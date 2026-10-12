package appstate

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	cf "github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func nativeURLTestValue(t *testing.T, spelling string, base uintptr) uintptr {
	t.Helper()
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	bytes := []byte(spelling)
	text := cf.CFStringCreateWithBytes(0, bytes, cf.CFIndex(len(bytes)), cf.CFStringEncoding(cf.KCFStringEncodingUTF8), false)
	if text == 0 {
		t.Fatal("create URL string")
	}
	defer lib.Release(uintptr(text))
	value := cf.CFURLCreateWithString(0, text, cf.CFURLRef(base))
	if value == 0 {
		t.Fatal("create URL")
	}
	t.Cleanup(func() { lib.Release(uintptr(value)) })
	return uintptr(value)
}

func TestNativeURLLexicalHost(t *testing.T) {
	f, err := loadContextURLFunctions()
	if err != nil {
		t.Fatal(err)
	}
	base := nativeURLTestValue(t, "https://www.example.test/dir/root?q=base", 0)
	for _, tt := range []struct {
		name, input      string
		base             uintptr
		metadata, detail string
		present          bool
	}{
		{"http", "http://www.example.test/a?q=x#f", 0, "http://www.example.test/a?q=x#f", "example.test/a?q=x#f", true},
		{"double prefix", "https://www.www.example.test/a", 0, "https://www.www.example.test/a", "www.example.test/a", true},
		{"case sensitive", "HTTPS://WWW.example.test/a", 0, "HTTPS://WWW.example.test/a", "HTTPS://WWW.example.test/a", true},
		{"ftp", "ftp://www.example.test/a", 0, "ftp://www.example.test/a", "ftp://example.test/a", true},
		{"relative", "../next?q=a%20b#f", base, "https://www.example.test/next?q=a%20b#f", "../next?q=a%20b#f", true},
		{"relative no base", "../next", 0, "../next", "", false},
		{"protocol relative", "//www.other.test/a", base, "https://www.other.test/a", "other.test/a", true},
		{"query only", "?q=x", base, "https://www.example.test/dir/root?q=x", "?q=x", true},
		{"empty relative", "", base, "https://www.example.test/dir/root?q=base", "", true},
		{"file", "file:///Users/example/a%20b", 0, "file:///Users/example/a%20b", "file:///Users/example/a%20b", true},
		{"data", "data:text/plain,a", 0, "data:text/plain,a", "", false},
		{"webdoc", "webdoc://a/b", 0, "webdoc://a/b", "", false},
		{"encoded Unicode", "https://example.test/%C3%A9/%E6%97%A5?q=%F0%9F%98%80", 0, "https://example.test/%C3%A9/%E6%97%A5?q=%F0%9F%98%80", "example.test/%C3%A9/%E6%97%A5?q=%F0%9F%98%80", true},
		{"encoded NUL", "https://example.test/a%00b", 0, "https://example.test/a%00b", "example.test/a%00b", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			value := nativeURLTestValue(t, tt.input, tt.base)
			for _, role := range []string{"AXLink", "AXImage"} {
				charged := 0
				out, err := f.lexical(context.Background(), value, role, func(n int) error { charged += n; return nil })
				want := nativeURLLexical{metadata: tt.metadata, detail: nativeOptionalString{tt.detail, tt.present}}
				if role == "AXImage" {
					want.detail = nativeOptionalString{}
				}
				if err != nil || out != want {
					t.Fatalf("role=%s got=%+v err=%v want=%+v", role, out, err, want)
				}
				if charged < len(out.metadata)+len(out.detail.text) {
					t.Fatalf("undercharged: %d", charged)
				}
			}
		})
	}
}

