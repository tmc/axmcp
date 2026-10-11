package appstate

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf16"
	"unsafe"

	"github.com/ebitengine/purego"
	cf "github.com/tmc/apple/corefoundation"
	cg "github.com/tmc/apple/coregraphics"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func TestResolveContextTitle(t *testing.T) {
	for _, tt := range []struct {
		name                string
		cg, ax, want        ContextTitle
		bundle              string
		layer               int64
		layerPresent        bool
		axCalls, levelCalls int
	}{
		{name: "CG wins", cg: ContextTitle{"CG", true}, ax: ContextTitle{"AX", true}, want: ContextTitle{"CG", true}},
		{name: "CG empty wins", cg: ContextTitle{"", true}, ax: ContextTitle{"AX", true}, want: ContextTitle{"", true}},
		{name: "AX fallback", ax: ContextTitle{"AX", true}, want: ContextTitle{"AX", true}, axCalls: 1},
		{name: "AX empty", ax: ContextTitle{"", true}, want: ContextTitle{"", true}, axCalls: 1},
		{name: "both absent", axCalls: 1},
		{name: "Finder absent", bundle: "com.apple.finder", layer: 18, layerPresent: true, want: ContextTitle{"Desktop", true}, axCalls: 1, levelCalls: 1},
		{name: "Finder empty", cg: ContextTitle{"", true}, bundle: "com.apple.finder", layer: 18, layerPresent: true, want: ContextTitle{"Desktop", true}, levelCalls: 1},
		{name: "wrong layer", cg: ContextTitle{"", true}, bundle: "com.apple.finder", layer: 2, layerPresent: true, want: ContextTitle{"", true}, levelCalls: 1},
		{name: "wrong bundle", cg: ContextTitle{"", true}, bundle: "other", layer: 18, layerPresent: true, want: ContextTitle{"", true}},
		{name: "missing layer", cg: ContextTitle{"", true}, bundle: "com.apple.finder", want: ContextTitle{"", true}},
		{name: "nonempty Finder", cg: ContextTitle{"Finder", true}, bundle: "com.apple.finder", layer: 18, layerPresent: true, want: ContextTitle{"Finder", true}},
		{name: "literal whitespace", cg: ContextTitle{" \t\n", true}, want: ContextTitle{" \t\n", true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, l := 0, 0
			got, err := resolveContextTitle(t.Context(), contextCGTitle{tt.cg, tt.layer, tt.layerPresent}, tt.bundle, func() (ContextTitle, error) { a++; return tt.ax, nil }, func() int64 { l++; return 18 })
			if got != tt.want || err != nil || a != tt.axCalls || l != tt.levelCalls {
				t.Fatalf("title=%+v err=%v callsAX=%d level=%d", got, err, a, l)
			}
		})
	}
	for _, stage := range []string{"before", "AX", "level"} {
		t.Run("cancel "+stage, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if stage == "before" {
				cancel()
			}
			calls := 0
			got, err := resolveContextTitle(ctx, contextCGTitle{layer: 18, layerPresent: true}, "com.apple.finder", func() (ContextTitle, error) {
				calls++
				if stage == "before" {
					t.Fatal("AX after cancel")
				}
				if stage == "AX" {
					cancel()
				}
				return ContextTitle{}, nil
			}, func() int64 {
				if stage == "AX" {
					t.Fatal("level after cancel")
				}
				cancel()
				return 18
			})
			if got != (ContextTitle{}) || !errors.Is(err, context.Canceled) || stage == "before" && calls != 0 {
				t.Fatalf("title=%+v err=%v", got, err)
			}
		})
	}
}

func titleTestFunctions(t *testing.T) *contextTitleFunctions {
	t.Helper()
	f, err := loadContextTitleFunctions()
	if err != nil {
		t.Fatal(err)
	}
	copy := *f
	return &copy
}

