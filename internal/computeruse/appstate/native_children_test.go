package appstate

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"

	as "github.com/tmc/apple/applicationservices"
	cf "github.com/tmc/apple/corefoundation"
	cg "github.com/tmc/apple/coregraphics"
)

type childTestCFFunctions struct {
	arrayCreate    func(uintptr, *uintptr, int, uintptr) uintptr
	retainCount    func(uintptr) int
	arrayCallbacks uintptr
}

// childTestCF loads only the Core Foundation operations used by these fixtures.
func childTestCF(t *testing.T) *childTestCFFunctions {
	t.Helper()
	loader := contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}
	h, err := loader.open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := loader.close(h); err != nil {
			t.Error(err)
		}
	})
	f := new(childTestCFFunctions)
	for _, entry := range []struct {
		name   string
		target any
	}{
		{"CFArrayCreate", &f.arrayCreate},
		{"CFGetRetainCount", &f.retainCount},
	} {
		if err := bindContextTitleFunction(loader, h, entry.name, entry.target); err != nil {
			t.Fatal(err)
		}
	}
	f.arrayCallbacks, err = loader.symbol(h, "kCFTypeArrayCallBacks")
	if err != nil {
		t.Fatal(err)
	}
	if f.arrayCallbacks == 0 {
		t.Fatal("missing kCFTypeArrayCallBacks")
	}
	return f
}

func childTestRetains(t *testing.T, ref uintptr) int {
	t.Helper()
	return childTestCF(t).retainCount(ref)
}

