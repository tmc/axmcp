package appstate

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"unicode/utf16"

	cf "github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func optionalStringValue(t *testing.T, text string) uintptr {
	t.Helper()
	value := cf.CFStringCreateMutable(0, 0)
	if value == 0 {
		t.Fatal("create mutable string")
	}
	chars := utf16.Encode([]rune(text))
	if len(chars) != 0 {
		cf.CFStringAppendCharacters(value, &chars[0], len(chars))
		runtime.KeepAlive(chars)
	}
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lib.Release(uintptr(value)) })
	return uintptr(value)
}

func optionalLegacyString(t *testing.T, value uintptr) string {
	t.Helper()
	length := cf.CFStringGetLength(cf.CFStringRef(value))
	buffer := make([]byte, length*4+1)
	if !cf.CFStringGetCString(cf.CFStringRef(value), &buffer[0], len(buffer), cf.CFStringEncoding(cf.KCFStringEncodingUTF8)) {
		return ""
	}
	return string(buffer[:strings.IndexByte(string(buffer), 0)])
}

func TestContextOptionalStringValues(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	original := contextStringCopy
	t.Cleanup(func() { contextStringCopy = original })
	count := titleRetainCount(t)
	for _, text := range []string{"", " ", "ascii", "漢字😀", "prefix\x00tail", strings.Repeat("long", 5000)} {
		t.Run(textName(text), func(t *testing.T) {
			value := optionalStringValue(t, text)
			baseline := count(value)
			for _, name := range []string{"AXTitle", "AXDescription"} {
				calls := 0
				contextStringCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
					calls++
					if ref != 321 || contextStringValue(key) != name {
						t.Fatal("wrong query")
					}
					lib.Retain(value)
					*out = value
					return 0
				}
				got, err := readContextOptionalString(t.Context(), 321, name, lib)
				want := contextStringRead{text: optionalLegacyString(t, value), observation: contextOptionalPayload{text: text, present: true, status: scalarObserved}}
				if err != nil || got != want || calls != 1 || count(value) != baseline {
					t.Fatalf("got=%+v want=%+v err=%v calls=%d retain=%d/%d", got, want, err, calls, count(value), baseline)
				}
			}
		})
	}
}
func textName(text string) string {
	switch {
	case text == "":
		return "empty"
	case text == " ":
		return "space"
	case len(text) > 100:
		return "long"
	case strings.ContainsRune(text, 0):
		return "nul"
	default:
		return text
	}
}

func TestContextOptionalStringStatuses(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	oldCopy, oldKey, oldType := contextStringCopy, contextOptionalStringKey, contextCFTypeID
	t.Cleanup(func() { contextStringCopy, contextOptionalStringKey, contextCFTypeID = oldCopy, oldKey, oldType })
	for _, tt := range []struct {
		name                                                 string
		status                                               axuiautomation.AXError
		nilValue, wrongType, cancel, keyMissing, typeMissing bool
		want                                                 scalarObservationStatus
	}{
		{name: "nil", nilValue: true, want: scalarObserved},
		{name: "no value nil", status: contextAXNoValue, nilValue: true, want: scalarObserved},
		{name: "unsupported nil", status: contextAXAttributeUnsupported, nilValue: true, want: scalarObserved},
		{name: "no value", status: contextAXNoValue, want: scalarObserved},
		{name: "unsupported", status: contextAXAttributeUnsupported, want: scalarObserved},
		{name: "error owned", status: -25204, want: scalarUnavailable},
		{name: "wrong type", wrongType: true, want: scalarInvalid},
		{name: "cancel owned", cancel: true},
		{name: "key missing", keyMissing: true, want: scalarUnavailable},
		{name: "type missing", typeMissing: true, want: scalarUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			contextOptionalStringKey = oldKey
			contextCFTypeID = oldType
			if tt.keyMissing {
				contextOptionalStringKey = func(string) uintptr { return 0 }
			}
			if tt.typeMissing {
				contextCFTypeID = nil
			}
			value := optionalStringValue(t, "discard")
			count := titleRetainCount(t)
			baseline := count(value)
			calls := 0
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			contextStringCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
				calls++
				if !tt.nilValue {
					*out = value
					if tt.wrongType {
						*out = uintptr(cf.KCFBooleanTrue)
					}
					lib.Retain(*out)
				}
				if tt.cancel {
					cancel()
				}
				return tt.status
			}
			got, err := readContextOptionalString(ctx, 321, "AXTitle", lib)
			if tt.cancel {
				if !errors.Is(err, context.Canceled) || got != (contextStringRead{}) {
					t.Fatalf("cancel got=%+v err=%v", got, err)
				}
			} else if err != nil || got != (contextStringRead{observation: contextOptionalPayload{status: tt.want}}) {
				t.Fatalf("got=%+v err=%v", got, err)
			}
			wantCalls := 1
			if tt.keyMissing {
				wantCalls = 0
			}
			if calls != wantCalls || count(value) != baseline {
				t.Fatalf("copies=%d retain=%d/%d", calls, count(value), baseline)
			}
		})
	}
}

