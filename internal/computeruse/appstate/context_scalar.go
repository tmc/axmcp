package appstate

import (
	"context"
	"math"
	"strconv"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

type contextScalar struct {
	text      string
	floating  bool
	valueType computeruse.ValueType
}

const (
	contextAXNoValue              axuiautomation.AXError = -25212
	contextAXAttributeUnsupported axuiautomation.AXError = -25205
)

var contextValueCopy = axuiautomation.AXUIElementCopyAttributeValue

// captureContextValue reads AXValue once under the caller's grouped AX budget.
// It distinguishes observed absence from unavailable metadata and preserves
// scalar text conversion, including the text area's typed-string policy.
func captureContextValue(ctx context.Context, ref uintptr, role, subrole string, lib *cfhandle.Library) (scalar contextScalar, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			scalar, err = contextScalar{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	key := corefoundation.CFStringCreateWithCString(0, "AXValue", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	if key == 0 {
		return contextScalar{}, nil
	}
	defer lib.Release(uintptr(key))
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	var value uintptr
	status := contextValueCopy(ref, uintptr(key), &value)
	defer lib.Release(value)
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	if status == contextAXNoValue || status == contextAXAttributeUnsupported || status == 0 && value == 0 {
		return contextScalar{valueType: computeruse.ValueType{Known: true}}, nil
	}
	if status != 0 {
		return contextScalar{}, nil
	}
	f, loadErr := loadContextValueTypeFunctions()
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	if loadErr == nil {
		scalar.valueType, err = f.classify(ctx, value, role, subrole)
		if err != nil {
			return contextScalar{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	if role == "AXTextArea" {
		scalar.text = contextStringValue(value)
	} else {
		f, loadErr := loadContextDateFunctions()
		if err := ctx.Err(); err != nil {
			return contextScalar{}, err
		}
		isDate := false
		if loadErr == nil {
			kind := f.typeID(value)
			if err := ctx.Err(); err != nil {
				return contextScalar{}, err
			}
			dateType := f.getDateType()
			if err := ctx.Err(); err != nil {
				return contextScalar{}, err
			}
			isDate = kind == dateType
		}
		if isDate {
			scalar.text, err = captureContextDate(ctx, ref, value, lib)
			if err != nil {
				return contextScalar{}, err
			}
		} else {
			scalar.text, scalar.floating = contextScalarValue(value)
		}
	}
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	return scalar, nil
}

// contextScalarValue reports float type only for successfully converted values.
func contextScalarValue(value uintptr) (string, bool) {
	if value == 0 || contextCFTypeID == nil {
		return "", false
	}
	switch contextCFTypeID(value) {
	case uintptr(corefoundation.CFStringGetTypeID()):
		return contextStringValue(value), false
	case uintptr(corefoundation.CFBooleanGetTypeID()):
		if corefoundation.CFBooleanGetValue(corefoundation.CFBooleanRef(value)) {
			return "on", false
		}
		return "off", false
	case uintptr(corefoundation.CFNumberGetTypeID()):
		n := corefoundation.CFNumberRef(value)
		if !corefoundation.CFNumberIsFloatType(n) {
			var v int64
			if corefoundation.CFNumberGetValue(n, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&v)) {
				return strconv.FormatInt(v, 10), false
			}
			return "", false
		}
		var v float64
		if !corefoundation.CFNumberGetValue(n, corefoundation.KCFNumberFloat64Type, unsafe.Pointer(&v)) || math.IsNaN(v) || math.IsInf(v, 0) {
			return "", false
		}
		bits := 64
		if corefoundation.CFNumberGetByteSize(n) == 4 {
			bits = 32
		}
		return strconv.FormatFloat(v, 'g', -1, bits), true
	}
	return "", false
}