// titleTestDescriptions creates owned real CF collections. Standard callbacks
// keep borrowed keys/values alive through the returned array's lifetime.
func titleTestDescriptions(t *testing.T, f *contextTitleFunctions, number, pid, layer any, name *string, count int) uintptr {
	t.Helper()
	var keys, values []uintptr
	add := func(key string, value uintptr) {
		data := []byte(key)
		k := f.stringCreate(0, unsafe.SliceData(data), len(data), uint32(cf.KCFStringEncodingUTF8), false)
		keys = append(keys, k)
		values = append(values, value)
		t.Cleanup(func() {
			f.release(k)
			if value != 0 {
				f.release(value)
			}
		})
	}
	makeNumber := func(value any) uintptr {
		switch n := value.(type) {
		case int64:
			return uintptr(cf.CFNumberCreate(0, cf.KCFNumberSInt64Type, unsafe.Pointer(&n)))
		case float64:
			return uintptr(cf.CFNumberCreate(0, cf.KCFNumberDoubleType, unsafe.Pointer(&n)))
		case string:
			data := []byte(n)
			return f.stringCreate(0, unsafe.SliceData(data), len(data), uint32(cf.KCFStringEncodingUTF8), false)
		case nil:
			return 0
		default:
			t.Fatalf("bad fixture type %T", value)
			return 0
		}
	}
	if number != nil {
		add("kCGWindowNumber", makeNumber(number))
	}
	if pid != nil {
		add("kCGWindowOwnerPID", makeNumber(pid))
	}
	if layer != nil {
		add("kCGWindowLayer", makeNumber(layer))
	}
	if name != nil {
		chars := utf16.Encode([]rune(*name))
		var value uintptr
		if len(chars) == 0 {
			value = f.stringCreate(0, nil, 0, uint32(cf.KCFStringEncodingUTF8), false)
		} else {
			value = uintptr(cf.CFStringCreateWithCharacters(0, &chars[0], len(chars)))
		}
		add("kCGWindowName", value)
	}
	var dictionary cf.CFDictionaryRef
	if len(keys) > 0 {
		dictionary = cf.CFDictionaryCreate(0, unsafe.Pointer(&keys[0]), unsafe.Pointer(&values[0]), len(keys), &cf.KCFTypeDictionaryKeyCallBacks, &cf.KCFTypeDictionaryValueCallBacks)
	} else {
		dictionary = cf.CFDictionaryCreate(0, nil, nil, 0, &cf.KCFTypeDictionaryKeyCallBacks, &cf.KCFTypeDictionaryValueCallBacks)
	}
	t.Cleanup(func() { f.release(uintptr(dictionary)) })
	items := make([]uintptr, count)
	for i := range items {
		items[i] = uintptr(dictionary)
	}
	var array cf.CFArrayRef
	if len(items) == 0 {
		array = cf.CFArrayCreate(0, nil, 0, &cf.KCFTypeArrayCallBacks)
	} else {
		array = cf.CFArrayCreate(0, unsafe.Pointer(&items[0]), len(items), &cf.KCFTypeArrayCallBacks)
	}
	t.Cleanup(func() { f.release(uintptr(array)) })
	return uintptr(array)
}

