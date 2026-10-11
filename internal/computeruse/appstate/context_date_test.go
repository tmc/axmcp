package appstate

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/foundation"
	"github.com/tmc/apple/objc"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func dateTestFunctions(t *testing.T) *contextDateFunctions {
	t.Helper()
	f, err := loadContextDateFunctions()
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestContextDateFormatterNative(t *testing.T) {
	f := dateTestFunctions(t)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := f.poolPush()
	defer f.poolPop(pool)
	for _, seconds := range []float64{-978307200, 0, 814752000, 2147483647} {
		date := corefoundation.CFDateCreate(0, corefoundation.CFAbsoluteTime(seconds))
		if date == 0 {
			t.Fatal("create date")
		}
		defer f.release(uintptr(date))
		for policy := 0; policy < 4; policy++ {
			formatter := foundation.NewDateFormatter()
			if formatter.ID == 0 {
				t.Fatal("create reference formatter")
			}
			switch policy {
			case 0:
				formatter.SetDateStyle(foundation.NSDateFormatterStyle(1))
				formatter.SetTimeStyle(0)
			case 1:
				formatter.SetDateStyle(0)
				formatter.SetTimeStyle(foundation.NSDateFormatterStyle(1))
			case 2:
				formatter.SetDateStyle(foundation.NSDateFormatterStyle(1))
				formatter.SetTimeStyle(foundation.NSDateFormatterStyle(1))
			case 3:
				formatter.SetDateFormat("MMMM yyyy")
			}
			want := formatter.StringFromDate(foundation.NSDateFromID(objc.ID(date)))
			formatter.Release()
			got, err := f.format(context.Background(), uintptr(date), policy)
			if err != nil || got != want || got == "" {
				t.Fatalf("seconds=%g policy=%d got=%q want=%q err=%v", seconds, policy, got, want, err)
			}
		}
	}
}

func TestCaptureContextDatePolicies(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	f := dateTestFunctions(t)
	date := corefoundation.CFDateCreate(0, 0)
	defer lib.Release(uintptr(date))
	old := contextDateCopy
	t.Cleanup(func() { contextDateCopy = old })
	for _, tt := range []struct {
		name      string
		component int64
		status    axuiautomation.AXError
		present   bool
		policy    int
		negative  bool
	}{
		{"absent", 0, 0, false, 2, false}, {"unsupported", 0, contextAXAttributeUnsupported, false, 2, false}, {"failed", 0, -25204, false, 2, false},
		{"zero", 0, 0, true, 2, false}, {"time c", 0xc, 0, true, 1, false}, {"time e", 0xe, 0, true, 1, false}, {"month year", 0xc0, 0, true, 3, false}, {"date", 0xe0, 0, true, 0, false}, {"both ec", 0xec, 0, true, 2, false}, {"both ee", 0xee, 0, true, 2, false}, {"unrecognized", 17, 0, true, 2, false}, {"negative", -1, 0, true, 2, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := corefoundation.CFNumberCreate(0, corefoundation.KCFNumberSInt64Type, unsafe.Pointer(&tt.component))
			defer lib.Release(uintptr(n))
			calls := 0
			contextDateCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
				calls++
				if ref != 321 || contextStringValue(key) != "AXDateTimeComponents" {
					t.Fatal("wrong date attribute identity")
				}
				if tt.present {
					lib.Retain(uintptr(n))
					*out = uintptr(n)
				}
				return tt.status
			}
			got, err := captureContextDate(context.Background(), 321, uintptr(date), lib)
			if tt.negative {
				if !errors.Is(err, ErrContextTreeUnavailable) || got != "" {
					t.Fatalf("got %q %v", got, err)
				}
			} else {
				want, e := f.format(context.Background(), uintptr(date), tt.policy)
				if e != nil || err != nil || got != want {
					t.Fatalf("got %q %v want %q %v", got, err, want, e)
				}
			}
			if calls != 1 {
				t.Fatalf("calls=%d", calls)
			}
		})
	}
}

func TestContextDateStringLimits(t *testing.T) {
	f := dateTestFunctions(t)
	for _, tt := range []struct {
		text     string
		accepted bool
	}{{"", true}, {"café\x00終", true}, {strings.Repeat("x", 16384), true}, {strings.Repeat("x", 16385), false}, {strings.Repeat("😀", 8192), true}, {strings.Repeat("😀", 8193), false}} {
		bytes := []byte(tt.text)
		ref := f.stringCreate(0, unsafe.SliceData(bytes), len(bytes), uint32(corefoundation.KCFStringEncodingUTF8), false)
		if ref == 0 {
			t.Fatal("create string")
		}
		defer f.release(ref)
		got, err := f.string(context.Background(), ref)
		want := ""
		if tt.accepted {
			want = tt.text
		}
		if err != nil || got != want {
			t.Fatalf("len=%d gotlen=%d err=%v", len(tt.text), len(got), err)
		}
	}
}

