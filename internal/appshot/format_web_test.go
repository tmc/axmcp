package appshot

import (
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
