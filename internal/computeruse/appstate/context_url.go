package appstate

import (
	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

// contextElementURL borrows the caller's grouped AX timeout. The copied
// attribute is owned here; CFURLGetString returns a borrowed string.
func contextElementURL(el *axuiautomation.Element) string {
	loadAXBindings()
	if contextCFTypeID == nil {
		return ""
	}
	lib, err := cfhandle.Open()
	if err != nil {
		return ""
	}
	attr := corefoundation.CFStringCreateWithCString(0, "AXURL", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(attr))
	var value uintptr
	if axuiautomation.AXUIElementCopyAttributeValue(el.Ref(), uintptr(attr), &value) != 0 || value == 0 {
		return ""
	}
	defer lib.Release(value)
	return contextURLValue(value)
}

func contextURLValue(value uintptr) string {
	loadAXBindings()
	if value == 0 || contextCFTypeID == nil || contextCFTypeID(value) != uintptr(corefoundation.CFURLGetTypeID()) {
		return ""
	}
	s := corefoundation.CFURLGetString(corefoundation.CFURLRef(value))
	if s == 0 || corefoundation.CFStringGetLength(s) > 16384 {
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
