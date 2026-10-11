package appshot

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/computeruse"
)

func TestExactWindowImageGeometry(t *testing.T) {
	maxInt := int(^uint(0) >> 1)
	minInt := -maxInt - 1
	upper := math.Ldexp(1, strconv.IntSize-1)
	belowUpper := math.Floor(math.Nextafter(upper, 0))
	type geometryCase struct {
		name, field string
		window      int
		rectangle   float64
		want        bool
	}
	cases := []geometryCase{
		{"upper out of range", "x", maxInt, upper, false},
		{"upper cross sign wrap", "x", minInt, upper, false},
		{"lower out of range", "x", minInt, math.Min(math.Nextafter(-upper, math.Inf(-1)), -upper-1), false},
		{"minimum coordinate", "x", minInt, -upper, true},
		{"large in range", "x", int(belowUpper), belowUpper, true},
		{"negative half", "x", -2, -1.5, true},
		{"positive half", "y", 2, 1.5, true},
		{"nonfinite coordinate", "x", 0, math.Inf(1), false},
	}
	if strconv.IntSize == 64 {
		large := int64(9007199254740993)
		for _, field := range []string{"x", "y", "width", "height"} {
			cases = append(cases, geometryCase{"rounded mismatch " + field, field, int(large), 9007199254740992, false})
		}
		for _, field := range []string{"x", "y"} {
			cases = append(cases, geometryCase{"negative mismatch " + field, field, -int(large), -9007199254740992, false})
		}
		cases = append(cases, geometryCase{"exact large width", "width", int(large - 1), 9007199254740992, true})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := wireFixture(t)
			rect := &r.Image.Metadata.GlobalRect
			switch tc.field {
			case "x":
				r.Window.X, rect.X = tc.window, tc.rectangle
			case "y":
				r.Window.Y, rect.Y = tc.window, tc.rectangle
			case "width":
				r.Window.Width, rect.Width = tc.window, tc.rectangle
				r.Image.Metadata.ScaleX = float64(r.Image.Metadata.Width) / rect.Width
			case "height":
				r.Window.Height, rect.Height = tc.window, tc.rectangle
				r.Image.Metadata.ScaleY = float64(r.Image.Metadata.Height) / rect.Height
			}
			t.Run("build", func(t *testing.T) {
				built, err := Build(r.App, r.Window, r.ProcessStart, []Node{{ElementNode: computeruse.ElementNode{ParentIndex: -1, Role: "AXWindow"}}}, r.PNG, &r.Image.Metadata, Options{Image: "required"}, r.CaptureStartedAt, r.CaptureFinishedAt)
				if (err == nil) != tc.want || (!tc.want && (built.Context != "" || len(built.PNG) != 0)) {
					t.Fatalf("build error=%v, want valid=%t", err, tc.want)
				}
			})
			t.Run("tool result", func(t *testing.T) {
				tool, err := ToolResult(r)
				if (err == nil) != tc.want || (!tc.want && tool != nil) {
					t.Fatalf("tool error=%v, want valid=%t", err, tc.want)
				}
			})
			t.Run("model inputs", func(t *testing.T) {
				data, err := json.Marshal(r)
				if err != nil {
					// Nonfinite floats cannot be valid metadata JSON either.
					if !tc.want && math.IsInf(tc.rectangle, 0) {
						return
					}
					t.Fatal(err)
				}
				tool := &mcp.CallToolResult{StructuredContent: json.RawMessage(data), Content: []mcp.Content{
					&mcp.TextContent{Text: string(data)},
					&mcp.TextContent{Text: r.Context},
					&mcp.ImageContent{MIMEType: "image/png", Data: r.PNG},
				}}
				inputs, err := ModelInputs(tool)
				if (err == nil) != tc.want || (!tc.want && inputs != nil) || (tc.want && len(inputs) != 2) {
					t.Fatalf("model inputs=%d error=%v, want valid=%t", len(inputs), err, tc.want)
				}
			})
			t.Run("export", func(t *testing.T) {
				parent, err := testWorkspace("appshot-geometry-")
				if err != nil {
					t.Fatal(err)
				}
				defer os.RemoveAll(parent)
				// Export rejects a symlinked parent; resolve the host home alias.
				parent, err = filepath.EvalSymlinks(parent)
				if err != nil {
					t.Fatal(err)
				}
				checks := 0
				err = ExportChecked(context.Background(), filepath.Join(parent, "attachment"), r, func(context.Context) error { checks++; return nil })
				if (err == nil) != tc.want {
					t.Fatalf("export error=%v, want valid=%t", err, tc.want)
				}
				entries, err := os.ReadDir(parent)
				if err != nil {
					t.Fatal(err)
				}
				if tc.want {
					if checks != 1 || len(entries) != 1 || entries[0].Name() != "attachment" {
						t.Fatalf("export checks=%d entries=%v", checks, entries)
					}
				} else if checks != 0 || len(entries) != 0 {
					t.Fatalf("rejected export checks=%d entries=%v", checks, entries)
				}
			})
		})
	}
}
