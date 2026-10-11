package appshot

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/computeruse"
)

func TestContextPublicationLimit(t *testing.T) {
	for _, tt := range []struct {
		name    string
		size    int
		unicode bool
	}{{"below", (1 << 20) - 1, false}, {"boundary", 1 << 20, false}, {"excessive", (1 << 20) + 1, false}, {"unicode excessive", (1 << 20) + 1, true}} {
		t.Run(tt.name, func(t *testing.T) {
			size := tt.size
			r := Result{Version: 1, AppshotID: "bounded", App: computeruse.AppInfo{Name: "Example", BundleID: "com.example"}}
			header := contextHeader(r.App, r.Window, nil)
			bodySize := size - len(header) - len("</appshot>")
			text := strings.Repeat("x", bodySize)
			if tt.unicode {
				text = strings.Repeat("😀", bodySize/4) + strings.Repeat("x", bodySize%4)
			}
			r.Context = header + text + "</appshot>"
			excessive := size > 1<<20
			t.Run("tool result", func(t *testing.T) {
				got, err := ToolResult(r)
				if excessive {
					if got != nil || ErrorCode(err) != "resource_limit" {
						t.Fatalf("published excessive context: success=%t code=%q", got != nil, ErrorCode(err))
					}
				} else if err != nil || got == nil {
					t.Fatalf("boundary rejected: %v", err)
				} else if inputs, err := ModelInputs(got); err != nil || len(inputs) != 1 || inputs[0].Text != r.Context {
					t.Fatalf("boundary roundtrip rejected: %v", err)
				}
			})
			t.Run("model inputs", func(t *testing.T) {
				data, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				for _, pair := range []struct {
					name               string
					paired, structured bool
				}{{"fallback", true, false}, {"structured", true, true}, {"mismatched fallback", false, false}, {"mismatched structured", false, true}} {
					t.Run(pair.name, func(t *testing.T) {
						paired := pair.paired
						contextBlock := r.Context
						if !paired {
							contextBlock = "short"
						}
						tool := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}, &mcp.TextContent{Text: contextBlock}}}
						if pair.structured {
							tool.StructuredContent = r
						}
						got, err := ModelInputs(tool)
						if excessive {
							if got != nil || ErrorCode(err) != "resource_limit" {
								t.Fatalf("excessive context paired=%t: success=%t code=%q", paired, got != nil, ErrorCode(err))
							}
						} else if paired && (err != nil || len(got) != 1 || got[0].Text != r.Context) {
							t.Fatalf("boundary rejected: %v", err)
						} else if !paired && (got != nil || err == nil) {
							t.Fatal("mismatched context accepted")
						}
					})
				}
			})
			t.Run("export", func(t *testing.T) {
				dir, err := testWorkspace("appshot-context-limit-")
				if err != nil {
					t.Fatal(err)
				}
				defer os.RemoveAll(dir)
				parent, err := filepath.EvalSymlinks(dir)
				if err != nil {
					t.Fatal(err)
				}
				dest := filepath.Join(parent, "capture")
				checked := false
				err = ExportChecked(t.Context(), dest, r, func(ctx context.Context) error { checked = true; return nil })
				if excessive {
					entries, listErr := os.ReadDir(parent)
					if ErrorCode(err) != "resource_limit" || checked || listErr != nil || len(entries) != 0 {
						t.Fatalf("excessive export: code=%q checked=%t entries=%d list=%v", ErrorCode(err), checked, len(entries), listErr)
					}
				} else if err != nil || !checked {
					t.Fatalf("boundary rejected: %v", err)
				} else if text, err := os.ReadFile(filepath.Join(dest, "context.txt")); err != nil || string(text) != r.Context {
					t.Fatalf("boundary export context mismatch: %v", err)
				}
			})
		})
	}
}

func TestModelInputsContextLimitBeforeMetadata(t *testing.T) {
	tool := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "{"}, &mcp.TextContent{Text: strings.Repeat("x", (1<<20)+1)}}}
	got, err := ModelInputs(tool)
	if got != nil || ErrorCode(err) != "resource_limit" {
		t.Fatalf("oversized context parsed metadata: success=%t code=%q", got != nil, ErrorCode(err))
	}
}
