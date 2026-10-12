package appstate

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
)

// The original URL remains lease-owned. Only copied metadata and final display
// leave this component; default native configuration has no URL length caps.
type nativeURLLexical struct {
	metadata string
	detail   nativeOptionalString
}

func (l *nativeLease) url(ctx context.Context, value uintptr, role string) (out nativeURLLexical, err error) {
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			out = nativeURLLexical{}
		}
	}()
	if err = l.check(ctx); err != nil {
		return
	}
	if value == 0 {
		return out, nil
	}
	if err = l.spend(ctx, len(l.owned)); err != nil {
		return
	}
	if !slices.Contains(l.owned, value) {
		return out, ErrContextTreeUnavailable
	}
	f, err := loadContextURLFunctions()
	if err != nil {
		return out, err
	}
	return f.lexical(ctx, value, role, func(n int) error { return l.reserve(ctx, &l.text, n, l.limits.maxTextBytes) })
}

// lexical performs no acquisition. charge is the caller's cumulative ledger;
// failed/canceled work discards output but never refunds its consumed budget.
func (f *contextURLFunctions) lexical(ctx context.Context, value uintptr, role string, charge func(int) error) (out nativeURLLexical, err error) {
	if ctx == nil || f == nil || charge == nil {
		return out, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			err = e
		}
		if err != nil {
			out = nativeURLLexical{}
		}
	}()
	if err = ctx.Err(); err != nil {
		return
	}
	if value == 0 {
		return
	}
	kind := f.typeID(value)
	if err = ctx.Err(); err != nil {
		return
	}
	urlType := f.urlType()
	if err = ctx.Err(); err != nil {
		return
	}
	if kind != urlType {
		return
	}
	if err = ctx.Err(); err != nil {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := f.poolPush()
	defer f.poolPop(pool)
	if err = ctx.Err(); err != nil {
		return
	}
	if !f.kindOf(value, f.isKind, f.urlClass) {
		return
	}
	if err = ctx.Err(); err != nil {
		return
	}
	absolute := f.object(value, f.absolute)
	if out.metadata, err = f.copyString(ctx, absolute, charge); err != nil {
		return
	}
	scheme := f.object(value, f.scheme)
	schemeText, err := f.copyString(ctx, scheme, charge)
	if err != nil {
		return out, err
	}
	if scheme == 0 || schemeText == "data" || schemeText == "webdoc" || role == "AXImage" {
		return
	}
	isFile := f.boolean(value, f.file)
	if err = ctx.Err(); err != nil {
		return
	}
	if isFile {
		// Even identical metadata/detail are two copied lexical fields.
		if err = charge(len(out.metadata)); err != nil {
			return
		}
		if err = ctx.Err(); err != nil {
			return
		}
		out.detail = nativeOptionalString{strings.Clone(out.metadata), true}
		return
	}
	allocated := f.object(f.componentsClass, f.alloc)
	if err = ctx.Err(); err != nil {
		if allocated != 0 {
			f.void(allocated, f.release)
		}
		return
	}
	if allocated == 0 {
		return out, ErrContextTreeUnavailable
	}
	// init consumes allocated, including nil and replacement results.
	components := f.initURL(allocated, f.init, value, false)
	if components != 0 {
		defer f.void(components, f.release)
	}
	if err = ctx.Err(); err != nil {
		return
	}
	if components == 0 {
		return
	}
	componentScheme := f.object(components, f.scheme)
	componentSchemeText, err := f.copyString(ctx, componentScheme, charge)
	if err != nil {
		return out, err
	}
	if componentSchemeText == "http" || componentSchemeText == "https" {
		f.setObject(components, f.setScheme, 0)
		if err = ctx.Err(); err != nil {
			return
		}
	}
	host := f.object(components, f.host)
	hostText, err := f.copyString(ctx, host, charge)
	if err != nil {
		return out, err
	}
	if strings.HasPrefix(hostText, "www.") {
		// Use the original NSString's exact ASCII prefix boundary. This is not a
		// URL parser and does not reconstitute the original relative/base URL.
		stripped := f.indexObject(host, f.substring, 4)
		if err = ctx.Err(); err != nil {
			return
		}
		if stripped == 0 {
			return out, ErrContextTreeUnavailable
		}
		f.setObject(components, f.setHost, stripped)
		if err = ctx.Err(); err != nil {
			return
		}
	}
	text := f.object(components, f.text)
	if err = ctx.Err(); err != nil {
		return
	}
	if text == 0 {
		return
	}
	display, err := f.copyString(ctx, text, charge)
	if err != nil {
		return out, err
	}
	if strings.HasPrefix(display, "//") {
		display = display[2:]
	}
	out.detail = nativeOptionalString{display, true}
	return
}

func (f *contextURLFunctions) copyString(ctx context.Context, value uintptr, charge func(int) error) (string, error) {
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
	stringType := f.stringType()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if kind != stringType {
		return "", ErrContextTreeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	length := f.stringLength(value)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// This allocation bound is application policy, independent of native URL caps.
	if length < 0 || length > 1<<20 {
		return "", ErrCaptureResourceLimit
	}
	if length == 0 {
		if err := charge(0); err != nil {
			return "", err
		}
		return "", ctx.Err()
	}
	var required int
	converted := f.stringBytes(value, corefoundation.CFRange{Length: corefoundation.CFIndex(length)}, uint32(corefoundation.KCFStringEncodingUTF8), 0, false, nil, 0, &required)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if converted != length || required < 1 || required > 1<<20 {
		return "", ErrCaptureResourceLimit
	}
	if err := charge(required); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	buffer := make([]byte, required)
	var used int
	converted = f.stringBytes(value, corefoundation.CFRange{Length: corefoundation.CFIndex(length)}, uint32(corefoundation.KCFStringEncodingUTF8), 0, false, unsafe.SliceData(buffer), len(buffer), &used)
	runtime.KeepAlive(buffer)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if converted != length || used < 1 || used != len(buffer) || !utf8.Valid(buffer[:used]) {
		return "", ErrContextTreeUnavailable
	}
	return string(buffer[:used]), nil
}
