package appstate

import (
	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

// contextElementString copies a bounded string under the caller's AX budget.
// It does not stringify values of other Core Foundation types.
func contextElementString(el *axuiautomation.Element, name string) string {
	if el == nil || contextCFTypeID == nil {
		return ""
	}
	lib, err := cfhandle.Open()
	if err != nil {
		return ""
	}
	attr := corefoundation.CFStringCreateWithCString(0, name, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(attr))
	var value uintptr
	if axuiautomation.AXUIElementCopyAttributeValue(el.Ref(), uintptr(attr), &value) != 0 || value == 0 {
		return ""
	}
	defer lib.Release(value)
	return contextStringValue(value)
}

func contextStringValue(value uintptr) string {
	if value == 0 || contextCFTypeID == nil || contextCFTypeID(value) != uintptr(corefoundation.CFStringGetTypeID()) {
		return ""
	}
	s := corefoundation.CFStringRef(value)
	length := corefoundation.CFStringGetLength(s)
	if length < 0 || length > 16384 {
		return ""
	}
	buffer := make([]byte, 65537)
	var used corefoundation.CFIndex
	converted := corefoundation.CFStringGetBytes(s, corefoundation.CFRange{Length: length}, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8), 0, false, buffer, len(buffer), &used)
	if converted != length || used < 0 || used > len(buffer) {
		return ""
	}
	return string(buffer[:used])
}