func childTestFunctions(t *testing.T) (*contextTitleFunctions, *nativeChildGeometryFunctions) {
	t.Helper()
	f, e := loadContextTitleFunctions()
	if e != nil {
		t.Fatal(e)
	}
	g, e := loadNativeChildGeometryFunctions()
	if e != nil {
		t.Fatal(e)
	}
	return f, g
}
func childTestRef(t *testing.T, pid int32) uintptr {
	t.Helper()
	ref := uintptr(as.AXUIElementCreateApplication(pid))
	if ref == 0 {
		t.Fatal("create receiver")
	}
	f, _ := childTestFunctions(t)
	t.Cleanup(func() { f.release(ref) })
	return ref
}
func childTestArray(t *testing.T, f *contextTitleFunctions, refs []uintptr) uintptr {
	t.Helper()
	var p *uintptr
	if len(refs) > 0 {
		p = &refs[0]
	}
	// Callback structure address is a native address, never a Go-buffer handle.
	h := childTestCF(t)
	ref := h.arrayCreate(0, p, len(refs), h.arrayCallbacks)
	if ref == 0 {
		t.Fatal("create array")
	}
	t.Cleanup(func() { f.release(ref) })
	return ref
}
func childTestReader(t *testing.T, ctx context.Context, count int64, refs []uintptr) (*nativeChildReader, uintptr, *[]string) {
	t.Helper()
	l, _ := leaseTest(t, ctx)
	l.limits.maxOrigins = 1000
	l.limits.maxOwnedRefs = 2000
	l.limits.maxAXCalls = 2000
	f, g := childTestFunctions(t)
	parent := childTestRef(t, int32(os.Getpid()))
	origin := leaseOrigin(t, l, parent)
	array := childTestArray(t, f, refs)
	tx, e := l.newTransaction(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	calls := new([]string)
	r := &nativeChildReader{lease: l, tx: tx, fresh: func(_ context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
		return nativeLeaseFreshResult{}, nil
	}}
	r.f = nativeChildFunctions{
		count: func(_ context.Context, _ uintptr, key string) (int64, int32, error) {
			*calls = append(*calls, "count:"+key)
			if key == "AXChildren" {
				return count, 0, nil
			}
			return 0, 0, nil
		},
		copy: func(_ context.Context, _ uintptr, key string) (uintptr, int32, error) {
			*calls = append(*calls, "copy:"+key)
			if key == "AXChildren" {
				l.f.retain(array)
				return array, 0, nil
			}
			return 0, -25212, nil
		},
		subset: func(_ context.Context, _ uintptr, key string, index, max int) (uintptr, int32, error) {
			*calls = append(*calls, "subset:"+key)
			l.f.retain(array)
			return array, 0, nil
		},
		arrayCount: func(ctx context.Context, ref uintptr) (int, error) { return nativeChildArrayCount(ctx, ref, f) },
		array: func(ctx context.Context, ref uintptr, max int) ([]uintptr, int, error) {
			return nativeChildArray(ctx, ref, max, f, uintptr(as.AXUIElementGetTypeID()))
		},
		rect: g.rectangle,
	}
	return r, origin, calls
}
func TestNativeChildrenCountBranches(t *testing.T) {
	for _, tt := range []struct {
		name   string
		count  int64
		want   []string
		length int
	}{
		{"zero", 0, []string{"count:AXChildren"}, 0},
		{"whole100", 100, []string{"count:AXChildren", "copy:AXChildren"}, 3},
		{"geometry101", 101, []string{"count:AXChildren", "count:AXVisibleRows", "count:AXVisibleChildren", "copy:AXChildren", "copy:AXFrame", "copy:AXPosition"}, 0},
		{"geometry499", 499, []string{"count:AXChildren", "count:AXVisibleRows", "count:AXVisibleChildren", "copy:AXChildren", "copy:AXFrame", "copy:AXPosition"}, 0},
		{"omit500", 500, []string{"count:AXChildren", "count:AXVisibleRows", "count:AXVisibleChildren"}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			refs := []uintptr{childTestRef(t, 1800001), childTestRef(t, 1800002), childTestRef(t, 1800003)}
			r, o, calls := childTestReader(t, t.Context(), tt.count, refs)
			// Missing parent and child geometry: verify no Size query follows nil Position.
			out, e := r.children(t.Context(), o)
			if e != nil {
				t.Fatal(e)
			}
			if len(out.origins) != tt.length {
				t.Fatalf("length=%d", len(out.origins))
			}
			got := *calls
			if tt.count == 101 || tt.count == 499 {
				got = got[:len(tt.want)]
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("calls=%v want=%v", got, tt.want)
			}
			if tt.count == 100 && (!out.reportedPresent || out.reported != 100 || out.rawCount != 3) {
				t.Fatalf("count lost: %+v", out)
			}
		})
	}
}
func TestNativeChildrenIntervals(t *testing.T) {
	for _, tt := range []struct {
		name       string
		mask       []bool
		start, end int
	}{
		{"equal last", []bool{true, true, false, true, true}, 3, 5},
		{"longest", []bool{true, false, true, true, false, true}, 2, 4},
		{"no run", []bool{false, false}, 0, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, b, found := nativeChildLongest(tt.mask)
			if a != tt.start || b != tt.end || found != (tt.end > tt.start) {
				t.Fatalf("%d,%d,%v", a, b, found)
			}
		})
	}
	mask := make([]bool, 33)
	for i := 0; i < len(mask); i += 3 {
		mask[i] = true
	}
	if a, b, ok := nativeChildLongest(mask); !ok || a != 30 || b != 31 {
		t.Fatalf("streaming last tie %d,%d,%v", a, b, ok)
	}
	for _, tt := range []struct{ start, end, count, budget, wstart, wend int }{
		{2, 3, 7, 4, 0, 4}, {0, 1, 7, 4, 0, 4}, {6, 7, 7, 4, 3, 7}, {2, 102, 110, 100, 2, 102}, {2, 103, 110, 100, 2, 103}, {2, 3, 7, 0, 2, 3},
	} {
		a, b := nativeChildExpand(tt.start, tt.end, tt.count, tt.budget)
		if a != tt.wstart || b != tt.wend {
			t.Fatalf("expand %+v => %d,%d", tt, a, b)
		}
	}
}
func TestNativeChildrenRectangleOracle(t *testing.T) {
	rects := []nativeChildRect{{0, 0, 10, 10}, {10, 0, 10, 10}, {20, 0, 1, 1}, {0, 0, 0, 0}, {10, 10, -5, -5}, {2, 2, 1, 1}}
	for _, a := range rects {
		convert := func(r nativeChildRect) cf.CGRect {
			return cf.CGRect{Origin: cf.CGPoint{X: r.x, Y: r.y}, Size: cf.CGSize{Width: r.width, Height: r.height}}
		}
		inset, e := nativeChildInset(a)
		native := cg.CGRectInset(convert(a), 1, 1)
		if e != nil || inset != (nativeChildRect{native.Origin.X, native.Origin.Y, native.Size.Width, native.Size.Height}) {
			t.Fatalf("inset %+v got=%+v want=%+v err=%v", a, inset, native, e)
		}
		for _, b := range rects {
			convert := func(r nativeChildRect) cf.CGRect {
				return cf.CGRect{Origin: cf.CGPoint{X: r.x, Y: r.y}, Size: cf.CGSize{Width: r.width, Height: r.height}}
			}
			want := cg.CGRectIntersectsRect(convert(a), convert(b))
			if got, e := nativeChildIntersects(a, b); e != nil || got != want {
				t.Fatalf("a=%+v b=%+v got=%v want=%v", a, b, got, want)
			}
		}
	}
}
func TestNativeChildrenArrayQualification(t *testing.T) {
	f, _ := childTestFunctions(t)
	a := childTestRef(t, 1800101)
	b := childTestRef(t, 1800102)
	raw := childTestArray(t, f, []uintptr{a, b, a})
	base := childTestRetains(t, a)
	refs, n, e := nativeChildArray(t.Context(), raw, 3, f, uintptr(as.AXUIElementGetTypeID()))
	if e != nil || n != 3 || !reflect.DeepEqual(refs, []uintptr{a, b, a}) {
		t.Fatalf("refs=%v n=%d err=%v", refs, n, e)
	}
	if childTestRetains(t, a) != base {
		t.Fatal("borrowed array decoder retained member")
	}
	if _, _, e := nativeChildArray(t.Context(), raw, 2, f, uintptr(as.AXUIElementGetTypeID())); !errors.Is(e, ErrCaptureResourceLimit) {
		t.Fatal("prefix admitted", e)
	}
	s := cf.CFStringCreateMutable(0, 0)
	defer f.release(uintptr(s))
	bad := childTestArray(t, f, []uintptr{a, uintptr(s), b})
	if refs, _, e := nativeChildArray(t.Context(), bad, 3, f, uintptr(as.AXUIElementGetTypeID())); !errors.Is(e, ErrContextTreeUnavailable) || refs != nil {
		t.Fatal("foreign member admitted", refs, e)
	}
}
func TestNativeChildrenAXValueTypes(t *testing.T) {
	f, g := childTestFunctions(t)
	for kind := 1; kind <= 3; kind++ {
		words := [4]float64{3, 4, 5, 6}
		ref := uintptr(as.AXValueCreate(as.AXValueType(kind), unsafe.Pointer(&words[0])))
		if ref == 0 {
			t.Fatal("create AXValue")
		}
		func() {
			defer f.release(ref)
			for want := 1; want <= 3; want++ {
				got, present, e := g.rectangle(t.Context(), ref, want)
				if e != nil || present != (kind == want) {
					t.Fatalf("kind=%d want=%d got=%+v present=%v err=%v", kind, want, got, present, e)
				}
			}
		}()
	}
}