func TestContextDateLifecycleAndCancellation(t *testing.T) {
	for _, stage := range []string{"success", "nil alloc", "nil init", "nil output", "pool", "alloc", "init", "date style", "time style", "format", "output", "decode"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cancelled := false
			check := func(phase string) {
				if stage == phase {
					cancel()
					cancelled = true
				}
			}
			calls := []string{}
			released := []uintptr{}
			pops := 0
			f := contextDateFunctions{formatterClass: 10, alloc: 1, init: 2, setDate: 3, setTime: 4, setFormat: 5, fromDate: 6, releaseSelector: 7,
				poolPush: func() uintptr { calls = append(calls, "pool"); check("pool"); return 20 }, poolPop: func(p uintptr) {
					if p != 20 {
						t.Fatal("wrong pool")
					}
					pops++
				},
				object: func(ref, sel uintptr) uintptr {
					if cancelled {
						t.Fatal("object read after observed cancellation")
					}
					if sel == 1 {
						calls = append(calls, "alloc")
						check("alloc")
						if stage == "nil alloc" {
							return 0
						}
						return 30
					}
					if ref != 30 || sel != 2 {
						t.Fatal("wrong init")
					}
					calls = append(calls, "init")
					check("init")
					if stage == "nil init" {
						return 0
					}
					return 31
				},
				integerArg: func(ref, sel uintptr, style int) {
					if cancelled || ref != 31 {
						t.Fatal("setter after cancel or wrong init object")
					}
					if sel == 3 {
						calls = append(calls, "date style")
						check("date style")
					} else {
						calls = append(calls, "time style")
						check("time style")
					}
				},
				stringCreate: func(uintptr, *byte, int, uint32, bool) uintptr { return 50 }, release: func(ref uintptr) { released = append(released, ref) },
				voidArg: func(ref, sel, arg uintptr) {
					if ref != 31 || sel != 5 || arg != 50 || cancelled {
						t.Fatal("wrong format setter")
					}
					check("format")
				},
				objectArg: func(ref, sel, arg uintptr) uintptr {
					if cancelled || ref != 31 || sel != 6 || arg != 99 {
						t.Fatal("wrong formatter/date or call after cancel")
					}
					calls = append(calls, "output")
					check("output")
					if stage == "nil output" {
						return 0
					}
					return 40
				},
				void: func(ref, sel uintptr) {
					if sel != 7 {
						t.Fatal("wrong release selector")
					}
					released = append(released, ref)
				},
				typeID: func(uintptr) uintptr { check("decode"); return 1 }, getStringType: func() uintptr { return 1 }, stringLength: func(uintptr) int { return 0 },
			}
			policy := 2
			if stage == "format" {
				policy = 3
			}
			text, err := f.format(ctx, 99, policy)
			if text != "" || cancelled && !errors.Is(err, context.Canceled) || !cancelled && err != nil || pops != 1 {
				t.Fatalf("text=%q err=%v pops=%d calls=%v", text, err, pops, calls)
			}
			wantRelease := uintptr(31)
			if stage == "pool" || stage == "nil alloc" || stage == "nil init" {
				wantRelease = 0
			}
			if stage == "alloc" {
				wantRelease = 30
			}
			formatterReleases := 0
			for _, ref := range released {
				if ref == 30 || ref == 31 {
					formatterReleases++
					if ref != wantRelease {
						t.Fatalf("release %d want %d", ref, wantRelease)
					}
				}
			}
			wantCount := 1
			if wantRelease == 0 {
				wantCount = 0
			}
			if formatterReleases != wantCount {
				t.Fatalf("releases=%v want formatter count %d", released, wantCount)
			}
		})
	}
}

