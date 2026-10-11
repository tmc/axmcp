package appstate

import (
	"context"
	"runtime"
	"unicode/utf8"
	"unsafe"

	cf "github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

// ContextTitle preserves the distinction between absent and present-empty title
// metadata. Text is empty when Present is false.
type ContextTitle struct {
	Text    string
	Present bool
}

type contextCGTitle struct {
	ContextTitle
	layer        int64
	layerPresent bool
}

var contextTitleCopy = axuiautomation.AXUIElementCopyAttributeValue
var contextTitleRead = readContextTitle

func readContextTitle(ctx context.Context, ref uintptr, windowID uint32, pid int32, bundleID string) (title ContextTitle, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			title, err = ContextTitle{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return ContextTitle{}, err
	}
	f, loadErr := loadContextTitleFunctions()
	var cgTitle contextCGTitle
	if loadErr == nil {
		cgTitle, err = f.read(ctx, windowID, pid)
		if err != nil {
			return ContextTitle{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return ContextTitle{}, err
	}
	return resolveContextTitle(ctx, cgTitle, bundleID, func() (ContextTitle, error) {
		return readAXContextTitle(ctx, ref)
	}, func() int64 { return int64(f.level(18)) })
}

func resolveContextTitle(ctx context.Context, cgTitle contextCGTitle, bundleID string, ax func() (ContextTitle, error), desktopLevel func() int64) (title ContextTitle, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			title, err = ContextTitle{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return ContextTitle{}, err
	}
	title = cgTitle.ContextTitle
	if !title.Present {
		title, err = ax()
		if e := ctx.Err(); e != nil {
			return ContextTitle{}, e
		}
		if err != nil {
			return ContextTitle{}, err
		}
	}
	if title.Text == "" && cgTitle.layerPresent && bundleID == "com.apple.finder" {
		level := desktopLevel()
		if err := ctx.Err(); err != nil {
			return ContextTitle{}, err
		}
		if cgTitle.layer == level {
			return ContextTitle{Text: "Desktop", Present: true}, nil
		}
	}
	return title, nil
}

// readAXContextTitle replaces the existing metadata AXTitle read. It keeps the
// caller's window timeout and never changes the tree's independent title reads.
func readAXContextTitle(ctx context.Context, ref uintptr) (title ContextTitle, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			title, err = ContextTitle{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return ContextTitle{}, err
	}
	lib, err := cfhandle.Open()
	if err != nil {
		return ContextTitle{}, ErrContextTreeUnavailable
	}
	key := cf.CFStringCreateWithCString(0, "AXTitle", cf.CFStringEncoding(cf.KCFStringEncodingUTF8))
	if key == 0 {
		return ContextTitle{}, nil
	}
	defer lib.Release(uintptr(key))
	if err := ctx.Err(); err != nil {
		return ContextTitle{}, err
	}
	var value uintptr
	status := contextTitleCopy(ref, uintptr(key), &value)
	defer lib.Release(value)
	if err := ctx.Err(); err != nil {
		return ContextTitle{}, err
	}
	if status != 0 || value == 0 {
		return ContextTitle{}, nil
	}
	text, present, err := roleDescriptionString(ctx, value)
	return ContextTitle{Text: text, Present: present}, err
}

func (f *contextTitleFunctions) read(ctx context.Context, windowID uint32, pid int32) (title contextCGTitle, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			title, err = contextCGTitle{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return contextCGTitle{}, err
	}
	if windowID == 0 || pid <= 0 {
		return contextCGTitle{}, ErrContextTargetChanged
	}
	// Window IDs are opaque pointer bit patterns, not CF objects. Nil callbacks
	// prevent CoreFoundation from retaining/releasing these integer tokens.
	ids := [1]uintptr{uintptr(windowID)}
	array := f.arrayCreate(0, unsafe.Pointer(&ids[0]), 1, nil)
	runtime.KeepAlive(ids)
	if array == 0 {
		return contextCGTitle{}, ErrContextTreeUnavailable
	}
	defer f.release(array)
	if err := ctx.Err(); err != nil {
		return contextCGTitle{}, err
	}
	descriptions := f.descriptions(array)
	if descriptions == 0 {
		return contextCGTitle{}, nil
	}
	defer f.release(descriptions)
	if err := ctx.Err(); err != nil {
		return contextCGTitle{}, err
	}
	return f.parse(ctx, descriptions, windowID, pid)
}

func (f *contextTitleFunctions) parse(ctx context.Context, descriptions uintptr, windowID uint32, pid int32) (title contextCGTitle, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			title, err = contextCGTitle{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return contextCGTitle{}, err
	}
	arrayType := f.typeID(descriptions)
	if err := ctx.Err(); err != nil {
		return contextCGTitle{}, err
	}
	if arrayType != f.arrayType() {
		return contextCGTitle{}, ErrContextTreeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return contextCGTitle{}, err
	}
	count := f.arrayCount(descriptions)
	if err := ctx.Err(); err != nil {
		return contextCGTitle{}, err
	}
	if count == 0 {
		return contextCGTitle{}, nil
	}
	if count != 1 {
		return contextCGTitle{}, ErrContextTreeUnavailable
	}
	dictionary := f.arrayValue(descriptions, 0)
	if err := ctx.Err(); err != nil {
		return contextCGTitle{}, err
	}
	if dictionary == 0 || f.typeID(dictionary) != f.dictionaryType() {
		return contextCGTitle{}, ErrContextTreeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return contextCGTitle{}, err
	}
	var values [4]uintptr
	for i, name := range []string{"kCGWindowNumber", "kCGWindowOwnerPID", "kCGWindowName", "kCGWindowLayer"} {
		if err := ctx.Err(); err != nil {
			return contextCGTitle{}, err
		}
		data := []byte(name)
		key := f.stringCreate(0, unsafe.SliceData(data), len(data), uint32(cf.KCFStringEncodingUTF8), false)
		runtime.KeepAlive(data)
		if key == 0 {
			return contextCGTitle{}, ErrContextTreeUnavailable
		}
		if err := ctx.Err(); err != nil {
			f.release(key)
			return contextCGTitle{}, err
		}
		values[i] = f.dictionaryValue(dictionary, key)
		f.release(key)
		if err := ctx.Err(); err != nil {
			return contextCGTitle{}, err
		}
	}
	number, ok, err := f.number(ctx, values[0])
	if err != nil {
		return contextCGTitle{}, err
	}
	if err := ctx.Err(); err != nil {
		return contextCGTitle{}, err
	}
	owner, ownerOK, err := f.number(ctx, values[1])
	if err != nil {
		return contextCGTitle{}, err
	}
	if !ok || !ownerOK || number <= 0 || number > int64(^uint32(0)) || owner <= 0 || owner > 1<<31-1 {
		return contextCGTitle{}, ErrContextTreeUnavailable
	}
	if uint32(number) != windowID || int32(owner) != pid {
		return contextCGTitle{}, ErrContextTargetChanged
	}
	text, present, err := f.string(ctx, values[2])
	if err != nil {
		return contextCGTitle{}, err
	}
	title.ContextTitle = ContextTitle{Text: text, Present: present}
	title.layer, title.layerPresent, err = f.number(ctx, values[3])
	if err != nil {
		return contextCGTitle{}, err
	}
	return title, nil
}

func (f *contextTitleFunctions) number(ctx context.Context, value uintptr) (int64, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if value == 0 {
		return 0, false, nil
	}
	typeID := f.typeID(value)
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if typeID != f.numberType() {
		return 0, false, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	floating := f.numberFloat(value)
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if floating {
		return 0, false, nil
	}
	var n int64
	ok := f.numberValue(value, cf.KCFNumberSInt64Type, unsafe.Pointer(&n))
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	return n, ok, nil
}

func (f *contextTitleFunctions) string(ctx context.Context, value uintptr) (text string, present bool, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			text, present, err = "", false, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if value == 0 {
		return "", false, nil
	}
	typeID := f.typeID(value)
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if typeID != f.stringType() {
		return "", false, nil
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	length := f.stringLength(value)
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if length < 0 {
		return "", false, nil
	}
	if length > roleDescriptionLimit {
		return "", false, ErrCaptureResourceLimit
	}
	if length == 0 {
		return "", true, nil
	}
	var used int
	span := cf.CFRange{Length: length}
	converted := f.stringBytes(value, span, uint32(cf.KCFStringEncodingUTF8), 0, false, nil, 0, &used)
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if converted != length || used <= 0 {
		return "", false, nil
	}
	if used > roleDescriptionLimit {
		return "", false, ErrCaptureResourceLimit
	}
	data := make([]byte, used)
	converted = f.stringBytes(value, span, uint32(cf.KCFStringEncodingUTF8), 0, false, unsafe.SliceData(data), len(data), &used)
	runtime.KeepAlive(data)
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	if converted != length || used != len(data) || !utf8.Valid(data) {
		return "", false, nil
	}
	return string(data), true, nil
}
