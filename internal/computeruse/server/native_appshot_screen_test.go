package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"

	"github.com/tmc/axmcp/internal/appshotmcp"

	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/computeruse"
)

type appshotScreenTestBackend struct {
	*nativeDiscoveryTestBackend
	screen        bool
	screenQueries int
	denyAX        bool
	denyApproval  bool
}

func (b *appshotScreenTestBackend) AppshotAccess(ctx context.Context, app computeruse.AppInfo, screen bool) (computeruse.PermissionState, computeruse.ApprovalState, error) {
	if screen {
		b.screenQueries++
		return b.DiscoveryAccess(ctx, app)
	}
	return computeruse.PermissionState{AccessibilityGranted: !b.denyAX}, computeruse.ApprovalState{Approved: !b.denyApproval}, ctx.Err()
}

func (b *appshotScreenTestBackend) DiscoveryAccess(ctx context.Context, app computeruse.AppInfo) (computeruse.PermissionState, computeruse.ApprovalState, error) {
	return computeruse.PermissionState{AccessibilityGranted: !b.denyAX, ScreenRecordingGranted: b.screen}, computeruse.ApprovalState{Approved: !b.denyApproval}, ctx.Err()
}

func TestNativeAppshotInitialAccess(t *testing.T) {
	for _, tc := range []struct {
		name, policy, code   string
		ax, approval, screen bool
	}{
		{"AX denied", "auto", "permission_denied", false, true, true},
		{"approval denied", "auto", "approval_required", true, false, true},
		{"required screen denied", "required", "permission_denied", true, true, false},
		{"auto screen denied", "auto", "", true, true, false},
		{"omit screen denied", "omit", "", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, old, windows := appshotNativeFixture(t)
			b := &appshotScreenTestBackend{nativeDiscoveryTestBackend: old.nativeDiscoveryTestBackend, denyAX: !tc.ax, denyApproval: !tc.approval, screen: tc.screen}
			r.backend = b
			out, err := r.appshot(t.Context(), nil, nativeAppshotInput{TargetHandle: "handle", Image: tc.policy})
			if appshot.ErrorCode(err) != tc.code {
				t.Fatalf("error=%v want %s", err, tc.code)
			}
			if tc.code != "" && (windows.calls != 0 || out.Context != "" || len(out.PNG) != 0) {
				t.Fatal("denied operation captured or returned content")
			}
			if tc.code == "" && (windows.calls != 1 || out.Context == "" || len(out.PNG) != 0) {
				t.Fatal("text-only capture failed")
			}
			if tc.policy == "omit" && b.screenQueries != 0 {
				t.Fatal("omit queried screen")
			}
		})
	}
}

func TestNativeAppshotQueuedDeadline(t *testing.T) {
	r, _, windows := appshotNativeFixture(t)
	observed := nativeTestObserve(t, r)
	observation := r.observation
	r.gate <- struct{}{}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
	defer cancel()
	out, err := r.appshot(ctx, nil, nativeAppshotInput{TargetHandle: "handle", Image: "omit"})
	<-r.gate
	if appshot.ErrorCode(err) != "deadline_exceeded" || out.Context != "" || windows.calls != 0 || r.observation != observation {
		t.Fatalf("queued deadline captured or published: %v", err)
	}
	lease, err := r.store.Acquire(observed.StateID)
	if err != nil {
		t.Fatal("queued capture changed action lease:", err)
	}
	lease.Close()
}
func TestNativeAppshotScreenRevocationAfterEncoding(t *testing.T) {
	for _, policy := range []string{"auto", "required"} {
		t.Run(policy, func(t *testing.T) {
			r, old, w := appshotNativeFixture(t)
			b := &appshotScreenTestBackend{nativeDiscoveryTestBackend: old.nativeDiscoveryTestBackend, screen: true}
			r.backend = b
			var pixels bytes.Buffer
			if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
				t.Fatal(err)
			}
			data := pixels.Bytes()
			target := w.targets[0]
			meta := &computeruse.ScreenshotInfo{ImageID: fmt.Sprintf("%x", sha256.Sum256(data)), Width: 2, Height: 2, SourceKind: "window", TargetWindow: target.Window.WindowID, GlobalRect: computeruse.CaptureRect{Width: 2, Height: 1}, ScaleX: 1, ScaleY: 2, Displays: []computeruse.DisplayInfo{{ID: 1, Bounds: computeruse.CaptureRect{Width: 100, Height: 100}, PixelWidth: 200, PixelHeight: 200}}}
			w.captureShot = func(context.Context) (appshot.Result, error) {
				now := time.Now()
				return appshot.Build(target.App, target.Window, target.Start, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}, data, meta, appshot.Options{Image: policy}, now, now)
			}
			out, err := r.appshotComplete(t.Context(), nil, nativeAppshotInput{TargetHandle: "handle", Image: policy}, func(shot appshot.Result) error {
				if _, err := appshotmcp.ToolResult(shot); err != nil {
					return err
				}
				b.screen = false
				return nil
			})
			if appshot.ErrorCode(err) != "permission_denied" || len(out.PNG) != 0 {
				t.Fatalf("screen permission revoked after serialization: error=%v returned_pixels=%d", err, len(out.PNG))
			}
		})
	}
}

