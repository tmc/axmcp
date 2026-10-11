package appshot

import (
	"strings"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/computeruse"
)

// The native mode-2 presentation initializer appends its title input between
// literal quotes. These cases distinguish that grammar from Go string quoting.
func TestNativeTitleFraming(t *testing.T) {
	for _, tt := range []struct {
		name, title, attribute, preamble string
	}{
		{"empty", "", "", "Window: \"\", App: Editor."},
		{"ordinary", "Notes", ` window-title="Notes"`, "Window: \"Notes\", App: Editor."},
		{"quote", `Notes "draft"`, ` window-title="Notes &quot;draft&quot;"`, `Window: "Notes "draft"", App: Editor.`},
		{"backslash", `Notes\draft`, ` window-title="Notes\draft"`, `Window: "Notes\draft", App: Editor.`},
		{"tab", "first\tsecond", " window-title=\"first\tsecond\"", "Window: \"first\tsecond\", App: Editor."},
		{"newline", "first\nsecond", " window-title=\"first\nsecond\"", "Window: \"first\nsecond\", App: Editor."},
		{"unicode", "Notes 📝", ` window-title="Notes 📝"`, "Window: \"Notes 📝\", App: Editor."},
		{"line separator", "first\u2028second", " window-title=\"first\u2028second\"", "Window: \"first\u2028second\", App: Editor."},
		{"escaping and trim", `  <draft> & "notes"  `, ` window-title="&lt;draft&gt; &amp; &quot;notes&quot;"`, `Window: "  &lt;draft&gt; &amp; "notes"  ", App: Editor.`},
		// Normalization remains axmcp policy, separate from native acquisition.
		{"NUL normalization", "a\x00b", ` window-title="a�b"`, "Window: \"a�b\", App: Editor."},
		{"invalid UTF-8 normalization", "a\xffb", ` window-title="a�b"`, "Window: \"a�b\", App: Editor."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Now()
			result, err := Build(computeruse.AppInfo{Name: "Editor", BundleID: "dev.example.editor"}, computeruse.WindowInfo{Title: tt.title}, ProcessStart{}, []Node{{ElementNode: computeruse.ElementNode{Role: "AXStaticText", Value: "content", ParentIndex: -1}}}, nil, nil, Options{Image: "omit"}, now, now)
			if err != nil {
				t.Fatal(err)
			}
			want := `<appshot app="Editor" bundle-identifier="dev.example.editor"` + tt.attribute + ">\n" + tt.preamble + "\ntext content\n</appshot>"
			if result.Context != want || result.Window.Title != tt.title || result.Tree.Truncated {
				t.Fatalf("context=%q title=%q tree=%+v want=%q", result.Context, result.Window.Title, result.Tree, want)
			}
			tool, err := ToolResult(result)
			if err != nil {
				t.Fatal(err)
			}
			for _, fallback := range []bool{false, true} {
				if fallback {
					tool.StructuredContent = nil
				}
				inputs, err := ModelInputs(tool)
				if err != nil || len(inputs) != 1 || inputs[0].Text != want {
					t.Fatalf("fallback=%v inputs=%+v error=%v", fallback, inputs, err)
				}
			}
		})
	}
}

func TestNativeLiteralTitleBudget(t *testing.T) {
	// The quoted title needs 1025 bytes for framing plus the reserved truncation
	// line. Go quoting adds one more byte; raw enclosure fits the exact boundary.
	title := strings.Repeat("x", 452) + `"`
	for _, tt := range []struct {
		name      string
		maxBytes  int
		wantError bool
	}{{"fits", 1025, false}, {"one byte overflow", 1024, true}} {
		t.Run(tt.name, func(t *testing.T) {
			o, err := (Options{Image: "omit", MaxTextBytes: tt.maxBytes}).Normalize()
			if err != nil {
				t.Fatal(err)
			}
			text, _, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{Title: title}, nil, nil, o)
			if tt.wantError {
				if ErrorCode(err) != "resource_limit" || text != "" {
					t.Fatalf("text bytes=%d error=%v", len(text), err)
				}
				return
			}
			if err != nil || len(text)+len("[accessibility tree truncated]\n") != tt.maxBytes {
				t.Fatalf("text bytes=%d budget=%d error=%v", len(text), tt.maxBytes, err)
			}
		})
	}
}
