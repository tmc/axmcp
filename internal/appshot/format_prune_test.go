package appshot

import (
	"encoding/json"
	"github.com/tmc/axmcp/internal/computeruse"
	"os"
	"strings"
	"testing"
)

// Three recorded native bodies are paired with independent raw AX snapshots of
// the same controlled fixture. Secure rows/footer are outside this comparison.
func TestNativePrunedTrees(t *testing.T) {
	data, err := os.ReadFile("testdata/native_trees.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name  string
		Nodes []Node
		Want  string
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 3 {
		t.Fatalf("native trees=%d", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			app := computeruse.AppInfo{Name: "AppshotFixture"}
			window := computeruse.WindowInfo{Title: "Appshot Same Title"}
			o, _ := (Options{}).Normalize()
			text, info, err := format(app, window, nil, c.Nodes, o)
			if err != nil || info.Truncated || info.NodeCount != len(c.Nodes) {
				t.Fatalf("info=%+v error=%v", info, err)
			}
			text = strings.TrimPrefix(text, contextHeader(app, window, nil)+body(nativePreamble(app.Name, window.Title))+"\n")
			text = strings.TrimSuffix(text, "</appshot>")
			var rows []string
			for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
				if !strings.HasPrefix(strings.TrimLeft(line, "\t"), "secure text field") {
					rows = append(rows, line)
				}
			}
			got := strings.Join(rows, "\n") + "\n"
			if got != c.Want {
				t.Fatalf("native tree mismatch\ngot:\n%s\nwant:\n%s", got, c.Want)
			}
		})
	}
}

func TestNativePruningRetention(t *testing.T) {
	for _, tc := range []struct {
		name string
		node Node
		want bool
	}{
		{name: "empty group", node: Node{ElementNode: computeruse.ElementNode{Role: "AXGroup"}}},
		{name: "chrome stock help", node: Node{ElementNode: computeruse.ElementNode{Role: "AXButton"}, Subrole: "AXFullScreenButton", Help: "this button also has an action to zoom the window"}},
		{name: "unknown button", node: Node{ElementNode: computeruse.ElementNode{Role: "AXButton"}}, want: true},
		{name: "unknown group subrole", node: Node{ElementNode: computeruse.ElementNode{Role: "AXGroup"}, Subrole: "AXUnknownGroup"}, want: true},
		{name: "group help", node: Node{ElementNode: computeruse.ElementNode{Role: "AXGroup"}, Help: "hint"}, want: true},
		{name: "title", node: Node{ElementNode: computeruse.ElementNode{Role: "AXGroup", Title: "label"}}, want: true},
		{name: "settable", node: Node{ElementNode: computeruse.ElementNode{Role: "AXGroup", Settable: true}}, want: true},
		{name: "focused", node: Node{ElementNode: computeruse.ElementNode{Role: "AXGroup"}, Focused: true}, want: true},
		{name: "secure subrole", node: Node{ElementNode: computeruse.ElementNode{Role: "AXGroup", Value: "secret"}, Subrole: "AXSecureTextField"}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.node.Index = 1
			tc.node.ParentIndex = 0
			nodes := []Node{{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow"}}, tc.node}
			keep := nativeRetainedRows(nodes, len(nodes))
			if !keep[0] || keep[1] != tc.want {
				t.Fatalf("retained=%v want child=%t", keep, tc.want)
			}
			if tc.node.Subrole == "AXSecureTextField" && strings.Contains(nativeRow(tc.node), "secret") {
				t.Fatal("secure subrole value leaked")
			}
		})
	}
}

func TestNativePruningSubtreesAndLimits(t *testing.T) {
	nodes := []Node{{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow"}}, {ElementNode: computeruse.ElementNode{Index: 1, ParentIndex: 0, Role: "AXGroup"}}, {ElementNode: computeruse.ElementNode{Index: 2, ParentIndex: 1, Role: "AXGroup"}}}
	if keep := nativeRetainedRows(nodes, 3); keep[1] || keep[2] {
		t.Fatalf("empty subtree=%v", keep)
	}
	nodes[2].Value = "meaningful"
	if keep := nativeRetainedRows(nodes, 3); !keep[1] || !keep[2] {
		t.Fatalf("meaningful descendant=%v", keep)
	}
	nodes[2].Value = ""
	if keep := nativeRetainedRows(nodes, 2); !keep[1] {
		t.Fatalf("truncated candidate=%v", keep)
	}
	o, _ := (Options{MaxNodes: 2}).Normalize()
	_, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, nodes, o)
	if err != nil || !info.Truncated || info.Limit != "max_nodes" || info.NodeCount != 2 {
		t.Fatalf("info=%+v error=%v", info, err)
	}
	nodes[1].ParentIndex = 2
	nodes[2].ParentIndex = 1
	if keep := nativeRetainedRows(nodes, 3); !keep[1] || keep[2] {
		t.Fatalf("forward/cyclic parents=%v", keep)
	}
}

func TestNativePrunedRowBudget(t *testing.T) {
	o, _ := (Options{MaxTextBytes: 1024}).Normalize()
	nodes := []Node{{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow"}}, {ElementNode: computeruse.ElementNode{Index: 1, ParentIndex: 0, Role: "AXGroup"}, RoleDescription: strings.Repeat("x", 2000)}}
	text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, nodes, o)
	if err != nil || info.Truncated || info.NodeCount != 2 || strings.Contains(text, "xxx") || len(text) > 1024 {
		t.Fatalf("length=%d info=%+v error=%v", len(text), info, err)
	}
}
