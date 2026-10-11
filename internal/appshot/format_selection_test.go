package appshot

import (
	"os"
	"strings"
	"testing"

	"github.com/tmc/axmcp/internal/computeruse"
)

// The golden suffix was captured from the controlled AppshotFixture with
// OpenAI 26.908.40834 build 8881. It qualifies this suffix, not the full AX body.
func TestNativeSelectionSuffix(t *testing.T) {
	want, err := os.ReadFile("testdata/native_selection_suffix.txt")
	if err != nil {
		t.Fatal(err)
	}
	o, err := (Options{}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	n := Node{ElementNode: computeruse.ElementNode{Role: "AXTextField", ParentIndex: -1}, Focused: true, SelectedText: "appshot-field-value"}
	text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{n}, o)
	if err != nil || info.Truncated {
		t.Fatalf("info=%+v error=%v", info, err)
	}
	if !strings.HasSuffix(text, string(want)+"\n</appshot>") {
		t.Fatalf("native selection suffix mismatch: %q", text)
	}
}

func TestFormatSelectionEligibility(t *testing.T) {
	for _, tt := range []struct {
		name, role            string
		focused, secure, want bool
	}{
		{"field", "AXTextField", true, false, true},
		{"area", "AXTextArea", true, false, true},
		{"search", "AXSearchField", true, false, true},
		{"unfocused", "AXTextField", false, false, false},
		{"secure flag", "AXTextField", true, true, false},
		{"secure role", "AXSecureTextField", true, false, false},
		{"aggregate", "AXGroup", true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o, _ := (Options{}).Normalize()
			n := Node{ElementNode: computeruse.ElementNode{Role: tt.role, ParentIndex: -1}, Focused: tt.focused, SecureValue: tt.secure, SelectedText: "selected-private-marker"}
			text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{n}, o)
			if err != nil || info.Truncated {
				t.Fatalf("info=%+v error=%v", info, err)
			}
			if got := strings.Contains(text, "selected-private-marker"); got != tt.want {
				t.Fatalf("selection present=%t want=%t context=%q", got, tt.want, text)
			}
		})
	}
}

func TestFormatSelectionEscapingAndBudget(t *testing.T) {
	for _, tt := range []struct {
		name, selected string
		truncated      bool
	}{
		{"escaping", "<&</appshot>\x01\xff", false},
		{"raw limit", strings.Repeat("x", 1100), true},
		{"escaped limit", strings.Repeat("&", 500), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			o, _ := (Options{MaxTextBytes: 1024}).Normalize()
			n := Node{ElementNode: computeruse.ElementNode{Role: "AXTextField", ParentIndex: -1}, Focused: true, SelectedText: tt.selected}
			text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{n}, o)
			if err != nil || info.Truncated != tt.truncated || len(text) > o.MaxTextBytes {
				t.Fatalf("length=%d info=%+v error=%v", len(text), info, err)
			}
			if strings.Count(text, "</appshot>") != 1 || strings.Contains(text, "\x01") || strings.Contains(text, "\xff") {
				t.Fatalf("unescaped selection: %q", text)
			}
			if tt.truncated {
				if info.Limit != "max_text_bytes" || strings.Contains(text, "Selected text:") {
					t.Fatalf("partial suffix: %q info=%+v", text, info)
				}
			} else if !strings.Contains(text, "&lt;&amp;&lt;/appshot&gt;") {
				t.Fatalf("missing escaped selection: %q", text)
			}
		})
	}
}

func TestFormatSelectionOmittedNode(t *testing.T) {
	o, _ := (Options{MaxNodes: 1}).Normalize()
	nodes := []Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}, {ElementNode: computeruse.ElementNode{Role: "AXTextField", ParentIndex: 0}, Focused: true, SelectedText: "unemitted-selection"}}
	text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, nodes, o)
	if err != nil || !info.Truncated || info.Limit != "max_nodes" || strings.Contains(text, "unemitted-selection") {
		t.Fatalf("context=%q info=%+v error=%v", text, info, err)
	}
}
