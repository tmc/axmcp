package appstate

import (
	"strings"
	"testing"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func TestContextURLValue(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, value, want string }{
		{"web URL", "https://example.invalid/appshot?a=1&b=2", "https://example.invalid/appshot?a=1&b=2"},
		{"excessive URL", "https://example.invalid/" + strings.Repeat("a", 16384), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := corefoundation.CFStringCreateWithCString(0, tc.value, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(s))
			u := corefoundation.CFURLCreateWithString(0, s, 0)
			if u == 0 {
				t.Fatal("create controlled CFURL")
			}
			defer lib.Release(uintptr(u))
			if got := contextURLValue(uintptr(u)); got != tc.want {
				t.Fatalf("URL=%q want %q", got, tc.want)
			}
			if got := contextURLValue(uintptr(s)); got != "" {
				t.Fatalf("accepted string attribute as CFURL: %q", got)
			}
		})
	}
	if got := contextURLValue(0); got != "" {
		t.Fatalf("null URL=%q", got)
	}
}
