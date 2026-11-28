package appstate

import (
	"context"
	"unicode/utf8"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

var selectionCopyAttribute = axuiautomation.AXUIElementCopyAttributeValue

// selectionAttribute preserves native failure classes for selection reads only.
func selectionAttribute(ctx context.Context, ref uintptr, name string, parameter uintptr, lib *cfhandle.Library) (uintptr, error) {
	loadAXBindings()
	if err := webBoundReference(ctx, ref); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	key := corefoundation.CFStringCreateWithCString(0, name, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(key))
	var value uintptr
	var status int32
	if parameter == 0 {
		status = selectionCopyAttribute(ref, uintptr(key), &value)
	} else {
		if copyParameterizedAttribute == nil {
			return 0, nil
		}
		status = copyParameterizedAttribute(ref, uintptr(key), parameter, &value)
	}
	if err := ctx.Err(); err != nil {
		lib.Release(value)
		return 0, err
	}
	if status != 0 {
		lib.Release(value)
		if status == -25212 || parameter == 0 && status == -25205 || parameter != 0 && status == -25213 {
			return 0, nil
		}
		return 0, ErrContextTreeUnavailable
	}
	return value, nil
}

// selectionText reads a bounded selection without changing caller eligibility.
func selectionText(ctx context.Context, read func(string) (uintptr, error), parameter func(string, uintptr) (uintptr, error), lib *cfhandle.Library) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	text, err := selectionRead(ctx, read, parameter, lib)
	if e := ctx.Err(); e != nil {
		return "", e
	}
	return text, err
}

func selectionRead(ctx context.Context, read func(string) (uintptr, error), parameter func(string, uintptr) (uintptr, error), lib *cfhandle.Library) (string, error) {
	loadAXBindings()
	call := func(name string, input uintptr) (uintptr, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		var value uintptr
		var err error
		if input == 0 {
			value, err = read(name)
		} else {
			value, err = parameter(name, input)
		}
		if e := ctx.Err(); e != nil {
			err = e
		}
		if err != nil {
			lib.Release(value)
			return 0, err
		}
		return value, nil
	}
	direct, err := call("AXSelectedText", 0)
	defer lib.Release(direct)
	if err != nil {
		return "", err
	}
	text, length, err := selectionString(direct)
	if e := ctx.Err(); e != nil {
		return "", e
	}
	if err != nil || text != "" {
		return text, err
	}
	if parameter == nil || webRangeType == nil || contextCFTypeID == nil {
		return "", ctx.Err()
	}
	marker, err := call("AXSelectedTextMarkerRange", 0)
	defer lib.Release(marker)
	if err != nil || marker == 0 {
		return "", err
	}
	if contextCFTypeID(marker) != webRangeType() {
		return "", ErrContextTreeUnavailable
	}
	count, err := call("AXLengthForTextMarkerRange", marker)
	defer lib.Release(count)
	if err != nil || count == 0 {
		return "", err
	}
	if contextCFTypeID(count) != uintptr(corefoundation.CFNumberGetTypeID()) {
		return "", ErrContextTreeUnavailable
	}
	number := corefoundation.CFNumberRef(count)
	var advertised int64
	if corefoundation.CFNumberIsFloatType(number) || !corefoundation.CFNumberGetValue(number, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&advertised)) || advertised < 0 {
		return "", ErrContextTreeUnavailable
	}
	if advertised > 16384 {
		return "", ErrCaptureResourceLimit
	}
	if advertised == 0 {
		return "", ctx.Err()
	}
	value, err := call("AXStringForTextMarkerRange", marker)
	defer lib.Release(value)
	if err != nil || value == 0 {
		return "", err
	}
	text, length, err = selectionString(value)
	if err != nil {
		return "", err
	}
	if int64(length) != advertised {
		return "", ErrContextTreeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return text, nil
}

func selectionString(value uintptr) (string, int, error) {
	loadAXBindings()
	if value == 0 {
		return "", 0, nil
	}
	if contextCFTypeID == nil || contextCFTypeID(value) != uintptr(corefoundation.CFStringGetTypeID()) {
		return "", 0, ErrContextTreeUnavailable
	}
	length := corefoundation.CFStringGetLength(corefoundation.CFStringRef(value))
	if length < 0 {
		return "", 0, ErrContextTreeUnavailable
	}
	if length > 16384 {
		return "", 0, ErrCaptureResourceLimit
	}
	text := contextStringValue(value)
	if length > 0 && text == "" || !utf8.ValidString(text) {
		return "", 0, ErrContextTreeUnavailable
	}
	if len(text) > 65536 {
		return "", 0, ErrCaptureResourceLimit
	}
	return text, int(length), nil
}
