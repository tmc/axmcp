package core

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tmc/axmcp/internal/appshot/testfixture"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

func TestCaptureRejectsRevocationAndChurn(t *testing.T) {
	for _, tt := range []struct{ name, change, code string }{
		{"stable", "", ""}, {"revoked approval", "approval", "approval_required"}, {"restarted process", "birth", "target_changed"}, {"window replaced", "window", "target_changed"}, {"cancelled", "cancel", "cancelled"}, {"revoked AX permission", "permission", "permission_denied"}, {"revoked screen permission", "screen", "permission_denied"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			reads, auth, trust, screen := 0, 0, 0, 0
			start := ProcessStart{Seconds: 1}
			f := captureFunctions{resize: captureResizeIdentity, processStart: func(int) (ProcessStart, error) {
				reads++
				if tt.change == "birth" && reads == 2 {
					return ProcessStart{Seconds: 2}, nil
				}
				return start, nil
			}, trusted: func() bool { trust++; return tt.change != "permission" || trust == 1 }, capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
				if tt.change == "window" {
					return appstate.ContextCapture{}, appstate.ErrContextTargetChanged
				}
				if tt.change == "cancel" {
					cancel()
				}
				return appstate.ContextCapture{Window: computeruse.WindowInfo{WindowID: 1}, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}, RoleDescription: "standard window", URL: "https://example.invalid/"}, {ElementNode: computeruse.ElementNode{Index: 1, ParentIndex: 0, Role: "AXSlider", Value: "0.125", Settable: true}, FloatValue: true}, {ElementNode: computeruse.ElementNode{Index: 2, ParentIndex: 0, Role: "AXTextField", Value: "unselected-field-value"}, Focused: true, SelectedText: "selected-range-value"}, {ElementNode: computeruse.ElementNode{Index: 3, ParentIndex: 0, Role: "AXButton"}, Subrole: "AXCloseButton", RoleDescription: "close button"}}}, nil
			}}
			o := Options{Image: "omit"}
			if tt.change == "screen" {
				o.Image = "auto"
				f.screenTrusted = func() bool { screen++; return screen == 1 }
			}
			r, err := captureWith(ctx, computeruse.AppInfo{PID: 1}, 1, nil, start, o, func(context.Context, computeruse.AppInfo) error {
				auth++
				if tt.change == "approval" && auth == 2 {
					return NewError("approval_required", errors.New("revoked"))
				}
				return nil
			}, f)
			if ErrorCode(err) != tt.code {
				t.Fatalf("error=%v want %s", err, tt.code)
			}
			if tt.code != "" && (r.Context != "" || r.PNG != nil) {
				t.Fatal("failed capture leaked content")
			}
			if tt.code == "" && (strings.Contains(r.Context, "close button") || auth != 2 || !strings.Contains(r.Context, `standard window`) || !strings.Contains(r.Context, `URL: https://example.invalid/`) || !strings.Contains(r.Context, `slider (settable, float) 0.125`) || !strings.Contains(r.Context, "Selected text: ```\nselected-range-value\n```")) {
				t.Fatalf("auth checks=%d context=%q", auth, r.Context)
			}
		})
	}
}

func TestCaptureRetainsScreenHistory(t *testing.T) {
	start := ProcessStart{Seconds: 1}
	f := captureFunctions{resize: captureResizeIdentity,
		processStart: func(int) (ProcessStart, error) { return start, nil },
		trusted:      func() bool { return true }, screenTrusted: func() bool { return true },
		capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
			return appstate.ContextCapture{Window: computeruse.WindowInfo{WindowID: 1}, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}}, nil
		},
	}
	r, err := captureWith(t.Context(), computeruse.AppInfo{PID: 1}, 1, nil, start, Options{Image: "auto"}, nil, f)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.PNG) != 0 || !r.ScreenRecordingRequired() {
		t.Fatal("text-only downgrade lost observed screen grant")
	}
}

func TestResolveRunningApp(t *testing.T) {
	apps := []computeruse.AppInfo{{Name: "Example", BundleID: "com.example", PID: 1}, {Name: "Example", BundleID: "com.example", PID: 2}}
	for _, tt := range []struct{ selector, code string }{{"1", ""}, {"Example", "ambiguous_app"}, {"com.example", "ambiguous_app"}, {"Exam", "app_not_running"}} {
		_, err := resolveRunningApp(apps, tt.selector)
		if ErrorCode(err) != tt.code {
			t.Fatalf("%q: %v", tt.selector, err)
		}
	}
}

func TestCaptureInitialPermissions(t *testing.T) {
	for _, tc := range []struct {
		name, policy, code      string
		ax, screen              bool
		wantCapture, wantScreen int
	}{
		{"AX denied", "auto", "permission_denied", false, true, 0, 0},
		{"required screen denied", "required", "permission_denied", true, false, 0, 1},
		{"required screen granted", "required", "", true, true, 1, 2},
		{"auto screen denied", "auto", "", true, false, 1, 1},
		{"omit screen denied", "omit", "", true, false, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := ProcessStart{Seconds: 1}
			captures, screens := 0, 0
			pixels, metadata := testfixture.PNG(t)
			f := captureFunctions{resize: captureResizeIdentity,
				processStart:  func(int) (ProcessStart, error) { return start, nil },
				trusted:       func() bool { return tc.ax },
				screenTrusted: func() bool { screens++; return tc.screen },
				capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
					captures++
					raw := appstate.ContextCapture{Window: computeruse.WindowInfo{WindowID: 7, Width: 1, Height: 1}, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1, Title: "private-initial-marker"}}}}
					if tc.policy == "required" {
						raw.PNG, raw.Screenshot = pixels, metadata
					}
					return raw, nil
				},
			}
			result, err := captureWith(t.Context(), computeruse.AppInfo{PID: 1}, 7, nil, start, Options{Image: tc.policy}, nil, f)
			if ErrorCode(err) != tc.code || captures != tc.wantCapture || screens != tc.wantScreen {
				t.Fatalf("error=%v captures=%d screen queries=%d", err, captures, screens)
			}
			if tc.code != "" && (result.Context != "" || result.Image != nil || len(result.PNG) != 0) {
				t.Fatal("initial denial returned captured content")
			}
			if tc.code == "" {
				if result.Context == "" || (result.Image != nil) != (tc.policy == "required") {
					t.Fatal("text capture did not succeed")
				}
				if tc.policy == "auto" && (len(result.Warnings) != 1 || result.Warnings[0] != "image_unavailable") {
					t.Fatal("missing auto image warning")
				}
				if tc.policy == "omit" && len(result.Warnings) != 0 {
					t.Fatal("omit warned about screen permission")
				}
			}
		})
	}
}

func captureResizeIdentity(ctx context.Context, data []byte, metadata *computeruse.ScreenshotInfo) ([]byte, *computeruse.ScreenshotInfo, error) {
	return data, metadata, ctx.Err()
}
