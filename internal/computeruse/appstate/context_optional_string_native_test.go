package appstate

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
	"github.com/tmc/axmcp/internal/ui"
)

// TestContextOptionalStringNativeCapture uses only an explicitly supplied
// controlled fixture. It does not request permissions or change its UI.
func TestContextOptionalStringNativeCapture(t *testing.T) {
	if os.Getenv("AXMCP_APPSHOT_NATIVE_TEST") != "1" {
		t.Skip("controlled native fixture not requested")
	}
	pid, err := strconv.Atoi(os.Getenv("AXMCP_APPSHOT_FIXTURE_PID"))
	if err != nil || pid <= 0 {
		t.Skip("controlled AppshotFixture PID not supplied")
	}
	if !ui.IsTrusted() {
		t.Skip("Accessibility permission missing; live optional string capture unqualified")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	apps, err := ListApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, app := range apps {
		if app.PID == pid && app.BundleID == "dev.tmc.axmcp.appshotfixture" {
			found = true
		}
	}
	if !found {
		t.Fatal("PID is not the controlled AppshotFixture")
	}
	app := axuiautomation.NewApplicationFromPID(int32(pid))
	if app == nil {
		t.Fatal("fixture unavailable")
	}
	defer app.Close()
	windows := app.WindowList()
	defer releaseContextElements(windows)
	if len(windows) == 0 {
		t.Fatal("fixture has no windows")
	}
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	windowTitle := windows[0].Title()
	title := optionalStringValue(t, "controlled-prefix\x00full-tail")
	description := optionalStringValue(t, "")
	original := contextStringCopy
	t.Cleanup(func() { contextStringCopy = original })
	counts := make(map[string]int)
	contextStringCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
		name := contextStringValue(key)
		switch name {
		case "AXTitle":
			lib.Retain(title)
			*out = title
			counts[name]++
			return 0
		case "AXDescription":
			lib.Retain(description)
			*out = description
			counts[name]++
			return 0
		default:
			return original(ref, key, out)
		}
	}
	capture, err := CaptureContextWindow(ctx, computeruse.AppInfo{PID: pid}, windows[0].WindowID(), windows[0], 2000, "omit")
	if err != nil {
		t.Fatal(err)
	}
	if capture.Window.Title != windowTitle {
		t.Fatalf("window metadata changed: %q want %q", capture.Window.Title, windowTitle)
	}
	if len(capture.Nodes) == 0 {
		t.Fatal("fixture yielded no rows")
	}
	for _, node := range capture.Nodes {
		if node.Title != "controlled-prefix" || node.titleObservation != (contextOptionalPayload{text: "controlled-prefix\x00full-tail", present: true, status: scalarObserved}) {
			t.Fatalf("title projection/observation: %+v", node)
		}
		if node.Description != "" || node.descriptionObservation != (contextOptionalPayload{present: true, status: scalarObserved}) {
			t.Fatalf("description projection/observation: %+v", node)
		}
	}
	if counts["AXTitle"] != len(capture.Nodes) || counts["AXDescription"] != len(capture.Nodes) {
		t.Fatalf("query counts=%v rows=%d", counts, len(capture.Nodes))
	}
	t.Logf("controlled capture retained complete optional strings in %d rows with one query per attribute", len(capture.Nodes))
}
