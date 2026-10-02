package appstate

import (
	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
	"strings"
	"testing"
)

func TestContextStringValue(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, value, want string }{
		{"unicode", "placeholder café ☃", "placeholder café ☃"},
		{"limit", strings.Repeat("x", 16384), strings.Repeat("x", 16384)},
		{"oversized", strings.Repeat("x", 16385), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := corefoundation.CFStringCreateWithCString(0, tc.value, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(s))
			if got := contextStringValue(uintptr(s)); got != tc.want {
				t.Fatalf("string length=%d want=%d", len(got), len(tc.want))
			}
		})
	}
	s := corefoundation.CFStringCreateWithCString(0, "https://example.invalid", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(s))
	u := corefoundation.CFURLCreateWithString(0, s, 0)
	defer lib.Release(uintptr(u))
	if got := contextStringValue(uintptr(u)); got != "" {
		t.Fatalf("accepted URL as string: %q", got)
	}
	if got := contextStringValue(0); got != "" {
		t.Fatalf("null string=%q", got)
	}
}
