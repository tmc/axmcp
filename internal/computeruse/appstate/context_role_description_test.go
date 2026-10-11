package appstate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/ebitengine/purego"
	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func TestRoleDescriptionString(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, text string
		present    bool
		err        error
	}{
		{"empty", "", true, nil},
		{"localized", "按钮 café 😀", true, nil},
		{"embedded NUL", "a\x00b", true, nil},
		{"old helper limit exceeded", strings.Repeat("x", 16385), true, nil},
		{"exact bytes", strings.Repeat("x", roleDescriptionLimit), true, nil},
		{"UTF16 excessive", strings.Repeat("x", roleDescriptionLimit+1), false, ErrCaptureResourceLimit},
		{"exact multibyte bytes", strings.Repeat("界", roleDescriptionLimit/3) + "x", true, nil},
		{"UTF8 excessive", strings.Repeat("界", roleDescriptionLimit/3+1), false, ErrCaptureResourceLimit},
	} {
		t.Run(tt.name, func(t *testing.T) {
			chars := utf16.Encode([]rune(tt.text))
			var ref corefoundation.CFStringRef
			if len(chars) == 0 {
				ref = corefoundation.CFStringCreateWithCString(0, "", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			} else {
				ref = corefoundation.CFStringCreateWithCharacters(0, &chars[0], len(chars))
			}
			defer lib.Release(uintptr(ref))
			text, present, err := roleDescriptionString(t.Context(), uintptr(ref))
			if present != tt.present || !errors.Is(err, tt.err) || tt.present && text != tt.text || !tt.present && text != "" {
				t.Fatalf("text bytes=%d present=%v err=%v", len(text), present, err)
			}
		})
	}
	for _, ref := range []uintptr{0, uintptr(corefoundation.KCFBooleanTrue)} {
		text, present, err := roleDescriptionString(t.Context(), ref)
		if text != "" || present || err != nil {
			t.Fatalf("unavailable ref=%d text=%q present=%v err=%v", ref, text, present, err)
		}
	}
	invalid := []uint16{0xd800}
	ref := corefoundation.CFStringCreateWithCharacters(0, &invalid[0], 1)
	defer lib.Release(uintptr(ref))
	if text, present, err := roleDescriptionString(t.Context(), uintptr(ref)); text != "" || present || err != nil {
		t.Fatalf("invalid UTF16 text=%q present=%v err=%v", text, present, err)
	}
}

func TestContextRoleDescription(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	// Mutable objects avoid immortal/coalesced constant-string retain counts.
	value := corefoundation.CFStringCreateMutable(0, 0)
	defer lib.Release(uintptr(value))
	corefoundation.CFStringAppendCString(value, "label", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	handle, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	defer purego.Dlclose(handle)
	symbol, err := purego.Dlsym(handle, "CFGetRetainCount")
	if err != nil || symbol == 0 {
		t.Fatalf("retain-count symbol=%d err=%v", symbol, err)
	}
	var retainCount func(uintptr) int
	purego.RegisterFunc(&retainCount, symbol)
	baseline := retainCount(uintptr(value))
	original := roleDescriptionCopy
	defer func() { roleDescriptionCopy = original }()
	for _, tt := range []struct {
		name   string
		status int32
		absent bool
		cancel bool
	}{
		{"success", 0, false, false},
		{"missing", -25212, true, false},
		{"unsupported retained value", -25205, false, false},
		{"provider error retained value", -25202, false, false},
		{"success nil", 0, true, false},
		{"cancel copy", 0, false, true},
		{"cancel error", -25202, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			roleDescriptionCopy = func(ref, key uintptr, out *uintptr) int32 {
				calls++
				if ref != 123 || contextStringValue(key) != "AXRoleDescription" {
					t.Fatal("wrong element or attribute")
				}
				if !tt.absent {
					lib.Retain(uintptr(value))
					*out = uintptr(value)
				}
				if tt.cancel {
					cancel()
				}
				return tt.status
			}
			text, present, err := contextRoleDescription(ctx, 123, lib)
			wantPresent := tt.status == 0 && !tt.absent && !tt.cancel
			if calls != 1 || present != wantPresent || wantPresent && text != "label" || !wantPresent && text != "" || tt.cancel && !errors.Is(err, context.Canceled) || !tt.cancel && err != nil {
				t.Fatalf("calls=%d text=%q present=%v err=%v", calls, text, present, err)
			}
			if got := retainCount(uintptr(value)); got != baseline {
				t.Fatalf("retain count=%d want=%d", got, baseline)
			}
		})
	}
	t.Run("cancel before read", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		roleDescriptionCopy = func(uintptr, uintptr, *uintptr) int32 { t.Fatal("read after cancellation"); return 0 }
		if _, present, err := contextRoleDescription(ctx, 123, lib); present || !errors.Is(err, context.Canceled) {
			t.Fatalf("present=%v err=%v", present, err)
		}
	})
}

func TestRoleDescriptionDecodeCancellation(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	value := corefoundation.CFStringCreateWithCString(0, "label", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(value))
	originalType, originalBytes := contextCFTypeID, roleDescriptionBytes
	defer func() { contextCFTypeID, roleDescriptionBytes = originalType, originalBytes }()
	for _, stage := range []string{"type", "bytes"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			contextCFTypeID = func(ref uintptr) uintptr {
				if stage == "type" {
					cancel()
				}
				return originalType(ref)
			}
			roleDescriptionBytes = func(ref corefoundation.CFStringRef, r corefoundation.CFRange, encoding corefoundation.CFStringEncoding, loss byte, external bool, buffer []byte, max corefoundation.CFIndex, used *corefoundation.CFIndex) corefoundation.CFIndex {
				if stage == "type" {
					t.Fatal("converted after cancellation")
				}
				converted := originalBytes(ref, r, encoding, loss, external, buffer, max, used)
				cancel()
				return converted
			}
			text, present, err := roleDescriptionString(ctx, uintptr(value))
			if text != "" || present || !errors.Is(err, context.Canceled) {
				t.Fatalf("text=%q present=%v err=%v", text, present, err)
			}
		})
	}
}

func TestRoleDescriptionMalformedCounts(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	value := corefoundation.CFStringCreateWithCString(0, "label", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(value))
	original := roleDescriptionBytes
	defer func() { roleDescriptionBytes = original }()
	for _, tt := range []struct {
		name             string
		measured, copied int
		cancel           bool
	}{
		{"zero measured", 0, 0, false}, {"negative measured", -1, 0, false}, {"short copy", 5, 4, false}, {"excessive copy", 5, 6, false}, {"invalid UTF8", 5, 5, false}, {"cancel malformed", 0, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			roleDescriptionBytes = func(_ corefoundation.CFStringRef, r corefoundation.CFRange, _ corefoundation.CFStringEncoding, _ byte, _ bool, buffer []byte, _ corefoundation.CFIndex, used *corefoundation.CFIndex) corefoundation.CFIndex {
				calls++
				if buffer == nil {
					*used = tt.measured
				} else {
					copy(buffer, "label")
					*used = tt.copied
					if tt.name == "invalid UTF8" {
						buffer[0] = 0xff
					}
				}
				if tt.cancel {
					cancel()
				}
				return r.Length
			}
			text, present, err := roleDescriptionString(ctx, uintptr(value))
			if text != "" || present || tt.cancel && !errors.Is(err, context.Canceled) || !tt.cancel && err != nil {
				t.Fatalf("text=%q present=%v err=%v", text, present, err)
			}
			if tt.measured <= 0 && calls != 1 {
				t.Fatalf("calls=%d want1", calls)
			}
		})
	}
}