func TestContextOptionalStringDecodeFailures(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	originalCopy, originalBytes := contextStringCopy, roleDescriptionBytes
	t.Cleanup(func() { contextStringCopy = originalCopy; roleDescriptionBytes = originalBytes })
	value := optionalStringValue(t, "ok")
	contextStringCopy = func(_, _ uintptr, out *uintptr) axuiautomation.AXError { lib.Retain(value); *out = value; return 0 }
	for _, phase := range []string{"query partial", "decode partial", "decode invalid utf8", "query cancel", "decode cancel"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			roleDescriptionBytes = func(s cf.CFStringRef, r cf.CFRange, e cf.CFStringEncoding, loss byte, external bool, buffer []byte, max int, used *int) int {
				calls++
				converted := originalBytes(s, r, e, loss, external, buffer, max, used)
				if phase == "query partial" && calls == 1 || phase == "decode partial" && calls == 2 {
					return converted - 1
				}
				if phase == "decode invalid utf8" && calls == 2 {
					buffer[0] = 0xff
				}
				if phase == "query cancel" && calls == 1 || phase == "decode cancel" && calls == 2 {
					cancel()
				}
				return converted
			}
			got, err := readContextOptionalString(ctx, 321, "AXDescription", lib)
			if strings.HasSuffix(phase, "cancel") {
				if !errors.Is(err, context.Canceled) || got != (contextStringRead{}) {
					t.Fatalf("cancel got=%+v err=%v", got, err)
				}
			} else if err != nil || got != (contextStringRead{observation: contextOptionalPayload{status: scalarInvalid}}) {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
}

func TestContextOptionalStringBoundsAndCancellation(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	originalCopy, originalType := contextStringCopy, contextCFTypeID
	t.Cleanup(func() { contextStringCopy = originalCopy; contextCFTypeID = originalType })
	large := optionalStringValue(t, strings.Repeat("x", roleDescriptionLimit+1))
	count := titleRetainCount(t)
	baseline := count(large)
	contextStringCopy = func(_, _ uintptr, out *uintptr) axuiautomation.AXError { lib.Retain(large); *out = large; return 0 }
	got, err := readContextOptionalString(t.Context(), 321, "AXTitle", lib)
	if !errors.Is(err, ErrCaptureResourceLimit) || got != (contextStringRead{}) || count(large) != baseline {
		t.Fatalf("bound got=%+v err=%v", got, err)
	}
	for _, phase := range []string{"before", "type"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			copies, types := 0, 0
			value := optionalStringValue(t, "value")
			base := count(value)
			contextStringCopy = func(_, _ uintptr, out *uintptr) axuiautomation.AXError {
				copies++
				lib.Retain(value)
				*out = value
				return 0
			}
			contextCFTypeID = func(ref uintptr) uintptr { types++; cancel(); return originalType(ref) }
			if phase == "before" {
				cancel()
			}
			got, err := readContextOptionalString(ctx, 321, "AXTitle", lib)
			if !errors.Is(err, context.Canceled) || got != (contextStringRead{}) || count(value) != base {
				t.Fatal("late output or leaked value")
			}
			if phase == "before" && copies != 0 || phase == "type" && (copies != 1 || types != 1) {
				t.Fatalf("copies=%d types=%d", copies, types)
			}
		})
	}
	contextStringCopy = func(uintptr, uintptr, *uintptr) axuiautomation.AXError { t.Fatal("expanded attribute scope"); return 0 }
	contextCFTypeID = originalType
	if got, err := readContextOptionalString(t.Context(), 321, "AXValue", lib); !errors.Is(err, ErrContextTreeUnavailable) || got != (contextStringRead{}) {
		t.Fatal("accepted AXValue")
	}
}

func TestContextElementStringErrorOutputRelease(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	app := axuiautomation.NewApplicationFromPID(123)
	if app == nil {
		t.Fatal("create AX receiver")
	}
	defer app.Close()
	value := optionalStringValue(t, "discard")
	count := titleRetainCount(t)
	baseline := count(value)
	original := contextStringCopy
	t.Cleanup(func() { contextStringCopy = original })
	contextStringCopy = func(_, _ uintptr, out *uintptr) axuiautomation.AXError {
		lib.Retain(value)
		*out = value
		return -25204
	}
	if got := contextElementString(app.Root(), "AXHelp"); got != "" || count(value) != baseline {
		t.Fatalf("text=%q retain=%d/%d", got, count(value), baseline)
	}
}
