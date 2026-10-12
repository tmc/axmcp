package appstate

import (
	"context"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	cf "github.com/tmc/apple/corefoundation"
)

// Only geometry value conversion lives here. Shared AX acquisition bindings
// supply count, whole/subset Copy and the AX receiver type to the reader.
type nativeChildGeometryFunctions struct {
	intersects func(cf.CGRect, cf.CGRect) bool
	inset      func(cf.CGRect, float64, float64) cf.CGRect
	typeID     func(uintptr) uintptr
	valueType  func() uintptr
	valueKind  func(uintptr) int32
	value      func(uintptr, int32, unsafe.Pointer) bool
}

var loadNativeChildGeometryFunctions = sync.OnceValues(func() (*nativeChildGeometryFunctions, error) {
	return openNativeChildGeometryFunctions(contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose})
})

func openNativeChildGeometryFunctions(loader contextTitleLoader) (_ *nativeChildGeometryFunctions, err error) {
	f := new(nativeChildGeometryFunctions)
	var handles []uintptr
	defer func() {
		if err != nil {
			for i := len(handles) - 1; i >= 0; i-- {
				_ = loader.close(handles[i])
			}
		}
	}()
	for _, group := range []struct {
		path     string
		bindings []struct {
			name   string
			target any
		}
	}{
		{"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", []struct {
			name   string
			target any
		}{{"CFGetTypeID", &f.typeID}}},
		{"/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", []struct {
			name   string
			target any
		}{{"AXValueGetTypeID", &f.valueType}, {"AXValueGetType", &f.valueKind}, {"AXValueGetValue", &f.value}}},
		{"/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", []struct {
			name   string
			target any
		}{{"CGRectIntersectsRect", &f.intersects}, {"CGRectInset", &f.inset}}},
	} {
		h, e := loader.open(group.path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if e != nil {
			return nil, fmt.Errorf("open child geometry: %w", e)
		}
		if h == 0 {
			return nil, fmt.Errorf("open child geometry: zero handle")
		}
		handles = append(handles, h)
		for _, b := range group.bindings {
			if e := bindContextTitleFunction(loader, h, b.name, b.target); e != nil {
				return nil, e
			}
		}
	}
	return f, nil
}
func (f *nativeChildGeometryFunctions) rectangle(ctx context.Context, raw uintptr, kind int) (out nativeChildRect, present bool, err error) {
	if ctx == nil {
		return out, false, ErrContextTreeUnavailable
	}
	if err = ctx.Err(); err != nil {
		return
	}
	if f == nil || raw == 0 || kind < 1 || kind > 3 {
		return out, false, ErrContextTreeUnavailable
	}
	if f.typeID(raw) != f.valueType() || f.valueKind(raw) != int32(kind) {
		return out, false, ctx.Err()
	}
	var words [4]float64
	present = f.value(raw, int32(kind), unsafe.Pointer(&words[0]))
	if err = ctx.Err(); err != nil {
		return nativeChildRect{}, false, err
	}
	if !present {
		return out, false, nil
	}
	switch kind {
	case 1:
		out.x, out.y = words[0], words[1]
	case 2:
		out.width, out.height = words[0], words[1]
	case 3:
		out = nativeChildRect{words[0], words[1], words[2], words[3]}
	}
	return
}
func nativeChildArrayCount(ctx context.Context, raw uintptr, f *contextTitleFunctions) (int, error) {
	if ctx == nil {
		return 0, ErrContextTreeUnavailable
	}
	if e := ctx.Err(); e != nil {
		return 0, e
	}
	if f == nil || raw == 0 || f.typeID(raw) != f.arrayType() {
		return 0, ErrContextTreeUnavailable
	}
	n := f.arrayCount(raw)
	if e := ctx.Err(); e != nil {
		return 0, e
	}
	if n < 0 {
		return 0, ErrContextTreeUnavailable
	}
	return n, nil
}
func nativeChildArray(ctx context.Context, raw uintptr, limit int, f *contextTitleFunctions, receiverType uintptr) ([]uintptr, int, error) {
	n, e := nativeChildArrayCount(ctx, raw, f)
	if e != nil {
		return nil, 0, e
	}
	if limit <= 0 || n > limit {
		return nil, n, ErrCaptureResourceLimit
	}
	if receiverType == 0 {
		return nil, n, ErrContextTreeUnavailable
	}
	refs := make([]uintptr, 0, n)
	for i := 0; i < n; i++ {
		if e := ctx.Err(); e != nil {
			return nil, n, e
		}
		ref := f.arrayValue(raw, i)
		// The source compactMap can drop failed conversions. Our complete-candidate
		// admission rejects foreign members instead of silently hiding their loss.
		if ref == 0 || f.typeID(ref) != receiverType {
			return nil, n, ErrContextTreeUnavailable
		}
		refs = append(refs, ref)
	}
	return refs, n, ctx.Err()
}

// This constructor loads checked tables but performs no AX provider operation.
// The returned adapter is private and remains disconnected from capture.
func newNativeChildReader(lease *nativeLease, tx *nativeLeaseTransaction, fresh nativeLeaseFreshAcquire) (*nativeChildReader, error) {
	if lease == nil || tx == nil || tx.lease != lease {
		return nil, ErrContextTreeUnavailable
	}
	if e := lease.check(lease.ctx); e != nil {
		return nil, e
	}
	f, e := loadContextTitleFunctions()
	if e != nil {
		return nil, e
	}
	g, e := loadNativeChildGeometryFunctions()
	if e != nil {
		return nil, e
	}
	ax, e := loadNativeAXFunctions()
	if e != nil {
		return nil, e
	}
	return nativeChildReaderWithFunctions(lease, tx, fresh, f, g, ax), nil
}
func nativeChildReaderWithFunctions(l *nativeLease, tx *nativeLeaseTransaction, fresh nativeLeaseFreshAcquire, f *contextTitleFunctions, g *nativeChildGeometryFunctions, ax *nativeAXFunctions) *nativeChildReader {
	r := &nativeChildReader{lease: l, tx: tx, fresh: fresh}
	r.f.prepare = func(ctx context.Context, ref uintptr) error { return l.check(ctx) }
	r.f.count = func(ctx context.Context, ref uintptr, key string) (int64, int32, error) {
		k, e := nativeChildKey(ctx, l, f, key)
		if e != nil {
			return 0, 0, e
		}
		defer f.release(k)
		if e := nativeChildPrepareAX(ctx, l, ref, ax.timeout); e != nil {
			return 0, 0, e
		}
		var n int
		status := ax.count(ref, k, &n)
		return int64(n), status, nil
	}
	r.f.copy = func(ctx context.Context, ref uintptr, key string) (uintptr, int32, error) {
		k, e := nativeChildKey(ctx, l, f, key)
		if e != nil {
			return 0, 0, e
		}
		defer f.release(k)
		if e := nativeChildPrepareAX(ctx, l, ref, ax.timeout); e != nil {
			return 0, 0, e
		}
		var out uintptr
		status := ax.value(ref, k, &out)
		return out, status, nil
	}
	r.f.subset = func(ctx context.Context, ref uintptr, key string, index, max int) (uintptr, int32, error) {
		k, e := nativeChildKey(ctx, l, f, key)
		if e != nil {
			return 0, 0, e
		}
		defer f.release(k)
		if e := nativeChildPrepareAX(ctx, l, ref, ax.timeout); e != nil {
			return 0, 0, e
		}
		var out uintptr
		status := ax.values(ref, k, index, max, &out)
		return out, status, nil
	}
	r.f.arrayCount = func(ctx context.Context, raw uintptr) (int, error) { return nativeChildArrayCount(ctx, raw, f) }
	r.f.array = func(ctx context.Context, raw uintptr, max int) ([]uintptr, int, error) {
		return nativeChildArray(ctx, raw, max, f, ax.elementType())
	}
	r.f.rect = g.rectangle
	return r
}
func nativeChildKey(ctx context.Context, l *nativeLease, f *contextTitleFunctions, key string) (uintptr, error) {
	if len(key) == 0 || len(key) > 1024 {
		return 0, ErrContextTreeUnavailable
	}
	if e := l.spend(ctx, len(key)+1); e != nil {
		return 0, e
	}
	b := []byte(key)
	ref := f.stringCreate(0, &b[0], len(b), uint32(cf.KCFStringEncodingUTF8), false)
	if e := l.check(ctx); e != nil {
		if ref != 0 {
			f.release(ref)
		}
		return 0, e
	}
	if ref == 0 {
		return 0, ErrContextTreeUnavailable
	}
	return ref, nil
}
func nativeChildPrepareAX(ctx context.Context, l *nativeLease, ref uintptr, timeout func(uintptr, float32) int32) error {
	if e := l.check(ctx); e != nil {
		return e
	}
	deadline, ok := ctx.Deadline()
	if d, yes := l.ctx.Deadline(); yes && (!ok || d.Before(deadline)) {
		deadline, ok = d, true
	}
	if !ok || ref == 0 || timeout == nil {
		return ErrContextTreeUnavailable
	}
	if e := l.spend(ctx, 1); e != nil {
		return e
	}
	if e := l.authorizeAX(ctx); e != nil {
		return e
	}
	seconds, valid := nativeContextTimeout(time.Until(deadline).Seconds())
	if !valid {
		return context.DeadlineExceeded
	}
	status := timeout(ref, seconds)
	if e := l.check(ctx); e != nil {
		return e
	}
	if status != 0 {
		return ErrContextTreeUnavailable
	}
	if e := l.spend(ctx, 1); e != nil {
		return e
	}
	return l.authorizeAX(ctx)
}
