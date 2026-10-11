package appstate

import (
	"context"
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/tmc/axmcp/internal/computeruse"
)

type contextValueTypeFunctions struct {
	typeID      func(uintptr) uintptr
	numberType  func() uintptr
	booleanType func() uintptr
	stringType  func() uintptr
	dateType    func() uintptr
	numberFloat func(uintptr) bool
}

var loadContextValueTypeFunctions = sync.OnceValues(func() (*contextValueTypeFunctions, error) {
	return openContextValueTypeFunctions(contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose})
})

func openContextValueTypeFunctions(loader contextTitleLoader) (*contextValueTypeFunctions, error) {
	h, err := loader.open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("open value type: %w", err)
	}
	if h == 0 {
		return nil, fmt.Errorf("open value type: zero handle")
	}
	f := new(contextValueTypeFunctions)
	for _, b := range []struct {
		name string
		fn   any
	}{
		{"CFGetTypeID", &f.typeID}, {"CFNumberGetTypeID", &f.numberType}, {"CFBooleanGetTypeID", &f.booleanType}, {"CFStringGetTypeID", &f.stringType}, {"CFDateGetTypeID", &f.dateType}, {"CFNumberIsFloatType", &f.numberFloat},
	} {
		if err := bindContextTitleFunction(loader, h, b.name, b.fn); err != nil {
			_ = loader.close(h)
			return nil, err
		}
	}
	// Bound classifier functions remain available for process lifetime.
	return f, nil
}

func (f *contextValueTypeFunctions) classify(ctx context.Context, value uintptr, role, subrole string) (kind computeruse.ValueType, err error) {
	defer func() {
		if e := ctx.Err(); e != nil {
			kind, err = computeruse.ValueType{}, e
		}
	}()
	if err := ctx.Err(); err != nil {
		return computeruse.ValueType{}, err
	}
	if value == 0 {
		return computeruse.ValueType{Known: true}, nil
	}
	if role == "AXCheckBox" && (subrole == "AXSwitch" || subrole == "AXToggle") {
		return computeruse.ValueType{Name: "boolean", Known: true, Present: true}, nil
	}
	typeID := f.typeID(value)
	if err := ctx.Err(); err != nil {
		return computeruse.ValueType{}, err
	}
	name := "unknown"
	numberType := f.numberType()
	if err := ctx.Err(); err != nil {
		return computeruse.ValueType{}, err
	}
	if typeID == numberType {
		floating := f.numberFloat(value)
		if err := ctx.Err(); err != nil {
			return computeruse.ValueType{}, err
		}
		name = "integer"
		if floating {
			name = "float"
		}
	} else {
		booleanType := f.booleanType()
		if err := ctx.Err(); err != nil {
			return computeruse.ValueType{}, err
		}
		if typeID == booleanType {
			name = "boolean"
		} else {
			stringType := f.stringType()
			if err := ctx.Err(); err != nil {
				return computeruse.ValueType{}, err
			}
			if typeID == stringType {
				name = "string"
			} else {
				dateType := f.dateType()
				if err := ctx.Err(); err != nil {
					return computeruse.ValueType{}, err
				}
				if typeID == dateType {
					name = "date"
				}
			}
		}
	}
	return computeruse.ValueType{Name: name, Known: true, Present: true}, nil
}
