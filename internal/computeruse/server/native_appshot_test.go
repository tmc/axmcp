package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/appshotmcp"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/computeruse"
)

type appshotTestBackend struct {
	*nativeDiscoveryTestBackend
	revoke   bool
	accesses int
	screen   bool
}

func (b *appshotTestBackend) DiscoveryAccess(ctx context.Context, app computeruse.AppInfo) (computeruse.PermissionState, computeruse.ApprovalState, error) {
	b.accesses++
	return computeruse.PermissionState{AccessibilityGranted: true, ScreenRecordingGranted: b.screen, Pending: !b.screen}, computeruse.ApprovalState{Approved: !b.deny && !(b.revoke && b.accesses > 1)}, ctx.Err()
}

type appshotTestWindows struct {
	*nativeTestWindowSet
	captureShot func(context.Context) (appshot.Result, error)
	calls       int
}

func (w *appshotTestWindows) CaptureAppshot(ctx context.Context, index int, options appshot.Options, access func(context.Context, computeruse.AppInfo) error) (appshot.Result, error) {
	w.calls++
	if w.captureShot != nil {
		return w.captureShot(ctx)
	}
	target := w.targets[index]
	return appshot.Result{Version: 1, AppshotID: "fixture", App: target.App, Window: target.Window, ProcessStart: target.Start, Context: "<appshot app=\"Fixture\" bundle-identifier=\"test.fixture\">\n[0] AXWindow\n</appshot>"}, nil
}
func appshotNativeFixture(t *testing.T) (*nativeRunner, *appshotTestBackend, *appshotTestWindows) {
	t.Helper()
	r, b := newDiscoveryTestRunner(t)
	b.target.Window.Width, b.target.Window.Height = 2, 1
	backend := &appshotTestBackend{nativeDiscoveryTestBackend: b}
	r.backend = backend
	windows := &appshotTestWindows{nativeTestWindowSet: &nativeTestWindowSet{done: make(chan struct{}), targets: []nativeTarget{b.target}}}
	r.targets[nil] = map[string]*nativeRetainedTarget{"handle": {windows: &nativeWindowGroup{nativeWindowSet: windows, refs: 1}, target: b.target}}
	return r, backend, windows
}
func TestNativeAppshotPreservesObservation(t *testing.T) {
	r, _, w := appshotNativeFixture(t)
	observed := nativeTestObserve(t, r)
	original := r.observation
	shot, err := r.appshot(t.Context(), nil, nativeAppshotInput{TargetHandle: "handle", Image: "omit"})
	if err != nil || shot.Context == "" {
		t.Fatalf("shot=%+v error=%v", shot, err)
	}
	if w.calls != 1 || r.observation != original || r.targets[nil]["handle"] == nil {
		t.Fatal("appshot changed retained target or current observation")
	}
	lease, err := r.store.Acquire(observed.StateID)
	if err != nil {
		t.Fatal("appshot invalidated action token:", err)
	}
	lease.Close()
}
func TestNativeAppshotRejectsForeignHandle(t *testing.T) {
	r, _, w := appshotNativeFixture(t)
	_, err := r.appshot(t.Context(), &mcp.CallToolRequest{Session: new(mcp.ServerSession)}, nativeAppshotInput{TargetHandle: "handle"})
	if appshot.ErrorCode(err) != "invalid_argument" || w.calls != 0 {
		t.Fatalf("error=%v calls=%d", err, w.calls)
	}
}
func TestNativeAppshotDiscardsFailures(t *testing.T) {
	for _, mode := range []string{"denied", "revoked", "cancelled", "changed", "capture", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			r, b, w := appshotNativeFixture(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch mode {
			case "denied":
				b.deny = true
			case "revoked":
				b.revoke = true
			case "cancelled":
				w.captureShot = func(context.Context) (appshot.Result, error) {
					cancel()
					return appshot.Result{Context: "private"}, nil
				}
			case "changed":
				w.changeBirth = true
			case "deadline":
				w.captureShot = func(ctx context.Context) (appshot.Result, error) {
					<-ctx.Done()
					return appshot.Result{Context: "private"}, nil
				}
			case "capture":
				w.captureShot = func(context.Context) (appshot.Result, error) {
					return appshot.Result{Context: "private"}, appshot.NewError("image_unavailable", fmt.Errorf("failed"))
				}
			}
			timeout := 30000
			if mode == "deadline" {
				timeout = 5
			}
			shot, err := r.appshot(ctx, nil, nativeAppshotInput{TargetHandle: "handle", TimeoutMS: timeout})
			if err == nil || shot.Context != "" || len(shot.PNG) != 0 {
				t.Fatalf("failure returned content: %+v %v", shot, err)
			}
			if mode == "cancelled" && appshot.ErrorCode(err) != "cancelled" {
				t.Fatalf("cancel code=%q", appshot.ErrorCode(err))
			}
			if mode == "deadline" && appshot.ErrorCode(err) != "deadline_exceeded" {
				t.Fatalf("deadline code=%q", appshot.ErrorCode(err))
			}
			if r.targets[nil]["handle"] == nil {
				t.Fatal("failure released target")
			}
		})
	}
}
func TestNativeAppshotWire(t *testing.T) {
	r, _, w := appshotNativeFixture(t)
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	registerNativeAppshotTool(server, r)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	// Wire handles are owned by the actual server connection.
	r.targets[ss] = r.targets[nil]
	delete(r.targets, nil)
	for _, args := range []map[string]any{{"TARGET_HANDLE": "handle", "image": "omit"}, {"target_handle": "handle", "image": "omit", "MAX_NODES": 0}, {"target_handle": "handle", "app": "Fixture"}, {"target_handle": "handle", "timeout_ms": 0}, {"target_handle": "handle", "max_nodes": nil}, {"target_handle": "handle", "image": "wrong"}, {"target_handle": "handle", "image": ""}} {
		result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "native_appshot", Arguments: args})
		if err != nil || !result.IsError {
			t.Fatalf("invalid arguments accepted: %+v %v", result, err)
		}
	}
	for _, raw := range []string{
		`{"target_handle":null,"target_handle":"handle","image":"omit"}`,
		`{"target_handle":"handle","image":"omit","max_nodes":0,"max_nodes":10}`,
		`{"target_handle":"handle","image":"omit","image":"omit"}`,
		`{"target_handle":"handle","image":"omit","max_nodes":0,"max_\u006eodes":10}`,
	} {
		result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "native_appshot", Arguments: json.RawMessage(raw)})
		if err != nil || !result.IsError {
			t.Fatalf("duplicate arguments accepted: %s result=%+v error=%v", raw, result, err)
		}
	}
	if w.calls != 0 {
		t.Fatal("invalid request read target")
	}
	result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "native_appshot", Arguments: map[string]any{"target_handle": "handle", "image": "omit"}})
	if err != nil || result.IsError || result.StructuredContent == nil {
		t.Fatalf("result=%+v error=%v", result, err)
	}
	texts := 0
	for _, content := range result.Content {
		if _, ok := content.(*mcp.TextContent); ok {
			texts++
		}
	}
	if texts != 2 {
		t.Fatalf("text blocks=%d", texts)
	}
}