func TestContextTitleCGParser(t *testing.T) {
	for _, tt := range []struct {
		name               string
		number, pid, layer any
		nameValue          *string
		count              int
		want               ContextTitle
		layerPresent       bool
		err                error
	}{
		{name: "name", number: int64(7), pid: int64(123), layer: int64(18), nameValue: newTitleString("CG"), count: 1, want: ContextTitle{"CG", true}, layerPresent: true},
		{name: "empty", number: int64(7), pid: int64(123), nameValue: newTitleString(""), count: 1, want: ContextTitle{"", true}},
		{name: "missing name", number: int64(7), pid: int64(123), layer: int64(18), count: 1, layerPresent: true},
		{name: "bad layer", number: int64(7), pid: int64(123), layer: "18", count: 1},
		{name: "floating layer", number: int64(7), pid: int64(123), layer: float64(18), count: 1},
		{name: "empty descriptions", count: 0},
		{name: "two descriptions", number: int64(7), pid: int64(123), count: 2, err: ErrContextTreeUnavailable},
		{name: "wrong ID", number: int64(8), pid: int64(123), count: 1, err: ErrContextTargetChanged},
		{name: "wrong PID", number: int64(7), pid: int64(124), count: 1, err: ErrContextTargetChanged},
		{name: "missing ID", pid: int64(123), count: 1, err: ErrContextTreeUnavailable},
		{name: "missing PID", number: int64(7), count: 1, err: ErrContextTreeUnavailable},
		{name: "floating ID", number: float64(7), pid: int64(123), count: 1, err: ErrContextTreeUnavailable},
		{name: "wrong ID type", number: "7", pid: int64(123), count: 1, err: ErrContextTreeUnavailable},
		{name: "zero ID", number: int64(0), pid: int64(123), count: 1, err: ErrContextTreeUnavailable},
		{name: "oversized ID", number: int64(1) << 32, pid: int64(123), count: 1, err: ErrContextTreeUnavailable},
		{name: "negative PID", number: int64(7), pid: int64(-1), count: 1, err: ErrContextTreeUnavailable},
		{name: "oversized PID", number: int64(7), pid: int64(1) << 31, count: 1, err: ErrContextTreeUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := titleTestFunctions(t)
			array := titleTestDescriptions(t, f, tt.number, tt.pid, tt.layer, tt.nameValue, tt.count)
			got, err := f.parse(t.Context(), array, 7, 123)
			if got.ContextTitle != tt.want || got.layerPresent != tt.layerPresent || !errors.Is(err, tt.err) {
				t.Fatalf("title=%+v err=%v", got, err)
			}
		})
	}
	f := titleTestFunctions(t)
	if _, err := f.parse(t.Context(), uintptr(cf.KCFBooleanTrue), 7, 123); !errors.Is(err, ErrContextTreeUnavailable) {
		t.Fatal(err)
	}
	array := cf.CFArrayCreate(0, nil, 0, &cf.KCFTypeArrayCallBacks)
	defer f.release(uintptr(array))
	copy := *f
	copy.arrayCount = func(uintptr) int { return 1 }
	copy.arrayValue = func(uintptr, int) uintptr { return uintptr(cf.KCFBooleanTrue) }
	if _, err := copy.parse(t.Context(), uintptr(array), 7, 123); !errors.Is(err, ErrContextTreeUnavailable) {
		t.Fatal(err)
	}
}

func newTitleString(s string) *string { return &s }

func TestContextTitleCGString(t *testing.T) {
	f := titleTestFunctions(t)
	for _, tt := range []struct {
		name, text string
		want       bool
		err        error
	}{
		{"empty", "", true, nil}, {"NUL unicode", "\x00quoted \"\\\n界😀", true, nil}, {"exact", strings.Repeat("x", 1<<20), true, nil}, {"UTF16 limit", strings.Repeat("x", 1<<20+1), false, ErrCaptureResourceLimit}, {"UTF8 limit", strings.Repeat("界", (1<<20)/3+1), false, ErrCaptureResourceLimit},
	} {
		t.Run(tt.name, func(t *testing.T) {
			chars := utf16.Encode([]rune(tt.text))
			var value uintptr
			if len(chars) == 0 {
				value = f.stringCreate(0, nil, 0, uint32(cf.KCFStringEncodingUTF8), false)
			} else {
				value = uintptr(cf.CFStringCreateWithCharacters(0, &chars[0], len(chars)))
			}
			defer f.release(value)
			text, present, err := f.string(t.Context(), value)
			if present != tt.want || !errors.Is(err, tt.err) || present && text != tt.text || !present && text != "" {
				t.Fatalf("bytes=%d present=%v err=%v", len(text), present, err)
			}
		})
	}
	if text, present, err := f.string(t.Context(), uintptr(cf.KCFBooleanTrue)); text != "" || present || err != nil {
		t.Fatalf("wrong type=%q %v %v", text, present, err)
	}
}

