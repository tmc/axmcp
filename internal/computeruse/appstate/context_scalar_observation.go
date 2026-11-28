package appstate

import (
	"context"
	"unicode/utf8"

	"github.com/tmc/apple/corefoundation"
)

type scalarObservationStatus uint8

const (
	scalarWithheld scalarObservationStatus = iota
	scalarObserved
	scalarUnavailable
	scalarInvalid
)

type contextOptionalPayload struct {
	text    string
	present bool
	status  scalarObservationStatus
}
type contextOptionalBool struct {
	value   bool
	present bool
	status  scalarObservationStatus
}
type contextScalarObservation struct {
	payload contextOptionalPayload
	boolean contextOptionalBool
}

var contextScalarStringLength = corefoundation.CFStringGetLength
var contextScalarStringBytes = corefoundation.CFStringGetBytes

func contextScalarString(value uintptr) (string, contextOptionalPayload) {
	text, payload, _ := contextScalarStringObservation(context.Background(), value)
	return text, payload
}
func contextScalarStringObservation(ctx context.Context, value uintptr) (text string, payload contextOptionalPayload, err error) {
	loadAXBindings()
	defer func() {
		if e := ctx.Err(); e != nil {
			text, payload, err = "", contextOptionalPayload{}, e
		}
	}()
	payload.status = scalarUnavailable
	if err := ctx.Err(); err != nil {
		return "", contextOptionalPayload{}, err
	}
	if value == 0 || contextCFTypeID == nil {
		return
	}
	kind := contextCFTypeID(value)
	if err := ctx.Err(); err != nil {
		return "", contextOptionalPayload{}, err
	}
	stringType := uintptr(corefoundation.CFStringGetTypeID())
	if err := ctx.Err(); err != nil {
		return "", contextOptionalPayload{}, err
	}
	if kind != stringType {
		payload.status = scalarObserved
		return
	}
	length := contextScalarStringLength(corefoundation.CFStringRef(value))
	if err := ctx.Err(); err != nil {
		return "", contextOptionalPayload{}, err
	}
	payload.status = scalarInvalid
	if length < 0 || length > 16384 {
		return
	}
	buffer := make([]byte, 65537)
	var used corefoundation.CFIndex
	converted := contextScalarStringBytes(corefoundation.CFStringRef(value), corefoundation.CFRange{Length: length}, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8), 0, false, buffer, len(buffer), &used)
	if err := ctx.Err(); err != nil {
		return "", contextOptionalPayload{}, err
	}
	if converted != length || used < 0 || used > len(buffer) {
		return
	}
	text = string(buffer[:used]) // Preserve the legacy projection, including invalid bytes.
	if used > 65536 || length > 0 && used == 0 || length == 0 && used != 0 || !utf8.ValidString(text) {
		return
	}
	payload = contextOptionalPayload{text: text, present: true, status: scalarObserved}
	return
}

func (f *contextScalarObservationFunctions) boolean(ctx context.Context, value uintptr) (result contextOptionalBool, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			result, err = contextOptionalBool{}, e
		}
	}()
	result.status = scalarUnavailable
	if err := ctx.Err(); err != nil {
		return contextOptionalBool{}, err
	}
	kind := f.typeID(value)
	if err := ctx.Err(); err != nil {
		return contextOptionalBool{}, err
	}
	booleanType := f.booleanType()
	if err := ctx.Err(); err != nil {
		return contextOptionalBool{}, err
	}
	if kind == booleanType {
		b := f.booleanValue(value)
		if err := ctx.Err(); err != nil {
			return contextOptionalBool{}, err
		}
		return contextOptionalBool{value: b, present: true, status: scalarObserved}, nil
	}
	numberType := f.numberType()
	if err := ctx.Err(); err != nil {
		return contextOptionalBool{}, err
	}
	if kind == numberType {
		ordinary, err := f.ordinaryNumber(ctx, value)
		if err != nil {
			return contextOptionalBool{}, err
		}
		if !ordinary {
			return result, nil
		}
		var number float64
		ok := f.numberDouble(value, int(corefoundation.KCFNumberFloat64Type), &number)
		if err := ctx.Err(); err != nil {
			return contextOptionalBool{}, err
		}
		result.status = scalarObserved
		if ok && (number == 0 || number == 1) {
			result.value = number == 1
			result.present = true
		}
		return result, nil
	}
	for _, getType := range []func() uintptr{f.stringType, f.dateType, f.urlType, f.dataType} {
		t := getType()
		if err := ctx.Err(); err != nil {
			return contextOptionalBool{}, err
		}
		if kind == t {
			return contextOptionalBool{status: scalarObserved}, nil
		}
	}
	return result, nil
}

func observeContextScalar(ctx context.Context, value uintptr, role string, originalPayload, stringPayload contextOptionalPayload, payloadQualified bool) (observation contextScalarObservation, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			observation, err = contextScalarObservation{}, e
		}
	}()
	observation.payload.status = scalarUnavailable
	if payloadQualified && originalPayload.status != scalarWithheld {
		observation.payload = originalPayload
	}
	if stringPayload.status != scalarWithheld {
		observation.payload = stringPayload
	}
	observation.boolean.status = scalarUnavailable
	if err := ctx.Err(); err != nil {
		return contextScalarObservation{}, err
	}
	f, loadErr := loadContextScalarObservationFunctions()
	if err := ctx.Err(); err != nil {
		return contextScalarObservation{}, err
	}
	if loadErr != nil {
		return observation, nil
	}
	observation.boolean, err = f.boolean(ctx, value)
	if err != nil {
		return contextScalarObservation{}, err
	}
	kind := f.typeID(value)
	if err := ctx.Err(); err != nil {
		return contextScalarObservation{}, err
	}
	stringType := f.stringType()
	if err := ctx.Err(); err != nil {
		return contextScalarObservation{}, err
	}
	if kind == stringType {
		observation.payload = stringPayload
		if err := ctx.Err(); err != nil {
			return contextScalarObservation{}, err
		}
		return observation, nil
	}
	booleanType := f.booleanType()
	if err := ctx.Err(); err != nil {
		return contextScalarObservation{}, err
	}
	numberType := f.numberType()
	if err := ctx.Err(); err != nil {
		return contextScalarObservation{}, err
	}
	if kind == booleanType || kind == numberType {
		if kind == booleanType {
			if role == "AXTextArea" {
				observation.payload = contextOptionalPayload{status: scalarObserved}
				return observation, nil
			}
			observation.payload = originalPayload
			return observation, nil
		}
		ordinary, err := f.ordinaryNumber(ctx, value)
		if err != nil {
			return contextScalarObservation{}, err
		}
		if !ordinary {
			return observation, nil
		}
		if role == "AXTextArea" {
			observation.payload = contextOptionalPayload{status: scalarObserved}
		} else {
			observation.payload = originalPayload
		}
		return observation, nil
	}
	dateType := f.dateType()
	if err := ctx.Err(); err != nil {
		return contextScalarObservation{}, err
	}
	if kind == dateType {
		if role == "AXTextArea" {
			observation.payload.status = scalarObserved
		} else if originalPayload.status != scalarWithheld {
			observation.payload = originalPayload
		}
		return observation, nil
	}
	for _, getType := range []func() uintptr{f.urlType, f.dataType} {
		t := getType()
		if err := ctx.Err(); err != nil {
			return contextScalarObservation{}, err
		}
		if kind == t {
			observation.payload.status = scalarObserved
			return observation, nil
		}
	}
	return observation, nil
}
