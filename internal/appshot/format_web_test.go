package appshot

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/tmc/axmcp/internal/computeruse"
)

func TestNativeWebRow(t *testing.T) {
	recorded, err := os.ReadFile("testdata/native_web_body.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := nativeWebRowOracle(t, recorded)
	value := strings.SplitN(want, "Value: ", 2)[1]
	node := Node{ElementNode: computeruse.ElementNode{Role: "AXWebArea", Description: "Controlled appshot web fixture", Value: value}, RoleDescription: "HTML content", URL: "https://example.invalid/appshot-fixture", WebDocument: true}
	if got := nativeRow(node); got != want {
		t.Fatalf("native web row:\ngot %q\nwant %q", got, want)
	}
	node.WebDocument = false
	if nativeRow(node) == want {
		t.Fatal("generic URL fallback unexpectedly matches native web oracle")
	}
}

func nativeWebRowOracle(t *testing.T, recorded []byte) string {
	t.Helper()
	start := strings.Index(string(recorded), "HTML content ")
	end := strings.Index(string(recorded), "\n\t\tscroll bar")
	if start < 0 || end < start {
		t.Fatal("invalid native web oracle")
	}
	return string(recorded[start:end])
}

func TestNativeWebHTTPRow(t *testing.T) {
	recorded, err := os.ReadFile("testdata/native_web_styles_body.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := nativeWebRowOracle(t, recorded)
	node := Node{ElementNode: computeruse.ElementNode{Role: "AXWebArea", Description: "Controlled appshot style matrix", Value: strings.SplitN(want, "Value: ", 2)[1]}, RoleDescription: "HTML content", URL: "http://example.invalid/appshot-fixture", WebDocument: true}
	if got := nativeRow(node); got != want {
		t.Fatalf("native HTTP style row:\ngot %q\nwant %q", got, want)
	}
}

func TestNativeWebSelection(t *testing.T) {
	var f struct{ App, Title, Selected, Value, Want string }
	data, err := os.ReadFile("testdata/native_web_focus.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	nodes := []Node{
		{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow", Title: f.Title}},
		{ElementNode: computeruse.ElementNode{Index: 1, ParentIndex: 0, Role: "AXScrollArea"}},
		{ElementNode: computeruse.ElementNode{Index: 2, ParentIndex: 1, Role: "AXWebArea", Description: "Controlled appshot web focus", Value: f.Value}, RoleDescription: "HTML content", URL: "https://example.invalid/appshot-focus", WebDocument: true, SelectedText: f.Selected},
		{ElementNode: computeruse.ElementNode{Index: 3, ParentIndex: 0, Role: "AXStaticText", Value: f.Title}},
	}
	o, _ := (Options{}).Normalize()
	app := computeruse.AppInfo{Name: f.App}
	window := computeruse.WindowInfo{Title: f.Title}
	got, info, err := format(app, window, nil, nodes, o)
	want := contextHeader(app, window, nil) + body(f.Want) + "\n</appshot>"
	if err != nil || info.Truncated || got != want {
		t.Fatalf("native web selection err=%v info=%+v\ngot %q\nwant %q", err, info, got, want)
	}
	for _, tt := range []struct {
		name      string
		change    func([]Node)
		options   Options
		truncated bool
	}{
		{name: "ordinary web area", change: func(n []Node) { n[2].WebDocument = false }},
		{name: "wrong role", change: func(n []Node) { n[2].Role = "AXGroup" }},
		{name: "secure", change: func(n []Node) { n[2].SecureValue = true; n[2].SelectedText = "selection-leak-marker" }},
		{name: "omitted", options: Options{MaxNodes: 2}, truncated: true},
		{name: "selection budget", change: func(n []Node) { n[2].SelectedText = strings.Repeat("q", 1500) }, options: Options{MaxTextBytes: 1024}, truncated: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			copyNodes := append([]Node(nil), nodes...)
			if tt.change != nil {
				tt.change(copyNodes)
			}
			o, _ := tt.options.Normalize()
			got, info, err := format(app, window, nil, copyNodes, o)
			if err != nil || info.Truncated != tt.truncated || strings.Contains(got, "Selected text:") || strings.Contains(got, "selection-leak-marker") {
				t.Fatalf("selection guard: err=%v info=%+v text=%q", err, info, got)
			}
		})
	}
}

func TestNativeWebEmptyFocus(t *testing.T) {
	var f struct{ App, Title, Value, Want string }
	data, err := os.ReadFile("testdata/native_web_empty_focus.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	for _, focused := range []bool{false, true} {
		nodes := []Node{
			{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow", Title: f.Title}},
			{ElementNode: computeruse.ElementNode{Index: 1, ParentIndex: 0, Role: "AXScrollArea"}},
			{ElementNode: computeruse.ElementNode{Index: 2, ParentIndex: 1, Role: "AXWebArea", Description: "Controlled appshot web focus", Value: f.Value}, RoleDescription: "HTML content", URL: "https://example.invalid/appshot-focus", WebDocument: true, Focused: focused},
			{ElementNode: computeruse.ElementNode{Index: 3, ParentIndex: 0, Role: "AXStaticText", Value: f.Title}},
		}
		nodes[2].WebFocus = &Node{ElementNode: computeruse.ElementNode{Role: "AXTextField", Title: "Controlled focus field", Description: "Controlled focus field", Value: "focus-selected-suffix", Settable: true}, Focused: true, RoleDescription: "text field"}
		o, _ := (Options{}).Normalize()
		app := computeruse.AppInfo{Name: f.App}
		window := computeruse.WindowInfo{Title: f.Title}
		got, info, err := format(app, window, nil, nodes, o)
		want := contextHeader(app, window, nil) + body(f.Want) + "\n</appshot>"
		if err != nil || info.Truncated || got != want {
			t.Errorf("web-focused=%t native empty focus: err=%v info=%+v\ngot %q\nwant %q", focused, err, info, got, want)
		}
	}
}

func TestWebFocusGuards(t *testing.T) {
	for _, tt := range []struct {
		name      string
		change    func([]Node)
		options   Options
		truncated bool
	}{
		{name: "secure document", change: func(n []Node) { n[0].SecureValue = true }},
		{name: "secure field", change: func(n []Node) { n[0].WebFocus.Subrole = "AXSecureTextField" }},
		{name: "unfocused", change: func(n []Node) { n[0].WebFocus.Focused = false }},
		{name: "ordinary node", change: func(n []Node) { n[0].WebDocument = false }},
		{name: "unsupported role", change: func(n []Node) { n[0].WebFocus.Role = "AXButton" }},
		{name: "selection wins", change: func(n []Node) { n[0].SelectedText = "selected" }},
		{name: "omitted document", change: func(n []Node) {}, options: Options{MaxNodes: 1}},
		{name: "field budget", change: func(n []Node) { n[0].WebFocus.Value = strings.Repeat("q", 1500) }, options: Options{MaxTextBytes: 1024}, truncated: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			nodes := []Node{{ElementNode: computeruse.ElementNode{Role: "AXWebArea", ParentIndex: -1}, WebDocument: true, WebFocus: &Node{ElementNode: computeruse.ElementNode{Role: "AXTextField", Value: "focus-leak-marker"}, Focused: true}}}
			tt.change(nodes)
			if tt.name == "omitted document" {
				nodes = append([]Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}, nodes...)
			}
			o, _ := tt.options.Normalize()
			got, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, nodes, o)
			if err != nil || strings.Contains(got, "focus-leak-marker") || tt.truncated && !info.Truncated {
				t.Fatalf("err=%v info=%+v text=%q", err, info, got)
			}
		})
	}
}
