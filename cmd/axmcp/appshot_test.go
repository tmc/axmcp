package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/computeruse"
)

func appshotFixture(t *testing.T) appshot.Result {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	pixels := buf.Bytes()
	metadata := &computeruse.ScreenshotInfo{ImageID: fmt.Sprintf("%x", sha256.Sum256(pixels)), Width: 4, Height: 4, SourceKind: "window", TargetWindow: 7, GlobalRect: computeruse.CaptureRect{Width: 2, Height: 2}, ScaleX: 2, ScaleY: 2, Displays: []computeruse.DisplayInfo{{ID: 1, Bounds: computeruse.CaptureRect{Width: 2, Height: 2}, PixelWidth: 4, PixelHeight: 4}}}
	result, err := appshot.Build(computeruse.AppInfo{Name: "Fixture", BundleID: "com.example.fixture", PID: 123}, computeruse.WindowInfo{WindowID: 7, Title: "counter <1>", Width: 2, Height: 2}, appshot.ProcessStart{Seconds: 1}, []appshot.Node{{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow", Title: "counter <1>"}}}, pixels, metadata, appshot.Options{}, time.Now().UTC(), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestAXAppshotMCPClient(t *testing.T) {
	fixture := appshotFixture(t)
	server := mcp.NewServer(&mcp.Implementation{Name: "appshot-fixture", Version: "1"}, nil)
	calls := 0
	registerAXAppshotCapture(server, func(ctx context.Context, input axAppshotInput) (appshot.Result, error) {
		calls++
		if input.App != "Fixture" || input.WindowID != 7 {
			t.Errorf("selector=%+v", input)
		}
		return fixture, ctx.Err()
	}, nil)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "fixture-client", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	tool, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "ax_appshot", Arguments: map[string]any{"app": "Fixture", "window_id": 7}})
	if err != nil || tool.IsError {
		t.Fatalf("tool=%+v err=%v", tool, err)
	}
	inputs, err := appshot.ModelInputs(tool)
	if err != nil || len(inputs) != 2 || inputs[0].Text != fixture.Context || inputs[1].Detail != "original" {
		t.Fatalf("inputs=%+v err=%v", inputs, err)
	}
	if !strings.HasPrefix(inputs[1].ImageURL, "data:image/png;base64,") {
		t.Fatal("image was not delivered separately")
	}
	data, _ := json.Marshal(tool.StructuredContent)
	if bytes.Contains(data, []byte("base64")) || bytes.Contains(data, []byte("image_url")) {
		t.Fatal("pixels duplicated in metadata")
	}
	for _, args := range []map[string]any{
		{"APP": "Fixture", "window_id": 7}, {"app": "Fixture", "window_id": 7, "MAX_NODES": 0},
		{"app": "Fixture", "target_handle": "foreign"}, {"app": "Fixture", "max_nodes": 0}, {"app": "Fixture", "timeout_ms": nil}, {"app": "Fixture", "image": ""}, {"app": "Fixture", "window_id": 0}, {"app": "Fixture", "image": "wrong"},
	} {
		result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "ax_appshot", Arguments: args})
		if err != nil || !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "invalid_argument") {
			t.Fatalf("invalid args accepted: %v result=%+v err=%v", args, result, err)
		}
	}
	for _, raw := range []string{
		`{"app":null,"app":"Fixture","window_id":7}`,
		`{"app":"Fixture","window_id":7,"max_nodes":0,"max_nodes":10}`,
		`{"app":"Fixture","window_id":7,"image":"omit","image":"omit"}`,
		`{"app":"Fixture","window_id":7,"max_nodes":0,"max_\u006eodes":10}`,
	} {
		result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "ax_appshot", Arguments: json.RawMessage(raw)})
		if err != nil || !result.IsError {
			t.Fatalf("duplicate arguments accepted: %s result=%+v error=%v", raw, result, err)
		}
	}
	if calls != 1 {
		t.Fatalf("invalid arguments reached capture: calls=%d", calls)
	}
}