func TestNativeAppshotTextScreenHistory(t *testing.T) {
	for _, policy := range []string{"auto", "omit"} {
		t.Run(policy, func(t *testing.T) {
			r, old, w := appshotNativeFixture(t)
			b := &appshotScreenTestBackend{nativeDiscoveryTestBackend: old.nativeDiscoveryTestBackend, screen: true}
			r.backend = b
			w.captureShot = func(context.Context) (appshot.Result, error) {
				target := w.targets[0]
				now := time.Now()
				return appshot.Build(target.App, target.Window, target.Start, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}, nil, nil, appshot.Options{Image: policy}, now, now)
			}
			out, err := r.appshotComplete(t.Context(), nil, nativeAppshotInput{TargetHandle: "handle", Image: policy}, func(shot appshot.Result) error {
				if _, err := appshotmcp.ToolResult(shot); err != nil {
					return err
				}
				b.screen = false
				return nil
			})
			if policy == "auto" {
				if appshot.ErrorCode(err) != "permission_denied" || out.Context != "" {
					t.Fatalf("downgraded result survived revocation: %v", err)
				}
			} else if err != nil || out.Context == "" || b.screenQueries != 0 {
				t.Fatalf("omit required screen: %v", err)
			}
		})
	}
}

// The fixture capture does not call access itself: the third request is the
// runner's publication gate, after the registered handler prepares ToolResult.
type appshotFinalGateBackend struct {
	*appshotScreenTestBackend
	checks int
	deny   string
}

func (b *appshotFinalGateBackend) AppshotAccess(ctx context.Context, app computeruse.AppInfo, screen bool) (computeruse.PermissionState, computeruse.ApprovalState, error) {
	b.checks++
	if b.checks == 3 {
		switch b.deny {
		case "AX":
			b.denyAX = true
		case "approval":
			b.denyApproval = true
		case "screen":
			b.screen = false
		}
	}
	return b.appshotScreenTestBackend.AppshotAccess(ctx, app, screen)
}

func TestNativeAppshotWireFinalGate(t *testing.T) {
	for _, denied := range []string{"AX", "approval", "screen"} {
		for _, policy := range []string{"auto", "required", "omit"} {
			t.Run(denied+"/"+policy, func(t *testing.T) {
				r, old, windows := appshotNativeFixture(t)
				b := &appshotFinalGateBackend{appshotScreenTestBackend: &appshotScreenTestBackend{nativeDiscoveryTestBackend: old.nativeDiscoveryTestBackend, screen: true}, deny: denied}
				r.backend = b
				var pixels bytes.Buffer
				if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
					t.Fatal(err)
				}
				data := pixels.Bytes()
				target := windows.targets[0]
				meta := &computeruse.ScreenshotInfo{ImageID: fmt.Sprintf("%x", sha256.Sum256(data)), Width: 2, Height: 2, SourceKind: "window", TargetWindow: target.Window.WindowID, GlobalRect: computeruse.CaptureRect{Width: 2, Height: 1}, ScaleX: 1, ScaleY: 2, Displays: []computeruse.DisplayInfo{{ID: 1, Bounds: computeruse.CaptureRect{Width: 100, Height: 100}, PixelWidth: 200, PixelHeight: 200}}}
				windows.captureShot = func(context.Context) (appshot.Result, error) {
					now := time.Now()
					return appshot.Build(target.App, target.Window, target.Start, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1, Title: "private-final-gate-marker"}}}, data, meta, appshot.Options{Image: policy}, now, now)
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
				result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "native_appshot", Arguments: map[string]any{"target_handle": "handle", "image": policy}})
				if err != nil {
					t.Fatal(err)
				}
				if b.checks != 3 || windows.calls != 1 {
					t.Fatalf("checks=%d captures=%d", b.checks, windows.calls)
				}
				if policy == "omit" && b.screenQueries != 0 {
					t.Fatal("omit queried screen permission")
				}
				if denied == "screen" && policy == "omit" {
					inputs, err := appshotmcp.ModelInputs(result)
					if result.IsError || err != nil || len(inputs) != 1 || len(result.Content) != 2 {
						t.Fatalf("omit failed final screen gate: result=%+v err=%v", result, err)
					}
					return
				}
				if !result.IsError || len(result.Content) != 1 || b.checks != 3 || windows.calls != 1 {
					t.Fatalf("final gate did not discard prepared blocks: result=%+v checks=%d captures=%d", result, b.checks, windows.calls)
				}
				raw, err := json.Marshal(result.StructuredContent)
				if err != nil {
					t.Fatal(err)
				}
				var metadata map[string]json.RawMessage
				if err := json.Unmarshal(raw, &metadata); err != nil {
					t.Fatal(err)
				}
				if len(metadata) != 1 || metadata["error"] == nil || bytes.Contains(raw, []byte("private-final-gate-marker")) {
					t.Fatalf("captured metadata in failure: %s", raw)
				}
				text, ok := result.Content[0].(*mcp.TextContent)
				code := "permission_denied"
				if denied == "approval" {
					code = "approval_required"
				}
				if !ok || !strings.Contains(text.Text, code) || strings.Contains(text.Text, "private-final-gate-marker") || strings.Contains(text.Text, "<appshot") {
					t.Fatalf("unsanitized final gate failure: %+v", result.Content)
				}
			})
		}
	}
}