func TestNativeChildrenSupportOrdering(t *testing.T) {
	for _, tt := range []struct {
		name      string
		p, q      []string
		qp, allow bool
	}{
		{"absent empty", nil, nil, false, true}, {"absent missing", []string{"AXRows"}, nil, false, false},
		{"Q empty", []string{"AXRows"}, []string{}, true, true}, {"Q contains P missing", nil, []string{"AXChildren"}, true, false},
		{"Q contains P present", []string{"AXChildren"}, []string{"AXChildren"}, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := childTestRef(t, 1800201)
			r, o, calls := childTestReader(t, t.Context(), 1, []uintptr{a})
			f, _ := childTestFunctions(t)
			raw := childTestArray(t, f, []uintptr{a})
			p := nativeLeaseProducer{p: tt.p, q: tt.q, qPresent: tt.qp, d: []nativeLeaseAttribute{{key: "AXChildren", raw: raw, count: 7, countPresent: true}}}
			// Array hit wins even if count's support gate rejects this same key.
			out, e := r.array(t.Context(), o, p, "AXChildren", 0)
			if e != nil || len(out.origins) != 1 || out.reported != 7 || !out.ranged || out.end != 1 {
				t.Fatalf("array=%+v err=%v", out, e)
			}
			n, present, _, e := r.count(t.Context(), o, p, "AXChildren")
			if e != nil || present != tt.allow || tt.allow && n != 7 {
				t.Fatalf("count=%d present=%v err=%v", n, present, e)
			}
			if len(*calls) != 0 {
				t.Fatal("cache refetched", *calls)
			}
		})
	}
}
func TestNativeChildrenVisibleReplacement(t *testing.T) {
	a, b, c := childTestRef(t, 1800301), childTestRef(t, 1800302), childTestRef(t, 1800303)
	for _, tt := range []struct {
		name      string
		candidate []uintptr
		visible   []uintptr
		want      []uintptr
		count     int64
	}{
		{"raw order", []uintptr{a, b, c, a, b}, []uintptr{b, a}, []uintptr{a, b}, 499},
		{"short run fallback", []uintptr{a, c, b}, []uintptr{b, a}, []uintptr{b, a}, 499},
		{"duplicates fallback", []uintptr{a, b}, []uintptr{a, a, b}, []uintptr{a, a, b}, 499},
		{"500 reject", []uintptr{a, b}, []uintptr{b, a}, []uintptr{b, a}, 500},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r, o, calls := childTestReader(t, t.Context(), 200, tt.candidate)
			f, _ := childTestFunctions(t)
			visibleRaw := childTestArray(t, f, tt.visible)
			fullRaw := childTestArray(t, f, tt.candidate)
			r.f.count = func(_ context.Context, _ uintptr, key string) (int64, int32, error) {
				*calls = append(*calls, "count:"+key)
				switch key {
				case "AXChildren":
					return 200, 0, nil
				case "AXVisibleRows":
					return int64(len(tt.visible)), 0, nil
				case "AXRows":
					return tt.count, 0, nil
				}
				return 0, 0, nil
			}
			r.f.subset = func(_ context.Context, _ uintptr, key string, index, max int) (uintptr, int32, error) {
				*calls = append(*calls, "subset:"+key)
				if key != "AXVisibleRows" || index != 0 || max != 500 {
					t.Fatal("wrong visible query")
				}
				r.lease.f.retain(visibleRaw)
				return visibleRaw, 0, nil
			}
			r.f.copy = func(_ context.Context, _ uintptr, key string) (uintptr, int32, error) {
				*calls = append(*calls, "copy:"+key)
				if key != "AXRows" {
					t.Fatal("unchosen query", key)
				}
				r.lease.f.retain(fullRaw)
				return fullRaw, 0, nil
			}
			out, e := r.children(t.Context(), o)
			if e != nil {
				t.Fatal(e)
			}
			var actual []uintptr
			for _, token := range out.origins {
				ref, e := r.lease.receiver(t.Context(), token)
				if e != nil {
					t.Fatal(e)
				}
				actual = append(actual, ref)
			}
			if !reflect.DeepEqual(actual, tt.want) {
				t.Fatalf("refs=%v want=%v", actual, tt.want)
			}
			if tt.count == 500 {
				for _, call := range *calls {
					if call == "copy:AXRows" {
						t.Fatal("count500 queried full array")
					}
				}
			}
		})
	}
}
func TestNativeChildrenCachedSuperset(t *testing.T) {
	a, b, c := childTestRef(t, 1800401), childTestRef(t, 1800402), childTestRef(t, 1800403)
	r, o, calls := childTestReader(t, t.Context(), 200, []uintptr{c, a, b, c, a, b})
	f, _ := childTestFunctions(t)
	raw := childTestArray(t, f, []uintptr{c, a, b, c, a, b})
	p := nativeLeaseProducer{p: nil, d: []nativeLeaseAttribute{{key: "AXRows", raw: raw, count: 499, countPresent: true}}}
	oa, ob := leaseOrigin(t, r.lease, a), leaseOrigin(t, r.lease, b)
	visible := nativeChildren{origins: []uintptr{ob, oa}}
	out, e := r.visible(t.Context(), o, p, "AXVisibleRows", visible)
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(out.origins, []uintptr{oa, ob}) || out.start != 4 || out.end != 6 || out.reported != 499 || out.rawCount != 6 {
		t.Fatalf("superset=%+v", out)
	}
	if len(*calls) != 0 {
		t.Fatal("cached superset refetched", *calls)
	}
}
func TestNativeChildrenCopyCleanup(t *testing.T) {
	for _, mode := range []string{"error status", "cancel", "callback error", "count failure"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			a := childTestRef(t, 1800501)
			r, o, calls := childTestReader(t, ctx, 101, []uintptr{a})
			f, _ := childTestFunctions(t)
			raw := childTestArray(t, f, []uintptr{a})
			base := childTestRetains(t, raw)
			r.f.copy = func(context.Context, uintptr, string) (uintptr, int32, error) {
				r.lease.f.retain(raw)
				switch mode {
				case "cancel":
					cancel()
					return raw, 0, nil
				case "callback error":
					return raw, 0, ErrContextTreeUnavailable
				default:
					return raw, -25204, nil
				}
			}
			if mode == "count failure" {
				r.f.count = func(context.Context, uintptr, string) (int64, int32, error) { return 99, -25204, nil }
			}
			out, e := r.array(ctx, o, nativeLeaseProducer{}, "AXChildren", map[string]int{"count failure": 500}[mode])
			switch mode {
			case "cancel":
				if !errors.Is(e, context.Canceled) {
					t.Fatal(e)
				}
			case "callback error":
				if !errors.Is(e, ErrContextTreeUnavailable) {
					t.Fatal(e)
				}
			default:
				if e != nil || !out.sourceFailure || !out.absent {
					t.Fatalf("out=%+v err=%v", out, e)
				}
			}
			if childTestRetains(t, raw) != base {
				t.Fatal("Copy output leaked")
			}
			if mode == "count failure" && len(*calls) != 0 {
				t.Fatal("count failure performed copy", *calls)
			}
		})
	}
}
func TestNativeChildrenOriginalProducerMemo(t *testing.T) {
	a := childTestRef(t, 1800601)
	r, o, _ := childTestReader(t, t.Context(), 1, []uintptr{a})
	acquires := 0
	r.fresh = func(context.Context, uintptr) (nativeLeaseFreshResult, error) {
		acquires++
		return nativeLeaseFreshResult{}, nil
	}
	for i := 0; i < 2; i++ {
		out, e := r.children(t.Context(), o)
		if e != nil || len(out.origins) != 1 {
			t.Fatalf("out=%+v err=%v", out, e)
		}
	}
	if acquires != 1 {
		t.Fatal("producer recreated during reconstruction", acquires)
	}
	r.lease.limits.maxAXCalls = r.lease.calls
	if _, e := r.children(t.Context(), o); !errors.Is(e, ErrCaptureResourceLimit) {
		t.Fatal("ledger renewed", e)
	}
}