func TestContextDateMalformedString(t *testing.T) {
	base := dateTestFunctions(t)
	for _, tt := range []struct {
		name                    string
		length, converted, used int
		invalid, cancel         bool
	}{
		{"negative length", -1, 0, 0, false, false}, {"oversized", 16385, 0, 0, false, false}, {"partial", 2, 1, 2, false, false}, {"negative bytes", 2, 2, -1, false, false}, {"overflow bytes", 2, 2, 9, false, false}, {"zero bytes", 2, 2, 0, false, false}, {"invalid utf8", 2, 2, 2, true, false}, {"cancel malformed", 2, 1, 2, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			f := *base
			f.typeID = func(uintptr) uintptr { return f.getStringType() }
			f.stringLength = func(uintptr) int { return tt.length }
			reads := 0
			f.stringBytes = func(_ uintptr, _ corefoundation.CFRange, _ uint32, _ byte, _ bool, data *byte, size int, used *int) int {
				reads++
				if size != tt.length*4 {
					t.Fatal("wrong bounded capacity")
				}
				*used = tt.used
				if tt.invalid {
					b := unsafe.Slice(data, size)
					b[0] = 0xff
					b[1] = 0xff
				}
				if tt.cancel {
					cancel()
				}
				return tt.converted
			}
			got, err := f.string(ctx, 123)
			if got != "" || tt.cancel && !errors.Is(err, context.Canceled) || !tt.cancel && err != nil {
				t.Fatalf("got %q %v", got, err)
			}
			if (tt.length < 0 || tt.length > 16384) && reads != 0 {
				t.Fatal("read oversized string")
			}
		})
	}
}

func TestCaptureContextDateOwnershipAndCancellation(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	base := dateTestFunctions(t)
	oldCopy, oldLoad := contextDateCopy, loadContextDateFunctions
	t.Cleanup(func() { contextDateCopy = oldCopy; loadContextDateFunctions = oldLoad })
	components := corefoundation.CFStringCreateMutable(0, 0)
	defer lib.Release(uintptr(components))
	retainCount := titleRetainCount(t)
	before := retainCount(uintptr(components))
	for _, status := range []axuiautomation.AXError{0, -25204, contextAXNoValue, contextAXAttributeUnsupported} {
		for _, cancelCopy := range []bool{false, true} {
			ctx, cancel := context.WithCancel(context.Background())
			f := *base
			formats := 0
			f.poolPush = func() uintptr { formats++; return 0 }
			f.poolPop = func(uintptr) {}
			f.object = func(uintptr, uintptr) uintptr { return 0 }
			loadContextDateFunctions = func() (*contextDateFunctions, error) { return &f, nil }
			contextDateCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
				lib.Retain(uintptr(components))
				*out = uintptr(components)
				if cancelCopy {
					cancel()
				}
				return status
			}
			got, err := captureContextDate(ctx, 321, 99, lib)
			cancel()
			if got != "" || cancelCopy && !errors.Is(err, context.Canceled) || !cancelCopy && err != nil || retainCount(uintptr(components)) != before || cancelCopy && formats != 0 {
				t.Fatalf("status=%d cancel=%t got=%q err=%v count=%d formats=%d", status, cancelCopy, got, err, retainCount(uintptr(components)), formats)
			}
		}
	}
}

func TestCaptureContextDateExtraReadGate(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	base := dateTestFunctions(t)
	oldValue, oldDate, oldLoad := contextValueCopy, contextDateCopy, loadContextDateFunctions
	t.Cleanup(func() { contextValueCopy = oldValue; contextDateCopy = oldDate; loadContextDateFunctions = oldLoad })
	date := corefoundation.CFDateCreate(0, 0)
	defer lib.Release(uintptr(date))
	s := corefoundation.CFStringCreateWithCString(0, "x", corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(s))
	for _, tt := range []struct {
		name, role, subrole string
		value               uintptr
		values, components  int
	}{
		{"date", "AXTextField", "", uintptr(date), 1, 1}, {"date textarea", "AXTextArea", "", uintptr(date), 1, 0}, {"string", "AXTextField", "", uintptr(s), 1, 0}, {"secure role", "AXSecureTextField", "", uintptr(date), 0, 0}, {"secure subrole", "AXTextField", "AXSecureTextField", uintptr(date), 0, 0}, {"unsupported", "AXButton", "", uintptr(date), 0, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v, c := 0, 0
			f := *base
			f.poolPush = func() uintptr { return 0 }
			f.poolPop = func(uintptr) {}
			f.object = func(uintptr, uintptr) uintptr { return 0 }
			loadContextDateFunctions = func() (*contextDateFunctions, error) { return &f, nil }
			contextValueCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
				v++
				if ref != 321 || contextStringValue(key) != "AXValue" {
					t.Fatal("wrong value acquisition")
				}
				lib.Retain(tt.value)
				*out = tt.value
				return 0
			}
			contextDateCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
				c++
				if ref != 321 || contextStringValue(key) != "AXDateTimeComponents" {
					t.Fatal("wrong components acquisition")
				}
				return contextAXNoValue
			}
			var captureErr error
			contextValue(tt.role, tt.subrole, func() string {
				got, err := captureContextValue(context.Background(), 321, tt.role, tt.subrole, lib)
				captureErr = err
				return got.text
			})
			if captureErr != nil || v != tt.values || c != tt.components {
				t.Fatalf("values=%d components=%d err=%v", v, c, captureErr)
			}
		})
	}
}

