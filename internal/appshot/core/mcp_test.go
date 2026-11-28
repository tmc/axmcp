package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/appshot/testfixture"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/computeruse"
)

func wireFixture(t *testing.T) Result {
	t.Helper()
	png, metadata := testfixture.PNG(t)
	r, err := Build(computeruse.AppInfo{Name: "Example<&", BundleID: "com.example"}, computeruse.WindowInfo{WindowID: 7, Title: "Document", Width: 1, Height: 1, ScreenshotWidth: 2, ScreenshotHeight: 2}, ProcessStart{Seconds: 1}, []Node{{ElementNode: computeruse.ElementNode{ParentIndex: -1, Role: "AXWindow", Title: "Document"}}}, png, metadata, Options{}, time.Now(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRejectWindowImageGeometryMismatch(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*computeruse.WindowInfo)
	}{
		{"x", func(w *computeruse.WindowInfo) { w.X++ }},
		{"y", func(w *computeruse.WindowInfo) { w.Y-- }},
		{"width", func(w *computeruse.WindowInfo) { w.Width++ }},
		{"height", func(w *computeruse.WindowInfo) { w.Height++ }},
		{"pixel width", func(w *computeruse.WindowInfo) { w.ScreenshotWidth++ }},
		{"pixel height", func(w *computeruse.WindowInfo) { w.ScreenshotHeight++ }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := wireFixture(t)
			tool, err := ToolResult(r)
			if err != nil {
				t.Fatal(err)
			}
			tc.change(&r.Window)
			now := time.Now()
			if built, err := Build(r.App, r.Window, r.ProcessStart, []Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}, r.PNG, &r.Image.Metadata, Options{Image: "required"}, now, now); err == nil || built.Context != "" || len(built.PNG) != 0 {
				t.Error("build accepted divergent window/image geometry")
			}
			if result, err := ToolResult(r); err == nil || result != nil {
				t.Error("tool accepted divergent window/image geometry")
			}
			data, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			tool.StructuredContent = nil
			tool.Content[0].(*mcp.TextContent).Text = string(data)
			if inputs, err := ModelInputs(tool); err == nil || inputs != nil {
				t.Error("model input accepted divergent window/image geometry")
			}
			parent, err := testWorkspace("appshot-geometry-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(parent)
			if err := Export(t.Context(), filepath.Join(parent, "capture"), r); err == nil {
				t.Error("export accepted divergent window/image geometry")
			}
			entries, err := os.ReadDir(parent)
			if err != nil || len(entries) != 0 {
				t.Fatalf("failed export left staging: entries=%v err=%v", entries, err)
			}
		})
	}
}

func TestBuildRoundedImageGeometry(t *testing.T) {
	data, metadata := testfixture.PNG(t)
	metadata.GlobalRect = computeruse.CaptureRect{X: -1.5, Y: 10.49, Width: 1.49, Height: 0.5}
	metadata.ScaleX, metadata.ScaleY = 2/metadata.GlobalRect.Width, 2/metadata.GlobalRect.Height
	now := time.Now()
	w := computeruse.WindowInfo{WindowID: 7, X: -2, Y: 10, Width: 1, Height: 1}
	shot, err := Build(computeruse.AppInfo{}, w, ProcessStart{}, []Node{{}}, data, metadata, Options{Image: "required"}, now, now)
	if err != nil {
		t.Fatal(err)
	}
	if shot.Window.ScreenshotWidth != 2 || shot.Window.ScreenshotHeight != 2 {
		t.Fatalf("derived pixel dimensions missing: %+v", shot.Window)
	}
	if _, err := ToolResult(shot); err != nil {
		t.Fatal(err)
	}
	w.Width = 0
	if shot, err := Build(computeruse.AppInfo{}, w, ProcessStart{}, []Node{{}}, data, metadata, Options{Image: "required"}, now, now); err == nil || shot.Context != "" {
		t.Fatal("missing logical geometry accepted")
	}
}
