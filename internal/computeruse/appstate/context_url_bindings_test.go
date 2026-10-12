package appstate

import (
	"errors"
	"reflect"
	"testing"
)

func TestContextURLBindingFailures(t *testing.T) {
	for _, stage := range []string{"open", "zero handle", "symbol", "zero symbol", "register"} {
		t.Run(stage, func(t *testing.T) {
			opens, closes, symbols := 0, 0, 0
			loader := contextTitleLoader{
				open: func(string, int) (uintptr, error) {
					opens++
					if opens == 2 && stage == "open" {
						return 0, errors.New("open")
					}
					if opens == 2 && stage == "zero handle" {
						return 0, nil
					}
					return uintptr(opens), nil
				},
				close: func(uintptr) error { closes++; return nil },
				symbol: func(uintptr, string) (uintptr, error) {
					symbols++
					if symbols == 3 && stage == "symbol" {
						return 0, errors.New("symbol")
					}
					if symbols == 3 && stage == "zero symbol" {
						return 0, nil
					}
					return uintptr(symbols), nil
				},
				register: func(any, uintptr) {
					if stage == "register" {
						panic("register")
					}
				},
			}
			f, err := openContextURLFunctions(loader)
			if f != nil || err == nil || closes != 1 {
				t.Fatalf("f=%v err=%v closed=%d", f, err, closes)
			}
		})
	}
}

func TestContextURLBindingCapabilities(t *testing.T) {
	for _, stage := range []string{"success", "NSURL", "NSURLComponents", "NSString", "selector", "instance method", "class method"} {
		t.Run(stage, func(t *testing.T) {
			names := map[uintptr]string{}
			symbols, closes := 0, 0
			loader := contextTitleLoader{
				open: func(string, int) (uintptr, error) { return 7, nil }, close: func(uintptr) error { closes++; return nil },
				symbol: func(_ uintptr, name string) (uintptr, error) {
					symbols++
					names[uintptr(symbols)] = name
					return uintptr(symbols), nil
				},
				register: func(target any, address uintptr) {
					v := reflect.ValueOf(target).Elem()
					name := names[address]
					v.Set(reflect.MakeFunc(v.Type(), func(args []reflect.Value) []reflect.Value {
						result := make([]reflect.Value, v.Type().NumOut())
						for i := range result {
							result[i] = reflect.Zero(v.Type().Out(i))
						}
						if len(result) == 0 || v.Type().Out(0).Kind() != reflect.Uintptr {
							return result
						}
						n := uintptr(1)
						switch name {
						case "objc_getClass":
							if args[0].String() == stage {
								n = 0
							}
						case "sel_registerName":
							if stage == "selector" && args[0].String() == "initWithURL:resolvingAgainstBaseURL:" {
								n = 0
							}
						case "class_getInstanceMethod":
							if stage == "instance method" {
								n = 0
							}
						case "class_getClassMethod":
							if stage == "class method" {
								n = 0
							}
						}
						result[0] = reflect.ValueOf(n)
						return result
					}))
				},
			}
			f, err := openContextURLFunctions(loader)
			if stage == "success" {
				if f == nil || err != nil || closes != 0 {
					t.Fatalf("f=%v err=%v closes=%d", f, err, closes)
				}
			} else if f != nil || err == nil || closes != 3 {
				t.Fatalf("f=%v err=%v closes=%d", f, err, closes)
			}
		})
	}
}
