package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/png"
	"testing"

	"github.com/tmc/axmcp/internal/appshot/testfixture"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

func TestCaptureImageProcessingGuards(t *testing.T) {
	for _, tt := range []struct{ name, policy, change, code string }{
		{"no op", "auto", "", ""}, {"processed output", "required", "output", ""},
		{"processed mismatch", "auto", "processed target", "target_changed"},
		{"processed exact geometry", "auto", "geometry", "target_changed"},
		{"cancel after transform identity", "auto", "post birth cancel", "cancelled"}, {"auto failure", "auto", "resize", ""},
		{"required failure", "required", "resize", "image_unavailable"},
		{"resource fatal", "auto", "resource", "resource_limit"},
		{"wrong original target", "auto", "target", "target_changed"},
		{"wrong original dimensions", "auto", "dimensions", "image_unavailable"},
		{"wrong original hash", "auto", "hash", "image_unavailable"},
		{"cancel during resize", "auto", "cancel", "cancelled"},
		{"deadline during resize", "auto", "deadline", "deadline_exceeded"},
		{"birth during resize", "auto", "birth", "target_changed"},
		{"screen revoked after failed resize", "auto", "screen", "permission_denied"},
		{"original pixels require final screen permission", "auto", "screen original", "permission_denied"},
		{"AX revoked during resize", "auto", "ax", "permission_denied"},
		{"approval revoked during resize", "auto", "approval", "approval_required"},
		{"omit bypass", "omit", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			base, cancel := context.WithCancel(t.Context())
			defer cancel()
			var ctx context.Context = base
			var expire func()
			if tt.change == "deadline" {
				c := &captureScreenExpiryContext{Context: base, done: make(chan struct{})}
				ctx = c
				expire = c.expire
				defer expire()
			}
			data, metadata := testfixture.PNG(t)
			window := computeruse.WindowInfo{WindowID: 7, Width: 1, Height: 1, ScreenshotWidth: 2, ScreenshotHeight: 2}
			switch tt.change {
			case "target":
				metadata.TargetWindow = 8
			case "dimensions":
				window.ScreenshotWidth = 3
			case "hash":
				metadata.ImageID = "invalid"
			}
			start := ProcessStart{Seconds: 1}
			processed := false
			calls := 0
			f := captureFunctions{
				processStart: func(int) (ProcessStart, error) {
					if processed && tt.change == "post birth cancel" {
						cancel()
					}
					if processed && tt.change == "birth" {
						return ProcessStart{Seconds: 2}, nil
					}
					return start, nil
				},
				trusted: func() bool { return !processed || tt.change != "ax" },
				screenTrusted: func() bool {
					if tt.change == "screen original" {
						return false
					}
					return !processed || tt.change != "screen"
				},
				capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
					return appstate.ContextCapture{Window: window, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}, PNG: data, Screenshot: metadata}, nil
				},
				resize: func(_ context.Context, p []byte, m *computeruse.ScreenshotInfo) ([]byte, *computeruse.ScreenshotInfo, error) {
					processed = true
					calls++
					if tt.change == "geometry" {
						m.GlobalRect.X += 0.25
						return p, m, nil
					}
					if tt.change == "processed target" {
						m.TargetWindow = 8
						return p, m, nil
					}
					if tt.change == "output" {
						var b bytes.Buffer
						if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
							return nil, nil, err
						}
						data := b.Bytes()
						hash := sha256.Sum256(data)
						m.ImageID = fmt.Sprintf("%x", hash)
						m.Width, m.Height, m.ScaleX, m.ScaleY = 1, 1, 1, 1
						return data, m, nil
					}
					if tt.change == "deadline" {
						expire()
					}
					if tt.change == "cancel" {
						cancel()
					}
					if tt.change == "resource" {
						return nil, nil, NewError("resource_limit", errors.New("source limit"))
					}
					if tt.change == "resize" || tt.change == "screen" || tt.change == "screen original" || tt.change == "target" || tt.change == "dimensions" || tt.change == "hash" {
						p[0] = 0
						m.Displays[0].ID = 99
						return nil, nil, NewError("image_unavailable", errors.New("unsupported layout"))
					}
					return p, m, nil
				},
			}
			result, err := captureWith(ctx, computeruse.AppInfo{PID: 1}, 7, nil, start, Options{Image: tt.policy}, func(context.Context, computeruse.AppInfo) error {
				if processed && tt.change == "approval" {
					return NewError("approval_required", errors.New("revoked"))
				}
				return nil
			}, f)
			if ErrorCode(err) != tt.code {
				t.Fatalf("error=%v want=%s", err, tt.code)
			}
			if data[0] != 137 || metadata.Displays[0].ID != 1 {
				t.Fatal("original capture mutated")
			}
			if tt.change == "target" || tt.change == "dimensions" || tt.change == "hash" || tt.policy == "omit" {
				if calls != 0 {
					t.Fatal("processor ran before original validation or under omit")
				}
			}
			if tt.code != "" {
				if result.Context != "" || result.PNG != nil {
					t.Fatal("failure leaked context")
				}
				return
			}
			if tt.change == "output" {
				if result.Image == nil || result.Image.Metadata.Width != 1 || result.Image.Metadata.Height != 1 || result.Image.Metadata.ScaleX != 1 || result.Window.ScreenshotWidth != 1 || result.Window.ScreenshotHeight != 1 || result.Image.Metadata.ImageID == metadata.ImageID {
					t.Fatal("processed metadata not applied")
				}
			}
			if tt.change == "resize" {
				if result.Image != nil || len(result.PNG) != 0 || result.Window.ScreenshotWidth != 0 || result.Window.ScreenshotHeight != 0 || !result.ScreenRecordingRequired() {
					t.Fatal("incomplete auto downgrade or lost permission history")
				}
			}
			if tt.change == "" && tt.policy != "omit" {
				if result.Image == nil || result.Image.Metadata.ImageID != metadata.ImageID {
					t.Fatal("no-op lost original image")
				}
			}
		})
	}
}