func TestContextTitleCGReadOwnership(t *testing.T) {
	for _, stage := range []string{"success", "nil descriptions", "create cancellation", "request cancellation", "parse cancellation", "malformed"} {
		t.Run(stage, func(t *testing.T) {
			f := titleTestFunctions(t)
			array := titleTestDescriptions(t, f, int64(7), int64(123), nil, newTitleString("CG"), 1)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			actualCreate, actualRelease, actualType := f.arrayCreate, f.release, f.typeID
			count := titleRetainCount(t)
			baseline := count(array)
			var request uintptr
			requestCalls, releases := 0, 0
			f.arrayCreate = func(a uintptr, p unsafe.Pointer, n int, callbacks unsafe.Pointer) uintptr {
				if n != 1 || callbacks != nil || p == nil || *(*uintptr)(p) != 7 {
					t.Fatal("not exact ID bits with nil callbacks")
				}
				request = actualCreate(a, p, n, callbacks)
				if stage == "create cancellation" {
					cancel()
				}
				return request
			}
			lib, err := cfhandle.Open()
			if err != nil {
				t.Fatal(err)
			}
			f.descriptions = func(input uintptr) uintptr {
				requestCalls++
				if input != request {
					t.Fatal("wrong source array")
				}
				if stage == "nil descriptions" {
					return 0
				}
				lib.Retain(array)
				if stage == "request cancellation" {
					cancel()
				}
				return array
			}
			f.release = func(value uintptr) {
				if value == request || value == array {
					releases++
				}
				actualRelease(value)
			}
			if stage == "parse cancellation" {
				f.arrayCount = func(uintptr) int { t.Fatal("count after observed type cancellation"); return 0 }
				f.typeID = func(ref uintptr) uintptr { cancel(); return actualType(ref) }
			}
			if stage == "malformed" {
				f.arrayCount = func(uintptr) int { return 2 }
			}
			got, err := f.read(ctx, 7, 123)
			if after := count(array); after != baseline {
				t.Fatalf("retained result=%d want=%d", after, baseline)
			}
			cancelled := strings.Contains(stage, "cancellation")
			if cancelled {
				if got != (contextCGTitle{}) || !errors.Is(err, context.Canceled) {
					t.Fatalf("title=%+v err=%v", got, err)
				}
			} else if stage == "malformed" {
				if !errors.Is(err, ErrContextTreeUnavailable) {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			wantReleases := 2
			if stage == "create cancellation" || stage == "nil descriptions" {
				wantReleases = 1
			}
			if releases != wantReleases || stage == "create cancellation" && requestCalls != 0 {
				t.Fatalf("releases=%d want=%d requests=%d", releases, wantReleases, requestCalls)
			}
		})
	}
}

func TestContextTitleAXFallback(t *testing.T) {
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	originalCopy, originalLoad := contextTitleCopy, loadContextTitleFunctions
	defer func() { contextTitleCopy, loadContextTitleFunctions = originalCopy, originalLoad }()
	loadContextTitleFunctions = func() (*contextTitleFunctions, error) { return nil, errors.New("unavailable binding") }
	for _, tt := range []struct {
		name, text                  string
		status                      int32
		nilValue, wrongType, cancel bool
	}{
		{name: "nonempty", text: "AX"}, {name: "present empty"}, {name: "missing", nilValue: true}, {name: "wrong type", wrongType: true}, {name: "error owned", text: "discard", status: -25202}, {name: "cancel owned", text: "discard", cancel: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			value := cf.CFStringCreateMutable(0, 0)
			defer lib.Release(uintptr(value))
			cf.CFStringAppendCString(value, tt.text, cf.CFStringEncoding(cf.KCFStringEncodingUTF8))
			calls := 0
			count := titleRetainCount(t)
			baseline := count(uintptr(value))
			contextTitleCopy = func(ref, key uintptr, out *uintptr) int32 {
				calls++
				if ref != 321 || contextStringValue(key) != "AXTitle" {
					t.Fatal("wrong AX selector")
				}
				if !tt.nilValue {
					if tt.wrongType {
						*out = uintptr(cf.KCFBooleanTrue)
					} else {
						*out = uintptr(value)
					}
					lib.Retain(*out)
				}
				if tt.cancel {
					cancel()
				}
				return tt.status
			}
			got, err := readContextTitle(ctx, 321, 7, 123, "")
			if gotCount := count(uintptr(value)); gotCount != baseline {
				t.Fatalf("retained=%d want=%d", gotCount, baseline)
			}
			present := !tt.nilValue && !tt.wrongType && tt.status == 0 && !tt.cancel
			if calls != 1 || got.Present != present || present && got.Text != tt.text || !present && got.Text != "" || tt.cancel && !errors.Is(err, context.Canceled) || !tt.cancel && err != nil {
				t.Fatalf("title=%+v err=%v calls=%d", got, err, calls)
			}
		})
	}
}

func TestContextTitleBindings(t *testing.T) {
	for _, stage := range []string{"success", "open", "second open", "release missing", "zero symbol", "register"} {
		t.Run(stage, func(t *testing.T) {
			opens := 0
			var closed []uintptr
			name := ""
			registrations := 0
			loader := contextTitleLoader{
				open: func(string, int) (uintptr, error) {
					opens++
					if stage == "open" && opens == 1 || stage == "second open" && opens == 2 {
						return 0, errors.New("unavailable")
					}
					return uintptr(opens), nil
				},
				symbol: func(_ uintptr, n string) (uintptr, error) {
					name = n
					if stage == "release missing" && n == "CFRelease" {
						return 0, errors.New("missing")
					}
					if stage == "zero symbol" && n == "CGWindowLevelForKey" {
						return 0, nil
					}
					return 1, nil
				},
				register: func(any, uintptr) {
					if stage == "register" && name == "CGWindowLevelForKey" {
						panic("registration rejected")
					}
					registrations++
				},
				close: func(h uintptr) error { closed = append(closed, h); return nil }}
			f, err := openContextTitleFunctions(loader)
			if stage == "success" {
				if err != nil || f == nil || registrations != 17 {
					t.Fatalf("f=%v err=%v registered=%d", f, err, registrations)
				}
			} else if err == nil || f != nil {
				t.Fatalf("f=%v err=%v", f, err)
			}
			var want []uintptr
			switch stage {
			case "second open", "release missing":
				want = []uintptr{1}
			case "zero symbol", "register":
				want = []uintptr{2, 1}
			}
			if !reflect.DeepEqual(closed, want) {
				t.Fatalf("closed=%v want=%v", closed, want)
			}
		})
	}
}

func TestContextCapturePIDBounds(t *testing.T) {
	for _, pid := range []int{0, -1, 1 << 31} {
		if out, err := CaptureContextWindow(t.Context(), computeruse.AppInfo{PID: pid}, 1, nil, 1, "omit"); err == nil || len(out.Nodes) != 0 || out.Title != nil {
			t.Fatalf("PID=%d capture=%+v err=%v", pid, out, err)
		}
	}
}

func titleRetainCount(t *testing.T) func(uintptr) int {
	t.Helper()
	h, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { purego.Dlclose(h) })
	symbol, err := purego.Dlsym(h, "CFGetRetainCount")
	if err != nil || symbol == 0 {
		t.Fatalf("retain symbol=%d err=%v", symbol, err)
	}
	var count func(uintptr) int
	purego.RegisterFunc(&count, symbol)
	return count
}

