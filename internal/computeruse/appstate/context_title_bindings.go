package appstate

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	cf "github.com/tmc/apple/corefoundation"
	cg "github.com/tmc/apple/coregraphics"
)

type contextTitleFunctions struct {
	arrayCreate     func(uintptr, unsafe.Pointer, int, unsafe.Pointer) uintptr
	arrayCount      func(uintptr) int
	arrayValue      func(uintptr, int) uintptr
	arrayType       func() uintptr
	dictionaryValue func(uintptr, uintptr) uintptr
	dictionaryType  func() uintptr
	typeID          func(uintptr) uintptr
	numberType      func() uintptr
	numberFloat     func(uintptr) bool
	numberValue     func(uintptr, cf.CFNumberType, unsafe.Pointer) bool
	stringCreate    func(uintptr, *byte, int, uint32, bool) uintptr
	stringType      func() uintptr
	stringLength    func(uintptr) int
	stringBytes     func(uintptr, cf.CFRange, uint32, byte, bool, *byte, int, *int) int
	release         func(uintptr)
	descriptions    func(uintptr) uintptr
	level           func(cg.CGWindowLevelKey) cg.CGWindowLevel
}

type contextTitleLoader struct {
	open     func(string, int) (uintptr, error)
	symbol   func(uintptr, string) (uintptr, error)
	register func(any, uintptr)
	close    func(uintptr) error
}

var loadContextTitleFunctions = sync.OnceValues(func() (*contextTitleFunctions, error) {
	return openContextTitleFunctions(contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose})
})

func openContextTitleFunctions(loader contextTitleLoader) (_ *contextTitleFunctions, err error) {
	f := new(contextTitleFunctions)
	var handles []uintptr
	defer func() {
		if err != nil {
			for i := len(handles) - 1; i >= 0; i-- {
				_ = loader.close(handles[i])
			}
		}
	}()
	for _, group := range []struct {
		framework string
		bindings  []struct {
			name string
			fn   any
		}
	}{
		{"CoreFoundation", []struct {
			name string
			fn   any
		}{
			{"CFArrayCreate", &f.arrayCreate}, {"CFArrayGetCount", &f.arrayCount}, {"CFArrayGetValueAtIndex", &f.arrayValue}, {"CFArrayGetTypeID", &f.arrayType},
			{"CFDictionaryGetValue", &f.dictionaryValue}, {"CFDictionaryGetTypeID", &f.dictionaryType}, {"CFGetTypeID", &f.typeID},
			{"CFNumberGetTypeID", &f.numberType}, {"CFNumberIsFloatType", &f.numberFloat}, {"CFNumberGetValue", &f.numberValue},
			{"CFStringCreateWithBytes", &f.stringCreate}, {"CFStringGetTypeID", &f.stringType}, {"CFStringGetLength", &f.stringLength}, {"CFStringGetBytes", &f.stringBytes}, {"CFRelease", &f.release},
		}},
		{"CoreGraphics", []struct {
			name string
			fn   any
		}{
			{"CGWindowListCreateDescriptionFromArray", &f.descriptions}, {"CGWindowLevelForKey", &f.level},
		}},
	} {
		path := "/System/Library/Frameworks/" + group.framework + ".framework/" + group.framework
		handle, e := loader.open(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if e != nil {
			return nil, fmt.Errorf("open %s: %w", group.framework, e)
		}
		if handle == 0 {
			return nil, fmt.Errorf("open %s: zero handle", group.framework)
		}
		handles = append(handles, handle)
		for _, binding := range group.bindings {
			if e := bindContextTitleFunction(loader, handle, binding.name, binding.fn); e != nil {
				return nil, e
			}
		}
	}
	// References and their cleanup operations require process-lifetime bindings.
	return f, nil
}

func bindContextTitleFunction(loader contextTitleLoader, handle uintptr, name string, target any) (err error) {
	symbol, err := loader.symbol(handle, name)
	if err != nil {
		return fmt.Errorf("bind %s: %w", name, err)
	}
	if symbol == 0 {
		return fmt.Errorf("bind %s: zero symbol", name)
	}
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("bind %s: %v", name, p)
		}
	}()
	loader.register(target, symbol)
	return nil
}
