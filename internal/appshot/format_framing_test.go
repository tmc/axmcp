package appshot

import (
	"github.com/tmc/axmcp/internal/computeruse"
	"os"
	"strings"
	"testing"
)

func TestNativeFraming(t *testing.T) {
	data, err := os.ReadFile("testdata/native_framing.txt")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(string(data), "\n", 2)
	n := Node{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow", Title: "Appshot Same Title"}, Focused: true}
	o, _ := (Options{}).Normalize()
	text, info, err := format(computeruse.AppInfo{Name: "AppshotFixture"}, computeruse.WindowInfo{Title: "Appshot Same Title"}, nil, []Node{n}, o)
	if err != nil || info.Truncated || !strings.Contains(text, "\n"+parts[0]+"\n") || !strings.HasSuffix(text, parts[1]+"</appshot>") {
		t.Fatalf("text=%q info=%+v error=%v", text, info, err)
	}
}

func TestNativeFocusFraming(t *testing.T) {
	for _, tc := range []struct {
		name                                string
		selected                            string
		secure                              bool
		limit                               int
		wantFocus, wantSelection, truncated bool
	}{
		{name: "focus", wantFocus: true},
		{name: "selection", selected: "selected", wantSelection: true},
		{name: "secure", selected: "never disclose", secure: true, wantFocus: true},
		{name: "omitted", limit: 1, truncated: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nodes := []Node{{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow"}}, {ElementNode: computeruse.ElementNode{Index: 1, ParentIndex: 0, Role: "AXTextField", Value: "field"}, Focused: true, SecureValue: tc.secure, SelectedText: tc.selected}}
			o, _ := (Options{MaxNodes: tc.limit}).Normalize()
			text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, nodes, o)
			if err != nil || info.Truncated != tc.truncated || strings.Contains(text, "The focused UI element is") != tc.wantFocus || strings.Contains(text, "Selected text:") != tc.wantSelection || strings.Contains(text, "never disclose") {
				t.Fatalf("text=%q info=%+v error=%v", text, info, err)
			}
		})
	}
}

func TestNativeFocusBudget(t *testing.T) {
	o, _ := (Options{MaxTextBytes: 1024}).Normalize()
	n := Node{ElementNode: computeruse.ElementNode{Role: "AXTextField", ParentIndex: -1, Value: strings.Repeat("x", 600)}, Focused: true}
	text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{n}, o)
	if err != nil || !info.Truncated || info.Limit != "max_text_bytes" || len(text) > 1024 || strings.Contains(text, "The focused UI element is") || !strings.Contains(text, "text field "+n.Value) {
		t.Fatalf("length=%d info=%+v error=%v", len(text), info, err)
	}
}

func TestNativePreambleBudget(t *testing.T) {
	o, _ := (Options{MaxTextBytes: 1024}).Normalize()
	text, _, err := format(computeruse.AppInfo{Name: strings.Repeat("a", 500)}, computeruse.WindowInfo{}, nil, []Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}, o)
	if ErrorCode(err) != "resource_limit" || text != "" {
		t.Fatalf("text=%q error=%v", text, err)
	}
}
