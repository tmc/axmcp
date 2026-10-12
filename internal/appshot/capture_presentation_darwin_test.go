package appshot

import (
	"context"
	"strings"
	"testing"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

func TestCapturePresentationRouting(t *testing.T) {
	for _, tt := range []struct {
		name           string
		empty, revoked bool
	}{{name: "rendered"}, {name: "empty", empty: true}, {name: "revoked", revoked: true}} {
		t.Run(tt.name, func(t *testing.T) {
			start := ProcessStart{Seconds: 1}
			p := appstate.ContextPresentation{RawNodeCount: 7}
			if !tt.empty {
				p.Body = []appstate.ContextPresentationRow{{Node: appstate.ContextPresentationNode{Role: "AXButton", Title: "rendered-marker"}}}
				p.Focus = []appstate.ContextPresentationRow{{Node: appstate.ContextPresentationNode{Role: "AXButton", Title: "independent-focus"}}}
			}
			checks := 0
			f := captureFunctions{
				processStart: func(int) (ProcessStart, error) { return start, nil },
				trusted:      func() bool { checks++; return !tt.revoked || checks == 1 },
				capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
					return appstate.ContextCapture{Window: computeruse.WindowInfo{WindowID: 1}, Presentation: &p, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXButton", Title: "legacy-marker"}}}}, nil
				},
			}
			r, err := captureWith(t.Context(), computeruse.AppInfo{PID: 1}, 1, nil, start, Options{Image: "omit"}, nil, f)
			if tt.revoked {
				if ErrorCode(err) != "permission_denied" || r.Context != "" || r.PNG != nil {
					t.Fatalf("result=%+v error=%v", r, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if r.Tree.NodeCount != 7 || strings.Contains(r.Context, "legacy-marker") {
				t.Fatalf("wrong presentation: %+v", r)
			}
			if !tt.empty && (!strings.Contains(r.Context, "rendered-marker") || !strings.Contains(r.Context, "independent-focus")) {
				t.Fatalf("context=%q", r.Context)
			}
		})
	}
}
