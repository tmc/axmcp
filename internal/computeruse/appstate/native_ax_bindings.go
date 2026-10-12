package appstate

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
)

// nativeAXFunctions forwards public AX operations without interpreting status or
// taking ownership of outputs. Callers own every nonzero Copy result, even when
// the status is an error. Array members remain borrowed from their array owner.
type nativeAXFunctions struct {
	names       func(uintptr, *uintptr) int32
	value       func(uintptr, uintptr, *uintptr) int32
	count       func(uintptr, uintptr, *int) int32
	values      func(uintptr, uintptr, int, int, *uintptr) int32
	elementType func() uintptr
	pid         func(uintptr, *int32) int32
	settable    func(uintptr, uintptr, *uint8) int32
	timeout     func(uintptr, float32) int32
	multiple    func(uintptr, uintptr, uint32, *uintptr) int32
	valueType   func() uintptr
	valueKind   func(uintptr) uint32
	valueError  func(uintptr, uint32, *int32) uint8
}

var loadNativeAXFunctions = sync.OnceValues(func() (*nativeAXFunctions, error) {
	return openNativeAXFunctions(contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose})
})

func openNativeAXFunctions(loader contextTitleLoader) (_ *nativeAXFunctions, err error) {
	h, err := loader.open("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("open native AX: %w", err)
	}
	if h == 0 {
		return nil, fmt.Errorf("open native AX: zero handle")
	}
	defer func() {
		if err != nil {
			_ = loader.close(h)
		}
	}()
	f := new(nativeAXFunctions)
	for _, b := range []struct {
		name string
		fn   any
	}{
		{"AXUIElementCopyAttributeNames", &f.names},
		{"AXUIElementCopyAttributeValue", &f.value},
		{"AXUIElementGetAttributeValueCount", &f.count},
		{"AXUIElementCopyAttributeValues", &f.values},
		{"AXUIElementGetTypeID", &f.elementType},
		{"AXUIElementGetPid", &f.pid},
		{"AXUIElementIsAttributeSettable", &f.settable},
		{"AXUIElementSetMessagingTimeout", &f.timeout},
		{"AXUIElementCopyMultipleAttributeValues", &f.multiple},
		{"AXValueGetTypeID", &f.valueType},
		{"AXValueGetType", &f.valueKind},
		{"AXValueGetValue", &f.valueError},
	} {
		if err := bindContextTitleFunction(loader, h, b.name, b.fn); err != nil {
			return nil, err
		}
	}
	// Keep the framework loaded for the lifetime of retained native references.
	return f, nil
}
