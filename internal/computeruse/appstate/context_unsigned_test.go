package appstate

import (
	"context"
	"errors"
	"math"
	"testing"
)

func unsignedTestFunctions() *contextUnsignedFunctions {
	encoding := []byte{'q', 0}
	return &contextUnsignedFunctions{objCType: 1, bytes: func(uintptr, uintptr) *byte { return &encoding[0] }, scalar: &contextScalarObservationFunctions{
		typeID: func(uintptr) uintptr { return 11 }, booleanType: func() uintptr { return 10 }, numberType: func() uintptr { return 11 }, stringType: func() uintptr { return 12 }, dateType: func() uintptr { return 13 }, urlType: func() uintptr { return 14 }, dataType: func() uintptr { return 15 }, booleanValue: func(uintptr) bool { return true }, numberInteger: func(_ uintptr, _ int, out *int64) bool { *out = 8; return true }, numberDouble: func(_ uintptr, _ int, out *float64) bool { *out = 8; return true }, numberFloat: func(uintptr) bool { return false }, objectClass: func(uintptr) uintptr { return 17 }, cache: &contextScalarClassCache{classes: map[uintptr]bool{17: true}},
	}}
}
func TestContextUnsignedQualification(t *testing.T) {
	for _, tt := range []struct {
		name         string
		encoding     []byte
		integer      int64
		ok, ordinary bool
		want         contextOptionalUnsigned
	}{
		{"signed-negative", []byte{'q', 0}, -1, true, true, contextOptionalUnsigned{status: scalarObserved}},
		{"unsigned-high", []byte{'Q', 0}, -1, true, true, contextOptionalUnsigned{value: math.MaxUint64, present: true, status: scalarObserved}},
		{"failed-number", []byte{'q', 0}, 8, false, true, contextOptionalUnsigned{status: scalarObserved}},
		{"malformed", []byte{'q', 'x'}, 8, true, true, contextOptionalUnsigned{status: scalarUnavailable}},
		{"unsupported", []byte{'?', 0}, 8, true, true, contextOptionalUnsigned{status: scalarUnavailable}},
		{"custom-class", []byte{'q', 0}, 8, true, false, contextOptionalUnsigned{status: scalarUnavailable}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := unsignedTestFunctions()
			f.scalar.cache.classes[17] = tt.ordinary
			f.bytes = func(uintptr, uintptr) *byte { return &tt.encoding[0] }
			f.scalar.numberInteger = func(_ uintptr, _ int, out *int64) bool { *out = tt.integer; return tt.ok }
			got, err := f.unsigned(context.Background(), 321)
			if err != nil || got != tt.want {
				t.Fatalf("got=%+v err=%v want=%+v", got, err, tt.want)
			}
		})
	}
	f := unsignedTestFunctions()
	f.bytes = func(uintptr, uintptr) *byte { return nil }
	got, err := f.unsigned(context.Background(), 321)
	if err != nil || got.status != scalarUnavailable || got.present {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}
func TestContextUnsignedCancellation(t *testing.T) {
	// Cancel after every native operation on integer, float and nonnumber paths.
	for _, kind := range []uintptr{10, 11, 12, 99} {
		for _, floating := range []bool{false, true} {
			for stop := 1; stop <= 12; stop++ {
				ctx, cancel := context.WithCancel(context.Background())
				f := unsignedTestFunctions()
				calls := 0
				tick := func() {
					calls++
					if calls == stop {
						cancel()
					}
				}
				f.scalar.typeID = func(uintptr) uintptr { tick(); return kind }
				f.scalar.booleanType = func() uintptr { tick(); return 10 }
				f.scalar.booleanValue = func(uintptr) bool { tick(); return true }
				f.scalar.numberType = func() uintptr { tick(); return 11 }
				f.scalar.stringType = func() uintptr { tick(); return 12 }
				f.scalar.dateType = func() uintptr { tick(); return 13 }
				f.scalar.urlType = func() uintptr { tick(); return 14 }
				f.scalar.dataType = func() uintptr { tick(); return 15 }
				f.scalar.objectClass = func(uintptr) uintptr { tick(); return 17 }
				f.scalar.numberFloat = func(uintptr) bool { tick(); return floating }
				f.scalar.numberInteger = func(_ uintptr, _ int, out *int64) bool { tick(); *out = 8; return true }
				f.scalar.numberDouble = func(_ uintptr, _ int, out *float64) bool { tick(); *out = 8; return true }
				encoding := []byte{'q', 0}
				f.bytes = func(uintptr, uintptr) *byte { tick(); return &encoding[0] }
				got, err := f.unsigned(ctx, 321)
				if calls >= stop && (!errors.Is(err, context.Canceled) || got != (contextOptionalUnsigned{})) {
					t.Fatalf("kind=%d float=%t stop=%d calls=%d got=%+v err=%v", kind, floating, stop, calls, got, err)
				}
				cancel()
			}
		}
	}
}

func TestContextUnsignedBindingFailures(t *testing.T) {
	for _, phase := range []string{"open", "zero handle", "symbol", "zero symbol", "register", "class", "selector", "method", "success"} {
		t.Run(phase, func(t *testing.T) {
			closed, symbols := 0, 0
			loader := contextTitleLoader{open: func(string, int) (uintptr, error) {
				if phase == "open" {
					return 0, errors.New("open")
				}
				if phase == "zero handle" {
					return 0, nil
				}
				return 7, nil
			}, close: func(uintptr) error { closed++; return nil }, symbol: func(uintptr, string) (uintptr, error) {
				symbols++
				if symbols == 3 && phase == "symbol" {
					return 0, errors.New("symbol")
				}
				if symbols == 3 && phase == "zero symbol" {
					return 0, nil
				}
				return uintptr(symbols), nil
			}, register: func(target any, _ uintptr) {
				if phase == "register" {
					panic("registration failure")
				}
				switch p := target.(type) {
				case *func(string) uintptr:
					index := symbols
					*p = func(string) uintptr {
						if index == 1 && phase == "class" || index == 2 && phase == "selector" {
							return 0
						}
						return 11
					}
				case *func(uintptr, uintptr) uintptr:
					*p = func(uintptr, uintptr) uintptr {
						if phase == "method" {
							return 0
						}
						return 12
					}
				case *func(uintptr, uintptr) *byte:
					*p = func(uintptr, uintptr) *byte { return nil }
				default:
					t.Fatalf("unexpected binding %T", target)
				}
			}}
			f, err := openContextUnsignedFunctions(loader, unsignedTestFunctions().scalar)
			wantClosed := 1
			if phase == "open" || phase == "zero handle" || phase == "success" {
				wantClosed = 0
			}
			if phase == "success" {
				if f == nil || err != nil {
					t.Fatalf("f=%v err=%v", f, err)
				}
			} else if f != nil || err == nil {
				t.Fatalf("f=%v err=%v", f, err)
			}
			if closed != wantClosed {
				t.Fatalf("closed=%d want=%d", closed, wantClosed)
			}
		})
	}
}
