package appstate

import (
	"context"
	"runtime"
	"unicode/utf8"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

var contextDateCopy = axuiautomation.AXUIElementCopyAttributeValue

func captureContextDate(ctx context.Context, ref, value uintptr, lib *cfhandle.Library) (string, error) {
	p, err := captureContextDateObservation(ctx, ref, value, lib)
	return p.text, err
}

// contextDateComponentsCopy transfers every nonzero copied output, even on error.
// It reads ordinary AXDateTimeComponents, never AXValue.
type contextDateComponentsCopy func(context.Context, uintptr) (uintptr, int32, error)

func captureContextDateObservation(ctx context.Context, ref, value uintptr, lib *cfhandle.Library) (contextOptionalPayload, error) {
	return captureContextDateObservationWithCopy(ctx, ref, value, lib, nil)
}

func captureContextDateObservationWithCopy(ctx context.Context, ref, value uintptr, lib *cfhandle.Library, copy contextDateComponentsCopy) (payload contextOptionalPayload, err error) {
	return captureContextDateObservationWithStatus(ctx, ref, value, lib, copy, func(status int32) bool { return status == 0 })
}

func captureContextDateObservationWithStatus(ctx context.Context, ref, value uintptr, lib *cfhandle.Library, copy contextDateComponentsCopy, accepted func(int32) bool) (payload contextOptionalPayload, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			payload, err = contextOptionalPayload{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarUnavailable}, err
	}
	f, e := loadContextDateFunctions()
	if e != nil {
		return contextOptionalPayload{status: scalarUnavailable}, nil
	}
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarUnavailable}, err
	}

	if copy == nil {
		copy = func(ctx context.Context, ref uintptr) (components uintptr, status int32, err error) {
			key := corefoundation.CFStringCreateWithCString(0, "AXDateTimeComponents", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(key))
			if key == 0 {
				return 0, int32(contextAXNoValue), nil
			}
			if err = ctx.Err(); err != nil {
				return
			}
			status = int32(contextDateCopy(ref, uintptr(key), &components))
			return
		}
	}
	policy := 2
	components, status, e := copy(ctx, ref)
	defer lib.Release(components)
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarUnavailable}, err
	}
	if e != nil {
		return contextOptionalPayload{status: scalarUnavailable}, e
	}
	if accepted(status) && components != 0 {
		integer, present, e := f.components(ctx, components)
		if e != nil {
			return contextOptionalPayload{status: scalarUnavailable}, e
		}
		if present {
			if integer < 0 {
				return contextOptionalPayload{status: scalarUnavailable}, ErrContextTreeUnavailable
			}
			policy = contextDatePolicy(integer)
		}
	}

	return f.formatObservation(ctx, value, policy)
}

func contextDatePolicy(components int64) int {
	switch components {
	case 0x0c, 0x0e:
		return 1
	case 0xc0:
		return 3
	case 0xe0:
		return 0
	default:
		return 2
	}
}

// components follows the bounded ordinary-number policy qualified against the
// retained Swift Int oracle. It does not coerce exceptional AX objects.
func (f *contextDateFunctions) components(ctx context.Context, value uintptr) (integer int64, present bool, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			integer, present, err = 0, false, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	kind := f.typeID(value)
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	booleanType := f.getBooleanType()
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if kind == booleanType {
		b := f.booleanValue(value)
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		if b {
			return 1, true, nil
		}
		return 0, true, nil
	}
	numberType := f.getNumberType()
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if kind != numberType {
		return 0, false, nil
	}
	ok := f.numberValue(value, int(corefoundation.KCFNumberSInt64Type), &integer)
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if !ok {
		return 0, false, nil
	}
	representation := f.bytes(value, f.objCType)
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if representation == nil {
		return 0, false, nil
	}
	encoding := unsafe.Slice(representation, 2)
	if encoding[1] != 0 {
		return 0, false, nil
	}
	switch encoding[0] {
	case 'C', 'S', 'I', 'L', 'Q':
		if integer < 0 {
			return 0, false, nil
		}
	case 'c', 's', 'i', 'l', 'q', 'f', 'd':
	default:
		return 0, false, nil
	}
	return integer, true, nil
}

