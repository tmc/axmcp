package appshot

import (
	"strings"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/computeruse"
)

func TestSecureSoleValueIgnoresSuppressedURL(t *testing.T) {
	for _, tt := range []struct {
		name, role, subrole, help, wantRow string
	}{
		{"standalone", "AXSecureTextField", "", "", "secure text field \uf79a"},
		{"subrole", "AXTextField", "AXSecureTextField", "", "secure text field \uf79a"},
		{"hint", "AXTextField", "AXSecureTextField", "label", "secure text field Help: label, Value: \uf79a"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := Node{ElementNode: computeruse.ElementNode{Role: tt.role, ParentIndex: -1, Value: "\uf79a"}, Subrole: tt.subrole, Help: tt.help, Focused: true}
			now := time.Now()
			var first string
			for _, url := range []string{"", "https://private-url.invalid/not-rendered"} {
				n.URL = url
				result, err := Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, []Node{n}, nil, nil, Options{Image: "omit"}, now, now)
				if err != nil {
					t.Fatal(err)
				}
				if first == "" {
					first = result.Context
				}
				if result.Context != first || !strings.Contains(result.Context, "\n"+tt.wantRow+"\n") || !strings.Contains(result.Context, "\nThe focused UI element is "+tt.wantRow+"\n") || result.Tree.OmittedSecureValues != 1 || result.Tree.Truncated {
					t.Fatalf("context=%q tree=%+v want row=%q", result.Context, result.Tree, tt.wantRow)
				}
				if strings.Contains(result.Context, "private-url") {
					t.Fatal("suppressed URL rendered")
				}
			}
		})
	}
	// A visible URL remains a second payload, so a nonsecure value is labeled.
	n := Node{ElementNode: computeruse.ElementNode{Role: "AXTextField", Value: "public"}, URL: "https://example.invalid"}
	if got := nativeRow(n); got != "text field Value: public, URL: https://example.invalid" {
		t.Fatalf("visible URL row=%q", got)
	}
}
