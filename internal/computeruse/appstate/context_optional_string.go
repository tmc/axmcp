package appstate

import (
	"context"
	"strings"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

type contextStringRead struct {
	text        string
	observation contextOptionalPayload
}

var contextOptionalStringKey = func(name string) uintptr {
	return uintptr(corefoundation.CFStringCreateWithCString(0, name, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8)))
}

// readContextOptionalString replaces one required title/description query.
// The caller sets the existing grouped AX timeout. The observation owns no CF
// handles and retains full text separately from the legacy first-NUL projection.
func readContextOptionalString(ctx context.Context, ref uintptr, name string, lib *cfhandle.Library) (result contextStringRead, err error) {
	if ctx == nil {
		return result, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			result, err = contextStringRead{}, e
		}
	}()
	if err = ctx.Err(); err != nil {
		return
	}
	if name != "AXTitle" && name != "AXDescription" {
		return result, ErrContextTreeUnavailable
	}
	result.observation.status = scalarUnavailable
	if ref == 0 || lib == nil {
		return
	}
	key := contextOptionalStringKey(name)
	defer lib.Release(key)
	if err = ctx.Err(); err != nil {
		return
	}
	if key == 0 {
		return
	}
	var value uintptr
	status := contextStringCopy(ref, key, &value)
	// Copy ownership applies even when the provider returns an AX error.
	defer lib.Release(value)
	if err = ctx.Err(); err != nil {
		return
	}
	return decodeContextOptionalString(ctx, value, int32(status))
}

// decodeContextOptionalString borrows value; it neither copies nor releases it.
func decodeContextOptionalString(ctx context.Context, value uintptr, status int32) (result contextStringRead, err error) {
	loadAXBindings()
	if ctx == nil {
		return result, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			result, err = contextStringRead{}, e
		}
	}()
	if err = ctx.Err(); err != nil {
		return
	}
	result.observation.status = scalarUnavailable
	if status == int32(contextAXNoValue) || status == int32(contextAXAttributeUnsupported) || status == 0 && value == 0 {
		result.observation.status = scalarObserved
		return
	}
	if status != 0 || contextCFTypeID == nil {
		return
	}
	kind := contextCFTypeID(value)
	if err = ctx.Err(); err != nil {
		return
	}
	stringType := uintptr(corefoundation.CFStringGetTypeID())
	if err = ctx.Err(); err != nil {
		return
	}
	result.observation.status = scalarInvalid
	if kind != stringType {
		return
	}
	text, present, e := roleDescriptionString(ctx, value)
	if e != nil {
		return contextStringRead{}, e
	}
	if !present {
		return
	}
	result.observation = contextOptionalPayload{text: text, present: true, status: scalarObserved}
	result.text = text
	if i := strings.IndexByte(text, 0); i >= 0 {
		result.text = text[:i]
	}
	return result, ctx.Err()
}
