package appshot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/coregraphics"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
	"github.com/tmc/axmcp/internal/ui"
)

// TestNativeFixture is opt-in because it opens controlled AppKit windows. It
// never prompts for permissions; grant the test host permissions in advance.
func TestNativeFixture(t *testing.T) {
	if os.Getenv("AXMCP_APPSHOT_NATIVE_TEST") != "1" {
		t.Skip("set AXMCP_APPSHOT_NATIVE_TEST=1 to compile and open the controlled AppKit fixture")
	}
	if !ui.IsTrusted() {
		t.Skip("host lacks Accessibility permission; no permission prompt requested")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(home, "tmp", "axmcp", time.Now().Format("20060102")+"-native-fixture")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(base, "fixture-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if !t.Failed() && os.Getenv("AXMCP_APPSHOT_NATIVE_KEEP_ARTIFACTS") != "1" {
			_ = os.RemoveAll(dir)
		}
	}()
	bundle := filepath.Join(dir, "AppshotFixture.app", "Contents")
	if err := os.MkdirAll(filepath.Join(bundle, "MacOS"), 0700); err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict><key>CFBundleExecutable</key><string>AppshotFixture</string><key>CFBundleIdentifier</key><string>dev.tmc.axmcp.appshotfixture</string><key>CFBundleName</key><string>AppshotFixture</string><key>CFBundlePackageType</key><string>APPL</string><key>NSHighResolutionCapable</key><true/></dict></plist>`
	if err := os.WriteFile(filepath.Join(bundle, "Info.plist"), []byte(plist), 0600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(bundle, "MacOS", "AppshotFixture")
	source := os.Getenv("AXMCP_APPSHOT_FIXTURE_SOURCE")
	if source == "" {
		source = "testdata/AppshotFixture.swift"
	}
	build := exec.Command("swiftc", source, "-o", binary)
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compile fixture: %v: %s", err, out)
	}
	fixtureLogPath := filepath.Join(dir, "fixture.log")
	fixtureLog, err := os.OpenFile(fixtureLogPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer fixtureLog.Close()
	cmd := exec.Command(binary, dir)
	cmd.Stdout, cmd.Stderr = fixtureLog, fixtureLog
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	// Fixture setup is separate from each capture request deadline.
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("fixture did not become ready; diagnostics=%s", fixtureLogPath)
		}
		time.Sleep(50 * time.Millisecond)
	}
	selector := strconv.Itoa(cmd.Process.Pid)
	// AppKit readiness does not establish that the running-app listing has
	// published this new process. Wait for the exact PID before capture begins.
	registration, cancelRegistration := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancelRegistration()
	var resolved computeruse.AppInfo
	backoff := 100 * time.Millisecond
	for {
		apps, err := appstate.ListApps(registration)
		if err != nil {
			t.Fatalf("fixture app registration: %v", err)
		}
		resolved, err = resolveRunningApp(apps, selector)
		if err == nil {
			break
		}
		select {
		case <-registration.Done():
			t.Fatalf("fixture app registration: %v: %v", registration.Err(), err)
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, time.Second)
	}
	if resolved.BundleID != "dev.tmc.axmcp.appshotfixture" {
		t.Fatalf("fixture bundle identity=%q", resolved.BundleID)
	}
	app := axuiautomation.NewApplicationFromPID(int32(cmd.Process.Pid))
	if app == nil {
		t.Fatal("connect fixture")
	}
	defer app.Close()
	windows := waitFixtureWindows(t, app)
	defer func() {
		for _, w := range windows {
			if w != nil {
				w.Release()
			}
		}
	}()
	if len(windows) != 2 {
		t.Fatalf("window count=%d want 2", len(windows))
	}
	editorText := "appshot-visible-editor\n" + strings.Repeat("fixture filler line\n", 40) + "appshot-offscreen-document-secret"
	ids := map[uint32]bool{}
	for _, w := range windows {
		id := w.WindowID()
		if id == 0 || ids[id] {
			t.Fatalf("invalid fixture window ID %d", id)
		}
		ids[id] = true
		result, err := Capture(context.Background(), selector, id, Options{Image: "omit"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if result.Window.WindowID != id || result.Window.Title != "Appshot Same Title" || result.Image != nil {
			t.Fatalf("window metadata=%+v image=%v", result.Window, result.Image)
		}
		for _, chrome := range []string{"close button", "full screen button", "minimize button", "increment arrow button", "decrement arrow button", "increment page button", "decrement page button"} {
			if strings.Contains(result.Context, "\t"+chrome) {
				t.Fatalf("empty native chrome retained: %s", chrome)
			}
		}
		if !strings.Contains(result.Context, body(nativePreamble(result.App.Name, result.Window.Title))+"\n") {
			t.Fatal("native framing missing")
		}
		if !strings.Contains(result.Context, `standard window Appshot Same Title`) {
			t.Fatal("native window role description missing")
		}
		if !strings.Contains(result.Context, "appshot-distinctive-window-") {
			t.Fatal("distinctive AX text missing")
		}
		for _, marker := range []string{`Help: appshot-help-hint`, `Placeholder: appshot-placeholder-hint`, `Details: appshot-value-description-hint`} {
			if !strings.Contains(result.Context, marker) {
				t.Fatalf("native descriptive attribute missing: %s", marker)
			}
		}
		for _, role := range []string{"scroll bar", "value indicator"} {
			found := false
			for _, line := range strings.Split(result.Context, "\n") {
				if strings.Contains(line, role+" ") {
					found = true
					if !strings.Contains(line, `(settable, float) 0`) || !strings.Contains(line, `(settable, float)`) {
						t.Fatalf("native %s numeric value missing: %s", role, line)
					}
				}
			}
			if !found {
				t.Fatalf("native %s missing", role)
			}
		}
		secureRow := "secure text field (settable) Help: appshot-secure-help-secret, Value: " + strings.Repeat("\uf79a", 32) + ", Details: appshot-secure-value-description-secret, Placeholder: appshot-secure-placeholder-secret"
		if !strings.Contains(result.Context, "\t"+secureRow+"\n") {
			t.Fatal("native secure field row missing")
		}
		if !strings.Contains(result.Context, editorText) {
			t.Fatal("full editor value missing")
		}
		if !strings.Contains(result.Context, "appshot-visible-editor") {
			t.Fatal("full editor prefix missing")
		}
		if strings.Contains(result.Context, "appshot-secret-must-never-appear") || result.Tree.OmittedSecureValues == 0 {
			t.Fatal("secure value omission failed")
		}
		if !coregraphics.CGPreflightScreenCaptureAccess() {
			t.Log("host lacks Screen Recording permission; required/image/scale qualification unavailable")
			continue
		}
		for _, mode := range []string{"auto", "required"} {
			image, err := Capture(context.Background(), selector, id, Options{Image: mode}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if image.Image == nil || len(image.PNG) == 0 {
				t.Fatalf("%s image missing", mode)
			}
			if err := ValidatePNG(image.PNG, &image.Image.Metadata); err != nil {
				t.Fatal(err)
			}

			assertFixturePixels(t, image, dir)
			if image.Image.Metadata.TargetWindow != id {
				t.Fatal("image target mismatch")
			}
		}
	}
	start, err := ReadProcessStart(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	send := func(t *testing.T, command string) {
		t.Helper()
		_ = os.Remove(filepath.Join(dir, "completed"))
		// Publish a complete command; the fixture polls concurrently.
		pending := filepath.Join(dir, "command.pending")
		if err := os.WriteFile(pending, []byte(command), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(pending, filepath.Join(dir, "command")); err != nil {
			t.Fatal(err)
		}
		until := time.Now().Add(5 * time.Second)
		for {
			if data, err := os.ReadFile(filepath.Join(dir, "completed")); err == nil && strings.TrimSpace(string(data)) == command {
				return
			}
			if time.Now().After(until) {
				t.Fatalf("fixture command %s did not complete", command)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}

	t.Run("value type controls", func(t *testing.T) {
		defer send(t, "remove-value-type-controls")
		send(t, "add-value-type-controls")
		lib, err := cfhandle.Open()
		if err != nil {
			t.Fatal(err)
		}
		framework, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			t.Fatal(err)
		}
		defer purego.Dlclose(framework)
		symbol, err := purego.Dlsym(framework, "CFGetTypeID")
		if err != nil {
			t.Fatal(err)
		}
		var typeID func(uintptr) uintptr
		purego.RegisterFunc(&typeID, symbol)
		key := corefoundation.CFStringCreateWithCString(0, "AXValue", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
		if key == 0 {
			t.Fatal("AXValue key unavailable")
		}
		defer lib.Release(uintptr(key))
		var target *axuiautomation.Element
		for _, w := range windows {
			el := fixtureElementByTitle(w, "appshot-value-slider", 0)
			if el != nil {
				el.Release()
				target = w
				break
			}
		}
		if target == nil {
			t.Fatal("owned value controls not found")
		}
		raw, err := appstate.CaptureContextWindow(t.Context(), resolved, target.WindowID(), target, 10000, "omit")
		if err != nil {
			t.Fatal(err)
		}
		shot, err := CaptureWindow(t.Context(), resolved, target, start, Options{Image: "omit"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		types := make(map[string]any)
		for _, marker := range []string{"appshot-value-static", "appshot-value-checkbox", "appshot-value-empty-string", "appshot-value-slider"} {
			el := fixtureElementByTitle(target, marker, 0)
			if el == nil {
				t.Fatalf("provider control missing: %s", marker)
			}
			var value uintptr
			status := axuiautomation.AXUIElementCopyAttributeValue(el.Ref(), uintptr(key), &value)
			role, subrole := el.Role(), el.Subrole()
			el.Release()
			if status != 0 || value == 0 {
				lib.Release(value)
				t.Fatalf("provider AXValue %s status=%d value=%x", marker, status, value)
			}
			id := typeID(value)
			name := "unknown"
			switch id {
			case uintptr(corefoundation.CFStringGetTypeID()):
				name = "string"
			case uintptr(corefoundation.CFBooleanGetTypeID()):
				name = "boolean"
			case uintptr(corefoundation.CFNumberGetTypeID()):
				name = "integer"
				if corefoundation.CFNumberIsFloatType(corefoundation.CFNumberRef(value)) {
					name = "float"
				}
			case uintptr(corefoundation.CFDateGetTypeID()):
				name = "date"
			}
			lib.Release(value)
			wantType := name
			if role == "AXCheckBox" && (subrole == "AXSwitch" || subrole == "AXToggle") {
				wantType = "boolean"
			}
			found := false
			for _, n := range raw.Nodes {
				if n.Title != marker {
					continue
				}
				found = true
				if !n.ValueType.Known || !n.ValueType.Present || n.ValueType.Name != wantType || n.Role != role || n.Subrole != subrole {
					t.Fatalf("value evidence marker=%s CFcategory=%s role=%s subrole=%s node=%+v", marker, name, role, subrole, n)
				}
				if marker == "appshot-value-empty-string" && (name != "string" || n.Value != "" || !n.Settable) {
					t.Fatalf("empty string provider=%+v", n)
				}
				if n.Description != "" || n.Help != "" || n.ValueDescription != "" || n.Placeholder != "" || n.URL != "" {
					t.Fatalf("unexpected control payload=%+v", n)
				}
				want := n.RoleDescription
				if n.Settable {
					if wantType == "string" {
						want += " (settable)"
					} else {
						want += " (settable, " + wantType + ")"
					}
				}
				want += " " + marker
				if n.Value != "" {
					want += ", Value: " + n.Value
				}
				rows := 0
				for _, line := range strings.Split(shot.Context, "\n") {
					if strings.Contains(line, marker) {
						rows++
						if strings.TrimLeft(line, "\t") != body(want) {
							t.Fatalf("value row=%q want=%q", line, want)
						}
					}
				}
				if rows != 1 {
					t.Fatalf("%s row count=%d", marker, rows)
				}
				types[marker] = map[string]any{"cf_type_id": id, "cf_category": name, "role": role, "subrole": subrole, "captured": n.ValueType, "settable": n.Settable, "value": n.Value}
				t.Logf("marker=%s CFtype=%d category=%s role=%s subrole=%q captured=%+v settable=%t", marker, id, name, role, subrole, n.ValueType, n.Settable)
			}
			if !found {
				t.Fatalf("captured control missing: %s", marker)
			}
		}
		for name, value := range map[string]any{"value-type-raw.json": raw, "value-type-result.json": shot, "value-type-provider.json": types} {
			data, err := json.MarshalIndent(value, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("value-type evidence=%s", dir)
	})

	t.Run("title acquisition", func(t *testing.T) {
		defer send(t, "title-restore")
		for _, command := range []string{"title-distinct", "title-empty"} {
			send(t, command)
			var provider struct {
				WindowID  uint32 `json:"window_id"`
				OwnerPID  int    `json:"owner_pid"`
				CGNumber  uint32 `json:"cg_number"`
				CGPresent bool   `json:"cg_title_present"`
				CGTitle   string `json:"cg_title"`
				AXTitle   string `json:"ax_title"`
			}
			data, err := os.ReadFile(filepath.Join(dir, "title.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &provider); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, command+"-provider.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			if provider.OwnerPID != cmd.Process.Pid || provider.CGNumber != provider.WindowID {
				t.Fatalf("provider identity=%+v", provider)
			}
			var target *axuiautomation.Element
			for _, w := range windows {
				if w.WindowID() == provider.WindowID {
					target = w
				}
			}
			if target == nil {
				t.Fatal("owned title window unavailable")
			}
			raw, err := appstate.CaptureContextWindow(t.Context(), resolved, provider.WindowID, target, 10000, "omit")
			if err != nil {
				t.Fatal(err)
			}
			want, present := provider.CGTitle, provider.CGPresent
			if !present {
				want, present = provider.AXTitle, true
			}
			if raw.Title == nil || raw.Title.Text != want || raw.Title.Present != present || raw.Window.Title != want {
				t.Fatalf("capture title=%+v window=%q provider=%+v", raw.Title, raw.Window.Title, provider)
			}
			rootFound := false
			for _, n := range raw.Nodes {
				if n.ParentIndex == -1 && n.Role == "AXWindow" {
					rootFound = true
					if n.Title != provider.AXTitle {
						t.Fatalf("raw AX root title=%q provider=%q", n.Title, provider.AXTitle)
					}
				}
			}
			if !rootFound {
				t.Fatal("raw AX root missing")
			}
			shot, err := CaptureWindow(t.Context(), resolved, target, start, Options{Image: "omit"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if shot.Window.Title != want || !strings.Contains(shot.Context, body(nativePreamble(shot.App.Name, want))+"\n") {
				t.Fatalf("title capture metadata=%q want=%q", shot.Window.Title, want)
			}
			for name, value := range map[string]any{command + "-raw.json": raw, command + "-result.json": shot, command + "-provider.json": provider} {
				data, err := json.MarshalIndent(value, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Logf("command=%s CG present=%t text=%q AX text=%q", command, provider.CGPresent, provider.CGTitle, provider.AXTitle)
			if command == "title-distinct" && (!provider.CGPresent || provider.CGTitle == provider.AXTitle) {
				t.Log("CG/AX precedence gate unqualified: provider did not expose differing titles")
			}
			if command == "title-empty" && (!provider.CGPresent || provider.CGTitle != "") {
				t.Log("present-empty CG gate unqualified: provider did not expose an empty CG string")
			}
		}
		t.Logf("title evidence=%s", dir)
	})

	t.Run("role presence controls", func(t *testing.T) {
		defer send(t, "remove-role-presence-controls")
		send(t, "add-role-presence-controls")
		var raw appstate.ContextCapture
		var target *axuiautomation.Element
		for _, w := range windows {
			capture, err := appstate.CaptureContextWindow(t.Context(), resolved, w.WindowID(), w, 10000, "omit")
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range capture.Nodes {
				if n.Title == "appshot-empty-role-button" {
					raw, target = capture, w
				}
			}
		}
		if target == nil {
			t.Fatal("owned role-presence controls not found")
		}
		shot, err := CaptureWindow(t.Context(), resolved, target, start, Options{Image: "omit"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, control := range []struct{ title, role string }{
			{"appshot-empty-role-button", "AXButton"},
			{"appshot-empty-role-checkbox", "AXCheckBox"},
		} {
			found := false
			for _, n := range raw.Nodes {
				if n.Title != control.title {
					continue
				}
				found = true
				if n.Role != control.role || n.RoleDescription != "" || !n.RoleDescriptionPresent {
					t.Fatalf("provider role evidence: %+v", n)
				}
				if n.FloatValue || n.Description != "" || n.Help != "" || n.ValueDescription != "" || n.Placeholder != "" || n.URL != "" {
					t.Fatalf("unexpected control payload: %+v", n)
				}
				want := control.title
				if n.Settable {
					want = "(settable) " + want
				}
				if n.Value != "" {
					want += ", Value: " + n.Value
				}
				rows := 0
				for _, line := range strings.Split(shot.Context, "\n") {
					if strings.Contains(line, control.title) {
						rows++
						if strings.TrimLeft(line, "\t") != body(want) {
							t.Fatalf("control row=%q want=%q", line, want)
						}
					}
				}
				if rows != 1 {
					t.Fatalf("%s row count=%d", control.title, rows)
				}
				t.Logf("provider title=%q role=%s present=%t description=%q settable=%t value=%q", n.Title, n.Role, n.RoleDescriptionPresent, n.RoleDescription, n.Settable, n.Value)
			}
			if !found {
				t.Fatalf("raw control missing: %s", control.title)
			}
		}
		for name, value := range map[string]any{"role-presence-raw.json": raw, "role-presence-result.json": shot} {
			data, err := json.MarshalIndent(value, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		t.Logf("role-presence evidence=%s", dir)
	})

	t.Run("retained full text", func(t *testing.T) {
		for _, w := range windows {
			shot, err := CaptureWindow(t.Context(), resolved, w, start, Options{Image: "omit"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(shot.Context, editorText) {
				t.Fatal("retained-window full editor text missing")
			}
		}
	})

	t.Run("focus framing", func(t *testing.T) {
		send(t, "focus-window")
		focused := app.FocusedElement()
		if focused == nil {
			t.Fatal("focused window unavailable")
		}
		defer focused.Release()
		focusedWindow := focused.WindowID()
		if focused.Role() != "AXWindow" || !ids[focusedWindow] {
			t.Fatal("fixture focus is not retained window")
		}
		for _, w := range windows {
			shot, err := Capture(t.Context(), selector, w.WindowID(), Options{Image: "omit"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			present := strings.Contains(shot.Context, "\nThe focused UI element is standard window Appshot Same Title\n")
			if present != (w.WindowID() == focusedWindow) {
				t.Fatalf("focus footer=%t window=%d focused=%d", present, w.WindowID(), focusedWindow)
			}
		}
	})

	t.Run("secure masks and focus", func(t *testing.T) {
		for _, tc := range []struct {
			command string
			count   int
		}{{"focus-secure", 32}, {"secure-empty", 0}, {"secure-short", 1}, {"secure-emoji", 160}} {
			send(t, tc.command)
			el := app.FocusedElement()
			if el == nil {
				t.Fatal("secure focus unavailable")
			}
			id := el.WindowID()
			secure := el.Subrole() == "AXSecureTextField"
			el.Release()
			if !secure || !ids[id] {
				t.Fatal("secure focus outside retained windows")
			}
			shot, err := Capture(t.Context(), selector, id, Options{Image: "omit"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			row := "secure text field (settable) Help: appshot-secure-help-secret"
			if tc.count > 0 {
				row += ", Value: " + strings.Repeat("\uf79a", tc.count)
			}
			row += ", Details: appshot-secure-value-description-secret, Placeholder: appshot-secure-placeholder-secret"
			if !strings.Contains(shot.Context, "\t"+row+"\n") || !strings.Contains(shot.Context, "\nThe focused UI element is "+row+"\n") || strings.Contains(shot.Context, "Selected text:") || strings.Contains(shot.Context, "appshot-secret-must-never-appear") {
				t.Fatalf("secure mask/focus mismatch: %s", tc.command)
			}
		}
	})

	t.Run("selected text", func(t *testing.T) {
		send(t, "select")
		el := app.FocusedElement()
		if el == nil {
			t.Fatal("selected fixture focus unavailable")
		}
		focusedWindow := el.WindowID()
		el.Release()
		if !ids[focusedWindow] {
			t.Fatal("selected fixture focus outside retained windows")
		}
		for _, w := range windows {
			result, err := Capture(context.Background(), selector, w.WindowID(), Options{Image: "omit"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			selected := strings.Contains(result.Context, "Selected text: ```\nappshot-selected-text\n```\n\nNote:")
			if selected && strings.Contains(result.Context, "The focused UI element is") {
				t.Fatal("focus sentence emitted beside selection")
			}
			if selected != (w.WindowID() == focusedWindow) {
				t.Fatalf("selection=%t captured window=%d focused window=%d", selected, w.WindowID(), focusedWindow)
			}
			if w.WindowID() != focusedWindow && strings.Contains(result.Context, "Selected text:") {
				t.Fatal("foreign-window selection included")
			}
		}
	})

	t.Run("focus preservation", func(t *testing.T) {
		focus := func() (uint32, bool) {
			t.Helper()
			el := app.FocusedElement()
			if el == nil {
				t.Fatal("fixture focused element unavailable")
			}
			defer el.Release()
			id := el.WindowID()
			if id == 0 {
				t.Fatal("fixture focused window unavailable")
			}
			return id, app.Root().BoolAttribute("AXFrontmost")
		}
		before, frontmost := focus()
		if !ids[before] {
			t.Fatal("fixture focus is outside retained windows")
		}
		for _, w := range windows {
			if w.WindowID() == before {
				continue
			}
			for _, mode := range []string{"omit", "required"} {
				if mode == "required" && !coregraphics.CGPreflightScreenCaptureAccess() {
					t.Skip("Screen Recording permission missing; image focus preservation unqualified")
				}
				if _, err := Capture(context.Background(), selector, w.WindowID(), Options{Image: mode}, nil); err != nil {
					t.Fatal(err)
				}
				after, active := focus()
				if after != before || active != frontmost {
					t.Fatalf("%s capture changed focus: window %d -> %d frontmost %t -> %t", mode, before, after, frontmost, active)
				}
			}
		}
	})

	t.Run("sheet", func(t *testing.T) {
		send(t, "sheet")
		defer send(t, "close-sheet")
		found := false
		for _, w := range windows {
			r, err := Capture(context.Background(), selector, w.WindowID(), Options{Image: "omit"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(r.Context, "appshot-distinctive-sheet") {
				found = true
				if !coregraphics.CGPreflightScreenCaptureAccess() {
					t.Skip("Screen Recording permission missing; sheet pixels unqualified")
				}
				shot, err := Capture(context.Background(), selector, w.WindowID(), Options{Image: "required"}, nil)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(shot.Context, "appshot-distinctive-sheet") {
					t.Fatal("sheet context missing from image capture")
				}
				decoded, err := png.Decode(bytes.NewReader(shot.PNG))
				if err != nil {
					t.Fatal(err)
				}
				// Color conversion may give cyan a nonzero red component.
				marked := 0
				for y := decoded.Bounds().Min.Y; y < decoded.Bounds().Max.Y; y++ {
					for x := decoded.Bounds().Min.X; x < decoded.Bounds().Max.X; x++ {
						r, g, b, _ := decoded.At(x, y).RGBA()
						if g > 50000 && b > 50000 && int64(g)-int64(r) > 20000 && int64(b)-int64(r) > 20000 {
							marked++
						}
					}
				}
				if marked < 100 {
					_ = os.WriteFile(filepath.Join(dir, "failed-sheet.png"), shot.PNG, 0600)
					t.Fatalf("sheet pixel marker missing: pixels=%d diagnostic=%s", marked, dir)
				}
			}
		}
		if !found {
			t.Skip("AppKit did not expose sheet in selected window AX subtree; sheet coverage unqualified")
		}
	})
	t.Run("moving capture", func(t *testing.T) {
		if !coregraphics.CGPreflightScreenCaptureAccess() {
			t.Skip("Screen Recording permission missing; movement during pixel capture unqualified")
		}
		send(t, "drift")
		defer send(t, "stop-drift")
		rejected := false
		for attempt := 0; attempt < 3; attempt++ {
			_, err := Capture(context.Background(), selector, windows[0].WindowID(), Options{Image: "required"}, nil)
			if ErrorCode(err) == "target_changed" || ErrorCode(err) == "capture_unstable" {
				rejected = true
				break
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if !rejected {
			t.Skip("no geometry change observed across bounded captures; movement rejection unqualified")
		}
	})
	for _, command := range []string{"minimize", "occlude"} {
		t.Run(command, func(t *testing.T) {
			if !coregraphics.CGPreflightScreenCaptureAccess() {
				t.Skip("Screen Recording permission missing; pixel behavior unqualified")
			}
			send(t, command)
			if command == "minimize" {
				defer send(t, "restore")
			}
			r, err := Capture(context.Background(), selector, windows[0].WindowID(), Options{Image: "required"}, nil)
			if err != nil {
				if ErrorCode(err) == "" {
					t.Fatal(err)
				}
				t.Logf("explicit unsupported case: %s", ErrorCode(err))
				return
			}
			if err := ValidatePNG(r.PNG, &r.Image.Metadata); err != nil {
				t.Fatal(err)
			}
			assertFixturePixels(t, r, dir)
		})
	}
	t.Run("large image resize", func(t *testing.T) {
		if !coregraphics.CGPreflightScreenCaptureAccess() {
			t.Skip("Screen Recording permission missing; large image resize unqualified")
		}
		// Restore before subsequent display/scale cases, including an initial
		// resize command whose acknowledgement times out after it took effect.
		defer send(t, "resize-small")
		send(t, "resize-large")
		var placement struct {
			WindowID  uint32                  `json:"window_id"`
			DisplayID uint32                  `json:"display_id"`
			Scale     float64                 `json:"scale"`
			Rect      computeruse.CaptureRect `json:"rect"`
		}
		data, err := os.ReadFile(filepath.Join(dir, "resize.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &placement); err != nil {
			t.Fatal(err)
		}
		if !ids[placement.WindowID] || placement.Scale <= 0 {
			t.Fatalf("fixture resize placement=%+v", placement)
		}
		// Raw capture is an independent source-size witness; generic appstate
		// capture has no appshot resize policy.
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		raw, err := appstate.CaptureContextWindow(ctx, resolved, placement.WindowID, nil, 10000, "required")
		if err != nil {
			t.Fatal(err)
		}
		if raw.Screenshot == nil || len(raw.PNG) == 0 {
			t.Fatal("raw fixture capture missing")
		}
		if err := ValidatePNG(raw.PNG, raw.Screenshot); err != nil {
			t.Fatal(err)
		}
		source := raw.Screenshot
		expectedWidth, expectedHeight, err := captureImageSize(source.Width, source.Height)
		if err != nil {
			t.Fatal(err)
		}
		if expectedWidth == source.Width && expectedHeight == source.Height {
			t.Skipf("owned window fits display but source%dx%d needs no reduction; large-image qualification unavailable", source.Width, source.Height)
		}
		assertFixturePixels(t, Result{PNG: raw.PNG, Context: "appshot-distinctive-window-0"}, dir)
		shot, err := Capture(t.Context(), selector, placement.WindowID, Options{Image: "required"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if shot.Image == nil || !strings.Contains(shot.Context, "appshot-distinctive-window-0") {
			t.Fatal("large context/image marker missing")
		}
		meta := shot.Image.Metadata
		if err := ValidatePNG(shot.PNG, &meta); err != nil {
			t.Fatal(err)
		}
		if err := validateWindowImage(shot.Window, &meta); err != nil {
			t.Fatal(err)
		}
		if max(meta.Width, meta.Height) > 1024 || min(meta.Width, meta.Height) > 768 || meta.Width != expectedWidth || meta.Height != expectedHeight {
			t.Fatalf("source%dx%d output%dx%d expected%dx%d", source.Width, source.Height, meta.Width, meta.Height, expectedWidth, expectedHeight)
		}
		hash := sha256.Sum256(shot.PNG)
		if meta.ImageID != fmt.Sprintf("%x", hash) || meta.ImageID == source.ImageID || bytes.Equal(raw.PNG, shot.PNG) {
			t.Fatal("resized image hash/bytes are stale")
		}
		if meta.TargetWindow != placement.WindowID || meta.GlobalRect != source.GlobalRect || shot.Window.X != raw.Window.X || shot.Window.Y != raw.Window.Y || shot.Window.Width != raw.Window.Width || shot.Window.Height != raw.Window.Height {
			t.Fatalf("logical window geometry changed: source=%+v image=%+v window=%+v", source, meta, shot.Window)
		}
		if math.Abs(meta.GlobalRect.X-placement.Rect.X) > 1 || math.Abs(meta.GlobalRect.Y-placement.Rect.Y) > 1 || math.Abs(meta.GlobalRect.Width-placement.Rect.Width) > 1 || math.Abs(meta.GlobalRect.Height-placement.Rect.Height) > 1 {
			t.Fatalf("fixture/source geometry mismatch: placement=%+v image=%+v", placement, meta)
		}
		if meta.ScaleX != float64(meta.Width)/meta.GlobalRect.Width || meta.ScaleY != float64(meta.Height)/meta.GlobalRect.Height {
			t.Fatal("transformed pixel scales are stale")
		}
		assertFixturePixels(t, shot, dir)
		if err := os.WriteFile(filepath.Join(dir, "resize-source.png"), raw.PNG, 0600); err != nil {
			t.Fatal(err)
		}
		if err := Export(t.Context(), filepath.Join(dir, "resize-result"), shot); err != nil {
			t.Fatal(err)
		}
		t.Logf("owned display=%d source=%dx%d resized=%dx%d backing_scale=%g logical=%+v scales=%g,%g source_hash=%s result_hash=%s artifacts=%s", placement.DisplayID, source.Width, source.Height, meta.Width, meta.Height, placement.Scale, meta.GlobalRect, meta.ScaleX, meta.ScaleY, source.ImageID, meta.ImageID, dir)
	})
	t.Run("mixed displays", func(t *testing.T) {
		if !coregraphics.CGPreflightScreenCaptureAccess() {
			t.Skip("Screen Recording permission missing; mixed-display pixels unqualified")
		}
		var screens []struct {
			DisplayID uint32  `json:"display_id"`
			Scale     float64 `json:"scale"`
		}
		data, err := os.ReadFile(filepath.Join(dir, "screens.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &screens); err != nil {
			t.Fatal(err)
		}
		byScale := make(map[float64]bool)
		byID := make(map[uint32]bool)
		for _, screen := range screens {
			byScale[screen.Scale] = true
			byID[screen.DisplayID] = true
		}
		if len(byID) < 2 {
			t.Skip("host has fewer than two displays; multi-display mapping unqualified")
		}
		// Select by the fixture's AX marker, independently of WindowList order.
		var id uint32
		for _, window := range windows {
			shot, err := Capture(context.Background(), selector, window.WindowID(), Options{Image: "omit"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(shot.Context, "appshot-distinctive-window-0") {
				id = window.WindowID()
			}
		}
		if id == 0 {
			t.Fatal("fixture window marker missing")
		}
		for _, screen := range screens {
			send(t, "display "+strconv.FormatUint(uint64(screen.DisplayID), 10))
			var placement struct {
				DisplayID uint32                  `json:"display_id"`
				WindowID  uint32                  `json:"window_id"`
				Scale     float64                 `json:"scale"`
				Rect      computeruse.CaptureRect `json:"rect"`
			}
			data, err := os.ReadFile(filepath.Join(dir, "placement.json"))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(data, &placement); err != nil {
				t.Fatal(err)
			}
			if placement.DisplayID != screen.DisplayID || placement.WindowID != id || placement.Scale != screen.Scale {
				t.Fatalf("fixture placement=%+v screen=%+v", placement, screen)
			}
			shot, err := Capture(context.Background(), selector, id, Options{Image: "required"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if shot.Image == nil || !strings.Contains(shot.Context, "appshot-distinctive-window-0") {
				t.Fatal("mixed-display context/image missing")
			}
			meta := shot.Image.Metadata
			if err := ValidatePNG(shot.PNG, &meta); err != nil {
				t.Fatal(err)
			}
			if meta.TargetWindow != id || math.Abs(meta.GlobalRect.X-placement.Rect.X) > 1 || math.Abs(meta.GlobalRect.Y-placement.Rect.Y) > 1 || math.Abs(meta.GlobalRect.Width-placement.Rect.Width) > 1 || math.Abs(meta.GlobalRect.Height-placement.Rect.Height) > 1 {
				t.Fatalf("AX/fixture geometry diverged: metadata=%+v placement=%+v", meta, placement)
			}
			if math.Abs(float64(meta.Width)-placement.Rect.Width*placement.Scale) > 1 || math.Abs(float64(meta.Height)-placement.Rect.Height*placement.Scale) > 1 {
				t.Fatalf("mixed-display pixel scale diverged: metadata=%+v placement=%+v", meta, placement)
			}
			contained := false
			for _, display := range meta.Displays {
				if display.ID == screen.DisplayID {
					r := meta.GlobalRect
					d := display.Bounds
					contained = r.X >= d.X && r.Y >= d.Y && r.X+r.Width <= d.X+d.Width && r.Y+r.Height <= d.Y+d.Height
				}
			}
			if !contained {
				t.Fatal("selected display does not contain fixture window")
			}
			assertFixturePixels(t, shot, dir)
			out := filepath.Join(dir, "mixed-display-"+strconv.FormatUint(uint64(screen.DisplayID), 10))
			if err := Export(context.Background(), out, shot); err != nil {
				t.Fatal(err)
			}
			t.Logf("display=%d backing_scale=%g PNG=%dx%d rect=%+v artifacts=%s", screen.DisplayID, placement.Scale, meta.Width, meta.Height, meta.GlobalRect, out)
		}
		t.Run("mixed backing scales", func(t *testing.T) {
			if len(byScale) < 2 {
				t.Skip("host displays have one backing scale; mixed-scale mapping unqualified")
			}
		})
	})
	t.Run("web content", func(t *testing.T) {
		send(t, "web")
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		recorded, err := os.ReadFile("testdata/native_web_body.txt")
		if err != nil {
			t.Fatal(err)
		}
		wantRow := body(nativeWebRowOracle(t, recorded))
		found := false
		var webWindow uint32
		for !found && ctx.Err() == nil {
			for _, w := range windows {
				shot, err := Capture(ctx, selector, w.WindowID(), Options{Image: "omit"}, nil)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "web-window-"+strconv.FormatUint(uint64(w.WindowID()), 10)+".txt"), []byte(shot.Context), 0600); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(shot.Context, "HTML content") {
					continue
				}
				if !strings.Contains(shot.Context, wantRow) {
					t.Fatalf("native web row mismatch; diagnostic=%s\ngot %s\nwant %s", dir, shot.Context, wantRow)
				}
				// The oracle's fixture used a distinct title/app name for safe
				// native-preview ownership. Normalize only those framing names.
				expectedBody := strings.ReplaceAll(string(recorded), "Appshot Web Native Probe", shot.Window.Title)
				expectedBody = strings.Replace(expectedBody, "App: AppshotWebFixture.", "App: "+shot.App.Name+".", 1)
				expectedContext := contextHeader(shot.App, shot.Window, nil) + body(expectedBody) + "\n</appshot>"
				if shot.Context != expectedContext {
					t.Fatalf("whole native web body mismatch; diagnostic=%s\ngot %s\nwant %s", dir, shot.Context, expectedContext)
				}

				found = true
				webWindow = w.WindowID()
				if err := os.WriteFile(filepath.Join(dir, "web-context.txt"), []byte(shot.Context), 0600); err != nil {
					t.Fatal(err)
				}
				for _, marker := range []string{"appshot-web-visible-heading", "appshot-web-visible-button", "appshot-web-visible-link", `[appshot-web-visible-link](example.invalid/appshot-link?a=1&amp;b=2)`, `URL: example.invalid/appshot-fixture`, "appshot-web-offscreen-secret", "appshot-web-offscreen-url", "[secure text field: Fixture password]", "[image: appshot-web-pixel-marker]"} {
					if !strings.Contains(shot.Context, marker) {
						t.Fatalf("visible web marker %s missing; diagnostic=%s", marker, dir)
					}
				}
				for _, marker := range []string{"appshot-web-hidden-secret", "appshot-web-script-secret", "appshot-web-secure-secret", "appshot-web-hidden-url"} {
					if strings.Contains(shot.Context, marker) {
						t.Fatalf("web context disclosed %s; diagnostic=%s", marker, dir)
					}
				}
				if strings.Count(shot.Context, "HTML content") != 1 || strings.Contains(shot.Context, "\n\t\t\tbutton") {
					t.Fatal("web document was not collapsed to one styled row")
				}
			}
			if !found {
				time.Sleep(100 * time.Millisecond)
			}
		}
		if !found {
			t.Fatalf("controlled web area absent; diagnostic=%s", dir)
		}
		t.Run("pixels", func(t *testing.T) {
			if !coregraphics.CGPreflightScreenCaptureAccess() {
				t.Skip("Screen Recording permission missing; web pixels unqualified")
			}
			shot, err := Capture(t.Context(), selector, webWindow, Options{Image: "required"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if shot.Image == nil || !strings.Contains(shot.Context, "appshot-web-visible-heading") {
				t.Fatal("web text/image pair missing")
			}
			assertFixturePixels(t, shot, dir)
			if err := Export(t.Context(), filepath.Join(dir, "web-image"), shot); err != nil {
				t.Fatal(err)
			}
			tool, err := ToolResult(shot)
			if err != nil {
				t.Fatal(err)
			}
			inputs, err := ModelInputs(tool)
			if err != nil || len(inputs) != 2 || inputs[0].Text != shot.Context {
				t.Fatalf("web model inputs: count=%d err=%v", len(inputs), err)
			}
		})
	})
	t.Run("web styles", func(t *testing.T) {
		send(t, "web-styles")
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		recorded, err := os.ReadFile("testdata/native_web_styles_body.txt")
		if err != nil {
			t.Fatal(err)
		}
		wantRow := body(nativeWebRowOracle(t, recorded))
		for ctx.Err() == nil {
			for _, w := range windows {
				shot, err := Capture(ctx, selector, w.WindowID(), Options{Image: "omit"}, nil)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(shot.Context, "Controlled appshot style matrix") {
					continue
				}
				if !strings.Contains(shot.Context, wantRow) {
					t.Fatalf("native style row mismatch; diagnostic=%s\ngot %s\nwant %s", dir, shot.Context, wantRow)
				}
				if err := os.WriteFile(filepath.Join(dir, "web-styles-context.txt"), []byte(shot.Context), 0600); err != nil {
					t.Fatal(err)
				}
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("controlled style area absent; diagnostic=%s", dir)
	})
	t.Run("web selection", func(t *testing.T) {
		send(t, "web-focus")
		var f struct{ Want string }
		recorded, err := os.ReadFile("testdata/native_web_focus.json")
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(recorded, &f); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		for ctx.Err() == nil {
			for _, w := range windows {
				shot, err := Capture(ctx, selector, w.WindowID(), Options{Image: "omit"}, nil)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(shot.Context, "Controlled appshot web focus") {
					if strings.Contains(shot.Context, "Selected text:") {
						t.Fatal("foreign-window web selection")
					}
					continue
				}
				expected := strings.ReplaceAll(f.Want, "Appshot Focus Native Probe", shot.Window.Title)
				expected = strings.Replace(expected, "App: AppshotFocusFixture.", "App: "+shot.App.Name+".", 1)
				want := contextHeader(shot.App, shot.Window, nil) + body(expected) + "\n</appshot>"
				if shot.Context != want {
					t.Fatalf("native web selection mismatch; diagnostic=%s\ngot %s\nwant %s", dir, shot.Context, want)
				}
				if err = os.WriteFile(filepath.Join(dir, "web-selection-context.txt"), []byte(shot.Context), 0600); err != nil {
					t.Fatal(err)
				}
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("controlled web focus absent; diagnostic=%s", dir)
	})
	t.Run("web empty selection", func(t *testing.T) {
		send(t, "web-focus-empty")
		var f struct{ Want string }
		recorded, err := os.ReadFile("testdata/native_web_empty_focus.json")
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(recorded, &f); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		for ctx.Err() == nil {
			for _, w := range windows {
				shot, err := Capture(ctx, selector, w.WindowID(), Options{Image: "omit"}, nil)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(shot.Context, "Controlled appshot web focus") {
					if strings.Contains(shot.Context, "Selected text:") {
						t.Fatal("foreign-window web selection")
					}
					continue
				}
				expected := strings.ReplaceAll(f.Want, "Appshot Empty Native Probe", shot.Window.Title)
				expected = strings.Replace(expected, "App: AppshotEmptyFixture.", "App: "+shot.App.Name+".", 1)
				want := contextHeader(shot.App, shot.Window, nil) + body(expected) + "\n</appshot>"
				if shot.Context != want {
					t.Fatalf("native web selection mismatch; diagnostic=%s\ngot %s\nwant %s", dir, shot.Context, want)
				}
				if err = os.WriteFile(filepath.Join(dir, "web-empty-selection-context.txt"), []byte(shot.Context), 0600); err != nil {
					t.Fatal(err)
				}
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("controlled web focus absent; diagnostic=%s", dir)
	})
	// Replacement keeps the same title while invalidating the retained AX ref.
	send(t, "replace")
	changed := false
	for _, w := range windows {
		_, err := CaptureWindow(context.Background(), computeruse.AppInfo{PID: cmd.Process.Pid}, w, start, Options{Image: "omit"}, nil)
		if ErrorCode(err) == "target_changed" {
			changed = true
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if !changed {
		t.Fatal("same-title replacement did not invalidate retained window")
	}

	t.Run("app exit", func(t *testing.T) {
		send(t, "exit")
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("fixture exit timed out")
		}
		until := time.Now().Add(5 * time.Second)
		for {
			_, err := ReadProcessStart(cmd.Process.Pid)
			if err != nil {
				break
			}
			if time.Now().After(until) {
				t.Fatal("fixture process did not exit")
			}
			time.Sleep(25 * time.Millisecond)
		}
		_, err := CaptureWindow(context.Background(), computeruse.AppInfo{PID: cmd.Process.Pid}, windows[0], start, Options{Image: "omit"}, nil)
		if ErrorCode(err) != "target_changed" {
			t.Fatalf("exited target error=%v", err)
		}
	})
	t.Run("app restart PID reuse", func(t *testing.T) {
		t.Skip("controlled PID reuse cannot be forced on host; injected process-birth regression covers changed instance")
	})

}

func assertFixturePixels(t *testing.T, result Result, dir string) {
	t.Helper()
	decoded, err := png.Decode(bytes.NewReader(result.PNG))
	if err != nil {
		t.Fatal(err)
	}
	wantMagenta := strings.Contains(result.Context, "appshot-distinctive-window-0") || strings.Contains(result.Context, "appshot-web-visible-heading")
	marked := 0
	bounds := decoded.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y += 2 {
		for x := bounds.Min.X; x < bounds.Max.X; x += 2 {
			r, g, b, _ := decoded.At(x, y).RGBA()
			if wantMagenta && r > 50000 && b > 50000 && g < 20000 {
				marked++
			}
			if !wantMagenta && r > 50000 && g > 50000 && b < 30000 {
				marked++
			}
		}
	}
	if marked < 100 {
		_ = os.WriteFile(filepath.Join(dir, "failed-marker.png"), result.PNG, 0600)
		t.Fatalf("selected-window pixel marker missing: marker pixels=%d magenta=%v diagnostic=%s", marked, wantMagenta, filepath.Join(dir, "failed-marker.png"))
	}

}

// fixtureElementByTitle retains only the matched owned element. Each child
// list is released during traversal; AXValue is read separately only on markers.
func fixtureElementByTitle(root *axuiautomation.Element, title string, depth int) (found *axuiautomation.Element) {
	if root == nil || depth > 32 {
		return nil
	}
	if root.Title() == title {
		return root
	}
	children := root.Children()
	defer func() {
		for _, child := range children {
			if child != nil && child != found {
				child.Release()
			}
		}
	}()
	for _, child := range children {
		if match := fixtureElementByTitle(child, title, depth+1); match != nil {
			return match
		}
	}
	return nil
}
