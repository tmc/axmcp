package appstate

import (
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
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

func TestContextStringCharacters(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, value, want string }{
		{"embedded NUL", "a\x00b", "a\x00b"},
		{"leading NUL", "\x00after", "\x00after"},
		{"unicode boundary", strings.Repeat("😀", 8192), strings.Repeat("😀", 8192)},
		{"unicode oversized", strings.Repeat("😀", 8193), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chars := utf16.Encode([]rune(tc.value))
			value := corefoundation.CFStringCreateWithCharacters(0, &chars[0], len(chars))
			defer lib.Release(uintptr(value))
			if got := contextStringValue(uintptr(value)); got != tc.want {
				t.Fatalf("value length=%d want=%d value prefix=%q", len(got), len(tc.want), got[:min(len(got), 20)])
			}
		})
	}
}
