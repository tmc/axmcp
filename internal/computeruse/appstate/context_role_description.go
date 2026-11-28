package appstate

import (
	"context"
	"unicode/utf8"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

const roleDescriptionLimit = 1 << 20

var roleDescriptionCopy = axuiautomation.AXUIElementCopyAttributeValue
var roleDescriptionBytes = corefoundation.CFStringGetBytes

// contextRoleDescription replaces one attribute read under the caller's grouped
// AX budget. Unavailable metadata is absent; excessive text fails the capture.
func contextRoleDescription(ctx context.Context, ref uintptr, lib *cfhandle.Library) (text string, present bool, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			text, present, err = "", false, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	key := corefoundation.CFStringCreateWithCString(0, "AXRoleDescription", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	if key == 0 {
		return "", false, nil
	}
	defer lib.Release(uintptr(key))
	var value uintptr
	status := roleDescriptionCopy(ref, uintptr(key), &value)
	defer lib.Release(value)
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if status != 0 || value == 0 {
		return "", false, nil
	}
	return roleDescriptionString(ctx, value)
}

func roleDescriptionString(ctx context.Context, value uintptr) (text string, present bool, err error) {
	loadAXBindings()
	defer func() {
		if e := ctx.Err(); e != nil {
			text, present, err = "", false, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if value == 0 || contextCFTypeID == nil || contextCFTypeID(value) != uintptr(corefoundation.CFStringGetTypeID()) {
		return "", false, nil
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	stringRef := corefoundation.CFStringRef(value)
	length := corefoundation.CFStringGetLength(stringRef)
	if length < 0 {
		return "", false, nil
	}
	if length > roleDescriptionLimit {
		return "", false, ErrCaptureResourceLimit
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if length == 0 {
		return "", true, nil
	}
	// A nil-buffer query counts the entire UTF-8 encoding before allocation.
	var used corefoundation.CFIndex
	span := corefoundation.CFRange{Length: length}
	encoding := corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8)
	converted := roleDescriptionBytes(stringRef, span, encoding, 0, false, nil, 0, &used)
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if converted != length || used <= 0 {
		return "", false, nil
	}
	if used > roleDescriptionLimit {
		return "", false, ErrCaptureResourceLimit
	}
	buffer := make([]byte, used)
	converted = roleDescriptionBytes(stringRef, span, encoding, 0, false, buffer, len(buffer), &used)
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if converted != length || used != len(buffer) || !utf8.Valid(buffer) {
		return "", false, nil
	}
	return string(buffer[:used]), true, nil
}
