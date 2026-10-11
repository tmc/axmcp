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

func captureContextDate(ctx context.Context, ref, value uintptr, lib *cfhandle.Library) (text string, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			text, err = "", e
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f, e := loadContextDateFunctions()
	if e != nil {
		return "", nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	policy := 2
	key := corefoundation.CFStringCreateWithCString(0, "AXDateTimeComponents", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	if key != 0 {
		defer lib.Release(uintptr(key))
		if err := ctx.Err(); err != nil {
			return "", err
		}
		var components uintptr
		status := contextDateCopy(ref, uintptr(key), &components)
		defer lib.Release(components)
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if status == 0 && components != 0 {
			integer, present, e := f.components(ctx, components)
			if e != nil {
				return "", e
			}
			if present {
				if integer < 0 {
					return "", ErrContextTreeUnavailable
				}
				policy = contextDatePolicy(integer)
			}
		}
	}
	return f.format(ctx, value, policy)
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

func (f *contextDateFunctions) format(ctx context.Context, date uintptr, policy int) (text string, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			text, err = "", e
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := f.poolPush()
	defer f.poolPop(pool)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	allocated := f.object(f.formatterClass, f.alloc)
	if allocated == 0 {
		return "", nil
	}
	// init consumes the allocated receiver, including replacement and nil results.
	if err := ctx.Err(); err != nil {
		f.void(allocated, f.releaseSelector)
		return "", err
	}
	formatter := f.object(allocated, f.init)
	if formatter != 0 {
		defer f.void(formatter, f.releaseSelector)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if formatter == 0 {
		return "", nil
	}
	if policy == 3 {
		bytes := []byte("MMMM yyyy")
		pattern := f.stringCreate(0, unsafe.SliceData(bytes), len(bytes), uint32(corefoundation.KCFStringEncodingUTF8), false)
		runtime.KeepAlive(bytes)
		if pattern != 0 {
			defer f.release(pattern)
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if pattern == 0 {
			return "", nil
		}
		f.voidArg(formatter, f.setFormat, pattern)
		if err := ctx.Err(); err != nil {
			return "", err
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
			return "", err
		}
		f.integerArg(formatter, f.setTime, timeStyle)
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	result := f.objectArg(formatter, f.fromDate, date)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return f.string(ctx, result)
}

func (f *contextDateFunctions) string(ctx context.Context, value uintptr) (text string, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			text, err = "", e
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if value == 0 {
		return "", nil
	}
	kind := f.typeID(value)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	stringType := f.getStringType()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if kind != stringType {
		return "", nil
	}
	length := f.stringLength(value)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if length < 0 || length > 16384 {
		return "", nil
	}
	if length == 0 {
		return "", nil
	}
	buffer := make([]byte, length*4)
	var used int
	converted := f.stringBytes(value, corefoundation.CFRange{Length: corefoundation.CFIndex(length)}, uint32(corefoundation.KCFStringEncodingUTF8), 0, false, unsafe.SliceData(buffer), len(buffer), &used)
	runtime.KeepAlive(buffer)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if converted != length || used <= 0 || used > len(buffer) || used > 65536 || !utf8.Valid(buffer[:used]) {
		return "", nil
	}
	return string(buffer[:used]), nil
}
