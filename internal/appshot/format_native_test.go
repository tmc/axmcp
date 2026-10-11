package appshot

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/tmc/axmcp/internal/computeruse"
)

// These rows pair independent raw AX snapshots of the controlled fixture with
// native body captures from OpenAI 26.908.40834 build 8881. They qualify scalar
// row rendering, not tree pruning, offscreen extraction or secure-field output.
func TestNativeRows(t *testing.T) {
	data, err := os.ReadFile("testdata/native_rows.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name string
		Node Node
		Want string
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 33 {
		t.Fatalf("native row cases=%d", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			if got := nativeRow(c.Node); got != c.Want {
				t.Fatalf("got  %q\nwant %q", got, c.Want)
			}
			o, _ := (Options{}).Normalize()
			c.Node.ParentIndex = -1
			got, _, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{c.Node}, o)
			if err != nil || !strings.Contains(got, "\n"+body(c.Want)+"\n</appshot>") {
				t.Fatalf("format=%q error=%v", got, err)
			}
		})
	}
}

func TestNativeRowDepthAndEscaping(t *testing.T) {
	nodes := []Node{
		{ElementNode: computeruse.ElementNode{Index: 0, ParentIndex: -1, Role: "AXWindow", Title: "<root>"}},
		{ElementNode: computeruse.ElementNode{Index: 1, ParentIndex: 0, Role: "AXStaticText", Value: "a&b\nsecond line"}},
		{ElementNode: computeruse.ElementNode{Index: 2, ParentIndex: 1, Role: "AXSlider", Value: "0", Settable: true}, FloatValue: true},
	}
	o, _ := (Options{}).Normalize()
	text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, nodes, o)
	want := "\nstandard window &lt;root&gt;\n\ttext a&amp;b\nsecond line\n\t\tslider (settable, float) 0\n</appshot>"
	if err != nil || info.Truncated || !strings.HasSuffix(text, want) {
		t.Fatalf("format=%q info=%+v error=%v", text, info, err)
	}
}

func TestNativeRowIgnoresIdentifier(t *testing.T) {
	o, _ := (Options{MaxTextBytes: 1024}).Normalize()
	n := Node{ElementNode: computeruse.ElementNode{Role: "AXStaticText", ParentIndex: -1, Value: "visible", Identifier: strings.Repeat("private-identifier", 1000)}}
	text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{n}, o)
	if err != nil || info.Truncated || !strings.Contains(text, "text visible") || strings.Contains(text, "private-identifier") {
		t.Fatalf("text=%q info=%+v error=%v", text, info, err)
	}
}
