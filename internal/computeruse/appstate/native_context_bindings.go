package appstate

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
)

type nativeContextFunctions struct {
	title                                        *contextTitleFunctions
	scalar                                       *contextScalarObservationFunctions
	dictionaryCount                              func(uintptr) int
	dictionaryKeys                               func(uintptr, *uintptr, *uintptr)
	retain                                       func(uintptr) uintptr
	class, selector                              func(string) uintptr
	superclass                                   func(uintptr) uintptr
	instanceMethod, classMethod                  func(uintptr, uintptr) uintptr
	object                                       func(uintptr, uintptr) uintptr
	objectArg                                    func(uintptr, uintptr, uintptr) uintptr
	pidObject                                    func(uintptr, uintptr, int32) uintptr
	poolPush                                     func() uintptr
	poolPop                                      func(uintptr)
	applicationClass, bundleClass                uintptr
	application, bundleURL, alloc, initURL, info uintptr
}

var loadNativeContextFunctions = sync.OnceValues(func() (*nativeContextFunctions, error) {
	t, err := loadContextTitleFunctions()
	if err != nil {
		return nil, err
	}
	s, err := loadContextScalarObservationFunctions()
	if err != nil {
		return nil, err
	}
	return openNativeContextFunctions(contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}, t, s)
})

func openNativeContextFunctions(loader contextTitleLoader, t *contextTitleFunctions, s *contextScalarObservationFunctions) (_ *nativeContextFunctions, err error) {
	if t == nil || s == nil {
		return nil, fmt.Errorf("native context: unavailable scalar functions")
	}
	f := &nativeContextFunctions{title: t, scalar: s}
	var handles []uintptr
	defer func() {
		if err != nil {
			for i := len(handles) - 1; i >= 0; i-- {
				_ = loader.close(handles[i])
			}
		}
	}()
	for _, g := range []struct {
		path     string
		bindings []struct {
			name   string
			target any
		}
	}{
		{"/System/Library/Frameworks/AppKit.framework/AppKit", nil},
		{"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", []struct {
			name   string
			target any
		}{
			{"CFDictionaryGetCount", &f.dictionaryCount}, {"CFDictionaryGetKeysAndValues", &f.dictionaryKeys}, {"CFRetain", &f.retain},
		}},
		{"/usr/lib/libobjc.A.dylib", []struct {
			name   string
			target any
		}{
			{"objc_getClass", &f.class}, {"sel_registerName", &f.selector}, {"class_getSuperclass", &f.superclass}, {"class_getInstanceMethod", &f.instanceMethod}, {"class_getClassMethod", &f.classMethod}, {"objc_msgSend", &f.object}, {"objc_msgSend", &f.objectArg}, {"objc_msgSend", &f.pidObject}, {"objc_autoreleasePoolPush", &f.poolPush}, {"objc_autoreleasePoolPop", &f.poolPop},
		}},
	} {
		h, e := loader.open(g.path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if e != nil {
			return nil, fmt.Errorf("open native context: %w", e)
		}
		if h == 0 {
			return nil, fmt.Errorf("open native context: zero handle")
		}
		handles = append(handles, h)
		for _, b := range g.bindings {
			if e = bindContextTitleFunction(loader, h, b.name, b.target); e != nil {
				return nil, e
			}
		}
	}
	f.applicationClass = f.class("NSRunningApplication")
	f.bundleClass = f.class("NSBundle")
	if f.applicationClass == 0 || f.bundleClass == 0 {
		return nil, fmt.Errorf("native context: unavailable class")
	}
	for _, v := range []struct {
		name        string
		class       uintptr
		classMethod bool
		target      *uintptr
	}{
		{"runningApplicationWithProcessIdentifier:", f.applicationClass, true, &f.application}, {"bundleURL", f.applicationClass, false, &f.bundleURL}, {"alloc", f.bundleClass, true, &f.alloc}, {"initWithURL:", f.bundleClass, false, &f.initURL}, {"objectForInfoDictionaryKey:", f.bundleClass, false, &f.info},
	} {
		sel := f.selector(v.name)
		var method uintptr
		if sel != 0 {
			if v.classMethod {
				method = f.classMethod(v.class, sel)
			} else {
				method = f.instanceMethod(v.class, sel)
			}
		}
		if method == 0 {
			return nil, fmt.Errorf("native context: unavailable %s", v.name)
		}
		*v.target = sel
	}
	return f, nil
}