func (f *contextDateFunctions) format(ctx context.Context, date uintptr, policy int) (string, error) {
	p, err := f.formatObservation(ctx, date, policy)
	return p.text, err
}
func (f *contextDateFunctions) formatObservation(ctx context.Context, date uintptr, policy int) (payload contextOptionalPayload, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			payload, err = contextOptionalPayload{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarUnavailable}, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := f.poolPush()
	defer f.poolPop(pool)
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarUnavailable}, err
	}
	allocated := f.object(f.formatterClass, f.alloc)
	if allocated == 0 {
		return contextOptionalPayload{status: scalarUnavailable}, nil
	}
	// init consumes the allocated receiver, including replacement and nil results.
	if err := ctx.Err(); err != nil {
		f.void(allocated, f.releaseSelector)
		return contextOptionalPayload{status: scalarUnavailable}, err
	}
	formatter := f.object(allocated, f.init)
	if formatter != 0 {
		defer f.void(formatter, f.releaseSelector)
	}
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarUnavailable}, err
	}
	if formatter == 0 {
		return contextOptionalPayload{status: scalarUnavailable}, nil
	}
	if policy == 3 {
		bytes := []byte("MMMM yyyy")
		pattern := f.stringCreate(0, unsafe.SliceData(bytes), len(bytes), uint32(corefoundation.KCFStringEncodingUTF8), false)
		runtime.KeepAlive(bytes)
		if pattern != 0 {
			defer f.release(pattern)
		}
		if err := ctx.Err(); err != nil {
			return contextOptionalPayload{status: scalarUnavailable}, err
		}
		if pattern == 0 {
			return contextOptionalPayload{status: scalarUnavailable}, nil
		}
		f.voidArg(formatter, f.setFormat, pattern)
		if err := ctx.Err(); err != nil {
			return contextOptionalPayload{status: scalarUnavailable}, err
		}
	} else {
		dateStyle, timeStyle := 1, 1
		if policy == 0 {
			timeStyle = 0
		}
		if policy == 1 {
			dateStyle = 0
		}
		f.integerArg(formatter, f.setDate, dateStyle)
		if err := ctx.Err(); err != nil {
			return contextOptionalPayload{status: scalarUnavailable}, err
		}
		f.integerArg(formatter, f.setTime, timeStyle)
		if err := ctx.Err(); err != nil {
			return contextOptionalPayload{status: scalarUnavailable}, err
		}
	}
	result := f.objectArg(formatter, f.fromDate, date)
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarUnavailable}, err
	}
	return f.stringObservation(ctx, result)
}

func (f *contextDateFunctions) string(ctx context.Context, value uintptr) (string, error) {
	p, err := f.stringObservation(ctx, value)
	return p.text, err
}
func (f *contextDateFunctions) stringObservation(ctx context.Context, value uintptr) (payload contextOptionalPayload, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			payload, err = contextOptionalPayload{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarInvalid}, err
	}
	if value == 0 {
		return contextOptionalPayload{status: scalarUnavailable}, nil
	}
	kind := f.typeID(value)
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarInvalid}, err
	}
	stringType := f.getStringType()
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarInvalid}, err
	}
	if kind != stringType {
		return contextOptionalPayload{status: scalarInvalid}, nil
	}
	length := f.stringLength(value)
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarInvalid}, err
	}
	if length < 0 || length > 16384 {
		return contextOptionalPayload{status: scalarInvalid}, nil
	}
	if length == 0 {
		return contextOptionalPayload{present: true, status: scalarObserved}, nil
	}
	buffer := make([]byte, length*4)
	var used int
	converted := f.stringBytes(value, corefoundation.CFRange{Length: corefoundation.CFIndex(length)}, uint32(corefoundation.KCFStringEncodingUTF8), 0, false, unsafe.SliceData(buffer), len(buffer), &used)
	runtime.KeepAlive(buffer)
	if err := ctx.Err(); err != nil {
		return contextOptionalPayload{status: scalarInvalid}, err
	}
	if converted != length || used <= 0 || used > len(buffer) || used > 65536 || !utf8.Valid(buffer[:used]) {
		return contextOptionalPayload{status: scalarInvalid}, nil
	}
	return contextOptionalPayload{text: string(buffer[:used]), present: true, status: scalarObserved}, nil
}
