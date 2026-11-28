package appstate

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
)

type contextHierarchyFunctions struct {
	copyHierarchy                                                  func(uintptr, uintptr, uintptr, *uintptr) int32
	typeID                                                         func(uintptr) uintptr
	stringType, arrayType, dictionaryType, numberType, booleanType func() uintptr
	arrayCreate                                                    func(uintptr, *uintptr, int, uintptr) uintptr
	dictionaryCreate                                               func(uintptr, *uintptr, *uintptr, int, uintptr, uintptr) uintptr
	numberCreate                                                   func(uintptr, int, *int64) uintptr
	retain                                                         func(uintptr) uintptr
	release                                                        func(uintptr)
	keys                                                           [7]uintptr
	trueValue                                                      uintptr
	arrayCallbacks, keyCallbacks, valueCallbacks                   uintptr
}

var loadContextHierarchyFunctions = sync.OnceValues(func() (*contextHierarchyFunctions, error) {
	return openContextHierarchyFunctions(contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}, contextHierarchyObjectSlot)
})

// contextHierarchyObjectSlot reads a checked Dlsym native variable address.
// It is never used for Go memory or for the CF callback-structure symbols.
func contextHierarchyObjectSlot(address uintptr) uintptr {
	return *(*uintptr)(cfPointer(address))
}

func openContextHierarchyFunctions(loader contextTitleLoader, slot func(uintptr) uintptr) (_ *contextHierarchyFunctions, err error) {
	f := new(contextHierarchyFunctions)
	var handles, retained []uintptr
	defer func() {
		if err != nil {
			for i := len(retained) - 1; i >= 0; i-- {
				f.release(retained[i])
			}
			for i := len(handles) - 1; i >= 0; i-- {
				_ = loader.close(handles[i])
			}
		}
	}()
	open := func(path string) (uintptr, error) {
		h, e := loader.open(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if e != nil {
			return 0, fmt.Errorf("open hierarchy: %w", e)
		}
		if h == 0 {
			return 0, fmt.Errorf("open hierarchy: zero handle")
		}
		handles = append(handles, h)
		return h, nil
	}
	cf, e := open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
	if e != nil {
		return nil, e
	}
	for _, b := range []struct {
		name   string
		target any
	}{
		{"CFGetTypeID", &f.typeID}, {"CFStringGetTypeID", &f.stringType}, {"CFArrayGetTypeID", &f.arrayType}, {"CFDictionaryGetTypeID", &f.dictionaryType}, {"CFNumberGetTypeID", &f.numberType}, {"CFBooleanGetTypeID", &f.booleanType},
		{"CFArrayCreate", &f.arrayCreate}, {"CFDictionaryCreate", &f.dictionaryCreate}, {"CFNumberCreate", &f.numberCreate}, {"CFRetain", &f.retain}, {"CFRelease", &f.release},
	} {
		if e := bindContextTitleFunction(loader, cf, b.name, b.target); e != nil {
			return nil, e
		}
	}
	symbol := func(h uintptr, name string) (uintptr, error) {
		p, e := loader.symbol(h, name)
		if e != nil {
			return 0, fmt.Errorf("resolve %s: %w", name, e)
		}
		if p == 0 {
			return 0, fmt.Errorf("resolve %s: zero symbol", name)
		}
		return p, nil
	}
	for _, b := range []struct {
		name   string
		target *uintptr
	}{{"kCFTypeArrayCallBacks", &f.arrayCallbacks}, {"kCFTypeDictionaryKeyCallBacks", &f.keyCallbacks}, {"kCFTypeDictionaryValueCallBacks", &f.valueCallbacks}} {
		p, e := symbol(cf, b.name)
		if e != nil {
			return nil, e
		}
		*b.target = p
	}
	object := func(h uintptr, name string, want uintptr) (uintptr, error) {
		p, e := symbol(h, name)
		if e != nil {
			return 0, e
		}
		v := slot(p)
		if v == 0 || f.typeID(v) != want {
			return 0, fmt.Errorf("resolve %s: invalid object", name)
		}
		r := f.retain(v)
		if r == 0 {
			return 0, fmt.Errorf("retain %s: zero object", name)
		}
		retained = append(retained, r)
		return r, nil
	}
	f.trueValue, e = object(cf, "kCFBooleanTrue", f.booleanType())
	if e != nil {
		return nil, e
	}
	hs, e := open("/System/Library/Frameworks/ApplicationServices.framework/Frameworks/HIServices.framework/HIServices")
	if e != nil {
		return nil, e
	}
	if e := bindContextTitleFunction(loader, hs, "AXUIElementCopyHierarchy", &f.copyHierarchy); e != nil {
		return nil, e
	}
	for i, suffix := range []string{"SkipInspectionForAttributesKey", "ArrayAttributesKey", "TruncateStringsKey", "MaxArrayCountKey", "ResultValueKey", "ResultCountKey", "IncompleteResultKey"} {
		f.keys[i], e = object(hs, "kAXUIElementCopyHierarchy"+suffix, f.stringType())
		if e != nil {
			return nil, e
		}
	}
	return f, nil
}