func TestNativeChildrenGeometryAndFallback(t *testing.T) {
	refs := []uintptr{childTestRef(t, 1800701), childTestRef(t, 1800702), childTestRef(t, 1800703)}
	r, o, calls := childTestReader(t, t.Context(), 101, refs)
	parent, _ := r.lease.receiver(t.Context(), o)
	f, _ := childTestFunctions(t)
	raw := childTestArray(t, f, refs)
	makeValue := func(kind int, words [4]float64) uintptr {
		v := uintptr(as.AXValueCreate(as.AXValueType(kind), unsafe.Pointer(&words[0])))
		if v == 0 {
			t.Fatal("create geometry")
		}
		t.Cleanup(func() { f.release(v) })
		return v
	}
	point := makeValue(1, [4]float64{0, 0})
	size := makeValue(2, [4]float64{10, 10})
	frame := makeValue(3, [4]float64{2, 2, 1, 1})
	r.f.copy = func(_ context.Context, ref uintptr, key string) (uintptr, int32, error) {
		*calls = append(*calls, "copy:"+key)
		v := uintptr(0)
		switch key {
		case "AXChildren":
			v = raw
		case "AXFrame":
			if ref != parent {
				v = frame
			}
		case "AXPosition":
			v = point
		case "AXSize":
			v = size
		}
		if v != 0 {
			r.lease.f.retain(v)
			return v, 0, nil
		}
		return 0, -25212, nil
	}
	out, e := r.children(t.Context(), o)
	if e != nil || len(out.origins) != 3 || !out.ranged || out.start != 0 || out.end != 3 || out.reported != 101 || !out.sourceFailure {
		t.Fatalf("geometry=%+v err=%v", out, e)
	}
	want := []string{"count:AXChildren", "count:AXVisibleRows", "count:AXVisibleChildren", "copy:AXChildren", "copy:AXFrame", "copy:AXPosition", "copy:AXSize", "copy:AXFrame", "copy:AXFrame", "copy:AXFrame"}
	if !reflect.DeepEqual(*calls, want) {
		t.Fatalf("calls=%v", *calls)
	}
	// A cached wrong geometry type falls through to the permitted live frame.
	p := nativeLeaseProducer{d: []nativeLeaseAttribute{{key: "AXFrame", raw: point}}}
	v, present, e := r.rectangle(t.Context(), out.origins[0], p)
	if e != nil || !present || v != (nativeChildRect{2, 2, 1, 1}) {
		t.Fatalf("cached invalid fallback=%+v,%v,%v", v, present, e)
	}
}
func TestNativeChildrenVisibleRowsPriority(t *testing.T) {
	a := childTestRef(t, 1800801)
	r, o, calls := childTestReader(t, t.Context(), 200, []uintptr{a})
	r.f.count = func(_ context.Context, _ uintptr, key string) (int64, int32, error) {
		*calls = append(*calls, "count:"+key)
		switch key {
		case "AXChildren":
			return 200, 0, nil
		case "AXVisibleRows", "AXVisibleChildren":
			return 1, 0, nil
		}
		return 0, 0, nil
	}
	if out, e := r.children(t.Context(), o); e != nil || len(out.origins) != 1 {
		t.Fatalf("out=%+v err=%v", out, e)
	}
	for _, call := range *calls {
		if call == "count:AXVisibleChildren" {
			t.Fatal("visibleChildren queried after rows won")
		}
	}
}

