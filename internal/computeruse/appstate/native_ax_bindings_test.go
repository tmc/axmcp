package appstate

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/ebitengine/purego"
)

var nativeAXSymbols = []string{
	"AXUIElementCopyAttributeNames", "AXUIElementCopyAttributeValue",
	"AXUIElementGetAttributeValueCount", "AXUIElementCopyAttributeValues",
	"AXUIElementGetTypeID", "AXUIElementGetPid",
	"AXUIElementIsAttributeSettable", "AXUIElementSetMessagingTimeout",
	"AXUIElementCopyMultipleAttributeValues", "AXValueGetTypeID", "AXValueGetType", "AXValueGetValue",
}

func TestNativeAXBindingsFailures(t *testing.T) {
	for _, phase := range []string{"success", "open", "zero handle", "missing", "zero symbol", "register"} {
		indices := []int{0}
		if phase == "missing" || phase == "zero symbol" || phase == "register" {
			indices = make([]int, len(nativeAXSymbols))
			for i := range indices {
				indices[i] = i
			}
		}
		for _, index := range indices {
			t.Run(fmt.Sprintf("%s/%d", phase, index), func(t *testing.T) {
				var symbols []string
				registrations, closes, opens := 0, 0, 0
				cause := errors.New("unavailable")
				loader := contextTitleLoader{
					open: func(path string, flags int) (uintptr, error) {
						opens++
						if path != "/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices" || flags != purego.RTLD_NOW|purego.RTLD_LOCAL {
							t.Fatalf("open %q flags=%d", path, flags)
						}
						if phase == "open" {
							return 0, cause
						}
						if phase == "zero handle" {
							return 0, nil
						}
						return 19, nil
					},
					symbol: func(h uintptr, name string) (uintptr, error) {
						if h != 19 {
							t.Fatalf("symbol handle=%d", h)
						}
						symbols = append(symbols, name)
						if len(symbols)-1 == index {
							if phase == "missing" {
								return 0, cause
							}
							if phase == "zero symbol" {
								return 0, nil
							}
						}
						return uintptr(len(symbols)), nil
					},
					register: func(target any, symbol uintptr) {
						if phase == "register" && int(symbol)-1 == index {
							panic("registration rejected")
						}
						// Initializing a table must not execute an AX operation.
						v := reflect.ValueOf(target).Elem()
						v.Set(reflect.MakeFunc(v.Type(), func([]reflect.Value) []reflect.Value { panic("AX called during initialization") }))
						registrations++
					},
					close: func(h uintptr) error {
						if h != 19 {
							t.Fatalf("close handle=%d", h)
						}
						closes++
						return errors.New("close failure")
					},
				}
				f, err := openNativeAXFunctions(loader)
				if opens != 1 {
					t.Fatalf("opens=%d", opens)
				}
				if phase == "success" {
					if err != nil || f == nil || registrations != len(nativeAXSymbols) || closes != 0 || !reflect.DeepEqual(symbols, nativeAXSymbols) {
						t.Fatalf("f=%v err=%v registered=%d closes=%d symbols=%v", f, err, registrations, closes, symbols)
					}
					return
				}
				if err == nil || f != nil {
					t.Fatalf("f=%v err=%v", f, err)
				}
				if phase == "open" || phase == "zero handle" {
					if closes != 0 || len(symbols) != 0 {
						t.Fatalf("closes=%d symbols=%v", closes, symbols)
					}
				} else {
					if closes != 1 || registrations != index || !reflect.DeepEqual(symbols, nativeAXSymbols[:index+1]) || !strings.Contains(err.Error(), nativeAXSymbols[index]) {
						t.Fatalf("err=%v closes=%d registered=%d symbols=%v", err, closes, registrations, symbols)
					}
				}
				if (phase == "open" || phase == "missing") && !errors.Is(err, cause) {
					t.Fatalf("lost cause: %v", err)
				}
			})
		}
	}
}

func TestNativeAXBindingsCache(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint(fail), func(t *testing.T) {
			opens := 0
			cause := errors.New("load failure")
			loader := contextTitleLoader{
				open: func(string, int) (uintptr, error) {
					opens++
					if fail {
						return 0, cause
					}
					return 1, nil
				},
				symbol: func(uintptr, string) (uintptr, error) { return 1, nil },
				register: func(target any, _ uintptr) {
					v := reflect.ValueOf(target).Elem()
					v.Set(reflect.MakeFunc(v.Type(), func([]reflect.Value) []reflect.Value { panic("unexpected call") }))
				},
				close: func(uintptr) error { t.Error("unexpected close"); return nil },
			}
			load := sync.OnceValues(func() (*nativeAXFunctions, error) {
				return openNativeAXFunctions(loader)
			})
			var wg sync.WaitGroup
			results := make([]*nativeAXFunctions, 24)
			errs := make([]error, len(results))
			for i := range results {
				wg.Add(1)
				go func() { defer wg.Done(); results[i], errs[i] = load() }()
			}
			wg.Wait()
			if opens != 1 {
				t.Fatalf("opens=%d", opens)
			}
			for i := range results {
				if results[i] != results[0] || errs[i] != errs[0] || fail && !errors.Is(errs[i], cause) || !fail && (results[i] == nil || errs[i] != nil) {
					t.Fatalf("result[%d]=%p,%v", i, results[i], errs[i])
				}
			}
		})
	}
}

