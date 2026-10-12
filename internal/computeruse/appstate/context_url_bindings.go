package appstate

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/tmc/apple/corefoundation"
)

type contextURLFunctions struct {
	typeID                              func(uintptr) uintptr
	urlType, stringType                 func() uintptr
	stringLength                        func(uintptr) int
	stringBytes                         func(uintptr, corefoundation.CFRange, uint32, byte, bool, *byte, int, *int) int
	object                              func(uintptr, uintptr) uintptr
	indexObject                         func(uintptr, uintptr, int) uintptr
	initURL                             func(uintptr, uintptr, uintptr, bool) uintptr
	boolean                             func(uintptr, uintptr) bool
	kindOf                              func(uintptr, uintptr, uintptr) bool
	setObject                           func(uintptr, uintptr, uintptr)
	void                                func(uintptr, uintptr)
	poolPush                            func() uintptr
	poolPop                             func(uintptr)
	urlClass, componentsClass           uintptr
	isKind, absolute, scheme, file      uintptr
	alloc, init, host, setHost          uintptr
	setScheme, text, release, substring uintptr
}

var loadContextURLFunctions = sync.OnceValues(func() (*contextURLFunctions, error) {
	return openContextURLFunctions(contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose})
})

func openContextURLFunctions(loader contextTitleLoader) (f *contextURLFunctions, err error) {
	f = new(contextURLFunctions)
	var handles []uintptr
	defer func() {
		if err != nil {
			for i := len(handles) - 1; i >= 0; i-- {
				_ = loader.close(handles[i])
			}
		}
	}()
	var class func(string) uintptr
	var selector func(string) uintptr
	var instanceMethod, classMethod func(uintptr, uintptr) uintptr
	for _, group := range []struct {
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
			{"CFGetTypeID", &f.typeID}, {"CFURLGetTypeID", &f.urlType}, {"CFStringGetTypeID", &f.stringType}, {"CFStringGetLength", &f.stringLength}, {"CFStringGetBytes", &f.stringBytes},
		}},
		{"/System/Library/Frameworks/Foundation.framework/Foundation", nil},
		{"/usr/lib/libobjc.A.dylib", []struct {
			name string
			fn   any
		}{
			{"objc_getClass", &class}, {"sel_registerName", &selector}, {"class_getInstanceMethod", &instanceMethod}, {"class_getClassMethod", &classMethod},
			{"objc_msgSend", &f.object}, {"objc_msgSend", &f.indexObject}, {"objc_msgSend", &f.initURL}, {"objc_msgSend", &f.boolean}, {"objc_msgSend", &f.kindOf}, {"objc_msgSend", &f.setObject}, {"objc_msgSend", &f.void},
			{"objc_autoreleasePoolPush", &f.poolPush}, {"objc_autoreleasePoolPop", &f.poolPop},
		}},
	} {
		h, e := loader.open(group.path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if e != nil {
			return nil, fmt.Errorf("open url bridge: %w", e)
		}
		if h == 0 {
			return nil, fmt.Errorf("open url bridge: zero handle")
		}
		handles = append(handles, h)
		for _, b := range group.bindings {
			if e := bindContextTitleFunction(loader, h, b.name, b.fn); e != nil {
				return nil, e
			}
		}
	}
	f.urlClass, f.componentsClass = class("NSURL"), class("NSURLComponents")
	stringClass := class("NSString")
	if f.urlClass == 0 || f.componentsClass == 0 || stringClass == 0 {
		return nil, fmt.Errorf("url bridge: unavailable class")
	}
	for _, s := range []struct {
		name   string
		target *uintptr
		owner  uintptr
		class  bool
	}{
		{"isKindOfClass:", &f.isKind, f.urlClass, false}, {"absoluteString", &f.absolute, f.urlClass, false}, {"scheme", &f.scheme, f.urlClass, false}, {"isFileURL", &f.file, f.urlClass, false},
		{"alloc", &f.alloc, f.componentsClass, true}, {"initWithURL:resolvingAgainstBaseURL:", &f.init, f.componentsClass, false}, {"scheme", &f.scheme, f.componentsClass, false},
		{"setScheme:", &f.setScheme, f.componentsClass, false}, {"host", &f.host, f.componentsClass, false}, {"setHost:", &f.setHost, f.componentsClass, false}, {"string", &f.text, f.componentsClass, false}, {"release", &f.release, f.componentsClass, false}, {"substringFromIndex:", &f.substring, stringClass, false},
	} {
		*s.target = selector(s.name)
		method := instanceMethod
		if s.class {
			method = classMethod
		}
		if *s.target == 0 || method(s.owner, *s.target) == 0 {
			return nil, fmt.Errorf("url bridge: unavailable method %s", s.name)
		}
	}
	// Successful bindings remain valid for process lifetime.
	return f, nil
}