func TestNativeChildrenCheckedAdapter(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	a := childTestRef(t, 1800901)
	r, o, _ := childTestReader(t, ctx, 1, []uintptr{a})
	f, g := childTestFunctions(t)
	raw := childTestArray(t, f, []uintptr{a})
	base := childTestRetains(t, raw)
	calls := []string{}
	timeouts := []float32{}
	ax := &nativeAXFunctions{
		timeout: func(_ uintptr, seconds float32) int32 {
			calls = append(calls, "timeout")
			timeouts = append(timeouts, seconds)
			return 0
		},
		count: func(_ uintptr, key uintptr, out *int) int32 {
			calls = append(calls, "count:"+contextStringValue(key))
			*out = 1
			return 0
		},
		value: func(_ uintptr, key uintptr, out *uintptr) int32 {
			calls = append(calls, "copy:"+contextStringValue(key))
			r.lease.f.retain(raw)
			*out = raw
			return 0
		},
		elementType: func() uintptr { return uintptr(as.AXUIElementGetTypeID()) },
	}
	adapter := nativeChildReaderWithFunctions(r.lease, r.tx, r.fresh, f, g, ax)
	out, e := adapter.children(ctx, o)
	if e != nil || len(out.origins) != 1 {
		t.Fatalf("out=%+v err=%v", out, e)
	}
	if !reflect.DeepEqual(calls, []string{"timeout", "count:AXChildren", "timeout", "copy:AXChildren"}) || r.lease.calls != 4 {
		t.Fatalf("calls=%v ledger=%d", calls, r.lease.calls)
	}
	if len(timeouts) != 2 || timeouts[0] <= 0 || timeouts[1] <= 0 || timeouts[1] > timeouts[0] {
		t.Fatal("timeout renewed", timeouts)
	}
	if childTestRetains(t, raw) != base {
		t.Fatal("checked adapter leaked Copy array")
	}
	before := len(calls)
	r.lease.limits.maxAXCalls = r.lease.calls
	if _, e := adapter.children(ctx, o); !errors.Is(e, ErrCaptureResourceLimit) {
		t.Fatal("ledger failure", e)
	}
	if len(calls) != before {
		t.Fatal("native callback after exhausted ledger", calls)
	}
}
func TestNativeChildrenGetValueFailure(t *testing.T) {
	_, g := childTestFunctions(t)
	copy := *g
	copy.value = func(uintptr, int32, unsafe.Pointer) bool { return false }
	words := [4]float64{2, 3, 4, 5}
	ref := uintptr(as.AXValueCreate(3, unsafe.Pointer(&words[0])))
	f, _ := childTestFunctions(t)
	defer f.release(ref)
	if got, present, e := copy.rectangle(t.Context(), ref, 3); e != nil || present || got != (nativeChildRect{}) {
		t.Fatalf("failed GetValue=%+v,%v,%v", got, present, e)
	}
}