func TestNativeAppshotWireCaptureAuthorization(t *testing.T) {
	for _, stage := range []string{"initial", "capture"} {
		for _, denied := range []string{"AX", "approval", "screen"} {
			for _, policy := range []string{"auto", "required", "omit"} {
				t.Run(stage+"/"+denied+"/"+policy, func(t *testing.T) {
					r, old, windows := appshotNativeFixture(t)
					b := &appshotScreenTestBackend{nativeDiscoveryTestBackend: old.nativeDiscoveryTestBackend, screen: true}
					r.backend = b
					deny := func() {
						switch denied {
						case "AX":
							b.denyAX = true
						case "approval":
							b.denyApproval = true
						case "screen":
							b.screen = false
						}
					}
					if stage == "initial" {
						deny()
					}
					windows.captureShot = func(context.Context) (appshot.Result, error) {
						target := windows.targets[0]
						var data []byte
						var metadata *computeruse.ScreenshotInfo
						if policy != "omit" && b.screen {
							var pixels bytes.Buffer
							if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
								return appshot.Result{}, err
							}
							data = pixels.Bytes()
							metadata = &computeruse.ScreenshotInfo{ImageID: fmt.Sprintf("%x", sha256.Sum256(data)), Width: 2, Height: 2, SourceKind: "window", TargetWindow: target.Window.WindowID, GlobalRect: computeruse.CaptureRect{Width: 2, Height: 1}, ScaleX: 1, ScaleY: 2, Displays: []computeruse.DisplayInfo{{ID: 1, Bounds: computeruse.CaptureRect{Width: 100, Height: 100}, PixelWidth: 200, PixelHeight: 200}}}
						}
						now := time.Now()
						shot, err := appshot.Build(target.App, target.Window, target.Start, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1, Title: "private-capture-gate-marker"}}}, data, metadata, appshot.Options{Image: policy}, now, now)
						if stage == "capture" {
							deny()
						}
						return shot, err
					}
					s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
					registerNativeAppshotTool(s, r)
					st, ct := mcp.NewInMemoryTransports()
					ss, err := s.Connect(t.Context(), st, nil)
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
					result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "native_appshot", Arguments: map[string]any{"target_handle": "handle", "image": policy}})
					if err != nil {
						t.Fatal(err)
					}
					code := "permission_denied"
					if denied == "approval" {
						code = "approval_required"
					}
					if denied == "screen" && (policy == "omit" || (stage == "initial" && policy == "auto")) {
						code = ""
					}
					wantCaptures := 1
					if stage == "initial" && code != "" {
						wantCaptures = 0
					}
					if windows.calls != wantCaptures || result.IsError != (code != "") {
						t.Fatalf("result=%+v captures=%d", result, windows.calls)
					}
					if policy == "omit" && b.screenQueries != 0 {
						t.Fatal("omit queried screen permission")
					}
					if code == "" {
						inputs, err := appshotmcp.ModelInputs(result)
						if err != nil || len(inputs) != 1 {
							t.Fatalf("text-only capture failed: %v", err)
						}
						var shot appshot.Result
						data, err := json.Marshal(result.StructuredContent)
						if err != nil {
							t.Fatal(err)
						}
						if err := json.Unmarshal(data, &shot); err != nil {
							t.Fatal(err)
						}
						if policy == "auto" && (len(shot.Warnings) != 1 || shot.Warnings[0] != "image_unavailable") {
							t.Fatal("missing denied-auto warning")
						}
						if policy == "omit" && len(shot.Warnings) != 0 {
							t.Fatal("omit returned screen warning")
						}
						return
					}
					if len(result.Content) != 1 {
						t.Fatal("capture denial returned attachment blocks")
					}
					text, ok := result.Content[0].(*mcp.TextContent)
					if !ok || !strings.Contains(text.Text, code) || strings.Contains(text.Text, "private") {
						t.Fatal("unsanitized capture denial")
					}
					data, err := json.Marshal(result.StructuredContent)
					if err != nil {
						t.Fatal(err)
					}
					var metadata map[string]json.RawMessage
					if err := json.Unmarshal(data, &metadata); err != nil {
						t.Fatal(err)
					}
					if len(metadata) != 1 || metadata["error"] == nil || bytes.Contains(data, []byte("private")) {
						t.Fatal("capture denial returned captured metadata")
					}
				})
			}
		}
	}
}

