package appstate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func TestSelectionText(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	original := webRangeType
	webRangeType = func() uintptr { return uintptr(corefoundation.CFBooleanGetTypeID()) }
	defer func() { webRangeType = original }()
	for _, tt := range []struct {
		name, direct, output, want                                                                                    string
		count                                                                                                         int64
		missingDirect, missingMarker, wrongMarker, wrongCount, wrongOutput, missingCount, missingOutput, nilParameter bool
		wrongDirect, floatCount                                                                                       bool
		cancel                                                                                                        string
		wantCalls                                                                                                     string
		err                                                                                                           error
	}{
		{name: "direct wins", direct: "direct", want: "direct", wantCalls: "AXSelectedText"},
		{name: "direct nil capabilities", direct: "direct", want: "direct", nilParameter: true, wantCalls: "AXSelectedText"},
		{name: "fallback", output: "chosen\r\n😀", count: 10, want: "chosen\r\n😀", wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange,AXStringForTextMarkerRange"},
		{name: "wrong direct", wrongDirect: true, wantCalls: "AXSelectedText", err: ErrContextTreeUnavailable},
		{name: "float count", floatCount: true, count: 1, output: "x", wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange", err: ErrContextTreeUnavailable},
		{name: "excessive output", output: strings.Repeat("x", 16385), count: 1, wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange,AXStringForTextMarkerRange", err: ErrCaptureResourceLimit},
		{name: "missing direct", missingDirect: true, output: "chosen", count: 6, want: "chosen", wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange,AXStringForTextMarkerRange"},
		{name: "missing marker", missingMarker: true, wantCalls: "AXSelectedText,AXSelectedTextMarkerRange"},
		{name: "wrong marker", wrongMarker: true, wantCalls: "AXSelectedText,AXSelectedTextMarkerRange", err: ErrContextTreeUnavailable},
		{name: "wrong count", wrongCount: true, wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange", err: ErrContextTreeUnavailable},
		{name: "negative count", count: -1, wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange", err: ErrContextTreeUnavailable},
		{name: "excessive count", count: 16385, wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange", err: ErrCaptureResourceLimit},
		{name: "zero count", wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange"},
		{name: "missing count", missingCount: true, wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange"},
		{name: "wrong output", count: 1, wrongOutput: true, wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange,AXStringForTextMarkerRange", err: ErrContextTreeUnavailable},
		{name: "mismatch", count: 2, output: "x", wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange,AXStringForTextMarkerRange", err: ErrContextTreeUnavailable},
		{name: "missing output", count: 1, missingOutput: true, wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange,AXStringForTextMarkerRange"},
		{name: "limit", count: 16384, output: strings.Repeat("😀", 8192), want: strings.Repeat("😀", 8192), wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange,AXStringForTextMarkerRange"},
		{name: "direct excessive", direct: strings.Repeat("x", 16385), wantCalls: "AXSelectedText", err: ErrCaptureResourceLimit},
		{name: "cancel direct", cancel: "AXSelectedText", wantCalls: "AXSelectedText", err: context.Canceled},
		{name: "cancel count", cancel: "AXLengthForTextMarkerRange", count: 1, output: "x", wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange", err: context.Canceled},
		{name: "cancel string", cancel: "AXStringForTextMarkerRange", count: 1, output: "x", wantCalls: "AXSelectedText,AXSelectedTextMarkerRange,AXLengthForTextMarkerRange,AXStringForTextMarkerRange", err: context.Canceled},
		{name: "cancel marker", cancel: "AXSelectedTextMarkerRange", wantCalls: "AXSelectedText,AXSelectedTextMarkerRange", err: context.Canceled},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			direct := corefoundation.CFStringCreateWithCString(0, tt.direct, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(direct))
			output := corefoundation.CFStringCreateWithCString(0, tt.output, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(output))
			count := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&tt.count))
			if tt.floatCount {
				lib.Release(uintptr(count))
				n := float64(tt.count)
				count = corefoundation.CFNumberCreate(0, corefoundation.KCFNumberDoubleType, unsafe.Pointer(&n))
			}
			defer lib.Release(uintptr(count))
			marker := uintptr(corefoundation.KCFBooleanTrue)
			var calls []string
			retain := func(v uintptr) uintptr { lib.Retain(v); return v }
			read := func(name string) (uintptr, error) {
				calls = append(calls, name)
				if tt.cancel == name {
					cancel()
				}
				switch name {
				case "AXSelectedText":
					if tt.wrongDirect {
						return retain(marker), nil
					}
					if tt.missingDirect {
						return 0, nil
					}
					return retain(uintptr(direct)), nil
				case "AXSelectedTextMarkerRange":
					if tt.missingMarker {
						return 0, nil
					}
					if tt.wrongMarker {
						return retain(uintptr(direct)), nil
					}
					return retain(marker), nil
				}
				t.Fatalf("unexpected read %s", name)
				return 0, nil
			}
			parameter := func(name string, input uintptr) (uintptr, error) {
				if input != marker {
					t.Fatalf("marker changed %x != %x", input, marker)
				}
				calls = append(calls, name)
				if tt.cancel == name {
					cancel()
				}
				switch name {
				case "AXLengthForTextMarkerRange":
					if tt.missingCount {
						return 0, nil
					}
					if tt.wrongCount {
						return retain(uintptr(direct)), nil
					}
					return retain(uintptr(count)), nil
				case "AXStringForTextMarkerRange":
					if tt.missingOutput {
						return 0, nil
					}
					if tt.wrongOutput {
						return retain(marker), nil
					}
					return retain(uintptr(output)), nil
				}
				t.Fatalf("unexpected parameter %s", name)
				return 0, nil
			}
			if tt.nilParameter {
				parameter = nil
			}
			got, err := selectionText(ctx, read, parameter, lib)
			if got != tt.want || !errors.Is(err, tt.err) || strings.Join(calls, ",") != tt.wantCalls {
				t.Fatalf("got length=%d err=%v calls=%v; want length=%d err=%v calls=%s", len(got), err, calls, len(tt.want), tt.err, tt.wantCalls)
			}
		})
	}
}

func TestSelectionNativeBoundary(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	originalCopy, originalParameter, originalTimeout := selectionCopyAttribute, copyParameterizedAttribute, axSetMessagingTimeout
	defer func() {
		selectionCopyAttribute = originalCopy
		copyParameterizedAttribute = originalParameter
		axSetMessagingTimeout = originalTimeout
	}()
	const ref, marker = uintptr(123), uintptr(456)
	axSetMessagingTimeout = func(got uintptr, _ float32) int32 {
		if got != ref {
			t.Fatalf("wrong element %x", got)
		}
		return 0
	}
	for _, tt := range []struct {
		name      string
		status    int32
		parameter bool
		want      error
	}{
		{"success", 0, false, nil}, {"no value", -25212, false, nil}, {"attribute unsupported", -25205, false, nil}, {"parameter unsupported", -25213, true, nil},
		{"attribute wrong unsupported", -25213, false, ErrContextTreeUnavailable}, {"parameter wrong unsupported", -25205, true, ErrContextTreeUnavailable},
		{"cannot complete", -25204, false, ErrContextTreeUnavailable}, {"not implemented", -25208, true, ErrContextTreeUnavailable}, {"invalid element", -25202, true, ErrContextTreeUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			value := corefoundation.CFStringCreateWithCString(0, "selected", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(value))
			selectionCopyAttribute = func(got, key uintptr, out *uintptr) int32 {
				if got != ref || contextStringValue(key) != "AXSelectedText" {
					t.Fatal("attribute identity changed")
				}
				lib.Retain(uintptr(value))
				*out = uintptr(value)
				return tt.status
			}
			copyParameterizedAttribute = func(got, key, input uintptr, out *uintptr) int32 {
				if got != ref || input != marker || contextStringValue(key) != "AXStringForTextMarkerRange" {
					t.Fatal("parameter identity changed")
				}
				lib.Retain(uintptr(value))
				*out = uintptr(value)
				return tt.status
			}
			input := uintptr(0)
			name := "AXSelectedText"
			if tt.parameter {
				input = marker
				name = "AXStringForTextMarkerRange"
			}
			got, err := selectionAttribute(context.Background(), ref, name, input, lib)
			defer lib.Release(got)
			if !errors.Is(err, tt.want) || tt.status != 0 && got != 0 || tt.status == 0 && got != uintptr(value) {
				t.Fatalf("value=%x error=%v", got, err)
			}
		})
	}
}

type selectionCancelContext struct {
	context.Context
	calls int
}

func (c *selectionCancelContext) Err() error {
	c.calls++
	if c.calls >= 4 {
		return context.Canceled
	}
	return nil
}
func TestSelectionDirectPostDecodeCancellation(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	value := corefoundation.CFStringCreateWithCString(0, "selected", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(value))
	ctx := &selectionCancelContext{Context: context.Background()}
	got, err := selectionText(ctx, func(string) (uintptr, error) { lib.Retain(uintptr(value)); return uintptr(value), nil }, nil, lib)
	if got != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("published %q err=%v", got, err)
	}
}

func TestSelectionEligibilityFallback(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		role, subrole string
		focused       bool
	}{
		{"AXSecureTextField", "", true}, {"AXTextField", "AXSecureTextField", true}, {"AXButton", "", true}, {"AXTextField", "", false},
	} {
		calls := 0
		read := func(name string) (uintptr, error) {
			calls++
			if name != "AXFocused" {
				t.Fatalf("ineligible read %s", name)
			}
			lib.Retain(uintptr(corefoundation.KCFBooleanFalse))
			return uintptr(corefoundation.KCFBooleanFalse), nil
		}
		parameter := func(string, uintptr) (uintptr, error) { t.Fatal("ineligible parameter read"); return 0, nil }
		got, focused, err := webAttachmentSelection(context.Background(), tt.role, tt.subrole, read, parameter, lib)
		wantCalls := 0
		if tt.role == "AXTextField" && tt.subrole == "" {
			wantCalls = 1
		}
		if got != "" || focused || err != nil || calls != wantCalls {
			t.Fatalf("eligibility %v got=%q focused=%v err=%v calls=%d", tt, got, focused, err, calls)
		}
	}
}

func TestSelectionNativePostCallCancellation(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	originalCopy, originalTimeout := selectionCopyAttribute, axSetMessagingTimeout
	defer func() { selectionCopyAttribute = originalCopy; axSetMessagingTimeout = originalTimeout }()
	axSetMessagingTimeout = func(uintptr, float32) int32 { return 0 }
	for _, status := range []int32{0, -25212, -25205, -25204} {
		ctx, cancel := context.WithCancel(context.Background())
		selectionCopyAttribute = func(_, _ uintptr, out *uintptr) int32 {
			lib.Retain(uintptr(corefoundation.KCFBooleanTrue))
			*out = uintptr(corefoundation.KCFBooleanTrue)
			cancel()
			return status
		}
		value, err := selectionAttribute(ctx, 123, "AXSelectedText", 0, lib)
		if value != 0 || !errors.Is(err, context.Canceled) {
			t.Fatalf("status=%d value=%x err=%v", status, value, err)
		}
	}
}

func TestSelectionMalformedDecodeCancellation(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	originalType, originalRange := contextCFTypeID, webRangeType
	defer func() { contextCFTypeID = originalType; webRangeType = originalRange }()
	webRangeType = func() uintptr { return uintptr(corefoundation.CFBooleanGetTypeID()) }
	empty := corefoundation.CFStringCreateWithCString(0, "", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(empty))
	marker := corefoundation.CFStringCreateWithCString(0, "wrong marker", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(marker))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	contextCFTypeID = func(value uintptr) uintptr {
		if value == uintptr(marker) {
			cancel()
		}
		return originalType(value)
	}
	calls := 0
	got, err := selectionText(ctx, func(name string) (uintptr, error) {
		v := uintptr(empty)
		if name == "AXSelectedTextMarkerRange" {
			v = uintptr(marker)
		}
		lib.Retain(v)
		return v, nil
	}, func(string, uintptr) (uintptr, error) { calls++; return 0, nil }, lib)
	if got != "" || !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatalf("got=%q err=%v parameters=%d", got, err, calls)
	}
}

func TestSelectionTimeoutCancellation(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	originalCopy, originalParameter, originalTimeout := selectionCopyAttribute, copyParameterizedAttribute, axSetMessagingTimeout
	defer func() {
		selectionCopyAttribute = originalCopy
		copyParameterizedAttribute = originalParameter
		axSetMessagingTimeout = originalTimeout
	}()
	for _, input := range []uintptr{0, 456} {
		ctx, cancel := context.WithCancel(context.Background())
		calls := 0
		axSetMessagingTimeout = func(uintptr, float32) int32 { cancel(); return 0 }
		selectionCopyAttribute = func(uintptr, uintptr, *uintptr) int32 { calls++; return 0 }
		copyParameterizedAttribute = func(uintptr, uintptr, uintptr, *uintptr) int32 { calls++; return 0 }
		value, err := selectionAttribute(ctx, 123, "selection", input, lib)
		if value != 0 || !errors.Is(err, context.Canceled) || calls != 0 {
			t.Fatalf("value=%x err=%v reads=%d", value, err, calls)
		}
	}
}
