package xcmcp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type fakeBridge struct {
	windows     *mcp.CallToolResult
	reads       map[string]*mcp.CallToolResult
	renders     map[string]*mcp.CallToolResult
	renderCalls []map[string]any
}

func (f *fakeBridge) callTool(_ context.Context, name string, args map[string]any) (*mcp.CallToolResult, error) {
	switch name {
	case "XcodeListWindows":
		return f.windows, nil
	case "XcodeRead":
		key := args["filePath"].(string)
		if r, ok := f.reads[key]; ok {
			return r, nil
		}
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "file not found"}}}, nil
	case "RenderPreview":
		f.renderCalls = append(f.renderCalls, args)
		key := args["sourceFilePath"].(string) + "#" + fmt.Sprint(args["previewDefinitionIndexInFile"])
		return f.renders[key], nil
	default:
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: "unexpected tool"}}}, nil
	}
}

func TestRenderAllPreviews(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "MeshView.swift")
	if err := os.WriteFile(source, []byte(`import SwiftUI

#Preview("A") { Text("A") }
#Preview("B") { Text("B") }
`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	bridge := &fakeBridge{
		windows: &mcp.CallToolResult{
			StructuredContent: map[string]any{
				"windows": []any{
					map[string]any{"tabIdentifier": "workspace-tab-1"},
				},
			},
		},
		renders: map[string]*mcp.CallToolResult{
			"MeshView.swift#0": {Content: []mcp.Content{&mcp.ImageContent{Data: []byte("png-a"), MIMEType: "image/png"}}},
			"MeshView.swift#1": {Content: []mcp.Content{&mcp.ImageContent{Data: []byte("png-b"), MIMEType: "image/png"}}},
		},
	}
	setXcodeBridge(bridge)
	t.Cleanup(func() { setXcodeBridge(nil) })

	out, err := renderAllPreviews(context.Background(), RenderAllPreviewsInput{
		Root: dir,
		Glob: "**/*.swift",
	})
	if err != nil {
		t.Fatalf("renderAllPreviews: %v", err)
	}
	if out.TabIdentifier != "workspace-tab-1" {
		t.Fatalf("TabIdentifier = %q, want workspace-tab-1", out.TabIdentifier)
	}
	if len(out.Results) != 2 {
		t.Fatalf("len(Results) = %d, want 2", len(out.Results))
	}
	for _, result := range out.Results {
		if !result.Success {
			t.Fatalf("preview result failed: %+v", result)
		}
		if _, err := os.Stat(result.SnapshotPath); err != nil {
			t.Fatalf("snapshot missing: %v", err)
		}
	}
}

// TestRenderAllPreviewsBridgeFallback covers the case where files are Xcode
// project paths that don't exist on the filesystem (e.g. Swift Packages).
// The tool should fall back to reading through the bridge.
func TestRenderAllPreviewsBridgeFallback(t *testing.T) {
	dir := t.TempDir()
	// No files created on disk — simulates Xcode project paths that differ
	// from filesystem layout (Swift Package scenario).

	bridge := &fakeBridge{
		windows: &mcp.CallToolResult{
			StructuredContent: map[string]any{
				"windows": []any{
					map[string]any{"tabIdentifier": "workspace-tab-1"},
				},
			},
		},
		reads: map[string]*mcp.CallToolResult{
			"MyPackage/MyPackage/ContentView.swift": {
				Content: []mcp.Content{&mcp.TextContent{Text: "import SwiftUI\n\n#Preview { Text(\"hi\") }\n"}},
			},
		},
		renders: map[string]*mcp.CallToolResult{
			"MyPackage/MyPackage/ContentView.swift#0": {
				Content: []mcp.Content{&mcp.ImageContent{Data: []byte("png-data"), MIMEType: "image/png"}},
			},
		},
	}
	setXcodeBridge(bridge)
	t.Cleanup(func() { setXcodeBridge(nil) })

	out, err := renderAllPreviews(context.Background(), RenderAllPreviewsInput{
		Root:  dir,
		Files: []string{"MyPackage/MyPackage/ContentView.swift"},
	})
	if err != nil {
		t.Fatalf("renderAllPreviews: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("len(Results) = %d, want 1", len(out.Results))
	}
	r := out.Results[0]
	if !r.Success {
		t.Fatalf("preview render failed: %s", r.Error)
	}
	if _, err := os.Stat(r.SnapshotPath); err != nil {
		t.Fatalf("snapshot missing: %v", err)
	}
}

func TestRenderAllPreviewsDoesNotCreateTempDirWithoutSnapshots(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	source := filepath.Join(dir, "PlainView.swift")
	if err := os.WriteFile(source, []byte(`import SwiftUI

struct PlainView: View {
	var body: some View { Text("plain") }
}
`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	bridge := &fakeBridge{
		windows: &mcp.CallToolResult{
			StructuredContent: map[string]any{
				"windows": []any{
					map[string]any{"tabIdentifier": "workspace-tab-1"},
				},
			},
		},
	}
	setXcodeBridge(bridge)
	t.Cleanup(func() { setXcodeBridge(nil) })

	out, err := renderAllPreviews(context.Background(), RenderAllPreviewsInput{
		Root: dir,
		Glob: "**/*.swift",
	})
	if err != nil {
		t.Fatalf("renderAllPreviews: %v", err)
	}
	if len(out.Results) != 0 {
		t.Fatalf("len(Results) = %d, want 0", len(out.Results))
	}
	assertNoPreviewTempDirs(t)
}

func TestRenderAllPreviewsRemovesTempDirWhenNoSnapshotWrites(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", t.TempDir())
	source := filepath.Join(dir, "BrokenView.swift")
	if err := os.WriteFile(source, []byte(`import SwiftUI

#Preview { Text("broken") }
`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	bridge := &fakeBridge{
		windows: &mcp.CallToolResult{
			StructuredContent: map[string]any{
				"windows": []any{
					map[string]any{"tabIdentifier": "workspace-tab-1"},
				},
			},
		},
		renders: map[string]*mcp.CallToolResult{
			"BrokenView.swift#0": {Content: []mcp.Content{&mcp.TextContent{Text: "render failed"}}},
		},
	}
	setXcodeBridge(bridge)
	t.Cleanup(func() { setXcodeBridge(nil) })

	out, err := renderAllPreviews(context.Background(), RenderAllPreviewsInput{
		Root: dir,
		Glob: "**/*.swift",
	})
	if err != nil {
		t.Fatalf("renderAllPreviews: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("len(Results) = %d, want 1", len(out.Results))
	}
	if out.Results[0].Success {
		t.Fatalf("preview unexpectedly succeeded: %+v", out.Results[0])
	}
	assertNoPreviewTempDirs(t)
}

func TestGlobMatch(t *testing.T) {
	if !globMatch("**/*.swift", "Sources/MeshView.swift") {
		t.Fatal("globMatch failed for recursive swift glob")
	}
	if globMatch("**/*.swift", "Sources/MeshView.m") {
		t.Fatal("globMatch matched non-swift file")
	}
}

func TestRenderAllPreviewsForwardsOverridesAndExtractsTrees(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "CardView.swift")
	if err := os.WriteFile(source, []byte("import SwiftUI\n#Preview { Text(\"Card\") }\n"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	bridge := &fakeBridge{
		windows: &mcp.CallToolResult{
			StructuredContent: map[string]any{
				"windows": []any{
					map[string]any{"tabIdentifier": "workspace-tab-9"},
				},
			},
		},
		renders: map[string]*mcp.CallToolResult{
			"CardView.swift#0": {
				Content: []mcp.Content{&mcp.ImageContent{Data: []byte("png-card"), MIMEType: "image/png"}},
				StructuredContent: map[string]any{
					"viewHierarchy": map[string]any{
						"textualDescription": "VStack > Text(\"Card\")",
					},
					"accessibilityTree": map[string]any{
						"textualDescription": "StaticText(label: \"Card\")",
					},
				},
			},
		},
	}
	setXcodeBridge(bridge)
	t.Cleanup(func() { setXcodeBridge(nil) })

	out, err := renderAllPreviews(context.Background(), RenderAllPreviewsInput{
		Root:                    dir,
		Files:                   []string{"CardView.swift"},
		PreviewVariantOverrides: map[string]any{"colorScheme": "dark"},
		AccessibilityMode:       true,
	})
	if err != nil {
		t.Fatalf("renderAllPreviews: %v", err)
	}
	if len(bridge.renderCalls) != 1 {
		t.Fatalf("expected 1 RenderPreview call, got %d", len(bridge.renderCalls))
	}
	call := bridge.renderCalls[0]
	if call["accessibilityMode"] != true {
		t.Fatalf("accessibilityMode = %v, want true", call["accessibilityMode"])
	}
	overrides, ok := call["previewVariantOverrides"].(map[string]any)
	if !ok || overrides["colorScheme"] != "dark" {
		t.Fatalf("previewVariantOverrides = %v, want colorScheme=dark", call["previewVariantOverrides"])
	}
	if len(out.Results) != 1 {
		t.Fatalf("len(Results) = %d, want 1", len(out.Results))
	}
	r := out.Results[0]
	if !r.Success {
		t.Fatalf("preview render failed: %+v", r)
	}
	if r.ViewHierarchy != `VStack > Text("Card")` {
		t.Fatalf("ViewHierarchy = %q, want VStack > Text(\"Card\")", r.ViewHierarchy)
	}
	if r.AccessibilityTree != `StaticText(label: "Card")` {
		t.Fatalf("AccessibilityTree = %q, want StaticText(label: \"Card\")", r.AccessibilityTree)
	}
}

func assertNoPreviewTempDirs(t *testing.T) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(os.TempDir(), "xcmcp-previews-*"))
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("preview temp dirs left behind: %v", matches)
	}
}
