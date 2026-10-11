package appstate

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/tmc/apple/corefoundation"
)

type contextDateFunctions struct {
	typeID func(uintptr) uintptr
	// Type getters have no receiver; separate fields preserve their ABI.
	getDateType, getNumberType, getBooleanType, getStringType                     func() uintptr
	booleanValue                                                                  func(uintptr) bool
	numberValue                                                                   func(uintptr, int, *int64) bool
	stringLength                                                                  func(uintptr) int
	stringBytes                                                                   func(uintptr, corefoundation.CFRange, uint32, byte, bool, *byte, int, *int) int
	stringCreate                                                                  func(uintptr, *byte, int, uint32, bool) uintptr
	release                                                                       func(uintptr)
	class                                                                         func(string) uintptr
	selector                                                                      func(string) uintptr
	instanceMethod, classMethod                                                   func(uintptr, uintptr) uintptr
	object                                                                        func(uintptr, uintptr) uintptr
	objectArg                                                                     func(uintptr, uintptr, uintptr) uintptr
	integerArg                                                                    func(uintptr, uintptr, int)
	voidArg                                                                       func(uintptr, uintptr, uintptr)
	void                                                                          func(uintptr, uintptr)
	bytes                                                                         func(uintptr, uintptr) *byte
	poolPush                                                                      func() uintptr
	poolPop                                                                       func(uintptr)
	formatterClass                                                                uintptr
	alloc, init, setDate, setTime, setFormat, fromDate, releaseSelector, objCType uintptr
}

var loadContextDateFunctions = sync.OnceValues(func() (*contextDateFunctions, error) {
	return openContextDateFunctions(contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose})
})

func openContextDateFunctions(loader contextTitleLoader) (f *contextDateFunctions, err error) {
	f = new(contextDateFunctions)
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
			{"CFGetTypeID", &f.typeID}, {"CFDateGetTypeID", &f.getDateType}, {"CFNumberGetTypeID", &f.getNumberType}, {"CFBooleanGetTypeID", &f.getBooleanType}, {"CFStringGetTypeID", &f.getStringType}, {"CFBooleanGetValue", &f.booleanValue}, {"CFNumberGetValue", &f.numberValue}, {"CFStringGetLength", &f.stringLength}, {"CFStringGetBytes", &f.stringBytes}, {"CFStringCreateWithBytes", &f.stringCreate}, {"CFRelease", &f.release}}},
		{"/System/Library/Frameworks/Foundation.framework/Foundation", nil},
		{"/usr/lib/libobjc.A.dylib", []struct {
			name string
			fn   any
		}{
			{"objc_getClass", &f.class}, {"sel_registerName", &f.selector}, {"class_getInstanceMethod", &f.instanceMethod}, {"class_getClassMethod", &f.classMethod},
			{"objc_msgSend", &f.object}, {"objc_msgSend", &f.objectArg}, {"objc_msgSend", &f.integerArg}, {"objc_msgSend", &f.voidArg}, {"objc_msgSend", &f.void}, {"objc_msgSend", &f.bytes}, {"objc_autoreleasePoolPush", &f.poolPush}, {"objc_autoreleasePoolPop", &f.poolPop}}},
	}
	for _, g := range groups {
		h, e := loader.open(g.path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if e != nil {
			return nil, fmt.Errorf("open date formatter: %w", e)
		}
		if h == 0 {
			return nil, fmt.Errorf("open date formatter: zero handle")
		}
		handles = append(handles, h)
		for _, b := range g.bindings {
			if e := bindContextTitleFunction(loader, h, b.name, b.fn); e != nil {
				return nil, e
			}
		}
	}
	f.formatterClass = f.class("NSDateFormatter")
	if f.formatterClass == 0 {
		return nil, fmt.Errorf("date formatter: unavailable class")
	}
	for _, s := range []struct {
		name   string
		target *uintptr
		class  bool
	}{{"alloc", &f.alloc, true}, {"init", &f.init, false}, {"setDateStyle:", &f.setDate, false}, {"setTimeStyle:", &f.setTime, false}, {"setDateFormat:", &f.setFormat, false}, {"stringFromDate:", &f.fromDate, false}, {"release", &f.releaseSelector, false}} {
		*s.target = f.selector(s.name)
		if *s.target == 0 {
			return nil, fmt.Errorf("date formatter: unavailable selector %s", s.name)
		}
		method := f.instanceMethod
		if s.class {
			method = f.classMethod
		}
		if method(f.formatterClass, *s.target) == 0 {
			return nil, fmt.Errorf("date formatter: unavailable method %s", s.name)
		}
	}
	numberClass := f.class("NSNumber")
	f.objCType = f.selector("objCType")
	if numberClass == 0 || f.objCType == 0 || f.instanceMethod(numberClass, f.objCType) == 0 {
		return nil, fmt.Errorf("date formatter: unavailable objCType")
	}
	// Successful bindings and class references remain valid for process lifetime.
	return f, nil
}