func TestNativeURLRejectedClassAndBudget(t *testing.T) {
	f, err := loadContextURLFunctions()
	if err != nil {
		t.Fatal(err)
	}
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	wrong := cf.CFStringCreateWithCString(0, "https://example.test", cf.CFStringEncoding(cf.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(wrong))
	integer := int64(42)
	number := cf.CFNumberCreate(0, cf.KCFNumberSInt64Type, unsafe.Pointer(&integer))
	defer lib.Release(uintptr(number))
	for _, value := range []uintptr{0, uintptr(wrong), uintptr(number), uintptr(cf.KCFNull), uintptr(cf.KCFBooleanTrue)} {
		out, err := f.lexical(context.Background(), value, "AXLink", func(int) error { t.Fatal("charged rejected object"); return nil })
		if err != nil || out != (nativeURLLexical{}) {
			t.Fatalf("out=%+v err=%v", out, err)
		}
	}
	value := nativeURLTestValue(t, "https://www.example.test/a", 0)
	remaining := 1
	out, err := f.lexical(context.Background(), value, "AXLink", func(n int) error {
		if n > remaining {
			return ErrCaptureResourceLimit
		}
		remaining -= n
		return nil
	})
	if !errors.Is(err, ErrCaptureResourceLimit) || out != (nativeURLLexical{}) {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestNativeURLLease(t *testing.T) {
	ctx := context.Background()
	l, _ := leaseTest(t, ctx)
	value := nativeURLTestValue(t, "https://example.test/a", 0)
	if _, err := l.url(ctx, value, "AXLink"); !errors.Is(err, ErrContextTreeUnavailable) {
		t.Fatalf("unowned error=%v", err)
	}
	if err := l.own(ctx, value); err != nil {
		t.Fatal(err)
	}
	out, err := l.url(ctx, value, "AXLink")
	if err != nil || out.detail.text != "example.test/a" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	if l.text < len(out.metadata)+len(out.detail.text) {
		t.Fatalf("ledger=%d", l.text)
	}
	l.close()
	if _, err := l.url(ctx, value, "AXLink"); !errors.Is(err, ErrContextTreeUnavailable) {
		t.Fatalf("closed error=%v", err)
	}
}

func TestNativeURLStringCopyBoundaries(t *testing.T) {
	f, err := loadContextURLFunctions()
	if err != nil {
		t.Fatal(err)
	}
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"", "a\x00b", "é日本語😀", strings.Repeat("a", 100)} {
		bytes := []byte(text)
		value := cf.CFStringCreateWithBytes(0, bytes, cf.CFIndex(len(bytes)), cf.CFStringEncoding(cf.KCFStringEncodingUTF8), false)
		got, err := f.copyString(context.Background(), uintptr(value), func(int) error { return nil })
		lib.Release(uintptr(value))
		if err != nil || got != text {
			t.Fatalf("got=%q err=%v want=%q", got, err, text)
		}
	}
	mock := *f
	calls := 0
	mock.stringLength = func(uintptr) int { return 10 }
	mock.stringBytes = func(_ uintptr, _ cf.CFRange, _ uint32, _ byte, _ bool, p *byte, _ int, used *int) int {
		calls++
		if p == nil {
			*used = 10
		} else {
			copy(unsafe.Slice(p, 10), "0123456789")
			*used = 9
		}
		return 10
	}
	value := cf.CFStringCreateWithCString(0, "a", cf.CFStringEncoding(cf.KCFStringEncodingUTF8))
	defer lib.Release(uintptr(value))
	if _, err := mock.copyString(context.Background(), uintptr(value), func(int) error { return nil }); !errors.Is(err, ErrContextTreeUnavailable) || calls != 2 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
	calls = 0
	if _, err := mock.copyString(context.Background(), uintptr(value), func(int) error { return ErrCaptureResourceLimit }); !errors.Is(err, ErrCaptureResourceLimit) || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestNativeURLCancellationOwnership(t *testing.T) {
	real, err := loadContextURLFunctions()
	if err != nil {
		t.Fatal(err)
	}
	value := nativeURLTestValue(t, "https://www.example.test/a?q=x#f", 0)
	run := func(stop int) int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		f := *real
		calls, pushed, popped, allocated, released := 0, 0, 0, 0, 0
		for _, fn := range []struct {
			name   string
			target any
		}{
			{"typeID", &f.typeID}, {"urlType", &f.urlType}, {"stringType", &f.stringType}, {"stringLength", &f.stringLength}, {"stringBytes", &f.stringBytes}, {"object", &f.object}, {"indexObject", &f.indexObject}, {"initURL", &f.initURL}, {"boolean", &f.boolean}, {"kindOf", &f.kindOf}, {"setObject", &f.setObject}, {"void", &f.void}, {"poolPush", &f.poolPush}, {"poolPop", &f.poolPop},
		} {
			field := reflect.ValueOf(fn.target).Elem()
			name := fn.name
			original := reflect.ValueOf(field.Interface())
			field.Set(reflect.MakeFunc(field.Type(), func(args []reflect.Value) []reflect.Value {
				if name == "poolPop" {
					popped++
					return original.Call(args)
				}
				if name == "void" {
					released++
					return original.Call(args)
				}
				if ctx.Err() != nil {
					t.Fatalf("read %s after cancellation", name)
				}
				result := original.Call(args)
				if name == "poolPush" {
					pushed++
				}
				if name == "object" && args[1].Uint() == uint64(f.alloc) && result[0].Uint() != 0 {
					allocated++
				}
				calls++
				if calls == stop {
					cancel()
				}
				return result
			}))
		}
		out, err := f.lexical(ctx, value, "AXLink", func(int) error { return ctx.Err() })
		if stop == 0 {
			if err != nil || !out.detail.present {
				t.Fatalf("baseline out=%+v err=%v", out, err)
			}
		} else if !errors.Is(err, context.Canceled) || out != (nativeURLLexical{}) {
			t.Fatalf("stop=%d out=%+v err=%v", stop, out, err)
		}
		if pushed != popped || allocated != released {
			t.Fatalf("stop=%d pools=%d/%d allocations=%d/releases=%d", stop, pushed, popped, allocated, released)
		}
		return calls
	}
	count := run(0)
	for stop := 1; stop <= count; stop++ {
		t.Run(fmt.Sprint(stop), func(t *testing.T) { run(stop) })
	}
}

func TestNativeURLChargeCancellation(t *testing.T) {
	real, err := loadContextURLFunctions()
	if err != nil {
		t.Fatal(err)
	}
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"", "a"} {
		bytes := []byte(text)
		value := cf.CFStringCreateWithBytes(0, bytes, cf.CFIndex(len(bytes)), cf.CFStringEncoding(cf.KCFStringEncodingUTF8), false)
		f := *real
		ctx, cancel := context.WithCancel(context.Background())
		original := f.stringBytes
		f.stringBytes = func(v uintptr, r cf.CFRange, e uint32, b byte, x bool, p *byte, n int, u *int) int {
			if ctx.Err() != nil {
				t.Fatal("bytes read after charge cancellation")
			}
			return original(v, r, e, b, x, p, n, u)
		}
		out, err := f.copyString(ctx, uintptr(value), func(int) error { cancel(); return nil })
		lib.Release(uintptr(value))
		cancel()
		if !errors.Is(err, context.Canceled) || out != "" {
			t.Fatalf("text=%q out=%q err=%v", text, out, err)
		}
	}
}

func TestNativeURLInitializerOwnership(t *testing.T) {
	real, err := loadContextURLFunctions()
	if err != nil {
		t.Fatal(err)
	}
	value := nativeURLTestValue(t, "https://www.example.test/a", 0)
	for _, nilResult := range []bool{true, false} {
		f := *real
		releases := 0
		f.void = func(receiver, selector uintptr) { releases++; real.void(receiver, selector) }
		f.initURL = func(allocated, selector, original uintptr, resolve bool) uintptr {
			if original != value || resolve {
				t.Fatal("lost original URL or resolved base")
			}
			// Model valid ObjC initializer consumption of the allocated receiver.
			real.void(allocated, real.release)
			if nilResult {
				return 0
			}
			replacement := real.object(real.componentsClass, real.alloc)
			return real.initURL(replacement, selector, original, resolve)
		}
		out, err := f.lexical(context.Background(), value, "AXLink", func(int) error { return nil })
		wantReleases := 1
		if nilResult {
			wantReleases = 0
		}
		if err != nil || out.metadata != "https://www.example.test/a" || out.detail.present == nilResult || releases != wantReleases {
			t.Fatalf("nil=%v out=%+v err=%v releases=%d want=%d", nilResult, out, err, releases, wantReleases)
		}
	}
}
