package appstate

import (
	"context"
	"math"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/foundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

// The constructions and Bool expectations are retained from the independent
// Swift6.3.3 AnyObject as? Bool oracle, 93 cases/18 admissions, macOS26.6.2 arm64.
func TestScalarObservationSwiftBoolOracle(t *testing.T) {
	date := dateTestFunctions(t)
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	oldValue, oldComponents := contextValueCopy, contextDateCopy
	t.Cleanup(func() { contextValueCopy = oldValue; contextDateCopy = oldComponents })
	contextDateCopy = func(uintptr, uintptr, *uintptr) axuiautomation.AXError { return contextAXNoValue }
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := date.poolPush()
	defer date.poolPop(pool)
	rows := []struct {
		name, input    string
		present, value bool
	}{
		{"ns-signed--9223372036854775808", "Int64:-9223372036854775808", false, false},
		{"cf-signed--9223372036854775808", "CFNumber SInt64:-9223372036854775808", false, false},
		{"ns-signed--9223372036854775807", "Int64:-9223372036854775807", false, false},
		{"cf-signed--9223372036854775807", "CFNumber SInt64:-9223372036854775807", false, false},
		{"ns-signed--2", "Int64:-2", false, false},
		{"cf-signed--2", "CFNumber SInt64:-2", false, false},
		{"ns-signed--1", "Int64:-1", false, false},
		{"cf-signed--1", "CFNumber SInt64:-1", false, false},
		{"ns-signed-0", "Int64:0", true, false},
		{"cf-signed-0", "CFNumber SInt64:0", true, false},
		{"ns-signed-1", "Int64:1", true, true},
		{"cf-signed-1", "CFNumber SInt64:1", true, true},
		{"ns-signed-2", "Int64:2", false, false},
		{"cf-signed-2", "CFNumber SInt64:2", false, false},
		{"ns-signed-9223372036854775806", "Int64:9223372036854775806", false, false},
		{"cf-signed-9223372036854775806", "CFNumber SInt64:9223372036854775806", false, false},
		{"ns-signed-9223372036854775807", "Int64:9223372036854775807", false, false},
		{"cf-signed-9223372036854775807", "CFNumber SInt64:9223372036854775807", false, false},
		{"unsigned-0", "UInt64:0", true, false},
		{"unsigned-1", "UInt64:1", true, true},
		{"unsigned-2", "UInt64:2", false, false},
		{"unsigned-9223372036854775807", "UInt64:9223372036854775807", false, false},
		{"unsigned-9223372036854775808", "UInt64:9223372036854775808", false, false},
		{"unsigned-18446744073709551614", "UInt64:18446744073709551614", false, false},
		{"unsigned-18446744073709551615", "UInt64:18446744073709551615", false, false},
		{"ns-double-fff0000000000000", "Float64 bits:fff0000000000000", false, false},
		{"cf-double-fff0000000000000", "CFNumber Float64 bits:fff0000000000000", false, false},
		{"ns-double-7ff8000000000000", "Float64 bits:7ff8000000000000", false, false},
		{"cf-double-7ff8000000000000", "CFNumber Float64 bits:7ff8000000000000", false, false},
		{"ns-double-ffefffffffffffff", "Float64 bits:ffefffffffffffff", false, false},
		{"cf-double-ffefffffffffffff", "CFNumber Float64 bits:ffefffffffffffff", false, false},
		{"ns-double-bff0000000000000", "Float64 bits:bff0000000000000", false, false},
		{"cf-double-bff0000000000000", "CFNumber Float64 bits:bff0000000000000", false, false},
		{"ns-double-8000000000000001", "Float64 bits:8000000000000001", false, false},
		{"cf-double-8000000000000001", "CFNumber Float64 bits:8000000000000001", false, false},
		{"ns-double-8000000000000000", "Float64 bits:8000000000000000", true, false},
		{"cf-double-8000000000000000", "CFNumber Float64 bits:8000000000000000", true, false},
		{"ns-double-0", "Float64 bits:0", true, false},
		{"cf-double-0", "CFNumber Float64 bits:0", true, false},
		{"ns-double-1", "Float64 bits:1", false, false},
		{"cf-double-1", "CFNumber Float64 bits:1", false, false},
		{"ns-double-3fe0000000000000", "Float64 bits:3fe0000000000000", false, false},
		{"cf-double-3fe0000000000000", "CFNumber Float64 bits:3fe0000000000000", false, false},
		{"ns-double-3fefffffffffffff", "Float64 bits:3fefffffffffffff", false, false},
		{"cf-double-3fefffffffffffff", "CFNumber Float64 bits:3fefffffffffffff", false, false},
		{"ns-double-3ff0000000000000", "Float64 bits:3ff0000000000000", true, true},
		{"cf-double-3ff0000000000000", "CFNumber Float64 bits:3ff0000000000000", true, true},
		{"ns-double-3ff0000000000001", "Float64 bits:3ff0000000000001", false, false},
		{"cf-double-3ff0000000000001", "CFNumber Float64 bits:3ff0000000000001", false, false},
		{"ns-double-3ff8000000000000", "Float64 bits:3ff8000000000000", false, false},
		{"cf-double-3ff8000000000000", "CFNumber Float64 bits:3ff8000000000000", false, false},
		{"ns-double-4000000000000000", "Float64 bits:4000000000000000", false, false},
		{"cf-double-4000000000000000", "CFNumber Float64 bits:4000000000000000", false, false},
		{"ns-double-43dfffffffffffff", "Float64 bits:43dfffffffffffff", false, false},
		{"cf-double-43dfffffffffffff", "CFNumber Float64 bits:43dfffffffffffff", false, false},
		{"ns-double-43e0000000000000", "Float64 bits:43e0000000000000", false, false},
		{"cf-double-43e0000000000000", "CFNumber Float64 bits:43e0000000000000", false, false},
		{"ns-double-43efffffffffffff", "Float64 bits:43efffffffffffff", false, false},
		{"cf-double-43efffffffffffff", "CFNumber Float64 bits:43efffffffffffff", false, false},
		{"ns-double-43f0000000000000", "Float64 bits:43f0000000000000", false, false},
		{"cf-double-43f0000000000000", "CFNumber Float64 bits:43f0000000000000", false, false},
		{"ns-double-43f0000000000001", "Float64 bits:43f0000000000001", false, false},
		{"cf-double-43f0000000000001", "CFNumber Float64 bits:43f0000000000001", false, false},
		{"ns-double-7ff0000000000000", "Float64 bits:7ff0000000000000", false, false},
		{"cf-double-7ff0000000000000", "CFNumber Float64 bits:7ff0000000000000", false, false},
		{"float-ff800000", "Float32 bits:ff800000", false, false},
		{"float-7fc00000", "Float32 bits:7fc00000", false, false},
		{"float-bf800000", "Float32 bits:bf800000", false, false},
		{"float-80000001", "Float32 bits:80000001", false, false},
		{"float-0", "Float32 bits:0", true, false},
		{"float-1", "Float32 bits:1", false, false},
		{"float-3f000000", "Float32 bits:3f000000", false, false},
		{"float-3f7fffff", "Float32 bits:3f7fffff", false, false},
		{"float-3f800000", "Float32 bits:3f800000", true, true},
		{"float-3f800001", "Float32 bits:3f800001", false, false},
		{"float-40000000", "Float32 bits:40000000", false, false},
		{"float-5f800000", "Float32 bits:5f800000", false, false},
		{"float-7f800000", "Float32 bits:7f800000", false, false},
		{"ns-bool-false", "NSNumber Bool:false", true, false},
		{"cf-bool-false", "CFBoolean:false", true, false},
		{"ns-bool-true", "NSNumber Bool:true", true, true},
		{"cf-bool-true", "CFBoolean:true", true, true},
		{"string-", "NSString:", false, false},
		{"string-0", "NSString:0", false, false},
		{"string-1", "NSString:1", false, false},
		{"string-true", "NSString:true", false, false},
		{"string-false", "NSString:false", false, false},
		{"string-on", "NSString:on", false, false},
		{"string-off", "NSString:off", false, false},
		{"string-18446744073709551615", "NSString:18446744073709551615", false, false},
		{"date", "NSDate:0", false, false},
		{"url", "NSURL:https://example.invalid", false, false},
		{"data", "NSData:0001", false, false},
	}
	for _, tt := range rows {
		t.Run(tt.name, func(t *testing.T) {
			var ref uintptr
			switch {
			case strings.HasPrefix(tt.input, "Int64:"):
				v, e := strconv.ParseInt(strings.TrimPrefix(tt.input, "Int64:"), 10, 64)
				if e != nil {
					t.Fatal(e)
				}
				ref = uintptr(foundation.NewNumberWithLongLong(v).ID)
			case strings.HasPrefix(tt.input, "UInt64:"):
				v, e := strconv.ParseUint(strings.TrimPrefix(tt.input, "UInt64:"), 10, 64)
				if e != nil {
					t.Fatal(e)
				}
				ref = uintptr(foundation.NewNumberWithUnsignedLongLong(v).ID)
			case strings.HasPrefix(tt.input, "CFNumber SInt64:"):
				v, e := strconv.ParseInt(strings.TrimPrefix(tt.input, "CFNumber SInt64:"), 10, 64)
				if e != nil {
					t.Fatal(e)
				}
				ref = uintptr(corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&v)))
			case strings.HasPrefix(tt.input, "CFNumber Float64 bits:"):
				bits, e := strconv.ParseUint(strings.TrimPrefix(tt.input, "CFNumber Float64 bits:"), 16, 64)
				if e != nil {
					t.Fatal(e)
				}
				v := math.Float64frombits(bits)
				ref = uintptr(corefoundation.CFNumberCreate(0, corefoundation.KCFNumberFloat64Type, unsafe.Pointer(&v)))
			case strings.HasPrefix(tt.input, "Float64 bits:"):
				bits, e := strconv.ParseUint(strings.TrimPrefix(tt.input, "Float64 bits:"), 16, 64)
				if e != nil {
					t.Fatal(e)
				}
				ref = uintptr(foundation.NewNumberWithDouble(math.Float64frombits(bits)).ID)
			case strings.HasPrefix(tt.input, "Float32 bits:"):
				bits, e := strconv.ParseUint(strings.TrimPrefix(tt.input, "Float32 bits:"), 16, 32)
				if e != nil {
					t.Fatal(e)
				}
				ref = uintptr(foundation.NewNumberWithFloat(math.Float32frombits(uint32(bits))).ID)
			case strings.HasPrefix(tt.input, "NSString:"):
				v := strings.TrimPrefix(tt.input, "NSString:")
				b := []byte(v)
				ref = date.stringCreate(0, unsafe.SliceData(b), len(b), uint32(corefoundation.KCFStringEncodingUTF8), false)
			case strings.HasPrefix(tt.input, "NSNumber Bool"):
				ref = uintptr(foundation.NewNumberWithBool(strings.HasSuffix(tt.input, "true")).ID)
			case strings.HasPrefix(tt.input, "CFBoolean"):
				ref = uintptr(corefoundation.KCFBooleanFalse)
				if strings.HasSuffix(tt.input, "true") {
					ref = uintptr(corefoundation.KCFBooleanTrue)
				}
				lib.Retain(ref)
			case tt.input == "NSDate:0":
				ref = uintptr(corefoundation.CFDateCreate(0, 0))
			case strings.HasPrefix(tt.input, "NSURL:"):
				urlText := corefoundation.CFStringCreateWithCString(0, strings.TrimPrefix(tt.input, "NSURL:"), corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
				defer lib.Release(uintptr(urlText))
				ref = uintptr(corefoundation.CFURLCreateWithString(0, urlText, 0))
			case tt.input == "NSData:0001":
				ref = uintptr(corefoundation.CFDataCreate(0, []byte{0, 1}, 2))
			default:
				t.Fatalf("unrecognized construction %q", tt.input)
			}
			if ref == 0 {
				t.Fatal("create oracle object")
			}
			defer lib.Release(ref)

			legacyText, legacyFloat := contextScalarValue(ref)
			if tt.input == "NSDate:0" {
				legacyText, err = date.format(context.Background(), ref, 2)
				if err != nil {
					t.Fatal(err)
				}
			}
			copies := 0
			contextValueCopy = func(element, key uintptr, out *uintptr) axuiautomation.AXError {
				copies++
				if element != 321 || contextStringValue(key) != "AXValue" {
					t.Fatal("wrong scalar copy")
				}
				lib.Retain(ref)
				*out = ref
				return 0
			}
			got, err := captureContextValue(context.Background(), 321, "AXSlider", "", lib)
			want := contextOptionalBool{value: tt.value, present: tt.present, status: scalarObserved}
			if err != nil || copies != 1 || got.observation.boolean != want || got.text != legacyText || got.floating != legacyFloat {
				t.Fatalf("got=%+v copies=%d err=%v wantBool=%+v legacy=%q/%t", got, copies, err, want, legacyText, legacyFloat)
			}
		})
	}
}