func TestNativeAppshotWireTextScreenHistory(t *testing.T) {
	for _, policy := range []string{"auto", "omit"} {
		t.Run(policy, func(t *testing.T) {
			r, old, windows := appshotNativeFixture(t)
			b := &appshotFinalGateBackend{appshotScreenTestBackend: &appshotScreenTestBackend{nativeDiscoveryTestBackend: old.nativeDiscoveryTestBackend, screen: true}, deny: "screen"}
			r.backend = b
			var prepared appshot.Result
			windows.captureShot = func(context.Context) (appshot.Result, error) {
				target := windows.targets[0]
				now := time.Now()
				var err error
				prepared, err = appshot.Build(target.App, target.Window, target.Start, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1, Title: "private-text-history-marker"}}}, nil, nil, appshot.Options{Image: policy}, now, now)
				return prepared, err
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
			result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "native_appshot", Arguments: map[string]any{"target_handle": "handle", "image": policy}})
			if err != nil {
				t.Fatal(err)
			}
			if b.checks != 3 || windows.calls != 1 || prepared.Context == "" || prepared.Image != nil || len(prepared.PNG) != 0 {
				t.Fatal("did not exercise prepared text at final permission gate")
			}
			if policy == "omit" {
				inputs, err := appshotmcp.ModelInputs(result)
				if result.IsError || err != nil || len(inputs) != 1 || inputs[0].Text != prepared.Context || b.screenQueries != 0 || len(prepared.Warnings) != 0 {
					t.Fatalf("omit required screen: result=%+v error=%v", result, err)
				}
				return
			}
			if len(prepared.Warnings) != 1 || prepared.Warnings[0] != "image_unavailable" || !result.IsError || len(result.Content) != 1 {
				t.Fatalf("downgraded auto survived revocation: %+v", result)
			}
			text, ok := result.Content[0].(*mcp.TextContent)
			if !ok || !strings.Contains(text.Text, "permission_denied") || strings.Contains(text.Text, "private") || strings.Contains(text.Text, "<appshot") {
				t.Fatal("text history denial leaked context")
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
				t.Fatalf("text history denial leaked metadata: %s", data)
			}
		})
	}
}

// The third access is after registered-handler serialization, as in the final
// permission matrix. Wait for cancellation there rather than inside capture.
type appshotFinalCancellationBackend struct {
	*appshotScreenTestBackend
	checks int
	cancel context.CancelFunc
}

func (b *appshotFinalCancellationBackend) AppshotAccess(ctx context.Context, app computeruse.AppInfo, screen bool) (computeruse.PermissionState, computeruse.ApprovalState, error) {
	b.checks++
	if b.checks == 3 {
		if b.cancel != nil {
			b.cancel()
		}
		<-ctx.Done()
	}
	return b.appshotScreenTestBackend.AppshotAccess(ctx, app, screen)
}