func TestAppshotCLI(t *testing.T) {
	fixture := appshotFixture(t)
	base, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-cli-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	for _, tc := range []struct {
		name    string
		args    []string
		wantErr bool
	}{
		{"metadata", []string{"--app", "Fixture"}, false},
		{"export", []string{"--app", "Fixture", "--output", filepath.Join(base, "capture")}, false},
		{"overwrite", []string{"--app", "Fixture", "--output", filepath.Join(base, "capture")}, true},
		{"missing app", nil, true}, {"zero timeout", []string{"--app", "Fixture", "--timeout-ms", "0"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := appshotCommand(func(context.Context, axAppshotInput) (appshot.Result, error) { return fixture, nil }, nil)
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetArgs(tc.args)
			err := cmd.ExecuteContext(t.Context())
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v want error=%v", err, tc.wantErr)
			}
			if tc.wantErr {
				if stdout.Len() != 0 {
					t.Fatal("failure leaked output")
				}
				return
			}
			var result appshot.Result
			if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Context != fixture.Context || result.PNG != nil || bytes.Contains(stdout.Bytes(), []byte("base64")) {
				t.Fatal("CLI metadata mismatch")
			}
		})
	}
	image, err := os.ReadFile(filepath.Join(base, "capture", "image.png"))
	if err != nil || !bytes.Equal(image, fixture.PNG) {
		t.Fatalf("exported PNG mismatch: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(base, "capture", "metadata.json"))
	if err != nil || !bytes.Contains(data, []byte(`"image_file": "image.png"`)) {
		t.Fatalf("missing image mapping: %v", err)
	}
}

func TestAXAppshotLateRevocation(t *testing.T) {
	for _, mode := range []string{"access", "screen"} {
		for _, policy := range []string{"auto", "required", "omit"} {
			t.Run(mode+"/"+policy, func(t *testing.T) {
				fixture := appshotFixture(t)
				if policy == "omit" {
					now := time.Now()
					var err error
					fixture, err = appshot.Build(fixture.App, fixture.Window, fixture.ProcessStart, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1, Title: "private-window-marker"}}}, nil, nil, appshot.Options{Image: policy}, now, now)
					if err != nil {
						t.Fatal(err)
					}
				}
				calls, gates, screenQueries := 0, 0, 0
				s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
				registerAXAppshotCapture(s, func(_ context.Context, in axAppshotInput) (appshot.Result, error) {
					calls++
					if in.Image != policy {
						t.Errorf("image=%q, want %q", in.Image, policy)
					}
					return fixture, nil
				}, func(ctx context.Context, r appshot.Result) error {
					gates++
					return checkAppshotPublication(ctx, r, func(context.Context, computeruse.AppInfo) error {
						if mode == "access" {
							return appshot.NewError("permission_denied", fmt.Errorf("private window text"))
						}
						return nil
					}, func() bool { screenQueries++; return false })
				})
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
				r, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "ax_appshot", Arguments: map[string]any{"app": "Fixture", "image": policy}})
				if err != nil {
					t.Fatal(err)
				}
				if calls != 1 || gates != 1 {
					t.Fatalf("captures=%d gates=%d", calls, gates)
				}
				wantQueries := 0
				if mode == "screen" && policy != "omit" {
					wantQueries = 1
				}
				if screenQueries != wantQueries {
					t.Fatalf("screen queries=%d, want %d", screenQueries, wantQueries)
				}
				if mode == "screen" && policy == "omit" {
					inputs, err := appshot.ModelInputs(r)
					if r.IsError || err != nil || len(inputs) != 1 || inputs[0].Text != fixture.Context || len(r.Content) != 2 {
						t.Fatalf("omit result=%+v error=%v", r, err)
					}
					return
				}
				if !r.IsError || len(r.Content) != 1 {
					t.Fatalf("result=%+v", r)
				}
				text, ok := r.Content[0].(*mcp.TextContent)
				if !ok || !strings.Contains(text.Text, "permission_denied") || strings.Contains(text.Text, "private") || strings.Contains(text.Text, "<appshot") {
					t.Fatal("revocation leaked content")
				}
				metadata, err := json.Marshal(r.StructuredContent)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(metadata, &fields); err != nil {
					t.Fatal(err)
				}
				if len(fields) != 1 || fields["error"] == nil || bytes.Contains(metadata, []byte("private")) {
					t.Fatalf("error retained capture metadata: %s", metadata)
				}
			})
		}
	}
}

