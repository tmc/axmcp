package appshot

import (
	"encoding/json"
	"github.com/tmc/axmcp/internal/computeruse"
	"os"
	"strings"
	"testing"
)

// Inputs retain the independent raw AX metadata; masks were separately observed
// as 32 U+F79A characters. Expected rows come from recorded native bodies.
func TestNativeSecureRows(t *testing.T) {
	data, err := os.ReadFile("testdata/native_secure_rows.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Source, Want string
		Node               Node
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 3 {
		t.Fatalf("native secure rows=%d", len(cases))
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			if got := nativeRow(c.Node); got != c.Want {
				t.Fatalf("native secure row mismatch\ngot: %s\nwant: %s", got, c.Want)
			}
		})
	}
}

func TestNativeSecureMaskDefense(t *testing.T) {
	for _, tt := range []struct{ name, value, want string }{
		{"empty", "", ""},
		{"short", "\uf79a", "\uf79a"},
		{"emoji length", strings.Repeat("\uf79a", 160), strings.Repeat("\uf79a", 160)},
		{"limit", strings.Repeat("\uf79a", 16384), strings.Repeat("\uf79a", 16384)},
		{"oversize", strings.Repeat("\uf79a", 16385), ""},
		{"plaintext", "private-value-marker", ""},
		{"mixed", "\uf79a" + "private-value-marker", ""},
		{"NUL tail", "\uf79a\x00private-value-marker", ""},
		{"bullet", "●", ""},
		{"invalid UTF-8", "\xff", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := Node{ElementNode: computeruse.ElementNode{Role: "AXTextField", ParentIndex: -1, Value: tt.value, Settable: true}, Subrole: "AXSecureTextField", Help: "label", FloatValue: true}
			want := "secure text field (settable) Help: label"
			if tt.want != "" {
				want += ", Value: " + tt.want
			}
			if got := nativeRow(n); got != want {
				t.Fatalf("row length=%d want=%d", len(got), len(want))
			}
		})
	}
	n := Node{ElementNode: computeruse.ElementNode{Role: "AXTextArea", Value: "\uf79a", Settable: true}, Subrole: "AXSecureTextField", Help: "private-hint"}
	if got := nativeRow(n); got != "text entry area [secure value omitted]" {
		t.Fatalf("unknown secure row=%q", got)
	}
}

func TestNativeSecureTextBudgetAndFocus(t *testing.T) {
	for _, field := range []string{"value", "help", "placeholder", "details"} {
		t.Run(field, func(t *testing.T) {
			n := Node{ElementNode: computeruse.ElementNode{Role: "AXSecureTextField", ParentIndex: -1}, Focused: true, SelectedText: "private-selection-marker"}
			switch field {
			case "value":
				n.Value = strings.Repeat("\uf79a", 400)
			case "help":
				n.Help = strings.Repeat("x", 1025)
			case "placeholder":
				n.Placeholder = strings.Repeat("x", 1025)
			case "details":
				n.ValueDescription = strings.Repeat("x", 1025)
			}
			o, _ := (Options{MaxTextBytes: 1024}).Normalize()
			text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{n}, o)
			if err != nil || !info.Truncated || len(text) > o.MaxTextBytes || strings.Contains(text, "private-selection-marker") {
				t.Fatalf("info=%+v bytes=%d error=%v", info, len(text), err)
			}
		})
	}
	n := Node{ElementNode: computeruse.ElementNode{Role: "AXSecureTextField", ParentIndex: -1, Value: "\uf79a", Settable: true}, Focused: true, SelectedText: "private-selection-marker", Help: "label <&"}
	o, _ := (Options{}).Normalize()
	text, info, err := format(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, []Node{n}, o)
	if err != nil || info.OmittedSecureValues != 1 || strings.Contains(text, "private-selection-marker") || !strings.Contains(text, "\nThe focused UI element is secure text field (settable) Help: label &lt;&amp;, Value: \uf79a\n") {
		t.Fatalf("focus=%q info=%+v error=%v", text, info, err)
	}
}