func TestNativeChildrenWorkBeforeDecode(t *testing.T) {
	a := childTestRef(t, 1801001)
	r, o, _ := childTestReader(t, t.Context(), 1, []uintptr{a})
	f, _ := childTestFunctions(t)
	raw := childTestArray(t, f, []uintptr{a})
	decoded := false
	r.f.array = func(context.Context, uintptr, int) ([]uintptr, int, error) {
		decoded = true
		return []uintptr{a}, 1, nil
	}
	p := nativeLeaseProducer{d: []nativeLeaseAttribute{{key: "AXChildren", raw: raw}}}
	r.lease.budget.limits.maxWork = r.lease.budget.work + len("AXChildren") + 1
	if _, e := r.array(t.Context(), o, p, "AXChildren", 0); !errors.Is(e, ErrCaptureResourceLimit) {
		t.Fatal("work exhausted", e)
	}
	if decoded {
		t.Fatal("decoded resource prefix before funding")
	}
}
func TestNativeChildrenDeadlineAndTimeoutFailure(t *testing.T) {
	leaseCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	caller, stop := context.WithTimeout(context.Background(), time.Hour)
	defer stop()
	r, _, _ := childTestReader(t, leaseCtx, 0, nil)
	called := false
	e := nativeChildPrepareAX(caller, r.lease, 1, func(_ uintptr, seconds float32) int32 {
		called = true
		if seconds <= 0 || seconds > 1 {
			t.Fatal("lease deadline ignored", seconds)
		}
		return -25204
	})
	if !called || !errors.Is(e, ErrContextTreeUnavailable) || r.lease.calls != 1 {
		t.Fatalf("called=%v err=%v calls=%d", called, e, r.lease.calls)
	}
	// Failed timeout cannot fund or run the actual query.
	before := r.lease.calls
	cancel()
	if e := nativeChildPrepareAX(caller, r.lease, 1, func(uintptr, float32) int32 { t.Fatal("timeout aftercancel"); return 0 }); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if r.lease.calls != before {
		t.Fatal("call charged after cancel")
	}
}
func TestNativeChildrenGeometryLoaderFailure(t *testing.T) {
	names := []string{"CFGetTypeID", "AXValueGetTypeID", "AXValueGetType", "AXValueGetValue", "CGRectIntersectsRect", "CGRectInset"}
	for _, fail := range names {
		t.Run(fail, func(t *testing.T) {
			opened, closed := 0, 0
			loader := contextTitleLoader{open: func(string, int) (uintptr, error) { opened++; return uintptr(opened), nil }, symbol: func(_ uintptr, name string) (uintptr, error) {
				if name == fail {
					return 0, errors.New("missing")
				}
				return 1, nil
			}, register: func(any, uintptr) {}, close: func(uintptr) error { closed++; return nil }}
			if f, e := openNativeChildGeometryFunctions(loader); e == nil || f != nil || closed != opened {
				t.Fatalf("f=%v err=%v close=%d/open=%d", f, e, closed, opened)
			}
		})
	}
}

