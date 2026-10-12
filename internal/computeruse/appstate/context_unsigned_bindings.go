package appstate

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
)

type contextUnsignedFunctions struct {
	scalar   *contextScalarObservationFunctions
	bytes    func(uintptr, uintptr) *byte
	objCType uintptr
}

var loadContextUnsignedFunctions = sync.OnceValues(func() (*contextUnsignedFunctions, error) {
	scalar, err := loadContextScalarObservationFunctions()
	if err != nil {
		return nil, err
	}
	return openContextUnsignedFunctions(contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}, scalar)
})

func openContextUnsignedFunctions(loader contextTitleLoader, scalar *contextScalarObservationFunctions) (f *contextUnsignedFunctions, err error) {
	f = &contextUnsignedFunctions{scalar: scalar}
	if scalar == nil {
		return nil, fmt.Errorf("unsigned conversion: unavailable scalar functions")
	}
	h, err := loader.open("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("open unsigned conversion: %w", err)
	}
	if h == 0 {
		return nil, fmt.Errorf("open unsigned conversion: zero handle")
	}
	defer func() {
		if err != nil {
			_ = loader.close(h)
		}
	}()
	var class func(string) uintptr
	var selector func(string) uintptr
	var method func(uintptr, uintptr) uintptr
	for _, b := range []struct {
		name string
		fn   any
	}{
		{"objc_getClass", &class}, {"sel_registerName", &selector}, {"class_getInstanceMethod", &method}, {"objc_msgSend", &f.bytes},
	} {
		if err := bindContextTitleFunction(loader, h, b.name, b.fn); err != nil {
			return nil, err
		}
	}
	c := class("NSNumber")
	f.objCType = selector("objCType")
	if c == 0 || f.objCType == 0 || method(c, f.objCType) == 0 {
		return nil, fmt.Errorf("unsigned conversion: unavailable objCType")
	}
	return f, nil
}
