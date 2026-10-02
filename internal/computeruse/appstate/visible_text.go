package appstate

import (
	"context"
	"math"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

var copyParameterizedAttribute func(uintptr, uintptr, uintptr, *uintptr) int32
var contextCFTypeID func(uintptr) uintptr
var contextAXValueTypeID func() uintptr
var contextAXValueType func(uintptr) int32

func init() {
	lib, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err == nil {
		purego.RegisterLibFunc(&copyParameterizedAttribute, lib, "AXUIElementCopyParameterizedAttributeValue")
		purego.RegisterLibFunc(&contextAXValueTypeID, lib, "AXValueGetTypeID")
		purego.RegisterLibFunc(&contextAXValueType, lib, "AXValueGetType")
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err == nil {
			purego.RegisterLibFunc(&contextCFTypeID, cf, "CFGetTypeID")
		}
	}
}

// visibleText never falls back to the aggregate document value. Unsupported or
// excessive advertised ranges are omitted rather than read behind the viewport.
func visibleText(readRange func() (int, int, bool), read func(int, int) string) string {
	location, length, ok := readRange()
	if !ok || location < 0 || length <= 0 || length > 16384 || location > math.MaxInt-length {
		return ""
	}
	return read(location, length)
}

func visibleElementText(ctx context.Context, el *axuiautomation.Element) string {
	if copyParameterizedAttribute == nil || contextCFTypeID == nil || contextAXValueTypeID == nil || contextAXValueType == nil {
		return ""
	}
	lib, err := cfhandle.Open()
	if err != nil {
		return ""
	}
	return visibleText(func() (int, int, bool) {
		if boundAXTimeout(ctx, el) != nil {
			return 0, 0, false
		}
		attr := corefoundation.CFStringCreateWithCString(0, "AXVisibleCharacterRange", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
		defer lib.Release(uintptr(attr))
		var value uintptr
		if axuiautomation.AXUIElementCopyAttributeValue(el.Ref(), uintptr(attr), &value) != 0 || value == 0 {
			return 0, 0, false
		}
		defer lib.Release(value)
		if contextCFTypeID(value) != contextAXValueTypeID() || contextAXValueType(value) != 4 {
			return 0, 0, false
		}
		var r corefoundation.CFRange
		if !axuiautomation.AXValueGetValue(value, 4, unsafe.Pointer(&r)) {
			return 0, 0, false
		}
		return r.Location, r.Length, true
	}, func(location, length int) string {
		if boundAXTimeout(ctx, el) != nil {
			return ""
		}
		r := corefoundation.CFRange{Location: location, Length: length}
		parameter := axuiautomation.AXValueCreate(4, unsafe.Pointer(&r))
		if parameter == 0 {
			return ""
		}
		defer lib.Release(parameter)
		attr := corefoundation.CFStringCreateWithCString(0, "AXStringForRange", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
		defer lib.Release(uintptr(attr))
		var value uintptr
		if copyParameterizedAttribute(el.Ref(), uintptr(attr), parameter, &value) != 0 || value == 0 {
			return ""
		}
		defer lib.Release(value)
		if contextCFTypeID(value) != uintptr(corefoundation.CFStringGetTypeID()) {
			return ""
		}
		if corefoundation.CFStringGetLength(corefoundation.CFStringRef(value)) > length {
			return ""
		}
		buffer := make([]byte, 65537)
		if !corefoundation.CFStringGetCString(corefoundation.CFStringRef(value), &buffer[0], len(buffer), corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8)) {
			return ""
		}
		for i, b := range buffer {
			if b == 0 {
				return string(buffer[:i])
			}
		}
		return ""
	})
}
