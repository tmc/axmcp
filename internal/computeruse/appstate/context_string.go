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
	if corefoundation.CFStringGetLength(s) > 16384 {
		return ""
	}
	buffer := make([]byte, 65537)
	if !corefoundation.CFStringGetCString(s, &buffer[0], len(buffer), corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8)) {
		return ""
	}
	for i, b := range buffer {
		if b == 0 {
			return string(buffer[:i])
		}
	}
	return ""
}