func ExampleContextTitle() {
	absent := ContextTitle{}
	empty := ContextTitle{Present: true}
	fmt.Printf("absent: present=%t text=%q\n", absent.Present, absent.Text)
	fmt.Printf("empty: present=%t text=%q\n", empty.Present, empty.Text)
	// Output:
	// absent: present=false text=""
	// empty: present=true text=""
}

func TestContextTitleNativeFlow(t *testing.T) {
	originalLoad, originalCopy := loadContextTitleFunctions, contextTitleCopy
	defer func() { loadContextTitleFunctions, contextTitleCopy = originalLoad, originalCopy }()
	for _, tt := range []struct {
		name                string
		nameValue           *string
		nilCG               bool
		count               int
		badName             bool
		bundle              string
		layer               any
		want                ContextTitle
		axCalls, levelCalls int
	}{
		{name: "CG nonempty", nameValue: newTitleString("CG"), count: 1, want: ContextTitle{"CG", true}},
		{name: "CG empty", nameValue: newTitleString(""), count: 1, want: ContextTitle{"", true}},
		{name: "nil CG fallback", nilCG: true, want: ContextTitle{"AX", true}, axCalls: 1},
		{name: "zero CG fallback", count: 0, want: ContextTitle{"AX", true}, axCalls: 1},
		{name: "missing name fallback", count: 1, want: ContextTitle{"AX", true}, axCalls: 1},
		{name: "bad name fallback", count: 1, badName: true, want: ContextTitle{"AX", true}, axCalls: 1},
		{name: "Finder exact key", nameValue: newTitleString(""), count: 1, bundle: "com.apple.finder", layer: int64(18), want: ContextTitle{"Desktop", true}, levelCalls: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			actual, err := originalLoad()
			if err != nil {
				t.Fatal(err)
			}
			f := *actual
			array := titleTestDescriptions(t, &f, int64(7), int64(123), tt.layer, tt.nameValue, tt.count)
			lib, err := cfhandle.Open()
			if err != nil {
				t.Fatal(err)
			}
			f.descriptions = func(uintptr) uintptr {
				if tt.nilCG {
					return 0
				}
				lib.Retain(array)
				return array
			}
			if tt.badName {
				original := f.dictionaryValue
				f.dictionaryValue = func(dict, key uintptr) uintptr {
					keyText, _, err := f.string(t.Context(), key)
					if err != nil {
						t.Fatal(err)
					}
					if keyText == "kCGWindowName" {
						return uintptr(cf.KCFBooleanTrue)
					}
					return original(dict, key)
				}
			}
			a, l := 0, 0
			f.level = func(key cg.CGWindowLevelKey) cg.CGWindowLevel {
				l++
				if key != 18 {
					t.Fatalf("desktop key=%d", key)
				}
				return 18
			}
			loadContextTitleFunctions = func() (*contextTitleFunctions, error) { return &f, nil }
			value := cf.CFStringCreateWithCString(0, "AX", cf.CFStringEncoding(cf.KCFStringEncodingUTF8))
			defer lib.Release(uintptr(value))
			contextTitleCopy = func(ref, key uintptr, out *uintptr) int32 {
				a++
				if ref != 321 || contextStringValue(key) != "AXTitle" {
					t.Fatal("wrong AX callback")
				}
				lib.Retain(uintptr(value))
				*out = uintptr(value)
				return 0
			}
			got, err := readContextTitle(t.Context(), 321, 7, 123, tt.bundle)
			if got != tt.want || err != nil || a != tt.axCalls || l != tt.levelCalls {
				t.Fatalf("title=%+v err=%v AX=%d level=%d", got, err, a, l)
			}
		})
	}
}

