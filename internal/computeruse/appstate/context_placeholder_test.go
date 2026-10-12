package appstate

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/ebitengine/purego"
	cf "github.com/tmc/apple/corefoundation"
)

func placeholderTestFunctions(t *testing.T) *contextPlaceholderFunctions {
	t.Helper()
	scalar, err := loadContextScalarObservationFunctions()
	if err != nil {
		t.Fatal(err)
	}
	ax, err := loadNativeAXFunctions()
	if err != nil {
		t.Fatal(err)
	}
	f, err := newContextPlaceholderFunctions(context.Background(), scalar, ax, func(context.Context, int) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func placeholderError(t *testing.T, code int32) uintptr {
	t.Helper()
	scalar, err := loadContextScalarObservationFunctions()
	if err != nil {
		t.Fatal(err)
	}
	h, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	defer purego.Dlclose(h)
	var create func(uint32, *int32) uintptr
	if err := bindContextTitleFunction(contextTitleLoader{symbol: purego.Dlsym, register: purego.RegisterFunc}, h, "AXValueCreate", &create); err != nil {
		t.Fatal(err)
	}
	ref := create(5, &code)
	if ref == 0 {
		t.Fatal("create AX error")
	}
	t.Cleanup(func() { scalar.release(ref) })
	return ref
}
func TestContextPlaceholderObjects(t *testing.T) {
	f := placeholderTestFunctions(t)
	for _, tc := range []struct {
		name string
		raw  uintptr
		kind contextPlaceholderKind
		code int32
	}{
		{"null", uintptr(cf.KCFNull), contextPlaceholderNull, 0},
		{"success error", placeholderError(t, 0), contextPlaceholderAXError, 0},
		{"no value", placeholderError(t, -25212), contextPlaceholderAXError, -25212},
		{"unsupported", placeholderError(t, -25205), contextPlaceholderAXError, -25205},
		{"other error", placeholderError(t, -25201), contextPlaceholderAXError, -25201},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := leaseRetains(tc.raw)
			work := 0
			got, err := f.classify(context.Background(), tc.raw, func(_ context.Context, n int) error { work += n; return nil })
			if err != nil || got.kind != tc.kind || got.errorCode != tc.code || work == 0 || leaseRetains(tc.raw) != before {
				t.Fatalf("got=%+v err=%v work=%d", got, err, work)
			}
			if got.sourceThrow(false) {
				t.Fatal("cached placeholder threw")
			}
			want := tc.kind == contextPlaceholderNull || tc.code != -25212
			if got.sourceThrow(true) != want {
				t.Fatalf("live throw=%v want=%v", got.sourceThrow(true), want)
			}
		})
	}
	// An ordinary negative number must retain its numeric payload, even when
	// its value happens to equal an AX error code.
	for _, n := range []int64{-25212, -25205, 0, 1} {
		ref := f.scalar.createInteger(0, int(cf.KCFNumberSInt64Type), &n)
		if ref == 0 {
			t.Fatal("create number")
		}
		func() {
			defer f.scalar.release(ref)
			got, err := f.classify(context.Background(), ref, func(context.Context, int) error { return nil })
			if err != nil || got.kind != contextPlaceholderUnavailable {
				t.Fatalf("numeric placeholder=%+v err=%v", got, err)
			}
			scalar, err := contextScalarConverted(context.Background(), ref)
			if err != nil || scalar.text != fmt.Sprint(n) || !scalar.observation.payload.present {
				t.Fatalf("number=%+v err=%v", scalar, err)
			}
		}()
	}
}
func placeholderFake() *contextPlaceholderFunctions {
	return &contextPlaceholderFunctions{nullClass: 7, scalar: &contextScalarObservationFunctions{typeID: func(uintptr) uintptr { return 75 }, nullType: func() uintptr { return 16 }, objectClass: func(uintptr) uintptr { return 7 }}, ax: &nativeAXFunctions{valueType: func() uintptr { return 75 }, valueKind: func(uintptr) uint32 { return 5 }, valueError: func(_ uintptr, _ uint32, out *int32) uint8 { *out = -25212; return 1 }}}
}
func TestContextPlaceholderMalformed(t *testing.T) {
	for _, phase := range []string{"nil functions", "zero raw", "foreign null class", "wrong AX kind", "failed extraction", "unknown type", "zero type", "nil budget", "budget error"} {
		t.Run(phase, func(t *testing.T) {
			f := placeholderFake()
			raw := uintptr(99)
			calls := 0
			spend := func(context.Context, int) error { calls++; return nil }
			switch phase {
			case "nil functions":
				f = nil
			case "zero raw":
				raw = 0
			case "foreign null class":
				f.scalar.typeID = func(uintptr) uintptr { return 16 }
				f.scalar.objectClass = func(uintptr) uintptr { return 8 }
			case "wrong AX kind":
				f.ax.valueKind = func(uintptr) uint32 { return 1 }
				f.ax.valueError = func(uintptr, uint32, *int32) uint8 { t.Fatal("extracted wrong type"); return 0 }
			case "failed extraction":
				f.ax.valueError = func(_ uintptr, _ uint32, out *int32) uint8 { *out = 0; return 0 }
			case "zero type":
				f.scalar.typeID = func(uintptr) uintptr { return 0 }
			case "unknown type":
				f.scalar.typeID = func(uintptr) uintptr { return 123 }
			case "nil budget":
				spend = nil
			case "budget error":
				spend = func(context.Context, int) error { return ErrCaptureResourceLimit }
				f.scalar.typeID = func(uintptr) uintptr { t.Fatal("read after budget"); return 0 }
			}
			got, err := f.classify(context.Background(), raw, spend)
			if got != (contextPlaceholder{}) {
				t.Fatalf("malformed qualified=%+v", got)
			}
			if phase == "nil budget" && !errors.Is(err, ErrContextTreeUnavailable) || phase == "budget error" && !errors.Is(err, ErrCaptureResourceLimit) {
				t.Fatal(err)
			}
			if phase != "nil budget" && phase != "budget error" && err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestContextPlaceholderCancellation(t *testing.T) {
	for _, phase := range []string{"type", "null type", "class", "AX type", "AX kind", "extract"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := placeholderFake()
			calls := 0
			boundary := func(name string) {
				if ctx.Err() != nil {
					t.Fatalf("%s after cancellation", name)
				}
				calls++
				if name == phase {
					cancel()
				}
			}
			f.scalar.typeID = func(uintptr) uintptr {
				boundary("type")
				if phase == "class" {
					return 16
				}
				return 75
			}
			f.scalar.nullType = func() uintptr { boundary("null type"); return 16 }
			f.scalar.objectClass = func(uintptr) uintptr { boundary("class"); return 7 }
			f.ax.valueType = func() uintptr { boundary("AX type"); return 75 }
			f.ax.valueKind = func(uintptr) uint32 { boundary("AX kind"); return 5 }
			f.ax.valueError = func(_ uintptr, _ uint32, out *int32) uint8 { boundary("extract"); *out = 0; return 1 }
			got, err := f.classify(ctx, 99, func(context.Context, int) error { return nil })
			if !errors.Is(err, context.Canceled) || got != (contextPlaceholder{}) || calls == 0 {
				t.Fatalf("got=%+v err=%v calls=%d", got, err, calls)
			}
		})
	}
}
func TestContextPlaceholderInitialization(t *testing.T) {
	for _, phase := range []string{"success", "open cancel", "zero handle cancel", "nil loader", "missing symbol", "zero symbol", "zero object", "wrong type", "wrong class", "retain cancel", "class cancel"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := placeholderFake()
			f.scalar.typeID = func(uintptr) uintptr {
				if phase == "wrong type" {
					return 99
				}
				return 16
			}
			retains, releases, closes := 0, 0, 0
			f.scalar.retain = func(v uintptr) uintptr {
				retains++
				if phase == "retain cancel" {
					cancel()
				}
				return v
			}
			f.scalar.release = func(uintptr) { releases++ }
			f.scalar.objectClass = func(uintptr) uintptr {
				if phase == "class cancel" {
					cancel()
				}
				if phase == "wrong class" {
					return 0
				}
				return 7
			}
			loader := contextTitleLoader{open: func(string, int) (uintptr, error) {
				if phase == "open cancel" {
					cancel()
					return 0, errors.New("open")
				}
				if phase == "zero handle cancel" {
					cancel()
					return 0, nil
				}
				return 11, nil
			}, symbol: func(uintptr, string) (uintptr, error) {
				if phase == "missing symbol" {
					return 0, errors.New("missing")
				}
				if phase == "zero symbol" {
					return 0, nil
				}
				return 22, nil
			}, close: func(uintptr) error { closes++; return nil }}
			if phase == "nil loader" {
				loader.open = nil
			}
			got, err := openContextPlaceholderFunctions(ctx, loader, func(uintptr) uintptr {
				if phase == "zero object" {
					return 0
				}
				return 33
			}, f.scalar, f.ax, func(context.Context, int) error { return nil })
			wantCloses := 1
			if phase == "nil loader" || phase == "open cancel" || phase == "zero handle cancel" {
				wantCloses = 0
			}
			if retains != releases || closes != wantCloses {
				t.Fatalf("retains=%d releases=%d closes=%d", retains, releases, closes)
			}
			if phase == "success" {
				if err != nil || got == nil || got.nullClass != 7 {
					t.Fatalf("got=%v err=%v", got, err)
				}
			} else if err == nil || got != nil {
				t.Fatalf("got=%v err=%v", got, err)
			}
			if phase == "retain cancel" || phase == "class cancel" || phase == "open cancel" || phase == "zero handle cancel" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestContextPlaceholderSharedBudget(t *testing.T) {
	ctx := context.Background()
	l, _ := leaseTest(t, ctx)
	f := placeholderTestFunctions(t)
	before := l.budget.work
	got, err := f.classify(ctx, uintptr(cf.KCFNull), l.spend)
	if err != nil || got.kind != contextPlaceholderNull || l.budget.work-before != 3 || l.calls != 0 {
		t.Fatalf("got=%+v err=%v work=%d calls=%d", got, err, l.budget.work-before, l.calls)
	}
	l.budget.work = l.budget.limits.maxWork
	got, err = f.classify(ctx, uintptr(cf.KCFNull), l.spend)
	if !errors.Is(err, ErrCaptureResourceLimit) || got != (contextPlaceholder{}) {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}
func TestContextPlaceholderUnsupportedObject(t *testing.T) {
	f := placeholderTestFunctions(t)
	h, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	defer purego.Dlclose(h)
	var create func(uint32, *[2]float64) uintptr
	if err := bindContextTitleFunction(contextTitleLoader{symbol: purego.Dlsym, register: purego.RegisterFunc}, h, "AXValueCreate", &create); err != nil {
		t.Fatal(err)
	}
	point := [2]float64{1, 2}
	ref := create(1, &point)
	if ref == 0 {
		t.Fatal("create AX point")
	}
	defer f.scalar.release(ref)
	got, err := f.classify(context.Background(), ref, func(context.Context, int) error { return nil })
	if err != nil || got != (contextPlaceholder{}) {
		t.Fatalf("point=%+v err=%v", got, err)
	}
}

func TestContextPlaceholderCFBindingFailures(t *testing.T) {
	for _, name := range []string{"CFNullGetTypeID", "CFRetain"} {
		t.Run(name, func(t *testing.T) {
			closes := 0
			loader := contextTitleLoader{
				open: func(string, int) (uintptr, error) { return 9, nil },
				symbol: func(_ uintptr, symbol string) (uintptr, error) {
					if symbol == name {
						return 0, errors.New("missing")
					}
					return 10, nil
				},
				register: func(any, uintptr) {},
				close:    func(uintptr) error { closes++; return nil },
			}
			f, err := openContextScalarObservationFunctions(loader)
			if f != nil || err == nil || closes != 1 {
				t.Fatalf("f=%v err=%v closes=%d", f, err, closes)
			}
		})
	}
}
