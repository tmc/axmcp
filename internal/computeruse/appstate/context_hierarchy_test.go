package appstate

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/ebitengine/purego"
	cf "github.com/tmc/apple/corefoundation"
)

func hierarchyTestFunctions(t *testing.T) *contextHierarchyFunctions {
	t.Helper()
	if hierarchyRetainCount == nil {
		t.Fatal("retain-count binding unavailable")
	}
	f, err := loadContextHierarchyFunctions()
	if err != nil {
		t.Fatal(err)
	}
	copy := *f
	copy.copyHierarchy = func(uintptr, uintptr, uintptr, *uintptr) int32 { t.Fatal("unexpected provider call"); return 0 }
	return &copy
}
func hierarchyTestString(t *testing.T, f *contextHierarchyFunctions) uintptr {
	t.Helper()
	ref := uintptr(cf.CFStringCreateMutable(0, 0))
	if ref == 0 {
		t.Fatal("create mutable string")
	}
	t.Cleanup(func() { f.release(ref) })
	return ref
}

var hierarchyRetainCount = func() func(uintptr) int {
	h, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	p, err := purego.Dlsym(h, "CFGetRetainCount")
	if err != nil {
		return nil
	}
	var f func(uintptr) int
	purego.RegisterFunc(&f, p)
	return f
}()

func hierarchyRetains(value uintptr) int { return hierarchyRetainCount(value) }

func TestContextHierarchyRequest(t *testing.T) {
	f := hierarchyTestFunctions(t)
	a := hierarchyTestString(t, f)
	b := hierarchyTestString(t, f)
	baselineA, baselineB := hierarchyRetains(a), hierarchyRetains(b)
	var dictionaryCount func(uintptr) int
	var dictionaryValue func(uintptr, uintptr) uintptr
	var arrayCount func(uintptr) int
	var arrayValue func(uintptr, int) uintptr
	var numberValue func(uintptr, int, *int64) bool
	var booleanValue func(uintptr) bool
	h, e := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if e != nil {
		t.Fatal(e)
	}
	defer purego.Dlclose(h)
	for _, binding := range []struct {
		name string
		fn   any
	}{{"CFDictionaryGetCount", &dictionaryCount}, {"CFDictionaryGetValue", &dictionaryValue}, {"CFArrayGetCount", &arrayCount}, {"CFArrayGetValueAtIndex", &arrayValue}, {"CFNumberGetValue", &numberValue}, {"CFBooleanGetValue", &booleanValue}} {
		p, e := purego.Dlsym(h, binding.name)
		if e != nil {
			t.Fatal(e)
		}
		purego.RegisterFunc(binding.fn, p)
	}
	for _, status := range []int32{0, -25201, -25205, 123} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			f.copyHierarchy = func(root, attrs, options uintptr, out *uintptr) int32 {
				calls++
				if root != 991 {
					t.Fatalf("root=%d", root)
				}
				if dictionaryCount(options) != 4 {
					t.Fatal("options count")
				}
				if dictionaryValue(options, f.keys[0]) != attrs {
					t.Fatal("ordinary association")
				}
				for i, array := range []uintptr{attrs, dictionaryValue(options, f.keys[1])} {
					want := [][]uintptr{{a, a, b}, {b, a, b}}[i]
					if arrayCount(array) != 3 {
						t.Fatal("array count/order changed")
					}
					for j, v := range want {
						if arrayValue(array, j) != v {
							t.Fatal("array member/order changed")
						}
					}
				}
				if v := dictionaryValue(options, f.keys[2]); f.typeID(v) != f.booleanType() || !booleanValue(v) {
					t.Fatal("truncate true")
				}
				var n int64
				v := dictionaryValue(options, f.keys[3])
				if f.typeID(v) != f.numberType() || !numberValue(v, int(cf.KCFNumberSInt64Type), &n) || n != 27 {
					t.Fatal("maximum association")
				}
				*out = f.retain(options)
				return status
			}
			out, err := f.copy(context.Background(), contextHierarchyRequest{root: 991, ordinary: []uintptr{a, a, b}, structural: []uintptr{b, a, b}, maxArrayCount: 27})
			if err != nil || out == nil || out.root == 0 || out.status != status || calls != 1 {
				t.Fatalf("out=%+v err=%v calls=%d", out, err, calls)
			}
			out.close()
			out.close()
			if hierarchyRetains(a) != baselineA || hierarchyRetains(b) != baselineB {
				t.Fatal("request/output references leaked")
			}
		})
	}
}

