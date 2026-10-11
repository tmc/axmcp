package appstate

import (
	"math"
	"strconv"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

// contextElementValue reads a scalar AXValue after secure classification.
func contextElementValue(el *axuiautomation.Element) string {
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
	return contextScalarValue(value)
}

func contextScalarValue(value uintptr) string {
	if value == 0 || contextCFTypeID == nil {
		return ""
	}
	switch contextCFTypeID(value) {
	case uintptr(corefoundation.CFStringGetTypeID()):
		return contextStringValue(value)
	case uintptr(corefoundation.CFBooleanGetTypeID()):
		return strconv.FormatBool(corefoundation.CFBooleanGetValue(corefoundation.CFBooleanRef(value)))
	case uintptr(corefoundation.CFNumberGetTypeID()):
		n := corefoundation.CFNumberRef(value)
		if !corefoundation.CFNumberIsFloatType(n) {
			var v int64
			if corefoundation.CFNumberGetValue(n, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&v)) {
				return strconv.FormatInt(v, 10)
			}
			return ""
		}
		var v float64
		if !corefoundation.CFNumberGetValue(n, corefoundation.KCFNumberFloat64Type, unsafe.Pointer(&v)) || math.IsNaN(v) || math.IsInf(v, 0) {
			return ""
		}
		bits := 64
		if corefoundation.CFNumberGetByteSize(n) == 4 {
			bits = 32
		}
		return strconv.FormatFloat(v, 'g', -1, bits)
	}
	return ""
}
