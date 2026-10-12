package appstate

import (
	"context"
	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/foundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
	"math"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"
)

// Retained Swift6.3.3 AnyObject as? UInt64 oracle: 93 original objects,
// 38 admissions, macOS26.6.2 arm64. Expectations are oracle results.
func TestContextUnsignedSwiftOracle(t *testing.T) {
	f, err := loadContextUnsignedFunctions()
	if err != nil {
		t.Fatal(err)
	}
	date := dateTestFunctions(t)
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := date.poolPush()
	defer date.poolPop(pool)
	rows := []struct {
		name, input string
		present     bool
		value       uint64
	}{
		{"ns-signed--9223372036854775808", "Int64:-9223372036854775808", false, 0},
		{"cf-signed--9223372036854775808", "CFNumber SInt64:-9223372036854775808", false, 0},
		{"ns-signed--9223372036854775807", "Int64:-9223372036854775807", false, 0},
		{"cf-signed--9223372036854775807", "CFNumber SInt64:-9223372036854775807", false, 0},
		{"ns-signed--2", "Int64:-2", false, 0},
		{"cf-signed--2", "CFNumber SInt64:-2", false, 0},
		{"ns-signed--1", "Int64:-1", false, 0},
		{"cf-signed--1", "CFNumber SInt64:-1", false, 0},
		{"ns-signed-0", "Int64:0", true, 0},
		{"cf-signed-0", "CFNumber SInt64:0", true, 0},
		{"ns-signed-1", "Int64:1", true, 1},
		{"cf-signed-1", "CFNumber SInt64:1", true, 1},
		{"ns-signed-2", "Int64:2", true, 2},
		{"cf-signed-2", "CFNumber SInt64:2", true, 2},
		{"ns-signed-9223372036854775806", "Int64:9223372036854775806", true, 9223372036854775806},
		{"cf-signed-9223372036854775806", "CFNumber SInt64:9223372036854775806", true, 9223372036854775806},
		{"ns-signed-9223372036854775807", "Int64:9223372036854775807", true, 9223372036854775807},
		{"cf-signed-9223372036854775807", "CFNumber SInt64:9223372036854775807", true, 9223372036854775807},
		{"unsigned-0", "UInt64:0", true, 0},
		{"unsigned-1", "UInt64:1", true, 1},
		{"unsigned-2", "UInt64:2", true, 2},
		{"unsigned-9223372036854775807", "UInt64:9223372036854775807", true, 9223372036854775807},
		{"unsigned-9223372036854775808", "UInt64:9223372036854775808", true, 9223372036854775808},
		{"unsigned-18446744073709551614", "UInt64:18446744073709551614", true, 18446744073709551614},
		{"unsigned-18446744073709551615", "UInt64:18446744073709551615", true, 18446744073709551615},
		{"ns-double-fff0000000000000", "Float64 bits:fff0000000000000", false, 0},
		{"cf-double-fff0000000000000", "CFNumber Float64 bits:fff0000000000000", false, 0},
		{"ns-double-7ff8000000000000", "Float64 bits:7ff8000000000000", false, 0},
		{"cf-double-7ff8000000000000", "CFNumber Float64 bits:7ff8000000000000", false, 0},
		{"ns-double-ffefffffffffffff", "Float64 bits:ffefffffffffffff", false, 0},
		{"cf-double-ffefffffffffffff", "CFNumber Float64 bits:ffefffffffffffff", false, 0},
		{"ns-double-bff0000000000000", "Float64 bits:bff0000000000000", false, 0},
		{"cf-double-bff0000000000000", "CFNumber Float64 bits:bff0000000000000", false, 0},
		{"ns-double-8000000000000001", "Float64 bits:8000000000000001", false, 0},
		{"cf-double-8000000000000001", "CFNumber Float64 bits:8000000000000001", false, 0},
		{"ns-double-8000000000000000", "Float64 bits:8000000000000000", true, 0},
		{"cf-double-8000000000000000", "CFNumber Float64 bits:8000000000000000", true, 0},
		{"ns-double-0", "Float64 bits:0", true, 0},
		{"cf-double-0", "CFNumber Float64 bits:0", true, 0},
		{"ns-double-1", "Float64 bits:1", false, 0},
		{"cf-double-1", "CFNumber Float64 bits:1", false, 0},
		{"ns-double-3fe0000000000000", "Float64 bits:3fe0000000000000", false, 0},
		{"cf-double-3fe0000000000000", "CFNumber Float64 bits:3fe0000000000000", false, 0},
		{"ns-double-3fefffffffffffff", "Float64 bits:3fefffffffffffff", false, 0},
		{"cf-double-3fefffffffffffff", "CFNumber Float64 bits:3fefffffffffffff", false, 0},
		{"ns-double-3ff0000000000000", "Float64 bits:3ff0000000000000", true, 1},
		{"cf-double-3ff0000000000000", "CFNumber Float64 bits:3ff0000000000000", true, 1},
		{"ns-double-3ff0000000000001", "Float64 bits:3ff0000000000001", false, 0},
		{"cf-double-3ff0000000000001", "CFNumber Float64 bits:3ff0000000000001", false, 0},
		{"ns-double-3ff8000000000000", "Float64 bits:3ff8000000000000", false, 0},
		{"cf-double-3ff8000000000000", "CFNumber Float64 bits:3ff8000000000000", false, 0},
		{"ns-double-4000000000000000", "Float64 bits:4000000000000000", true, 2},
		{"cf-double-4000000000000000", "CFNumber Float64 bits:4000000000000000", true, 2},
		{"ns-double-43dfffffffffffff", "Float64 bits:43dfffffffffffff", true, 9223372036854774784},
		{"cf-double-43dfffffffffffff", "CFNumber Float64 bits:43dfffffffffffff", true, 9223372036854774784},
		{"ns-double-43e0000000000000", "Float64 bits:43e0000000000000", true, 9223372036854775808},
		{"cf-double-43e0000000000000", "CFNumber Float64 bits:43e0000000000000", true, 9223372036854775808},
		{"ns-double-43efffffffffffff", "Float64 bits:43efffffffffffff", true, 18446744073709549568},
		{"cf-double-43efffffffffffff", "CFNumber Float64 bits:43efffffffffffff", true, 18446744073709549568},
		{"ns-double-43f0000000000000", "Float64 bits:43f0000000000000", false, 0},
		{"cf-double-43f0000000000000", "CFNumber Float64 bits:43f0000000000000", false, 0},
		{"ns-double-43f0000000000001", "Float64 bits:43f0000000000001", false, 0},
		{"cf-double-43f0000000000001", "CFNumber Float64 bits:43f0000000000001", false, 0},
		{"ns-double-7ff0000000000000", "Float64 bits:7ff0000000000000", false, 0},
		{"cf-double-7ff0000000000000", "CFNumber Float64 bits:7ff0000000000000", false, 0},
		{"float-ff800000", "Float32 bits:ff800000", false, 0},
		{"float-7fc00000", "Float32 bits:7fc00000", false, 0},
		{"float-bf800000", "Float32 bits:bf800000", false, 0},
		{"float-80000001", "Float32 bits:80000001", false, 0},
		{"float-0", "Float32 bits:0", true, 0},
		{"float-1", "Float32 bits:1", false, 0},
		{"float-3f000000", "Float32 bits:3f000000", false, 0},
		{"float-3f7fffff", "Float32 bits:3f7fffff", false, 0},
		{"float-3f800000", "Float32 bits:3f800000", true, 1},
		{"float-3f800001", "Float32 bits:3f800001", false, 0},
		{"float-40000000", "Float32 bits:40000000", true, 2},
		{"float-5f800000", "Float32 bits:5f800000", false, 0},
		{"float-7f800000", "Float32 bits:7f800000", false, 0},
		{"ns-bool-false", "NSNumber Bool:false", true, 0},
		{"cf-bool-false", "CFBoolean:false", true, 0},
		{"ns-bool-true", "NSNumber Bool:true", true, 1},
		{"cf-bool-true", "CFBoolean:true", true, 1},
		{"string-", "NSString:", false, 0},
		{"string-0", "NSString:0", false, 0},
		{"string-1", "NSString:1", false, 0},
		{"string-true", "NSString:true", false, 0},
		{"string-false", "NSString:false", false, 0},
		{"string-on", "NSString:on", false, 0},
		{"string-off", "NSString:off", false, 0},
		{"string-18446744073709551615", "NSString:18446744073709551615", false, 0},
		{"date", "NSDate:0", false, 0},
		{"url", "NSURL:https://example.invalid", false, 0},
		{"data", "NSData:0001", false, 0},
	}
	admissions := 0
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

			got, err := f.unsigned(context.Background(), ref)
			want := contextOptionalUnsigned{value: tt.value, present: tt.present, status: scalarObserved}
			if err != nil || got != want {
				t.Fatalf("got=%+v err=%v want=%+v", got, err, want)
			}
			if got.present {
				admissions++
			}
		})
	}
	if len(rows) != 93 || admissions != 38 {
		t.Fatalf("rows=%d admissions=%d", len(rows), admissions)
	}
}