func TestNativeAppshotWireFinalCancellation(t *testing.T) {
	for _, stage := range []string{"deadline", "client cancellation"} {
		for _, policy := range []string{"auto", "required", "omit"} {
			t.Run(stage+"/"+policy, func(t *testing.T) {
				r, old, windows := appshotNativeFixture(t)
				observed := nativeTestObserve(t, r)
				observation := r.observation
				b := &appshotFinalCancellationBackend{appshotScreenTestBackend: &appshotScreenTestBackend{nativeDiscoveryTestBackend: old.nativeDiscoveryTestBackend, screen: true}}
				r.backend = b
				var pixels bytes.Buffer
				if err := png.Encode(&pixels, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
					t.Fatal(err)
				}
				data := pixels.Bytes()
				target := windows.targets[0]
				meta := &computeruse.ScreenshotInfo{ImageID: fmt.Sprintf("%x", sha256.Sum256(data)), Width: 2, Height: 2, SourceKind: "window", TargetWindow: target.Window.WindowID, GlobalRect: computeruse.CaptureRect{Width: 2, Height: 1}, ScaleX: 1, ScaleY: 2, Displays: []computeruse.DisplayInfo{{ID: 1, Bounds: computeruse.CaptureRect{Width: 100, Height: 100}, PixelWidth: 200, PixelHeight: 200}}}
				now := time.Now()
				shot, err := appshot.Build(target.App, target.Window, target.Start, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1, Title: "private-final-cancellation-marker"}}}, data, meta, appshot.Options{Image: policy}, now, now)
				if err != nil {
					t.Fatal(err)
				}
				windows.captureShot = func(context.Context) (appshot.Result, error) { return shot, nil }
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
							// The SDK annotates the returned result after middleware.
							// Freeze it here before another goroutine inspects it.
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
				timeout := 1000
				if stage == "client cancellation" {
					b.cancel = cancel
					timeout = 30000
				}
				result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "native_appshot", Arguments: map[string]any{"target_handle": "handle", "image": policy, "timeout_ms": timeout}})
				if stage == "client cancellation" {
					if !errors.Is(err, context.Canceled) || result != nil {
						t.Fatalf("cancelled client received result=%+v error=%v", result, err)
					}
				} else {
					if err != nil || result == nil || !result.IsError || len(result.Content) != 1 {
						t.Fatalf("final deadline returned result=%+v error=%v", result, err)
					}
					text, ok := result.Content[0].(*mcp.TextContent)
					if !ok || !strings.Contains(text.Text, "deadline_exceeded") || strings.Contains(text.Text, "private") || strings.Contains(text.Text, "<appshot") {
						t.Fatal("final deadline leaked prepared content")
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
						t.Fatalf("final deadline retained metadata: %s", data)
					}
				}
				var completed response
				select {
				case completed = <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("server did not finish final cancellation")
				}
				serverResult, ok := completed.result.(*mcp.CallToolResult)
				if completed.err != nil || !ok || !serverResult.IsError || len(serverResult.Content) != 1 {
					t.Fatalf("server produced cancelled attachment: %+v error=%v", completed.result, completed.err)
				}
				text, ok := serverResult.Content[0].(*mcp.TextContent)
				code := "deadline_exceeded"
				if stage == "client cancellation" {
					code = "cancelled"
				}
				if !ok || !strings.Contains(text.Text, code) || strings.Contains(text.Text, "private") {
					t.Fatal("server final cancellation leaked context")
				}
				data, err = json.Marshal(serverResult.StructuredContent)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(data, &fields); err != nil {
					t.Fatal(err)
				}
				if len(fields) != 1 || fields["error"] == nil || bytes.Contains(data, []byte("private")) {
					t.Fatalf("server final cancellation leaked metadata: %s", data)
				}
				// Join server cleanup before inspecting retained state.
				err = r.run(t.Context(), 2000, func(context.Context) error {
					if b.checks != 3 || windows.calls != 1 || r.observation != observation || r.targets[ss]["handle"] != selected || selected.windows.refs != 1 || windows.closed.Load() != 0 {
						return fmt.Errorf("final cancellation changed capture, observation or ownership")
					}
					if policy == "omit" && b.screenQueries != 0 {
						return fmt.Errorf("omit queried screen permission")
					}
					return nil
				})
				if err != nil {
					t.Fatal(err)
				}
				lease, err := r.store.Acquire(observed.StateID)
				if err != nil {
					t.Fatal("final cancellation invalidated action lease:", err)
				}
				lease.Close()
			})
		}
	}
}
