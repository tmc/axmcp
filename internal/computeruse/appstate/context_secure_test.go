package appstate

import (
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func TestContextSecureMask(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, value, want string }{
		{"empty", "", ""},
		{"short", "\uf79a", "\uf79a"},
		{"emoji length", strings.Repeat("\uf79a", 160), strings.Repeat("\uf79a", 160)},
		{"limit", strings.Repeat("\uf79a", 16384), strings.Repeat("\uf79a", 16384)},
		{"oversize", strings.Repeat("\uf79a", 16385), ""},
		{"plaintext", "password-never-copy", ""},
		{"mixed", "\uf79a" + "password-never-copy", ""},
		{"NUL tail", "\uf79a\x00password-never-copy", ""},
		{"bullet", "●", ""},
		{"surrogate", "😀", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var value corefoundation.CFStringRef
			if tt.value == "" {
				value = corefoundation.CFStringCreateWithCString(0, "", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			} else {
				chars := utf16.Encode([]rune(tt.value))
				value = corefoundation.CFStringCreateWithCharacters(0, &chars[0], len(chars))
			}
			defer lib.Release(uintptr(value))
			if got := contextSecureMask(uintptr(value)); got != tt.want {
				t.Fatalf("mask length=%d want=%d", len(got), len(tt.want))
			}
		})
	}
	for _, value := range []uintptr{0, uintptr(corefoundation.KCFBooleanTrue)} {
		if got := contextSecureMask(value); got != "" {
			t.Fatal("accepted non-string secure mask")
		}
	}
}

func TestContextSecureTextField(t *testing.T) {
	for _, tt := range []struct {
		role, subrole string
		want          bool
	}{
		{"AXSecureTextField", "", true},
		{"AXTextField", "AXSecureTextField", true},
		{"AXTextField", "", false},
		{"AXTextArea", "AXSecureTextField", false},
		{"AXGroup", "AXSecureTextField", false},
	} {
		if got := contextSecureTextField(tt.role, tt.subrole); got != tt.want {
			t.Errorf("secure field %s/%s=%t want=%t", tt.role, tt.subrole, got, tt.want)
		}
	}
}
