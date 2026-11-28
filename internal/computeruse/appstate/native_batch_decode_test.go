package appstate

import (
	cf "github.com/tmc/apple/corefoundation"
	"strings"
	"testing"
)

func TestNativeBatchDecodeStrings(t *testing.T) {
	ctx, a, _ := batchAcquireFixture(t)
	for _, text := range []string{"", "a\x00b", strings.Repeat("x", 20000)} {
		raw, e := a.key(ctx, text)
		if e != nil {
			t.Fatal(e)
		}
		got, e := a.stringValue(ctx, raw)
		a.cf.release(raw)
		if e != nil || !got.present || got.text != text || got.status != scalarObserved {
			t.Fatalf("length%d => length%d %v", len(text), len(got.text), e)
		}
	}
}
func TestNativeBatchDecodePlaceholder(t *testing.T) {
	ctx, a, _ := batchAcquireFixture(t)
	facts, e := a.decode(ctx, []nativeAXBatchEntry{{key: "AXTitle", index: 0, raw: uintptr(cf.KCFNull), admitted: true}})
	if e != nil || facts["AXTitle"].text.present || facts["AXTitle"].text.status != scalarObserved {
		t.Fatalf("%+v %v", facts, e)
	}
}

func TestNativeBatchDecodeFlagsNull(t *testing.T) {
	ctx, a, _ := batchAcquireFixture(t)
	for _, key := range []string{"AXSelected", "AXFocused", "AXEnabled", "AXDisclosing", "AXTraits"} {
		facts, e := a.decode(ctx, []nativeAXBatchEntry{{key: key, raw: uintptr(cf.KCFNull), admitted: true}})
		if e != nil || facts[key].boolean.present || facts[key].unsigned.present || facts[key].status != scalarObserved {
			t.Fatalf("%s %+v %v", key, facts, e)
		}
	}
}

func TestNativeBatchDecodeScalars(t *testing.T) {
	ctx, a, _ := batchAcquireFixture(t)
	for _, tt := range []struct {
		name string
		raw  uintptr
		want string
	}{
		{"bool true", uintptr(cf.KCFBooleanTrue), "on"}, {"bool false", uintptr(cf.KCFBooleanFalse), "off"},
		{"number", nativeFlagsNumber(t, -25212), "-25212"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			facts, e := a.decode(ctx, []nativeAXBatchEntry{{key: "AXValue", raw: tt.raw, admitted: true}})
			if e != nil || facts["AXValue"].scalar.text != tt.want || !facts["AXValue"].scalar.valueType.Present {
				t.Fatalf("%+v %v", facts, e)
			}
		})
	}
}
