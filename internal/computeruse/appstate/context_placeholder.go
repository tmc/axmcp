package appstate

import (
	"context"
	"fmt"

	"github.com/ebitengine/purego"
	"github.com/tmc/apple/objc"
)

type contextPlaceholderKind uint8

const (
	contextPlaceholderUnavailable contextPlaceholderKind = iota
	contextPlaceholderNull
	contextPlaceholderAXError
)

// A placeholder is a fact about a borrowed object, not an AX producer status.
type contextPlaceholder struct {
	kind      contextPlaceholderKind
	errorCode int32
}

// Cached conversions suppress ordinary failures. Live conversions preserve the
// source throw distinction; the owning reader decides whether to catch it.
func (p contextPlaceholder) sourceThrow(live bool) bool {
	return live && (p.kind == contextPlaceholderNull || p.kind == contextPlaceholderAXError && p.errorCode != -25212)
}

type contextPlaceholderFunctions struct {
	scalar    *contextScalarObservationFunctions
	ax        *nativeAXFunctions
	nullClass uintptr
}

func newContextPlaceholderFunctions(ctx context.Context, scalar *contextScalarObservationFunctions, ax *nativeAXFunctions, spend func(context.Context, int) error) (*contextPlaceholderFunctions, error) {
	return openContextPlaceholderFunctions(ctx, contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}, contextPlaceholderObjectSlot, scalar, ax, spend)
}

// contextPlaceholderObjectSlot reads only a checked Dlsym native variable.
// The address is never Go memory or a native function pointer.
func contextPlaceholderObjectSlot(address uintptr) uintptr {
	return objc.ValueAt[uintptr](address)
}

func placeholderStep(ctx context.Context, spend func(context.Context, int) error) error {
	if ctx == nil || spend == nil {
		return ErrContextTreeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := spend(ctx, 1); err != nil {
		return err
	}
	return ctx.Err()
}

func openContextPlaceholderFunctions(ctx context.Context, loader contextTitleLoader, slot func(uintptr) uintptr, scalar *contextScalarObservationFunctions, ax *nativeAXFunctions, spend func(context.Context, int) error) (out *contextPlaceholderFunctions, err error) {
	if ctx == nil {
		return nil, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			out, err = nil, e
		}
	}()
	if loader.open == nil || loader.symbol == nil || loader.close == nil || scalar == nil || scalar.typeID == nil || scalar.nullType == nil || scalar.retain == nil || scalar.release == nil || scalar.objectClass == nil || ax == nil || ax.valueType == nil || ax.valueKind == nil || ax.valueError == nil || slot == nil {
		return nil, ErrContextTreeUnavailable
	}
	if err = placeholderStep(ctx, spend); err != nil {
		return nil, err
	}
	h, err := loader.open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("open placeholder: %w", err)
	}
	if h == 0 {
		return nil, ErrContextTreeUnavailable
	}
	// The existing scalar table keeps CoreFoundation loaded. This temporary
	// symbol lookup owns no callbacks or object lifetime beyond initialization.
	defer loader.close(h)
	if err = placeholderStep(ctx, spend); err != nil {
		return nil, err
	}
	address, err := loader.symbol(h, "kCFNull")
	if err != nil {
		return nil, fmt.Errorf("find null placeholder: %w", err)
	}
	if address == 0 {
		return nil, ErrContextTreeUnavailable
	}
	if err = placeholderStep(ctx, spend); err != nil {
		return nil, err
	}
	value := slot(address)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if value == 0 {
		return nil, ErrContextTreeUnavailable
	}
	if err = placeholderStep(ctx, spend); err != nil {
		return nil, err
	}
	retained := scalar.retain(value)
	if retained != 0 {
		defer scalar.release(retained)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if retained != value {
		return nil, ErrContextTreeUnavailable
	}
	if err = placeholderStep(ctx, spend); err != nil {
		return nil, err
	}
	kind := scalar.typeID(value)
	if err = placeholderStep(ctx, spend); err != nil {
		return nil, err
	}
	nullType := scalar.nullType()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if kind == 0 || kind != nullType {
		return nil, ErrContextTreeUnavailable
	}
	if err = placeholderStep(ctx, spend); err != nil {
		return nil, err
	}
	class := scalar.objectClass(value)
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if class == 0 {
		return nil, ErrContextTreeUnavailable
	}
	return &contextPlaceholderFunctions{scalar: scalar, ax: ax, nullClass: class}, nil
}

func (f *contextPlaceholderFunctions) classify(ctx context.Context, raw uintptr, spend func(context.Context, int) error) (out contextPlaceholder, err error) {
	if ctx == nil {
		return out, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			out, err = contextPlaceholder{}, e
		}
		if err != nil {
			out = contextPlaceholder{}
		}
	}()
	if err = placeholderStep(ctx, spend); err != nil {
		return out, err
	}
	if f == nil || f.scalar == nil || f.ax == nil || f.nullClass == 0 || raw == 0 || f.scalar.typeID == nil || f.scalar.nullType == nil || f.scalar.objectClass == nil || f.ax.valueType == nil || f.ax.valueKind == nil || f.ax.valueError == nil {
		return out, nil
	}
	kind := f.scalar.typeID(raw)
	if kind == 0 {
		return out, nil
	}
	if err = placeholderStep(ctx, spend); err != nil {
		return out, err
	}
	nullType := f.scalar.nullType()
	if err = ctx.Err(); err != nil {
		return out, err
	}
	if kind == nullType {
		if err = placeholderStep(ctx, spend); err != nil {
			return out, err
		}
		class := f.scalar.objectClass(raw)
		if class == f.nullClass {
			out.kind = contextPlaceholderNull
		}
		return out, nil
	}
	if err = placeholderStep(ctx, spend); err != nil {
		return out, err
	}
	valueType := f.ax.valueType()
	if err = ctx.Err(); err != nil {
		return out, err
	}
	if kind != valueType {
		return out, nil
	}
	if err = placeholderStep(ctx, spend); err != nil {
		return out, err
	}
	valueKind := f.ax.valueKind(raw)
	if err = ctx.Err(); err != nil {
		return out, err
	}
	if valueKind != 5 {
		return out, nil
	}
	if err = placeholderStep(ctx, spend); err != nil {
		return out, err
	}
	var code int32
	ok := f.ax.valueError(raw, 5, &code)
	if ok != 0 {
		out = contextPlaceholder{kind: contextPlaceholderAXError, errorCode: code}
	}
	return out, nil
}