func TestContextTitleCGMalformedCounts(t *testing.T) {
	base := titleTestFunctions(t)
	value := base.stringCreate(0, unsafe.SliceData([]byte("label")), 5, uint32(cf.KCFStringEncodingUTF8), false)
	defer base.release(value)
	for _, tt := range []struct {
		name             string
		measured, copied int
		cancel           bool
	}{
		{"zero", 0, 0, false}, {"negative", -1, 0, false}, {"short", 5, 4, false}, {"long", 5, 6, false}, {"invalidUTF8", 5, 5, false}, {"cancel malformed", 0, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := *base
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			f.stringBytes = func(_ uintptr, r cf.CFRange, _ uint32, _ byte, _ bool, data *byte, _ int, used *int) int {
				calls++
				if data == nil {
					*used = tt.measured
				} else {
					buffer := unsafe.Slice(data, 5)
					copy(buffer, "label")
					if tt.name == "invalidUTF8" {
						buffer[0] = 0xff
					}
					*used = tt.copied
				}
				if tt.cancel {
					cancel()
				}
				return r.Length
			}
			text, present, err := f.string(ctx, value)
			if text != "" || present || tt.cancel && !errors.Is(err, context.Canceled) || !tt.cancel && err != nil || tt.measured <= 0 && calls != 1 {
				t.Fatalf("text=%q present=%v err=%v calls=%d", text, present, err, calls)
			}
		})
	}
}

