package appshot

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/tmc/axmcp/internal/computeruse"
)

// The metadata and native body were independently recorded from the controlled
// WKWebView. The document value has its own attributed-text oracle.
func TestControlledWebWholeBody(t *testing.T) {
	data, err := os.ReadFile("testdata/native_web_tree.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		App, Title, Want string
		Nodes            []Node
	}
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	options, _ := (Options{}).Normalize()
	app := computeruse.AppInfo{Name: f.App}
	window := computeruse.WindowInfo{Title: f.Title}
	got, info, err := format(app, window, nil, f.Nodes, options)
	if err != nil || info.Truncated {
		t.Fatalf("format: %+v %v", info, err)
	}
	want := contextHeader(app, window, nil) + body(f.Want) + "\n</appshot>"
	if got != want {
		t.Fatalf("whole native body mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestWebWrapperGuards(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func([]Node) []Node
		limit  int
		want   bool
	}{
		{name: "recorded chain", want: true},
		{name: "labeled", change: func(n []Node) []Node { n[2].Title = "Group label"; return n }},
		{name: "help", change: func(n []Node) []Node { n[2].Help = "Group help"; return n }},
		{name: "focused", change: func(n []Node) []Node { n[2].Focused = true; return n }},
		{name: "settable", change: func(n []Node) []Node { n[2].Settable = true; return n }},
		{name: "secure", change: func(n []Node) []Node { n[2].Subrole = "AXSecureTextField"; return n }},
		{name: "unknown role description", change: func(n []Node) []Node { n[2].RoleDescription = "Region"; return n }},
		{name: "sibling", change: func(n []Node) []Node {
			return append(n, Node{ElementNode: computeruse.ElementNode{Index: 60, ParentIndex: 30, Role: "AXStaticText", Value: "label"}})
		}},
		{name: "truncated", limit: 4},
		{name: "cycle", change: func(n []Node) []Node { n[1].ParentIndex = 30; return n }},
		{name: "duplicate index", change: func(n []Node) []Node { n[4].Index = 40; return n }},
		{name: "unsupported web", change: func(n []Node) []Node { n[4].WebDocument = false; return n }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := []Node{
				{ElementNode: computeruse.ElementNode{Index: 10, ParentIndex: -1, Role: "AXWindow"}},
				{ElementNode: computeruse.ElementNode{Index: 20, ParentIndex: 10, Role: "AXGroup"}, RoleDescription: "group"},
				{ElementNode: computeruse.ElementNode{Index: 30, ParentIndex: 20, Role: "AXGroup"}, RoleDescription: "group"},
				{ElementNode: computeruse.ElementNode{Index: 40, ParentIndex: 30, Role: "AXScrollArea"}},
				{ElementNode: computeruse.ElementNode{Index: 50, ParentIndex: 40, Role: "AXWebArea"}, WebDocument: true},
			}
			if tc.change != nil {
				n = tc.change(n)
			}
			limit := tc.limit
			if limit == 0 {
				limit = len(n)
			}
			lifted := nativeWebWrappers(n, limit)
			if lifted[1] != tc.want || lifted[2] != tc.want {
				t.Fatalf("lifted=%v; want wrappers=%v", lifted, tc.want)
			}
			if lifted[0] || lifted[3] {
				t.Fatal("window/scroll identity lost")
			}
		})
	}
}