func TestNativeAppshotImagePermissionPolicy(t *testing.T) {
	for _, policy := range []string{"auto", "omit", "required"} {
		t.Run(policy, func(t *testing.T) {
			r, _, w := appshotNativeFixture(t)
			_, err := r.appshot(t.Context(), nil, nativeAppshotInput{TargetHandle: "handle", Image: policy})
			if policy == "required" {
				if appshot.ErrorCode(err) != "permission_denied" || w.calls != 0 {
					t.Fatalf("required error=%v calls=%d", err, w.calls)
				}
			} else if err != nil || w.calls != 1 {
				t.Fatalf("%s error=%v calls=%d", policy, err, w.calls)
			}
		})
	}
}

func TestNativeAppshotAcquireWithoutScreenRecording(t *testing.T) {
	for _, policy := range []string{"auto", "omit"} {
		t.Run(policy, func(t *testing.T) {
			r, b, _ := appshotNativeFixture(t)
			r.clearTargets(nil)
			discovered, err := r.discover(t.Context(), nil, nativeDiscoverInput{App: "Fixture"})
			if err != nil || len(discovered.Windows) == 0 {
				t.Fatalf("discover=%+v error=%v", discovered, err)
			}
			d := r.discoveries[nil]
			d.windows.nativeWindowSet = &appshotTestWindows{nativeTestWindowSet: b.sets[0]}
			selected, err := r.selectTarget(t.Context(), nil, nativeSelectInput{SelectionID: discovered.Windows[0].SelectionID})
			if err != nil {
				t.Fatal(err)
			}
			out, err := r.appshot(t.Context(), nil, nativeAppshotInput{TargetHandle: selected.TargetHandle, Image: policy})
			if err != nil || out.Context == "" {
				t.Fatalf("appshot=%+v error=%v", out, err)
			}
		})
	}
}