func TestContextTitleCGBoundaryCancellation(t *testing.T) {
	for _, stage := range []string{"count", "array value", "key", "dictionary value", "number type", "number float", "number value", "string length", "string count", "string copy"} {
		t.Run(stage, func(t *testing.T) {
			f := titleTestFunctions(t)
			array := titleTestDescriptions(t, f, int64(7), int64(123), int64(18), newTitleString("CG"), 1)
			count := titleRetainCount(t)
			baseline := count(array)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			lib, err := cfhandle.Open()
			if err != nil {
				t.Fatal(err)
			}
			f.descriptions = func(uintptr) uintptr { lib.Retain(array); return array }
			switch stage {
			case "count":
				original := f.arrayCount
				f.arrayCount = func(v uintptr) int { n := original(v); cancel(); return n }
				f.arrayValue = func(uintptr, int) uintptr { t.Fatal("array value after count cancellation"); return 0 }
			case "array value":
				original := f.arrayValue
				f.arrayValue = func(v uintptr, i int) uintptr { value := original(v, i); cancel(); return value }
				f.dictionaryType = func() uintptr { t.Fatal("dictionary decode after cancellation"); return 0 }
			case "key":
				original := f.stringCreate
				f.stringCreate = func(a uintptr, p *byte, n int, e uint32, b bool) uintptr {
					value := original(a, p, n, e, b)
					cancel()
					return value
				}
				f.dictionaryValue = func(uintptr, uintptr) uintptr { t.Fatal("dictionary read after key cancellation"); return 0 }
			case "dictionary value":
				original := f.dictionaryValue
				f.dictionaryValue = func(d, k uintptr) uintptr { v := original(d, k); cancel(); return v }
				f.numberType = func() uintptr { t.Fatal("number after dictionary cancellation"); return 0 }
			case "number type":
				original := f.numberType
				f.numberType = func() uintptr { v := original(); cancel(); return v }
				f.numberFloat = func(uintptr) bool { t.Fatal("float check after type cancellation"); return false }
			case "number float":
				original := f.numberFloat
				f.numberFloat = func(v uintptr) bool { b := original(v); cancel(); return b }
				f.numberValue = func(uintptr, cf.CFNumberType, unsafe.Pointer) bool {
					t.Fatal("number value after float cancellation")
					return false
				}
			case "number value":
				original := f.numberValue
				calls := 0
				f.numberValue = func(v uintptr, k cf.CFNumberType, p unsafe.Pointer) bool {
					calls++
					if calls > 1 {
						t.Fatal("second number after cancellation")
					}
					ok := original(v, k, p)
					cancel()
					return ok
				}
			case "string length":
				original := f.stringLength
				f.stringLength = func(v uintptr) int { n := original(v); cancel(); return n }
				f.stringBytes = func(uintptr, cf.CFRange, uint32, byte, bool, *byte, int, *int) int {
					t.Fatal("conversion after length cancellation")
					return 0
				}
			case "string count", "string copy":
				original := f.stringBytes
				calls := 0
				f.stringBytes = func(v uintptr, r cf.CFRange, e uint32, l byte, b bool, p *byte, n int, u *int) int {
					calls++
					if stage == "string count" && calls > 1 {
						t.Fatal("copy after count cancellation")
					}
					got := original(v, r, e, l, b, p, n, u)
					if stage == "string count" || p != nil {
						cancel()
					}
					return got
				}
			}
			got, err := f.read(ctx, 7, 123)
			if got != (contextCGTitle{}) || !errors.Is(err, context.Canceled) {
				t.Fatalf("title=%+v err=%v", got, err)
			}
			if after := count(array); after != baseline {
				t.Fatalf("retained result=%d want=%d", after, baseline)
			}
		})
	}
}