func TestAXAppshotCaptureFailureWire(t *testing.T) {
	for _, code := range []string{"permission_denied", "target_changed", "cancelled", "deadline_exceeded"} {
		t.Run(code, func(t *testing.T) {
			s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
			calls, gates := 0, 0
			registerAXAppshotCapture(s, func(context.Context, axAppshotInput) (appshot.Result, error) {
				calls++
				return appshot.Result{Context: "private-failed-capture-marker", PNG: []byte("private-pixels")}, appshot.NewError(code, fmt.Errorf("private-error-marker"))
			}, func(context.Context, appshot.Result) error { gates++; return nil })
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
			result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "ax_appshot", Arguments: map[string]any{"app": "Fixture"}})
			if err != nil {
				t.Fatal(err)
			}
			if !result.IsError || calls != 1 || gates != 0 || len(result.Content) != 1 {
				t.Fatalf("capture failure reached publication: %+v", result)
			}
			text, ok := result.Content[0].(*mcp.TextContent)
			if !ok || !strings.Contains(text.Text, code) || strings.Contains(text.Text, "private") {
				t.Fatal("unsanitized capture error")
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
				t.Fatalf("captured metadata leaked: %s", data)
			}
		})
	}
}

func TestAXAppshotWireClientCancellation(t *testing.T) {
	for _, stage := range []string{"capture", "final gate"} {
		for _, policy := range []string{"auto", "required", "omit"} {
			t.Run(stage+"/"+policy, func(t *testing.T) {
				fixture := appshotFixture(t)
				now := time.Now()
				shot, err := appshot.Build(fixture.App, fixture.Window, fixture.ProcessStart, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1, Title: "private-wire-cancel-marker"}}}, fixture.PNG, &fixture.Image.Metadata, appshot.Options{Image: policy}, now, now)
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				calls, gates := 0, 0
				server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
				registerAXAppshotCapture(server, func(ctx context.Context, _ axAppshotInput) (appshot.Result, error) {
					calls++
					if stage == "capture" {
						cancel()
						<-ctx.Done()
					}
					return shot, nil
				}, func(ctx context.Context, _ appshot.Result) error {
					gates++
					cancel()
					<-ctx.Done()
					// A successful callback cannot override observed cancellation.
					return nil
				})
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
				result, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "ax_appshot", Arguments: map[string]any{"app": "Fixture", "image": policy}})
				if !errors.Is(err, context.Canceled) || result != nil {
					t.Fatalf("cancelled client received result=%+v error=%v", result, err)
				}
				var completed response
				select {
				case completed = <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("server did not finish cancelled handler")
				}
				serverResult, ok := completed.result.(*mcp.CallToolResult)
				if completed.err != nil || !ok || !serverResult.IsError || len(serverResult.Content) != 1 {
					t.Fatalf("server produced cancelled attachment: %+v error=%v", completed.result, completed.err)
				}
				text, ok := serverResult.Content[0].(*mcp.TextContent)
				if !ok || !strings.Contains(text.Text, "cancelled") || strings.Contains(text.Text, "private") || strings.Contains(text.Text, "<appshot") {
					t.Fatal("server cancellation leaked context")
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
					t.Fatalf("server cancellation retained metadata: %s", data)
				}
				wantGates := 0
				if stage == "final gate" {
					wantGates = 1
				}
				if calls != 1 || gates != wantGates {
					t.Fatalf("captures=%d gates=%d", calls, gates)
				}
			})
		}
	}
}

func TestAXAppshotContextLimitWire(t *testing.T) {
	fixture := appshotFixture(t)
	fixture.Context = strings.Replace(fixture.Context, "</appshot>", strings.Repeat("private-oversized-context-", 50000)+"</appshot>", 1)
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	calls, gates := 0, 0
	registerAXAppshotCapture(server, func(context.Context, axAppshotInput) (appshot.Result, error) { calls++; return fixture, nil }, func(context.Context, appshot.Result) error { gates++; return nil })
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
	result, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "ax_appshot", Arguments: map[string]any{"app": "Fixture"}})
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || !result.IsError || calls != 1 || gates != 0 || len(result.Content) != 1 {
		t.Fatalf("oversized capture published: err=%v calls=%d gates=%d", err, calls, gates)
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
}