func TestNativeAppshotRejectsCaptureIdentityMismatch(t *testing.T) {
	for _, field := range []string{"pid", "birth", "window"} {
		t.Run(field, func(t *testing.T) {
			r, _, w := appshotNativeFixture(t)
			target := w.targets[0]
			w.captureShot = func(context.Context) (appshot.Result, error) {
				out := appshot.Result{App: target.App, ProcessStart: target.Start, Window: target.Window, Context: "private"}
				switch field {
				case "pid":
					out.App.PID++
				case "birth":
					out.ProcessStart.Seconds++
				case "window":
					out.Window.WindowID++
				}
				return out, nil
			}
			out, err := r.appshot(t.Context(), nil, nativeAppshotInput{TargetHandle: "handle"})
			if appshot.ErrorCode(err) != "target_changed" || out.Context != "" {
				t.Fatalf("out=%+v error=%v", out, err)
			}
		})
	}
}

func TestNativeAppshotRevocationAfterEncoding(t *testing.T) {
	r, b, _ := appshotNativeFixture(t)
	out, err := r.appshotComplete(t.Context(), nil, nativeAppshotInput{TargetHandle: "handle"}, func(appshot.Result) error { b.deny = true; return nil })
	if appshot.ErrorCode(err) != "approval_required" || out.Context != "" {
		t.Fatalf("out=%+v error=%v", out, err)
	}
}

