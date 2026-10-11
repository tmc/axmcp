package appstate

import (
	"context"
	"testing"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func TestCaptureContextBooleanPayload(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	old := contextValueCopy
	t.Cleanup(func() { contextValueCopy = old })
	roles := []struct{ role, subrole string }{{"AXRadioButton", ""}, {"AXSwitch", ""}, {"AXSlider", ""}, {"AXCheckBox", ""}, {"AXCheckBox", "AXSwitch"}, {"AXCheckBox", "AXToggle"}}
	for _, r := range roles {
		for _, b := range []struct {
			ref  uintptr
			text string
		}{{uintptr(corefoundation.KCFBooleanTrue), "on"}, {uintptr(corefoundation.KCFBooleanFalse), "off"}} {
			t.Run(r.role+"/"+r.subrole+"/"+b.text, func(t *testing.T) {
				calls := 0
				contextValueCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
					calls++
					if ref != 321 || contextStringValue(key) != "AXValue" {
						t.Fatal("wrong AX copy identity")
					}
					lib.Retain(b.ref)
					*out = b.ref
					return 0
				}
				got, err := captureContextValue(context.Background(), 321, r.role, r.subrole, lib)
				if err != nil || calls != 1 || got.text != b.text || got.floating || got.valueType != (computeruse.ValueType{Name: "boolean", Known: true, Present: true}) {
					t.Fatalf("got %+v err=%v calls=%d", got, err, calls)
				}
			})
		}
	}
}

func TestCaptureContextBooleanNegativeControls(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	old := contextValueCopy
	t.Cleanup(func() { contextValueCopy = old })
	capture := func(ref uintptr, role, subrole, text, kind string) {
		t.Helper()
		calls := 0
		contextValueCopy = func(element, key uintptr, out *uintptr) axuiautomation.AXError {
			calls++
			if element != 321 || contextStringValue(key) != "AXValue" {
				t.Fatal("wrong copy identity")
			}
			lib.Retain(ref)
			*out = ref
			return 0
		}
		got, err := captureContextValue(context.Background(), 321, role, subrole, lib)
		if err != nil || calls != 1 || got.text != text || got.floating || got.valueType != (computeruse.ValueType{Name: kind, Known: true, Present: true}) {
			t.Fatalf("%s/%s got %+v err=%v calls=%d want=%q %s", role, subrole, got, err, calls, text, kind)
		}
	}
	for _, v := range []struct {
		number int64
		text   string
	}{{-1, "-1"}, {0, "0"}, {1, "1"}} {
		n := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&v.number))
		if n == 0 {
			t.Fatal("create number")
		}
		defer lib.Release(uintptr(n))
		for _, r := range []struct{ role, subrole, kind string }{{"AXSlider", "", "integer"}, {"AXCheckBox", "", "integer"}, {"AXCheckBox", "AXSwitch", "boolean"}, {"AXCheckBox", "AXToggle", "boolean"}} {
			capture(uintptr(n), r.role, r.subrole, v.text, r.kind)
		}
	}
	for _, text := range []string{"true", "false", "on", "off", "0", "1"} {
		s := corefoundation.CFStringCreateWithCString(0, text, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
		if s == 0 {
			t.Fatal("create string")
		}
		defer lib.Release(uintptr(s))
		capture(uintptr(s), "AXTextField", "", text, "string")
	}
	capture(uintptr(corefoundation.KCFBooleanTrue), "AXTextArea", "", "", "boolean")
	capture(uintptr(corefoundation.KCFBooleanFalse), "AXTextArea", "", "", "boolean")
	for _, r := range []struct{ role, subrole string }{{"AXSecureTextField", ""}, {"AXTextField", "AXSecureTextField"}, {"AXButton", ""}, {"AXLink", ""}} {
		calls := 0
		contextValue(r.role, r.subrole, func() string { calls++; return "on" })
		if calls != 0 {
			t.Fatalf("%s/%s gained value read", r.role, r.subrole)
		}
	}
}
