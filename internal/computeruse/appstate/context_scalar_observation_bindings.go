package appstate

import (
	"context"
	"fmt"
	"math"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/tmc/apple/corefoundation"
)

type contextScalarClassCache struct {
	mu      sync.Mutex
	classes map[uintptr]bool
}
type contextScalarObservationFunctions struct {
	typeID                                                                     func(uintptr) uintptr
	booleanType, numberType, stringType, dateType, urlType, dataType, nullType func() uintptr
	booleanValue                                                               func(uintptr) bool
	numberDouble                                                               func(uintptr, int, *float64) bool
	numberInteger                                                              func(uintptr, int, *int64) bool
	numberFloat                                                                func(uintptr) bool
	createInteger                                                              func(uintptr, int, *int64) uintptr
	createDouble                                                               func(uintptr, int, *float64) uintptr
	retain                                                                     func(uintptr) uintptr
	release                                                                    func(uintptr)
	objectClass                                                                func(uintptr) uintptr
	cache                                                                      *contextScalarClassCache
}

var loadContextScalarObservationFunctions = sync.OnceValues(func() (*contextScalarObservationFunctions, error) {
	return openContextScalarObservationFunctions(contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose})
})

func openContextScalarObservationFunctions(loader contextTitleLoader) (f *contextScalarObservationFunctions, err error) {
	f = &contextScalarObservationFunctions{cache: new(contextScalarClassCache)}
	var handles []uintptr
	defer func() {
		if err != nil {
			for i := len(handles) - 1; i >= 0; i-- {
				_ = loader.close(handles[i])
			}
		}
	}()
	groups := []struct {
		path     string
		bindings []struct {
			name string
			fn   any
		}
	}{
		{"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", []struct {
			name string
			fn   any
		}{
			{"CFGetTypeID", &f.typeID}, {"CFNullGetTypeID", &f.nullType}, {"CFRetain", &f.retain}, {"CFBooleanGetTypeID", &f.booleanType}, {"CFNumberGetTypeID", &f.numberType}, {"CFStringGetTypeID", &f.stringType}, {"CFDateGetTypeID", &f.dateType}, {"CFURLGetTypeID", &f.urlType}, {"CFDataGetTypeID", &f.dataType}, {"CFBooleanGetValue", &f.booleanValue}, {"CFNumberGetValue", &f.numberDouble}, {"CFNumberGetValue", &f.numberInteger}, {"CFNumberIsFloatType", &f.numberFloat}, {"CFNumberCreate", &f.createInteger}, {"CFNumberCreate", &f.createDouble}, {"CFRelease", &f.release}}},
		{"/usr/lib/libobjc.A.dylib", []struct {
			name string
			fn   any
		}{{"object_getClass", &f.objectClass}}},
	}
	for _, g := range groups {
		h, e := loader.open(g.path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if e != nil {
			return nil, fmt.Errorf("open scalar observation: %w", e)
		}
		if h == 0 {
			return nil, fmt.Errorf("open scalar observation: zero handle")
		}
		handles = append(handles, h)
		for _, b := range g.bindings {
			if e := bindContextTitleFunction(loader, h, b.name, b.fn); e != nil {
				return nil, e
			}
		}
	}
	return f, nil
}
func (f *contextScalarObservationFunctions) ordinaryNumber(ctx context.Context, value uintptr) (ordinary bool, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			ordinary, err = false, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f.cache.mu.Lock()
	defer f.cache.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if f.cache.classes == nil {
		classes := make(map[uintptr]bool)
		remember := func(ref uintptr) (bool, error) {
			if ref != 0 {
				defer f.release(ref)
			}
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if ref == 0 {
				return false, nil
			}
			class := f.objectClass(ref)
			if err := ctx.Err(); err != nil {
				return false, err
			}
			if class == 0 {
				return false, nil
			}
			classes[class] = true
			return true, nil
		}
		for _, n := range []int64{0, 1, -1, math.MaxInt64, math.MinInt64} {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			ok, err := remember(f.createInteger(0, int(corefoundation.KCFNumberSInt64Type), &n))
			if err != nil || !ok {
				return false, err
			}
		}
		for _, n := range []float64{0, 1, 0.5, math.MaxFloat64} {
			if err := ctx.Err(); err != nil {
				return false, err
			}
			ok, err := remember(f.createDouble(0, int(corefoundation.KCFNumberFloat64Type), &n))
			if err != nil || !ok {
				return false, err
			}
		}
		f.cache.classes = classes
	}
	class := f.objectClass(value)
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return f.cache.classes[class], nil
}