func TestContextHierarchyOutput(t *testing.T) {
	for _, phase := range []string{"nil", "malformed", "cancel copy", "cancel type", "cancel dictionary type"} {
		t.Run(phase, func(t *testing.T) {
			f := hierarchyTestFunctions(t)
			value := hierarchyTestString(t, f)
			baseline := hierarchyRetains(value)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			originalType, originalDictionary := f.typeID, f.dictionaryType
			copied := false
			f.typeID = func(v uintptr) uintptr {
				if ctx.Err() != nil {
					t.Fatal("type query after cancellation")
				}
				kind := originalType(v)
				if copied && phase == "cancel type" {
					cancel()
				}
				return kind
			}
			f.dictionaryType = func() uintptr {
				if ctx.Err() != nil {
					t.Fatal("dictionary query after cancellation")
				}
				kind := originalDictionary()
				if phase == "cancel dictionary type" {
					cancel()
				}
				return kind
			}
			f.copyHierarchy = func(_, _, options uintptr, out *uintptr) int32 {
				copied = true
				if phase == "malformed" {
					*out = f.retain(value)
				} else if phase != "nil" {
					*out = f.retain(options)
				}
				if phase == "cancel copy" {
					cancel()
				}
				return -25205
			}
			out, err := f.copy(ctx, contextHierarchyRequest{root: 991})
			if phase == "nil" {
				if err != nil || out == nil || out.root != 0 || out.status != -25205 {
					t.Fatalf("nil out=%+v err=%v", out, err)
				}
				out.close()
			} else {
				want := ErrContextTreeUnavailable
				if phase != "malformed" {
					want = context.Canceled
				}
				if out != nil || !errors.Is(err, want) {
					t.Fatalf("out=%+v err=%v", out, err)
				}
			}
			if hierarchyRetains(value) != baseline {
				t.Fatal("error-returned output leaked")
			}
		})
	}
}

func TestContextHierarchyRequestFailures(t *testing.T) {
	for _, phase := range []string{"root", "negative maximum", "limit", "wrong attribute", "nil attribute", "array", "second array", "number", "dictionary", "cancel array", "cancel number", "cancel dictionary", "cancel attribute"} {
		t.Run(phase, func(t *testing.T) {
			f := hierarchyTestFunctions(t)
			value := hierarchyTestString(t, f)
			baseline := hierarchyRetains(value)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := contextHierarchyRequest{root: 991, ordinary: []uintptr{value}}
			switch phase {
			case "root":
				r.root = 0
			case "negative maximum":
				r.maxArrayCount = -1
			case "limit":
				r.ordinary = make([]uintptr, contextHierarchyAttributeLimit+1)
			case "wrong attribute":
				r.ordinary = []uintptr{f.trueValue}
			case "nil attribute":
				r.ordinary = []uintptr{0}
			}
			array, number, dictionary, kind := f.arrayCreate, f.numberCreate, f.dictionaryCreate, f.typeID
			arrays := 0
			check := func() {
				if ctx.Err() != nil {
					t.Fatal("native construction after cancellation")
				}
			}
			f.arrayCreate = func(a uintptr, p *uintptr, n int, c uintptr) uintptr {
				check()
				arrays++
				if phase == "array" || phase == "second array" && arrays == 2 {
					return 0
				}
				v := array(a, p, n, c)
				if phase == "cancel array" {
					cancel()
				}
				return v
			}
			f.numberCreate = func(a uintptr, n int, p *int64) uintptr {
				check()
				if phase == "number" {
					return 0
				}
				v := number(a, n, p)
				if phase == "cancel number" {
					cancel()
				}
				return v
			}
			f.dictionaryCreate = func(a uintptr, k, v *uintptr, n int, kc, vc uintptr) uintptr {
				check()
				if phase == "dictionary" {
					return 0
				}
				ref := dictionary(a, k, v, n, kc, vc)
				if phase == "cancel dictionary" {
					cancel()
				}
				return ref
			}
			f.typeID = func(v uintptr) uintptr {
				check()
				result := kind(v)
				if phase == "cancel attribute" {
					cancel()
				}
				return result
			}
			out, err := f.copy(ctx, r)
			if out != nil || err == nil {
				t.Fatalf("out=%+v err=%v", out, err)
			}
			if phase[:min(len(phase), 6)] == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if hierarchyRetains(value) != baseline {
				t.Fatal("temporary reference leaked")
			}
		})
	}
}

