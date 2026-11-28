package core

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/tmc/axmcp/internal/appshot/testfixture"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

// captureScreenExpiryContext injects observed expiry at the final preflight.
// It tests context handling without racing fixture preparation against a timer.
type captureScreenExpiryContext struct {
	context.Context
	done chan struct{}
	once sync.Once
}

func (c *captureScreenExpiryContext) Done() <-chan struct{} { return c.done }
func (c *captureScreenExpiryContext) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}
func (c *captureScreenExpiryContext) expire() { c.once.Do(func() { close(c.done) }) }

func TestCaptureFinalScreenTermination(t *testing.T) {
	for _, mode := range []string{"auto PNG", "required PNG", "auto text downgrade"} {
		for _, termination := range []string{"cancel", "deadline"} {
			t.Run(mode+"/"+termination, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				terminate := cancel
				want := context.Canceled
				if termination == "deadline" {
					expired := &captureScreenExpiryContext{Context: t.Context(), done: make(chan struct{})}
					defer expired.expire()
					ctx = expired
					terminate = expired.expire
					want = context.DeadlineExceeded
				}
				start := ProcessStart{Seconds: 1}
				pixels, metadata := testfixture.PNG(t)
				policy := "auto"
				if mode == "required PNG" {
					policy = "required"
				}
				if mode == "auto text downgrade" {
					pixels = nil
					metadata = nil
				}
				captures, screens := 0, 0
				f := captureFunctions{resize: captureResizeIdentity,
					processStart: func(int) (ProcessStart, error) { return start, nil },
					trusted:      func() bool { return true },
					screenTrusted: func() bool {
						screens++
						if screens == 2 {
							terminate()
						}
						return true
					},
					capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
						captures++
						return appstate.ContextCapture{Window: computeruse.WindowInfo{WindowID: 7, Width: 1, Height: 1}, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1, Title: "private-final-screen-marker"}}}, PNG: pixels, Screenshot: metadata}, nil
					},
				}
				shot, err := captureWith(ctx, computeruse.AppInfo{PID: 1}, 7, nil, start, Options{Image: policy}, nil, f)
				if captures != 1 || screens != 2 || !errors.Is(ctx.Err(), want) || !errors.Is(err, want) || !reflect.DeepEqual(shot, Result{}) {
					t.Fatalf("final preflight returned terminated result: captures=%d screens=%d context error=%v capture error=%v context bytes=%d pixels=%d", captures, screens, ctx.Err(), err, len(shot.Context), len(shot.PNG))
				}
			})
		}
	}
}

func TestCaptureFinalScreenPermissionPrecedence(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	start := ProcessStart{Seconds: 1}
	screens := 0
	f := captureFunctions{resize: captureResizeIdentity,
		processStart: func(int) (ProcessStart, error) { return start, nil },
		trusted:      func() bool { return true },
		screenTrusted: func() bool {
			screens++
			if screens == 2 {
				cancel()
				return false
			}
			return true
		},
		capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
			return appstate.ContextCapture{Window: computeruse.WindowInfo{WindowID: 7}, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}}, nil
		},
	}
	shot, err := captureWith(ctx, computeruse.AppInfo{PID: 1}, 7, nil, start, Options{Image: "auto"}, nil, f)
	if screens != 2 || !errors.Is(ctx.Err(), context.Canceled) || ErrorCode(err) != "permission_denied" || !reflect.DeepEqual(shot, Result{}) {
		t.Fatalf("final denial precedence changed: screens=%d error=%v", screens, err)
	}
}

func TestCaptureFinalScreenOmit(t *testing.T) {
	start := ProcessStart{Seconds: 1}
	captures, screens := 0, 0
	f := captureFunctions{resize: captureResizeIdentity,
		processStart:  func(int) (ProcessStart, error) { return start, nil },
		trusted:       func() bool { return true },
		screenTrusted: func() bool { screens++; return false },
		capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
			captures++
			return appstate.ContextCapture{Window: computeruse.WindowInfo{WindowID: 7}, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}}, nil
		},
	}
	shot, err := captureWith(t.Context(), computeruse.AppInfo{PID: 1}, 7, nil, start, Options{Image: "omit"}, nil, f)
	if err != nil || captures != 1 || screens != 0 || shot.Context == "" || shot.Image != nil || len(shot.PNG) != 0 || len(shot.Warnings) != 0 || shot.ScreenRecordingRequired() {
		t.Fatalf("omit queried screen or lost valid text: captures=%d screens=%d error=%v", captures, screens, err)
	}
}
