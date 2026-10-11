package appstate

import (
	"math"
	"testing"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func TestContextScalarNumbers(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name  string
		value int64
		want  string
	}{
		{"zero", 0, "0"},
		{"negative", -7, "-7"},
		{"maximum", math.MaxInt64, "9223372036854775807"},
		{"minimum", math.MinInt64, "-9223372036854775808"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&tt.value))
			if n == 0 {
				t.Fatal("create integer CFNumber")
			}
			defer lib.Release(uintptr(n))
			if got := contextScalarValue(uintptr(n)); got != tt.want {
				t.Fatalf("value=%q want=%q", got, tt.want)
			}
		})
	}
	for _, tt := range []struct {
		name  string
		value float64
		want  string
	}{
		{"float zero", 0, "0"},
		{"fraction", 0.125, "0.125"},
		{"nan", math.NaN(), ""},
		{"positive infinity", math.Inf(1), ""},
		{"negative infinity", math.Inf(-1), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberFloat64Type, unsafe.Pointer(&tt.value))
			if n == 0 {
				t.Fatal("create floating CFNumber")
			}
			defer lib.Release(uintptr(n))
			if got := contextScalarValue(uintptr(n)); got != tt.want {
				t.Fatalf("value=%q want=%q", got, tt.want)
			}
		})
	}
	v := float32(0.1)
	n := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberFloat32Type, unsafe.Pointer(&v))
	defer lib.Release(uintptr(n))
	if got := contextScalarValue(uintptr(n)); got != "0.1" {
		t.Fatalf("float32 value=%q", got)
	}
}

func TestContextScalarTypes(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	s := corefoundation.CFStringCreateWithCString(0, "scalar café", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(s))
	url := corefoundation.CFStringCreateWithCString(0, "https://example.invalid", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(url))
	u := corefoundation.CFURLCreateWithString(0, url, 0)
	if u == 0 {
		t.Fatal("create CFURL")
	}
	defer lib.Release(uintptr(u))
	for _, tt := range []struct {
		name  string
		value uintptr
		want  string
	}{
		{"string", uintptr(s), "scalar café"},
		{"true", uintptr(corefoundation.KCFBooleanTrue), "true"},
		{"false", uintptr(corefoundation.KCFBooleanFalse), "false"},
		{"url", uintptr(u), ""},
		{"null", 0, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := contextScalarValue(tt.value); got != tt.want {
				t.Fatalf("value=%q want=%q", got, tt.want)
			}
		})
	}
}
