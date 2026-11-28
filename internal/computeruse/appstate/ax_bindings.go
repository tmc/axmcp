package appstate

import (
	"sync"

	"github.com/ebitengine/purego"
)

var (
	axSetMessagingTimeout      func(element uintptr, timeoutInSeconds float32) int32
	axCopyActionNames          func(element uintptr, names *uintptr) int32
	webRangeType               func() uintptr
	webElementType             func() uintptr
	copyParameterizedAttribute func(uintptr, uintptr, uintptr, *uintptr) int32
	contextCFTypeID            func(uintptr) uintptr
	contextAXValueTypeID       func() uintptr
	contextAXValueType         func(uintptr) int32
)

// Bindings are published once, before the first native call. Missing symbols
// remain nil so callers can omit features unavailable on this system.
var loadAXBindings = sync.OnceFunc(func() {
	const flags = purego.RTLD_LAZY | purego.RTLD_GLOBAL
	ax, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", flags)
	if err == nil {
		for _, binding := range []struct {
			name   string
			target any
		}{
			{"AXUIElementSetMessagingTimeout", &axSetMessagingTimeout},
			{"AXUIElementCopyActionNames", &axCopyActionNames},
			{"AXTextMarkerRangeGetTypeID", &webRangeType},
			{"AXUIElementGetTypeID", &webElementType},
			{"AXUIElementCopyParameterizedAttributeValue", &copyParameterizedAttribute},
			{"AXValueGetTypeID", &contextAXValueTypeID},
			{"AXValueGetType", &contextAXValueType},
		} {
			if symbol, err := purego.Dlsym(ax, binding.name); err == nil {
				purego.RegisterFunc(binding.target, symbol)
			}
		}
	}
	cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", flags)
	if err == nil {
		if symbol, err := purego.Dlsym(cf, "CFGetTypeID"); err == nil {
			purego.RegisterFunc(&contextCFTypeID, symbol)
		}
	}
})
