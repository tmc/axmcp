package appstate

import (
	"strings"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func contextSecureTextField(role, subrole string) bool {
	return role == "AXSecureTextField" || role == "AXTextField" && subrole == "AXSecureTextField"
}

// contextElementSecureMask never converts an arbitrary secure value to text.
func contextElementSecureMask(el *axuiautomation.Element) string {
	loadAXBindings()
	if el == nil || contextCFTypeID == nil {
		return ""
	}
	lib, err := cfhandle.Open()
	if err != nil {
		return ""
	}
	attr := corefoundation.CFStringCreateWithCString(0, "AXValue", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(attr))
	var value uintptr
	if axuiautomation.AXUIElementCopyAttributeValue(el.Ref(), uintptr(attr), &value) != 0 || value == 0 {
		return ""
	}
	defer lib.Release(value)
	return contextSecureMask(value)
}

func contextSecureMask(value uintptr) string {
	loadAXBindings()
	if value == 0 || contextCFTypeID == nil || contextCFTypeID(value) != uintptr(corefoundation.CFStringGetTypeID()) {
		return ""
	}
	s := corefoundation.CFStringRef(value)
	length := corefoundation.CFStringGetLength(s)
	if length < 0 || length > 16384 {
		return ""
	}
	for i := corefoundation.CFIndex(0); i < length; i++ {
		if corefoundation.CFStringGetCharacterAtIndex(s, i) != 0xf79a {
			return ""
		}
	}
	return strings.Repeat("\uf79a", int(length))
}