// The callbacks are synthetic C ABI endpoints. Their reference outputs are
// sentinels and must never be passed to a native CF or AX operation.
func TestNativeAXBindingsABI(t *testing.T) {
	for _, bridge := range []bool{false, true} {
		t.Run(fmt.Sprint(bridge), func(t *testing.T) {
			var calls []string
			var got [][]uint64
			record := func(name string, args ...uint64) { calls = append(calls, name); got = append(got, args) }
			functions := []any{
				func(ref uintptr, out *uintptr) int32 { record("names", uint64(ref)); *out = 81; return -25204 },
				func(ref, key uintptr, out *uintptr) int32 {
					record("value", uint64(ref), uint64(key))
					*out = 82
					return -25205
				},
				func(ref, key uintptr, out *int) int32 {
					record("count", uint64(ref), uint64(key))
					*out = 1<<34 + 7
					return -25212
				},
				func(ref, key uintptr, index, maximum int, out *uintptr) int32 {
					record("values", uint64(ref), uint64(key), uint64(index), uint64(maximum))
					*out = 83
					return -25201
				},
				func() uintptr { record("type"); return 1<<35 + 9 },
				func(ref uintptr, out *int32) int32 { record("pid", uint64(ref)); *out = math.MinInt32; return -25202 },
				func(ref, key uintptr, out *uint8) int32 {
					record("settable", uint64(ref), uint64(key))
					*out = 1
					return -25208
				},
				func(ref uintptr, seconds float32) int32 {
					record("timeout", uint64(ref), uint64(math.Float32bits(seconds)))
					return -25211
				},
				func(ref, attrs uintptr, options uint32, out *uintptr) int32 {
					record("multiple", uint64(ref), uint64(attrs), uint64(options))
					*out = 84
					return -25212
				},
				func() uintptr { record("valueType"); return 1<<36 + 11 },
				func(ref uintptr) uint32 { record("valueKind", uint64(ref)); return 0x80000005 },
				func(ref uintptr, kind uint32, out *int32) uint8 {
					record("valueError", uint64(ref), uint64(kind))
					*out = math.MinInt32
					return 1
				},
			}
			loader := contextTitleLoader{
				open: func(string, int) (uintptr, error) { return 1, nil },
				symbol: func(_ uintptr, name string) (uintptr, error) {
					for i, n := range nativeAXSymbols {
						if n == name {
							if bridge {
								return purego.NewCallback(functions[i]), nil
							}
							return uintptr(i + 1), nil
						}
					}
					return 0, errors.New("unexpected symbol")
				},
				register: func(target any, address uintptr) {
					if bridge {
						purego.RegisterFunc(target, address)
						return
					}
					v := reflect.ValueOf(target).Elem()
					fn := reflect.ValueOf(functions[address-1])
					if v.Type() != fn.Type() {
						t.Fatalf("signature %v want %v", v.Type(), fn.Type())
					}
					v.Set(fn)
				},
				close: func(uintptr) error { t.Fatal("closed successful table"); return nil },
			}
			f, err := openNativeAXFunctions(loader)
			if err != nil {
				t.Fatal(err)
			}
			if len(calls) != 0 {
				t.Fatal("called during binding")
			}
			var out uintptr
			if status := f.names(11, &out); status != -25204 || out != 81 {
				t.Fatalf("names status=%d out=%d", status, out)
			}
			if status := f.value(12, 21, &out); status != -25205 || out != 82 {
				t.Fatalf("value status=%d out=%d", status, out)
			}
			var count int
			if status := f.count(13, 22, &count); status != -25212 || count != 1<<34+7 {
				t.Fatalf("count status=%d count=%d", status, count)
			}
			if status := f.values(14, 23, -1<<33, 1<<34+5, &out); status != -25201 || out != 83 {
				t.Fatalf("values status=%d out=%d", status, out)
			}
			if v := f.elementType(); v != 1<<35+9 {
				t.Fatalf("type=%d", v)
			}
			var pid int32
			if status := f.pid(15, &pid); status != -25202 || pid != math.MinInt32 {
				t.Fatalf("pid status=%d pid=%d", status, pid)
			}
			guard := [3]uint8{91, 0, 93}
			if status := f.settable(16, 24, &guard[1]); status != -25208 || guard != [3]uint8{91, 1, 93} {
				t.Fatalf("settable status=%d bytes=%v", status, guard)
			}
			for _, seconds := range []float32{1.25, 1.0 / 128, 31} {
				if status := f.timeout(17, seconds); status != -25211 {
					t.Fatalf("timeout status=%d", status)
				}
			}

			if status := f.multiple(18, 25, 0x80000001, &out); status != -25212 || out != 84 {
				t.Fatalf("multiple status=%d out=%d", status, out)
			}
			if v := f.valueType(); v != 1<<36+11 {
				t.Fatalf("valueType=%d", v)
			}
			if v := f.valueKind(19); v != 0x80000005 {
				t.Fatalf("valueKind=%d", v)
			}
			embedded := [3]int32{91, 0, 93}
			if ok := f.valueError(20, 0x80000005, &embedded[1]); ok != 1 || embedded != [3]int32{91, math.MinInt32, 93} {
				t.Fatalf("valueError ok=%d words=%v", ok, embedded)
			}
			wantNames := []string{"names", "value", "count", "values", "type", "pid", "settable", "timeout", "timeout", "timeout", "multiple", "valueType", "valueKind", "valueError"}
			negativeIndex := -int64(1 << 33)
			want := [][]uint64{{11}, {12, 21}, {13, 22}, {14, 23, uint64(negativeIndex), 1<<34 + 5}, nil, {15}, {16, 24}, {17, uint64(math.Float32bits(1.25))}, {17, uint64(math.Float32bits(1.0 / 128))}, {17, uint64(math.Float32bits(31))}, {18, 25, 0x80000001}, nil, {19}, {20, 0x80000005}}
			if !reflect.DeepEqual(calls, wantNames) || !reflect.DeepEqual(got, want) {
				t.Fatalf("calls=%v args=%v want=%v", calls, got, want)
			}
		})
	}
}