func TestContextHierarchyLoader(t *testing.T) {
	base := hierarchyTestFunctions(t)
	real := contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}
	for _, phase := range []string{"open", "zero open", "function", "zero function", "key", "zero key", "zero object", "wrong object", "register", "success"} {
		t.Run(phase, func(t *testing.T) {
			loader := real
			opened, closed, slots := 0, 0, 0
			loader.open = func(p string, n int) (uintptr, error) {
				if phase == "open" {
					return 0, errors.New("open")
				}
				if phase == "zero open" {
					return 0, nil
				}
				h, e := real.open(p, n)
				if e == nil {
					opened++
				}
				return h, e
			}
			loader.close = func(h uintptr) error { closed++; return real.close(h) }
			loader.symbol = func(h uintptr, n string) (uintptr, error) {
				if (phase == "function" || phase == "zero function") && n == "AXUIElementCopyHierarchy" || (phase == "key" || phase == "zero key") && n == "kAXUIElementCopyHierarchyArrayAttributesKey" {
					if phase == "zero function" || phase == "zero key" {
						return 0, nil
					}
					return 0, errors.New("missing")
				}
				return real.symbol(h, n)
			}
			loader.register = func(target any, address uintptr) {
				if phase == "register" {
					panic("registration")
				}
				real.register(target, address)
			}
			slot := func(address uintptr) uintptr {
				slots++
				v := contextHierarchyObjectSlot(address)
				if phase == "zero object" {
					return 0
				}
				if phase == "wrong object" {
					ref := cf.CFStringCreateWithCString(0, "not bool", cf.CFStringEncoding(cf.KCFStringEncodingUTF8))
					t.Cleanup(func() { base.release(uintptr(ref)) })
					return uintptr(ref)
				}
				return v
			}
			f, err := openContextHierarchyFunctions(loader, slot)
			if phase == "success" {
				if err != nil || f == nil || slots != 8 || closed != 0 {
					t.Fatalf("f=%v err=%v slots=%d closed=%d", f, err, slots, closed)
				}
				for _, v := range f.keys {
					f.release(v)
				}
				f.release(f.trueValue)
				return
			}
			if err == nil || f != nil || closed != opened {
				t.Fatalf("f=%v err=%v opened=%d closed=%d", f, err, opened, closed)
			}
		})
	}
}

func TestContextHierarchyLoaderRetains(t *testing.T) {
	base := hierarchyTestFunctions(t)
	value := hierarchyTestString(t, base)
	baseline := hierarchyRetains(value)
	for _, failure := range []bool{false, true} {
		loader := contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}
		slots := 0
		f, err := openContextHierarchyFunctions(loader, func(address uintptr) uintptr {
			slots++
			if slots == 1 {
				return contextHierarchyObjectSlot(address)
			}
			if failure && slots == 4 {
				return 0
			}
			return value
		})
		if failure {
			if err == nil || f != nil || hierarchyRetains(value) != baseline {
				t.Fatalf("failure f=%v err=%v retains=%d", f, err, hierarchyRetains(value))
			}
		} else {
			if err != nil || hierarchyRetains(value) != baseline+7 {
				t.Fatalf("success err=%v retains=%d", err, hierarchyRetains(value))
			}
			for _, key := range f.keys {
				f.release(key)
			}
			f.release(f.trueValue)
			if hierarchyRetains(value) != baseline {
				t.Fatal("constant ownership leaked")
			}
		}
	}
}

func TestContextHierarchyRequestRetains(t *testing.T) {
	f := hierarchyTestFunctions(t)
	value := hierarchyTestString(t, f)
	baseline := hierarchyRetains(value)
	f.copyHierarchy = func(_, _, options uintptr, out *uintptr) int32 {
		if hierarchyRetains(value) != baseline+3 {
			t.Fatalf("container retain count=%d want=%d", hierarchyRetains(value), baseline+3)
		}
		*out = f.retain(options)
		return -25205
	}
	out, err := f.copy(context.Background(), contextHierarchyRequest{root: 991, ordinary: []uintptr{value, value}, structural: []uintptr{value}})
	if err != nil {
		t.Fatal(err)
	}
	defer out.close()
	if hierarchyRetains(value) != baseline+3 {
		t.Fatal("output failed to keep member objects alive")
	}
	out.close()
	if hierarchyRetains(value) != baseline {
		t.Fatal("output member objects leaked")
	}
}
