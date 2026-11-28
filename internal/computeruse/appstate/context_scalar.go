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
	text        string
	floating    bool
	valueType   computeruse.ValueType
	observation contextScalarObservation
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
		return contextScalar{observation: contextScalarObservation{payload: contextOptionalPayload{status: scalarUnavailable}, boolean: contextOptionalBool{status: scalarUnavailable}}}, nil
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
	return decodeContextValue(ctx, ref, value, int32(status), role, subrole, lib)
}

// decodeContextValue borrows the copied object. Only the existing date-specific
// ordinary AXDateTimeComponents query may perform AX work; the caller owns its deadline.
func decodeContextValue(ctx context.Context, ref, value uintptr, status int32, role, subrole string, lib *cfhandle.Library) (contextScalar, error) {
	return decodeContextValueWithDateCopy(ctx, ref, value, status, role, subrole, lib, nil)
}

func decodeContextValueWithDateCopy(ctx context.Context, ref, value uintptr, status int32, role, subrole string, lib *cfhandle.Library, dateCopy contextDateComponentsCopy) (scalar contextScalar, err error) {
	loadAXBindings()
	defer func() {
		if e := ctx.Err(); e != nil {
			scalar, err = contextScalar{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	if status == int32(contextAXNoValue) || status == int32(contextAXAttributeUnsupported) || status == 0 && value == 0 {
		return contextScalar{valueType: computeruse.ValueType{Known: true}, observation: contextScalarObservation{payload: contextOptionalPayload{status: scalarObserved}, boolean: contextOptionalBool{status: scalarObserved}}}, nil
	}
	if status != 0 {
		return contextScalar{observation: contextScalarObservation{payload: contextOptionalPayload{status: scalarUnavailable}, boolean: contextOptionalBool{status: scalarUnavailable}}}, nil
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
	var stringPayload contextOptionalPayload
	payloadQualified := false
	if contextCFTypeID != nil {
		kind := contextCFTypeID(value)
		if err := ctx.Err(); err != nil {
			return contextScalar{}, err
		}
		stringType := uintptr(corefoundation.CFStringGetTypeID())
		if err := ctx.Err(); err != nil {
			return contextScalar{}, err
		}
		numberType := uintptr(corefoundation.CFNumberGetTypeID())
		if err := ctx.Err(); err != nil {
			return contextScalar{}, err
		}
		payloadQualified = kind != numberType
		if kind == stringType {
			scalar.text, stringPayload, err = contextScalarStringObservation(ctx, value)
			if err != nil {
				return contextScalar{}, err
			}
		}
	}
	if role == "AXTextArea" {
		if stringPayload.status == scalarWithheld {
			scalar.text = contextStringValue(value)
		}
	} else if stringPayload.status == scalarWithheld {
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
			var datePayload contextOptionalPayload
			datePayload, err = captureContextDateObservationWithCopy(ctx, ref, value, lib, dateCopy)
			scalar.text = datePayload.text
			scalar.observation.payload = datePayload
			if err != nil {
				return contextScalar{}, err
			}
		} else {
			converted, convertErr := contextScalarConverted(ctx, value)
			if convertErr != nil {
				return contextScalar{}, convertErr
			}
			scalar.text, scalar.floating = converted.text, converted.floating
			scalar.observation.payload = converted.observation.payload
		}
	}
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	originalPayload := scalar.observation.payload
	scalar.observation, err = observeContextScalar(ctx, value, role, originalPayload, stringPayload, payloadQualified)
	if stringPayload.status != scalarWithheld {
		scalar.observation.payload = stringPayload
	}
	if err != nil {
		return contextScalar{}, err
	}
	return scalar, nil
}

var contextScalarNumberInteger = func(value uintptr, out *int64) bool {
	return corefoundation.CFNumberGetValue(corefoundation.CFNumberRef(value), corefoundation.KCFNumberSInt64Type, unsafe.Pointer(out))
}
var contextScalarNumberDouble = func(value uintptr, out *float64) bool {
	return corefoundation.CFNumberGetValue(corefoundation.CFNumberRef(value), corefoundation.KCFNumberFloat64Type, unsafe.Pointer(out))
}
var contextScalarNumberFloat = corefoundation.CFNumberIsFloatType
var contextScalarNumberSize = corefoundation.CFNumberGetByteSize

// contextScalarValue reports float type only for successfully converted values.
func contextScalarValue(value uintptr) (string, bool) {
	scalar, _ := contextScalarConverted(context.Background(), value)
	return scalar.text, scalar.floating
}

func contextScalarConverted(ctx context.Context, value uintptr) (scalar contextScalar, err error) {
	loadAXBindings()
	defer func() {
		if e := ctx.Err(); e != nil {
			scalar, err = contextScalar{}, e
		}
	}()
	scalar.observation.payload.status = scalarUnavailable
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	if value == 0 || contextCFTypeID == nil {
		return scalar, nil
	}
	kind := contextCFTypeID(value)
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	stringType := uintptr(corefoundation.CFStringGetTypeID())
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	if kind == stringType {
		scalar.text, scalar.observation.payload, err = contextScalarStringObservation(ctx, value)
		return scalar, err
	}
	booleanType := uintptr(corefoundation.CFBooleanGetTypeID())
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	if kind == booleanType {
		b := corefoundation.CFBooleanGetValue(corefoundation.CFBooleanRef(value))
		if err := ctx.Err(); err != nil {
			return contextScalar{}, err
		}
		scalar.text = "off"
		if b {
			scalar.text = "on"
		}
		scalar.observation.payload = contextOptionalPayload{text: scalar.text, present: true, status: scalarObserved}
		return scalar, nil
	}
	numberType := uintptr(corefoundation.CFNumberGetTypeID())
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	if kind != numberType {
		return scalar, nil
	}
	scalar.observation.payload.status = scalarObserved
	isFloat := contextScalarNumberFloat(corefoundation.CFNumberRef(value))
	if err := ctx.Err(); err != nil {
		return contextScalar{}, err
	}
	if !isFloat {
		var n int64
		ok := contextScalarNumberInteger(value, &n)
		if err := ctx.Err(); err != nil {
			return contextScalar{}, err
		}
		if !ok {
			return scalar, nil
		}
		scalar.text = strconv.FormatInt(n, 10)
	} else {
		var n float64
		ok := contextScalarNumberDouble(value, &n)
		if err := ctx.Err(); err != nil {
			return contextScalar{}, err
		}
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return scalar, nil
		}
		size := contextScalarNumberSize(corefoundation.CFNumberRef(value))
		if err := ctx.Err(); err != nil {
			return contextScalar{}, err
		}
		bits := 64
		if size == 4 {
			bits = 32
		}
		scalar.text = strconv.FormatFloat(n, 'g', -1, bits)
		scalar.floating = true
	}
	scalar.observation.payload = contextOptionalPayload{text: scalar.text, present: true, status: scalarObserved}
	return scalar, nil
}