func TestNativeChildrenLeaseCachedProducer(t *testing.T) {
	a, b := childTestRef(t, 1801101), childTestRef(t, 1801102)
	r, o, calls := childTestReader(t, t.Context(), 0, []uintptr{a, b, a})
	f, _ := childTestFunctions(t)
	raw := childTestArray(t, f, []uintptr{a, b, a})
	// A supplied cached profile passes through the real lease snapshot path:
	// P derives from D keys, ownership transfers into the same capture lease.
	tx, e := r.lease.newTransaction(t.Context(), []nativeLeaseCachedInput{{origin: o, d: []nativeLeaseAttribute{{key: "AXChildren", raw: raw, count: 100, countPresent: true}}}})
	if e != nil {
		t.Fatal(e)
	}
	r.tx = tx
	out, e := r.children(t.Context(), o)
	if e != nil || len(out.origins) != 3 || out.reported != 100 || !out.reportedPresent || out.rawCount != 3 || out.origins[0] != out.origins[2] {
		t.Fatalf("cached=%+v err=%v", out, e)
	}
	if len(*calls) != 0 {
		t.Fatal("cached short array refetched", *calls)
	}
}

func TestNativeChildrenCachedRangePolicy(t *testing.T) {
	for _, tt := range []struct {
		name                    string
		full, ranged, supported bool
		wantCopy, wantAbsent    bool
		wantCount               int
	}{
		{"ordinaryRange", false, true, true, false, false, 1},
		{"fullRange", true, true, true, true, false, 3},
		{"fullComplete", true, false, true, false, false, 1},
		{"rangeUnsupported", true, true, false, false, true, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, b := childTestRef(t, 1801201), childTestRef(t, 1801202)
			r, o, calls := childTestReader(t, t.Context(), 499, []uintptr{a, b, a})
			f, _ := childTestFunctions(t)
			prefix := childTestArray(t, f, []uintptr{a})
			p := nativeLeaseProducer{p: []string{"AXChildren"}, d: []nativeLeaseAttribute{{key: "AXChildren", raw: prefix, count: 499, countPresent: true, rangePresent: tt.ranged}}}
			if !tt.supported {
				p.p = []string{"AXRows"}
			}
			out, e := r.readArray(t.Context(), o, p, "AXChildren", 0, tt.full)
			if e != nil || out.rawCount != tt.wantCount || out.absent != tt.wantAbsent {
				t.Fatalf("result=%+v error=%v", out, e)
			}
			copied := reflect.DeepEqual(*calls, []string{"copy:AXChildren"})
			if copied != tt.wantCopy || !tt.wantCopy && len(*calls) != 0 {
				t.Fatalf("calls=%v", *calls)
			}
		})
	}
}