func TestNativeAppshotImageClientRoundTrip(t *testing.T) {
	r, b, w := appshotNativeFixture(t)
	b.screen = true
	var encoded bytes.Buffer
	pixels := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	pixels.Set(2, 1, color.NRGBA{R: 171, G: 25, B: 80, A: 255})
	if err := png.Encode(&encoded, pixels); err != nil {
		t.Fatal(err)
	}
	data := encoded.Bytes()
	target := w.targets[0]
	metadata := &computeruse.ScreenshotInfo{ImageID: fmt.Sprintf("%x", sha256.Sum256(data)), Width: 4, Height: 2, SourceKind: "window", TargetWindow: target.Window.WindowID, GlobalRect: computeruse.CaptureRect{Width: 2, Height: 1}, ScaleX: 2, ScaleY: 2, Displays: []computeruse.DisplayInfo{{ID: 1, Bounds: computeruse.CaptureRect{Width: 100, Height: 100}, PixelWidth: 200, PixelHeight: 200}}}
	w.captureShot = func(context.Context) (appshot.Result, error) {
		now := time.Now().UTC()
		return appshot.Build(target.App, target.Window, target.Start, []appshot.Node{{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow", Title: "Fixture"}}}, data, metadata, appshot.Options{Image: "auto"}, now, now)
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1"}, nil)
	registerNativeAppshotTool(server, r)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "fixture", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	r.targets[ss] = r.targets[nil]
	delete(r.targets, nil)
	result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "native_appshot", Arguments: map[string]any{"target_handle": "handle", "image": "auto"}})
	if err != nil || result.IsError {
		t.Fatalf("result=%+v error=%v", result, err)
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var shot appshot.Result
	if err := json.Unmarshal(raw, &shot); err != nil {
		t.Fatal(err)
	}
	if shot.Image == nil || shot.Image.Metadata.TargetWindow != target.Window.WindowID || shot.Image.Name != "appshot-"+shot.AppshotID+".png" || !strings.Contains(shot.Context, ` image="`+shot.Image.Name+`"`) {
		t.Fatalf("image binding=%+v", shot)
	}
	if len(shot.PNG) != 0 || bytes.Contains(raw, []byte(base64.StdEncoding.EncodeToString(data))) || bytes.Contains(raw, []byte("base64")) {
		t.Fatal("image bytes leaked into structured metadata")
	}
	images := 0
	for _, item := range result.Content {
		switch item := item.(type) {
		case *mcp.ImageContent:
			images++
			if !bytes.Equal(item.Data, data) {
				t.Fatal("MCP changed pixels")
			}
		case *mcp.TextContent:
			if strings.Contains(item.Text, base64.StdEncoding.EncodeToString(data)) {
				t.Fatal("image bytes leaked into text")
			}
		}
	}
	if images != 1 {
		t.Fatalf("images=%d", images)
	}
	for _, fallback := range []bool{false, true} {
		wire := *result
		if fallback {
			wire.StructuredContent = nil
		}
		inputs, err := appshotmcp.ModelInputs(&wire)
		if err != nil || len(inputs) != 2 {
			t.Fatalf("fallback=%v inputs=%+v error=%v", fallback, inputs, err)
		}
		if inputs[0].Type != "input_text" || inputs[0].Text != shot.Context || inputs[1].Type != "input_image" || inputs[1].Detail != "original" {
			t.Fatalf("inputs=%+v", inputs)
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(inputs[1].ImageURL, "data:image/png;base64,"))
		if err != nil || !bytes.Equal(decoded, data) {
			t.Fatal("model adapter changed pixels")
		}
	}
}

func TestNativeAppshotWireCancellation(t *testing.T) {
	for _, stage := range []string{"queue deadline", "capture deadline", "client cancellation"} {
		for _, policy := range []string{"auto", "required", "omit"} {
			t.Run(stage+"/"+policy, func(t *testing.T) {
				r, b, windows := appshotNativeFixture(t)
				b.screen = true
				observed := nativeTestObserve(t, r)
				observation := r.observation
				server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
				registerNativeAppshotTool(server, r)
				type response struct {
					result mcp.Result
					err    error
				}
				done := make(chan response, 1)
				server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
					return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
						result, err := next(ctx, method, req)
						if method == "tools/call" {
							// The SDK annotates results after middleware returns.
							var frozen mcp.CallToolResult
							data, snapshotErr := json.Marshal(result)
							if snapshotErr == nil {
								snapshotErr = json.Unmarshal(data, &frozen)
							}
							if snapshotErr == nil {
								snapshotErr = err
							}
							done <- response{&frozen, snapshotErr}
						}
						return result, err
					}
				})
				st, ct := mcp.NewInMemoryTransports()
				ss, err := server.Connect(t.Context(), st, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer ss.Close()
				cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ct, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer cs.Close()
				selected := r.targets[nil]["handle"]
				r.targets[ss] = r.targets[nil]
				delete(r.targets, nil)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				timeout := 10
				if stage == "client cancellation" {
					timeout = 1000
				}
				if stage == "queue deadline" {
					r.gate <- struct{}{}
				} else {
					windows.captureShot = func(ctx context.Context) (appshot.Result, error) {
						if stage == "client cancellation" {
							cancel()
						}
						<-ctx.Done()
						// A provider returning partial content after cancellation must
						// not turn it into a successful attachment.
						return appshot.Result{Context: "private-cancelled-marker", PNG: []byte("private-pixels")}, nil
					}
				}
				result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "native_appshot", Arguments: map[string]any{"target_handle": "handle", "image": policy, "timeout_ms": timeout}})
				if stage == "queue deadline" {
					<-r.gate
				}
				if stage == "client cancellation" {
					if !errors.Is(err, context.Canceled) || result != nil {
						t.Fatalf("cancelled client received result=%+v error=%v", result, err)
					}
				} else {
					if err != nil || result == nil || !result.IsError || len(result.Content) != 1 {
						t.Fatalf("deadline result=%+v error=%v", result, err)
					}
					text, ok := result.Content[0].(*mcp.TextContent)
					if !ok || !strings.Contains(text.Text, "deadline_exceeded") || strings.Contains(text.Text, "private") {
						t.Fatal("unsanitized deadline result")
					}
					data, err := json.Marshal(result.StructuredContent)
					if err != nil {
						t.Fatal(err)
					}
					var fields map[string]json.RawMessage
					if err := json.Unmarshal(data, &fields); err != nil {
						t.Fatal(err)
					}
					if len(fields) != 1 || fields["error"] == nil || bytes.Contains(data, []byte("private")) {
						t.Fatalf("deadline retained capture metadata: %s", data)
					}
				}
				var completed response
				select {
				case completed = <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("server did not finish cancelled capture")
				}
				serverResult, ok := completed.result.(*mcp.CallToolResult)
				if completed.err != nil || !ok || !serverResult.IsError || len(serverResult.Content) != 1 {
					t.Fatalf("server produced cancelled capture: %+v error=%v", completed.result, completed.err)
				}
				text, ok := serverResult.Content[0].(*mcp.TextContent)
				code := "deadline_exceeded"
				if stage == "client cancellation" {
					code = "cancelled"
				}
				if !ok || !strings.Contains(text.Text, code) || strings.Contains(text.Text, "private") || strings.Contains(text.Text, "<appshot") {
					t.Fatal("server capture cancellation leaked context")
				}
				data, err := json.Marshal(serverResult.StructuredContent)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(data, &fields); err != nil {
					t.Fatal(err)
				}
				if len(fields) != 1 || fields["error"] == nil || bytes.Contains(data, []byte("private")) {
					t.Fatalf("server capture cancellation leaked metadata: %s", data)
				}
				// Reacquiring the runner gate joins server-side cleanup even when
				// client cancellation returns before its notification is handled.
				err = r.run(t.Context(), 2000, func(context.Context) error {
					wantCalls := 1
					if stage == "queue deadline" {
						wantCalls = 0
					}
					if windows.calls != wantCalls || r.observation != observation || r.targets[ss]["handle"] != selected || selected.windows.refs != 1 || windows.closed.Load() != 0 {
						return fmt.Errorf("cancellation changed capture, observation or retained ownership")
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				lease, err := r.store.Acquire(observed.StateID)
				if err != nil {
					t.Fatal("cancellation invalidated action lease:", err)
				}
				lease.Close()
			})
		}
	}
}

func TestNativeAppshotContextLimitWire(t *testing.T) {
	r, b, w := appshotNativeFixture(t)
	observed := nativeTestObserve(t, r)
	original := r.observation
	w.captureShot = func(context.Context) (appshot.Result, error) {
		return appshot.Result{Version: 1, AppshotID: "fixture", App: b.target.App, Window: b.target.Window, ProcessStart: b.target.Start, Context: "<appshot app=\"Fixture\" bundle-identifier=\"test.fixture\">\n" + strings.Repeat("private-oversized-context-", 50000) + "</appshot>"}, nil
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	registerNativeAppshotTool(server, r)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	r.targets[ss] = r.targets[nil]
	delete(r.targets, nil)
	target := r.targets[ss]["handle"]
	result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "native_appshot", Arguments: map[string]any{"target_handle": "handle", "image": "omit"}})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.IsError || w.calls != 1 || len(result.Content) != 1 {
		t.Fatalf("oversized capture published: calls=%d", w.calls)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(text.Text, "resource_limit") || strings.Contains(text.Text, "private") {
		t.Fatal("unsanitized size failure")
	}
	data, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var metadata map[string]json.RawMessage
	if err = json.Unmarshal(data, &metadata); err != nil {
		t.Fatal(err)
	}
	if len(metadata) != 1 || metadata["error"] == nil || bytes.Contains(data, []byte("private")) {
		t.Fatal("oversized capture metadata published")
	}
	if r.observation != original || r.targets[ss]["handle"] != target || target.windows.refs != 1 {
		t.Fatal("size rejection changed observation or target ownership")
	}
	lease, err := r.store.Acquire(observed.StateID)
	if err != nil {
		t.Fatal("size rejection invalidated action lease:", err)
	}
	lease.Close()
}