func TestContextDateBindingFailures(t *testing.T) {
	// Inject failures before class/selector dispatch; no invented addresses are called.
	for _, stage := range []string{"open first", "open second", "zero handle", "symbol", "zero symbol", "register"} {
		t.Run(stage, func(t *testing.T) {
			opens, closes, symbols := 0, 0, 0
			loader := contextTitleLoader{
				open: func(string, int) (uintptr, error) {
					opens++
					if stage == "open first" || stage == "open second" && opens == 2 {
						return 0, errors.New("open")
					}
					if stage == "zero handle" {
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
			f, err := openContextDateFunctions(loader)
			wantClose := 1
			if stage == "open first" || stage == "zero handle" {
				wantClose = 0
			}
			if f != nil || err == nil || closes != wantClose {
				t.Fatalf("f=%v err=%v close=%d want=%d", f, err, closes, wantClose)
			}
		})
	}
}

func TestContextDateBindingCapabilities(t *testing.T) {
	for _, stage := range []string{"success", "class", "selector", "method", "number class", "number method"} {
		t.Run(stage, func(t *testing.T) {
			names := map[uintptr]string{}
			symbols, closes := 0, 0
			loader := contextTitleLoader{open: func(string, int) (uintptr, error) { return 7, nil }, close: func(uintptr) error { closes++; return nil }, symbol: func(_ uintptr, name string) (uintptr, error) {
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
						if len(result) == 0 {
							return result
						}
						if v.Type().Out(0).Kind() == reflect.Uintptr {
							n := uintptr(1)
							switch name {
							case "objc_getClass":
								if stage == "class" && args[0].String() == "NSDateFormatter" || stage == "number class" && args[0].String() == "NSNumber" {
									n = 0
								}
							case "sel_registerName":
								if stage == "selector" && args[0].String() == "setTimeStyle:" {
									n = 0
								}
								if args[0].String() == "objCType" {
									n = 2
								}
							case "class_getInstanceMethod":
								if stage == "method" || stage == "number method" && args[1].Uint() == 2 {
									n = 0
								}
							}
							result[0] = reflect.ValueOf(n)
						}
						return result
					}))
				}}
			f, err := openContextDateFunctions(loader)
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

func TestContextDateComponentsBoundaries(t *testing.T) {
	for _, stage := range []string{"type", "boolean type", "number type", "number conversion", "representation", "nil representation", "long representation", "unknown representation", "unsigned overflow"} {
		t.Run(stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			cancelled := false
			check := func(name string) {
				if stage == name {
					cancel()
					cancelled = true
				}
			}
			encoding := [2]byte{'q', 0}
			f := contextDateFunctions{
				typeID: func(uintptr) uintptr { check("type"); return 2 }, getBooleanType: func() uintptr {
					if cancelled {
						t.Fatal("read after cancellation")
					}
					check("boolean type")
					return 1
				}, getNumberType: func() uintptr {
					if cancelled {
						t.Fatal("read after cancellation")
					}
					check("number type")
					return 2
				},
				numberValue: func(uintptr, int, *int64) bool {
					if cancelled {
						t.Fatal("read after cancellation")
					}
					check("number conversion")
					return true
				},
				bytes: func(uintptr, uintptr) *byte {
					if cancelled {
						t.Fatal("read after cancellation")
					}
					check("representation")
					switch stage {
					case "nil representation":
						return nil
					case "long representation":
						encoding[1] = 'x'
					case "unknown representation":
						encoding[0] = '?'
					case "unsigned overflow":
						encoding[0] = 'Q'
					}
					return &encoding[0]
				},
			}
			if stage == "unsigned overflow" {
				f.numberValue = func(_ uintptr, _ int, out *int64) bool { *out = -1; return true }
			}
			got, present, err := f.components(ctx, 123)
			if got != 0 || present || cancelled && !errors.Is(err, context.Canceled) || !cancelled && err != nil {
				t.Fatalf("got=%d present=%t err=%v", got, present, err)
			}
		})
	}
}