func TestNativeChildrenVisibleRangeFallback(t *testing.T) {
	a, b, c := childTestRef(t, 1801301), childTestRef(t, 1801302), childTestRef(t, 1801303)
	r, o, calls := childTestReader(t, t.Context(), 499, []uintptr{c, a, b})
	f, _ := childTestFunctions(t)
	prefix := childTestArray(t, f, []uintptr{c})
	full := childTestArray(t, f, []uintptr{c, a, b})
	r.f.copy = func(_ context.Context, _ uintptr, key string) (uintptr, int32, error) {
		*calls = append(*calls, "copy:"+key)
		r.lease.f.retain(full)
		return full, 0, nil
	}
	p := nativeLeaseProducer{p: []string{"AXRows"}, d: []nativeLeaseAttribute{{key: "AXRows", raw: prefix, count: 499, countPresent: true, rangePresent: true}}}
	oa, ob := leaseOrigin(t, r.lease, a), leaseOrigin(t, r.lease, b)
	out, e := r.visible(t.Context(), o, p, "AXVisibleRows", nativeChildren{origins: []uintptr{ob, oa}})
	if e != nil || !reflect.DeepEqual(out.origins, []uintptr{oa, ob}) || out.rawCount != 3 || out.start != 1 || out.end != 3 {
		t.Fatalf("fallback=%+v error=%v", out, e)
	}
	if !reflect.DeepEqual(*calls, []string{"copy:AXRows"}) {
		t.Fatal(*calls)
	}
	// A cached prefix containing every visible identity remains eligible.
	*calls = nil
	p.d[0].raw = full
	out, e = r.visible(t.Context(), o, p, "AXVisibleRows", nativeChildren{origins: []uintptr{ob, oa}})
	if e != nil || !reflect.DeepEqual(out.origins, []uintptr{oa, ob}) || len(*calls) != 0 {
		t.Fatalf("superset=%+v error=%v calls=%v", out, e, *calls)
	}
}

func TestNativeChildrenCachedNilDoesNotRetry(t *testing.T) {
	r, o, calls := childTestReader(t, t.Context(), 499, nil)
	p := nativeLeaseProducer{d: []nativeLeaseAttribute{{key: "AXChildren", count: 499, countPresent: true}}}
	out, e := r.fullArray(t.Context(), o, p, "AXChildren")
	if e != nil || !out.absent || len(*calls) != 0 {
		t.Fatalf("nil=%+v error=%v calls=%v", out, e, *calls)
	}
	p.d[0].raw = childTestRef(t, 1801401) // Genuine CF object, wrong array type.
	_, e = r.fullArray(t.Context(), o, p, "AXChildren")
	if !errors.Is(e, ErrContextTreeUnavailable) || len(*calls) != 0 {
		t.Fatalf("conversion=%v calls=%v", e, *calls)
	}
}

func TestNativeChildrenCachedRangeBranches(t *testing.T) {
	for _, count := range []int64{100, 101, 499, 500} {
		t.Run(strconv.FormatInt(count, 10), func(t *testing.T) {
			a, b := childTestRef(t, 1801501), childTestRef(t, 1801502)
			r, o, calls := childTestReader(t, t.Context(), count, []uintptr{a, b, a})
			f, _ := childTestFunctions(t)
			prefix := childTestArray(t, f, []uintptr{a})
			tx, e := r.lease.newTransaction(t.Context(), []nativeLeaseCachedInput{{origin: o, d: []nativeLeaseAttribute{{key: "AXChildren", raw: prefix, count: count, countPresent: true, rangePresent: true}}}})
			if e != nil {
				t.Fatal(e)
			}
			r.tx = tx
			out, e := r.children(t.Context(), o)
			if e != nil {
				t.Fatal(e)
			}
			wantRaw := 3
			wantCalls := []string{"copy:AXChildren", "copy:AXFrame", "copy:AXPosition", "copy:AXFrame", "copy:AXPosition", "copy:AXFrame", "copy:AXPosition"}
			if count == 100 {
				wantRaw, wantCalls = 1, nil
			} else if count == 500 {
				wantRaw, wantCalls = 0, nil
			}
			if out.rawCount != wantRaw || !reflect.DeepEqual(*calls, wantCalls) || out.reported != count {
				t.Fatalf("count=%d result=%+v calls=%v", count, out, *calls)
			}
		})
	}
}
