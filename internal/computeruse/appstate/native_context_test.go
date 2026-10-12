package appstate

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/ebitengine/purego"
)

// nativeContextTestCF loads only the CF operations used by these fixtures.
func nativeContextTestCF(t *testing.T) (_ *nativeContextFixture, err error) {
	t.Helper()
	loader := contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}
	handle, err := loader.open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			loader.close(handle)
		}
	}()
	f := new(nativeContextFixture)
	for _, entry := range []struct {
		name   string
		target any
	}{
		{"CFArrayCreate", &f.arrayCreate},
		{"CFDictionaryCreate", &f.dictionaryCreate},
		{"CFRetain", &f.retain},
		{"CFRelease", &f.release},
		{"CFArrayGetTypeID", &f.arrayType},
		{"CFGetRetainCount", &f.retainCount},
	} {
		if err = bindContextTitleFunction(loader, handle, entry.name, entry.target); err != nil {
			return nil, err
		}
	}
	for _, entry := range []struct {
		name   string
		target *uintptr
	}{
		{"kCFTypeArrayCallBacks", &f.arrayCallbacks},
		{"kCFTypeDictionaryKeyCallBacks", &f.keyCallbacks},
		{"kCFTypeDictionaryValueCallBacks", &f.valueCallbacks},
	} {
		*entry.target, err = loader.symbol(handle, entry.name)
		if err != nil {
			return nil, err
		}
		if *entry.target == 0 {
			return nil, fmt.Errorf("missing %s", entry.name)
		}
	}
	t.Cleanup(func() {
		if err := loader.close(handle); err != nil {
			t.Error(err)
		}
	})
	return f, nil
}

type nativeContextFixture struct {
	arrayCreate                                  func(uintptr, *uintptr, int, uintptr) uintptr
	dictionaryCreate                             func(uintptr, *uintptr, *uintptr, int, uintptr, uintptr) uintptr
	retain                                       func(uintptr) uintptr
	release                                      func(uintptr)
	arrayType                                    func() uintptr
	retainCount                                  func(uintptr) int
	arrayCallbacks, keyCallbacks, valueCallbacks uintptr
}

func contextAdapterTest(t *testing.T, ctx context.Context) *nativeContextAdapter {
	t.Helper()
	l, _ := leaseTest(t, ctx)
	f, err := loadNativeContextFunctions()
	if err != nil {
		t.Fatal(err)
	}
	return &nativeContextAdapter{lease: l, functions: f, defaultBackend: true}
}

func TestNativeContextDeadlineLease(t *testing.T) {
	leaseCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	a := contextAdapterTest(t, leaseCtx)
	var seconds float32
	a.axReads.timeout = func(ref uintptr, s float32) int32 { seconds = s; return 0 }
	caller, stop := context.WithTimeout(context.Background(), time.Hour)
	defer stop()
	if err := a.ax(caller, 1); err != nil {
		t.Fatal(err)
	}
	if seconds <= 0 || seconds > 1 {
		t.Fatalf("timeout renewed: %v", seconds)
	}
	if a.lease.calls != 2 {
		t.Fatalf("calls=%d", a.lease.calls)
	}
	cancel()
	if err := a.ax(caller, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	if a.lease.calls != 2 {
		t.Fatal("canceled call authorized")
	}
}

func TestNativeContextWholeBundleCasts(t *testing.T) {
	h, err := nativeContextTestCF(t)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name                       string
		outerBad, nestedBad, later bool
		scheme                     string
		want                       bool
	}{
		{name: "http", scheme: "http", want: true},
		{name: "case", scheme: "HTTP"},
		{name: "outer invalid after match", scheme: "http", outerBad: true},
		{name: "nested invalid after match", scheme: "http", nestedBad: true},
		{name: "later valid dictionary", scheme: "http", nestedBad: true, later: true, want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := contextAdapterTest(t, context.Background())
			_, lib := leaseTest(t, context.Background())
			str := func(s string) uintptr { return leaseString(t, lib, s) }
			array := func(v ...uintptr) uintptr {
				var p *uintptr
				if len(v) > 0 {
					p = &v[0]
				}
				r := h.arrayCreate(0, p, len(v), h.arrayCallbacks)
				if r == 0 {
					t.Fatal("array")
				}
				t.Cleanup(func() { h.release(r) })
				return r
			}
			dict := func(v uintptr) uintptr {
				k := str("CFBundleURLSchemes")
				r := h.dictionaryCreate(0, &k, &v, 1, h.keyCallbacks, h.valueCallbacks)
				if r == 0 {
					t.Fatal("dictionary")
				}
				t.Cleanup(func() { h.release(r) })
				return r
			}
			schemes := []uintptr{str(tt.scheme)}
			if tt.nestedBad {
				schemes = append(schemes, array())
			}
			outer := []uintptr{dict(array(schemes...))}
			if tt.outerBad {
				outer = append(outer, str("invalid"))
			}
			if tt.later {
				outer = append(outer, dict(array(str("http"))))
			}
			got, err := a.bundleHTTP(context.Background(), array(outer...))
			if err != nil || got != tt.want {
				t.Fatalf("got %v,%v want %v", got, err, tt.want)
			}
		})
	}
}

func TestNativeContextTimeoutConversion(t *testing.T) {
	for _, x := range []float64{0, -1, 1e-50} {
		if _, ok := nativeContextTimeout(x); ok {
			t.Fatalf("accepted %g", x)
		}
	}
	for _, x := range []float64{0.1, 0.99999999, 1e-30, 123.123456789} {
		got, ok := nativeContextTimeout(x)
		if !ok || got <= 0 || float64(got) > x {
			t.Fatalf("%g became %g, %v", x, got, ok)
		}
	}
}

func TestNativeContextValueSettable(t *testing.T) {
	for _, tt := range []struct {
		name, role, subrole, title   string
		chrome, missing, sourceError bool
		want                         bool
	}{
		{name: "ordinary", want: true},
		{name: "missing value", missing: true},
		{name: "source failure", sourceError: true},
		{name: "text field", chrome: true, role: "AXTextField", want: true},
		{name: "unsupported role", chrome: true, role: "AXButton"},
		{name: "date incrementor", chrome: true, role: "AXIncrementor", subrole: "AXDateField"},
		{name: "tab radio", chrome: true, role: "AXRadioButton", title: "AXTabButton", want: true},
		{name: "ordinary radio", chrome: true, role: "AXRadioButton", title: "other"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			a := contextAdapterTest(t, ctx)
			_, lib := leaseTest(t, ctx)
			origin := leaseOrigin(t, a.lease, leaseString(t, lib, "receiver"))
			input := nativeLeaseCachedInput{origin: origin}
			if !tt.missing {
				input.d = []nativeLeaseAttribute{{key: "AXValue"}}
			}
			tx, err := a.lease.newTransaction(ctx, []nativeLeaseCachedInput{input})
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			a.axReads.timeout = func(uintptr, float32) int32 { return 0 }
			a.axReads.settable = func(_ uintptr, _ uintptr, out *uint8) int32 {
				calls++
				*out = 1
				if tt.sourceError {
					return -1
				}
				return 0
			}
			payload := func(s string) contextOptionalPayload {
				return contextOptionalPayload{present: s != "", text: s, status: scalarObserved}
			}
			policy := nativeContextPolicy{qualified: true, lease: a.lease, second: tt.chrome, byte3: tt.chrome}
			got, err := a.valueSettable(ctx, nativeContextReceiver{tx, origin}, policy, 2, payload(tt.role), payload(tt.title), payload(tt.subrole))
			if err != nil || !got.present || got.value != tt.want {
				t.Fatalf("got %+v,%v want %v", got, err, tt.want)
			}
			if tt.missing && calls != 0 {
				t.Fatal("queried missing value")
			}
		})
	}
}

func TestNativeContextBoundedChildOwnership(t *testing.T) {
	h, err := nativeContextTestCF(t)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name                        string
		countError, invalid, cancel bool
	}{
		{name: "error status still consumes object"},
		{name: "count failure", countError: true},
		{name: "invalid first dropped", invalid: true},
		{name: "canceled copy releases", cancel: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			a := contextAdapterTest(t, ctx)
			_, lib := leaseTest(t, ctx)
			child := leaseString(t, lib, "controlled child")
			namesKey := leaseString(t, lib, "ChromeAXNodeId")
			makeArray := func(value uintptr) uintptr {
				p := h.arrayCreate(0, &value, 1, h.arrayCallbacks)
				if p == 0 {
					t.Fatal("array")
				}
				return p
			}
			raw := makeArray(child)
			names := makeArray(namesKey)
			defer h.release(raw)
			defer h.release(names)
			before := h.retainCount(raw)
			copies, supported := 0, 0
			a.axReads.timeout = func(uintptr, float32) int32 { return 0 }
			a.axReads.count = func(_ uintptr, _ uintptr, n *int) int32 {
				*n = 100
				if tt.countError {
					return -1
				}
				return 0
			}
			a.axReads.children = func(_ uintptr, _ uintptr, index, max int, out *uintptr) int32 {
				copies++
				if index != 0 || max != 1 {
					t.Fatal("unbounded child acquisition")
				}
				*out = h.retain(raw)
				if tt.cancel {
					cancel()
				}
				return -1
			}
			// A controlled type seam isolates ordering/ownership from provider queries.
			a.axReads.elementType = func() uintptr {
				if tt.invalid {
					return h.arrayType()
				}
				return a.functions.title.stringType()
			}
			a.axReads.supported = func(ref uintptr, out *uintptr) int32 {
				supported++
				if ref != child {
					t.Fatal("wrong child")
				}
				*out = h.retain(names)
				return 0
			}
			got, err := a.childChrome(ctx, 1)
			if tt.cancel {
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancel: %v", err)
				}
			} else if err != nil || got == (tt.countError || tt.invalid) {
				t.Fatalf("got %v,%v", got, err)
			}
			if h.retainCount(raw) != before {
				t.Fatal("copy result ownership leaked")
			}
			if tt.countError && copies != 0 {
				t.Fatal("copy after failed count")
			}
			if (tt.invalid || tt.countError || tt.cancel) && supported != 0 {
				t.Fatal("supported queried without converted child")
			}
		})
	}
}

func TestNativeContextPolicyRepeatedSourceRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	a := contextAdapterTest(t, ctx)
	_, lib := leaseTest(t, ctx)
	origin := leaseOrigin(t, a.lease, leaseString(t, lib, "policy receiver"))
	tx, err := a.lease.newTransaction(ctx, []nativeLeaseCachedInput{{origin: origin}})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	a.axReads.timeout = func(uintptr, float32) int32 { return 0 }
	a.axReads.pid = func(uintptr, *int32) int32 { calls++; return -1 }
	got, err := a.policy(ctx, nativeContextReceiver{tx, origin}, nativeContextReceiver{})
	if err != nil || !got.qualified || got.second || got.byte3 || calls != 2 {
		t.Fatalf("policy %+v,%v calls %d", got, err, calls)
	}
	cancel()
	got, err = a.policy(ctx, nativeContextReceiver{tx, origin}, nativeContextReceiver{})
	if !errors.Is(err, context.Canceled) || got != (nativeContextPolicy{}) {
		t.Fatalf("cancel published %+v,%v", got, err)
	}
}

func TestNativeContextPolicyUsesSecondF(t *testing.T) {
	h, err := nativeContextTestCF(t)
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct{ first, second bool }{{true, false}, {false, true}} {
		t.Run(fmt.Sprint(pair), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			a := contextAdapterTest(t, ctx)
			_, lib := leaseTest(t, ctx)
			app := leaseString(t, lib, "controlled app")
			bundle := leaseString(t, lib, "controlled bundle")
			url := leaseString(t, lib, "controlled URL")
			yes := leaseString(t, lib, "AtomApplication")
			no := leaseString(t, lib, "OtherApplication")
			f := *a.functions
			s := *f.scalar
			f.scalar = &s
			a.functions = &f
			oldType := s.typeID
			s.typeID = func(p uintptr) uintptr {
				if p == url {
					return s.urlType()
				}
				return oldType(p)
			}
			s.objectClass = func(p uintptr) uintptr {
				if p == app {
					return f.applicationClass
				}
				if p == bundle {
					return f.bundleClass
				}
				return 0
			}
			reads := 0
			child := leaseString(t, lib, "controlled first child")
			chromeKey := leaseString(t, lib, "ChromeAXNodeId")
			a.axReads.count = func(_ uintptr, _ uintptr, n *int) int32 { *n = 1; return 0 }
			a.axReads.children = func(_ uintptr, _ uintptr, index, max int, out *uintptr) int32 {
				if index != 0 || max != 1 {
					t.Fatal("unbounded G")
				}
				*out = h.arrayCreate(0, &child, 1, h.arrayCallbacks)
				return 0
			}
			a.axReads.elementType = func() uintptr { return f.title.stringType() }
			a.axReads.supported = func(_ uintptr, out *uintptr) int32 {
				*out = h.arrayCreate(0, &chromeKey, 1, h.arrayCallbacks)
				return 0
			}
			a.axReads.timeout = func(uintptr, float32) int32 { return 0 }
			a.axReads.pid = func(_ uintptr, p *int32) int32 { reads++; *p = 1; return 0 }
			f.pidObject = func(uintptr, uintptr, int32) uintptr { return app }
			f.object = func(p, sel uintptr) uintptr {
				if p == app && sel == f.bundleURL {
					return url
				}
				if p == f.bundleClass && sel == f.alloc {
					return f.retain(bundle)
				}
				t.Fatal("unexpected object selector")
				return 0
			}
			f.objectArg = func(p, sel, arg uintptr) uintptr {
				if sel == f.initURL {
					return p
				}
				if sel == f.info {
					key, ok, err := a.text(ctx, arg)
					if !ok || err != nil {
						t.Fatal(err)
					}
					if key == "CFBundleURLTypes" {
						return 0
					}
					match := pair.first
					if reads == 2 {
						match = pair.second
					}
					if match {
						return yes
					}
					return no
				}
				t.Fatal("unexpected argument selector")
				return 0
			}
			origin := leaseOrigin(t, a.lease, leaseString(t, lib, "origin"))
			tx, err := a.lease.newTransaction(ctx, []nativeLeaseCachedInput{{origin: origin}})
			if err != nil {
				t.Fatal(err)
			}
			got, err := a.policy(ctx, nativeContextReceiver{tx, origin}, nativeContextReceiver{tx, origin})
			if err != nil || got.first != pair.first || got.second != pair.second || got.byte3 != pair.second || reads != 2 {
				t.Fatalf("got %+v,%v reads=%d", got, err, reads)
			}
		})
	}
}

func TestNativeContextMalformedAndResourceInputs(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	a := contextAdapterTest(t, ctx)
	_, lib := leaseTest(t, ctx)
	origin := leaseOrigin(t, a.lease, leaseString(t, lib, "validation receiver"))
	tx, err := a.lease.newTransaction(ctx, []nativeLeaseCachedInput{{origin: origin, d: []nativeLeaseAttribute{{key: "AXValue"}}}})
	if err != nil {
		t.Fatal(err)
	}
	policy := nativeContextPolicy{qualified: true, lease: a.lease, second: true, byte3: true}
	calls := 0
	a.axReads.timeout = func(uintptr, float32) int32 { calls++; return 0 }
	a.axReads.settable = func(uintptr, uintptr, *uint8) int32 { calls++; return 0 }
	for _, role := range []contextOptionalPayload{
		{text: "AXTextField", status: scalarObserved},
		{present: true, text: "AXTextField", status: scalarInvalid},
	} {
		out, err := a.valueSettable(ctx, nativeContextReceiver{tx, origin}, policy, 2, role, contextOptionalPayload{}, contextOptionalPayload{})
		if !errors.Is(err, ErrContextTreeUnavailable) || out != (contextOptionalBool{}) {
			t.Fatalf("malformed published %+v,%v", out, err)
		}
	}
	if calls != 0 {
		t.Fatal("queried malformed observations")
	}
	a.lease.limits.maxAXCalls = 1
	a.axReads.timeout = func(uintptr, float32) int32 { calls++; return 0 }
	if err := a.ax(ctx, 1); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatalf("shared call budget: %v", err)
	}
	if calls != 1 {
		t.Fatal("query funded after call budget exhaustion")
	}
}

func TestNativeContextProducerSupportGates(t *testing.T) {
	h, err := nativeContextTestCF(t)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name                            string
		qPresent                        bool
		q                               []string
		fresh, unsupported, nativeFalse bool
		wantCalls, wantSupport          int
		want                            bool
	}{
		{name: "nil Q uses P", wantCalls: 1, want: true},
		{name: "present empty Q queries support", qPresent: true, wantCalls: 1, wantSupport: 1, want: true},
		{name: "present Q member uses P", qPresent: true, q: []string{"AXValue"}, wantCalls: 1, want: true},
		{name: "fresh P missing", fresh: true},
		{name: "outside Q unsupported", qPresent: true, unsupported: true, wantSupport: 1},
		{name: "successful native false", nativeFalse: true, wantCalls: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			a := contextAdapterTest(t, ctx)
			_, lib := leaseTest(t, ctx)
			origin := leaseOrigin(t, a.lease, leaseString(t, lib, "support receiver"))
			var cache []nativeLeaseCachedInput
			if !tt.fresh {
				cache = []nativeLeaseCachedInput{{origin: origin, d: []nativeLeaseAttribute{{key: "AXValue"}}, q: tt.q, qPresent: tt.qPresent}}
			}
			tx, err := a.lease.newTransaction(ctx, cache)
			if err != nil {
				t.Fatal(err)
			}
			if tt.fresh {
				_, err = tx.producer(ctx, origin, func(context.Context, uintptr) (nativeLeaseFreshResult, error) {
					return nativeLeaseFreshResult{d: []nativeLeaseAttribute{{key: "AXValue"}}}, nil
				})
				if !errors.Is(err, ErrContextTreeUnavailable) {
					t.Fatalf("malformed fresh P/D admitted: %v", err)
				}
				return
			}
			calls, supported := 0, 0
			a.axReads.timeout = func(uintptr, float32) int32 { return 0 }
			a.axReads.settable = func(_ uintptr, _ uintptr, out *uint8) int32 {
				calls++
				if !tt.nativeFalse {
					*out = 1
				}
				return 0
			}
			a.axReads.supported = func(_ uintptr, out *uintptr) int32 {
				supported++
				var values []uintptr
				if !tt.unsupported {
					values = []uintptr{leaseString(t, lib, "AXValue")}
				}
				var p *uintptr
				if len(values) > 0 {
					p = &values[0]
				}
				*out = h.arrayCreate(0, p, len(values), h.arrayCallbacks)
				return 0
			}
			got, err := a.valueSettable(ctx, nativeContextReceiver{tx, origin}, nativeContextPolicy{qualified: true, lease: a.lease}, 2, contextOptionalPayload{}, contextOptionalPayload{}, contextOptionalPayload{})
			if err != nil || got.value != tt.want || calls != tt.wantCalls || supported != tt.wantSupport {
				t.Fatalf("got %+v,%v calls/support %d/%d", got, err, calls, supported)
			}
		})
	}
}

func TestNativeContextZeroPIDAbsentApplication(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	a := contextAdapterTest(t, ctx)
	f := *a.functions
	a.functions = &f
	calls := 0
	f.pidObject = func(_ uintptr, _ uintptr, pid int32) uintptr {
		calls++
		if pid != 0 {
			t.Fatal("PID altered")
		}
		return 0
	}
	a.axReads.timeout = func(uintptr, float32) int32 { return 0 }
	a.axReads.pid = func(uintptr, *int32) int32 { return 0 }
	got, err := a.application(ctx, 1)
	if err != nil || got || calls != 1 {
		t.Fatalf("PID0 absent app: %v,%v calls=%d", got, err, calls)
	}
	a.axReads.pid = func(uintptr, *int32) int32 { return -1 }
	got, err = a.application(ctx, 1)
	if err != nil || got || calls != 1 {
		t.Fatalf("PID failure called factory: %v,%v calls=%d", got, err, calls)
	}
}

func TestNativeContextSharedPruneLease(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	a := contextAdapterTest(t, ctx)
	_, lib := leaseTest(t, ctx)
	origins := []uintptr{leaseOrigin(t, a.lease, leaseString(t, lib, "shared origin 1")), leaseOrigin(t, a.lease, leaseString(t, lib, "shared origin 2"))}
	work := 0
	w := &contextPruneWork{spendHook: func(ctx context.Context, n int) error { work += n; return a.lease.spend(ctx, n) }, callHook: a.lease.authorizeAX}
	var events []string
	a.axReads.timeout = func(uintptr, float32) int32 { events = append(events, "setter"); return 0 }
	r := contextPruneReads{settable: func(ctx context.Context, ref uintptr, key string) (bool, contextPruneSourceOutcome, error) {
		if err := a.prepareAXTimeout(ctx, ref); err != nil {
			return false, 0, err
		}
		if err := a.lease.check(ctx); err != nil {
			return false, 0, err
		}
		events = append(events, "query:"+key)
		return true, contextPruneSuccess, nil
	}}
	baseline := a.lease.budget.work
	for _, origin := range origins {
		ref, err := a.lease.receiver(ctx, origin)
		if err != nil {
			t.Fatal(err)
		}
		s := pruneTestSnapshot()
		s.receiver = ref
		s.p = []string{"AXSelected", "AXFocused"}
		out, err := readContextPruneState(ctx, s, r, w)
		if err != nil || !out.qualified || !out.selectable || !out.focusable {
			t.Fatalf("shared read %+v,%v", out, err)
		}
	}
	if a.lease.calls != 8 {
		t.Fatalf("query/setter charged %d, want 8", a.lease.calls)
	}
	if a.lease.budget.work-baseline != work+4 {
		t.Fatalf("work=%d hooks=%d", a.lease.budget.work-baseline, work)
	}
	want := []string{"setter", "query:AXSelected", "setter", "query:AXFocused", "setter", "query:AXSelected", "setter", "query:AXFocused"}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("native order %v", events)
	}
	a.lease.budget.limits.maxWork = a.lease.budget.work
	s := pruneTestSnapshot()
	s.p = []string{"AXFocused", "AXSelected"}
	out, err := readContextPruneState(ctx, s, r, w)
	if !errors.Is(err, ErrCaptureResourceLimit) || out != (contextPruneFlags{}) {
		t.Fatalf("renewed shared work %+v,%v", out, err)
	}
	if a.lease.calls != 8 || len(events) != len(want) {
		t.Fatal("resource failure executed query")
	}
}

func TestNativeContextReservedQueryTimeout(t *testing.T) {
	for _, tt := range []struct {
		name                      string
		limit                     int
		cancelSetter, setterError bool
		wantEvents                []string
		wantError                 error
	}{
		{name: "one slot no native", limit: 1, wantError: ErrCaptureResourceLimit},
		{name: "two slots setter query", limit: 2, wantEvents: []string{"setter", "query"}},
		{name: "setter cancels", limit: 2, cancelSetter: true, wantEvents: []string{"setter"}, wantError: context.Canceled},
		{name: "setter source error", limit: 2, setterError: true, wantEvents: []string{"setter"}, wantError: ErrContextTreeUnavailable},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			a := contextAdapterTest(t, ctx)
			a.lease.limits.maxAXCalls = tt.limit
			w := &contextPruneWork{spendHook: a.lease.spend, callHook: a.lease.authorizeAX}
			var events []string
			a.axReads.timeout = func(uintptr, float32) int32 {
				events = append(events, "setter")
				if tt.cancelSetter {
					cancel()
				}
				if tt.setterError {
					return -1
				}
				return 0
			}
			err := w.call(ctx)
			if err == nil {
				err = a.prepareAXTimeout(ctx, 1)
				if tt.cancelSetter && !errors.Is(err, context.Canceled) {
					t.Fatalf("setter cancellation not returned: %v", err)
				}
			}
			if err == nil {
				err = a.lease.check(ctx)
			}
			if err == nil {
				events = append(events, "query")
			}
			if !errors.Is(err, tt.wantError) || !reflect.DeepEqual(events, tt.wantEvents) {
				t.Fatalf("events=%v err=%v", events, err)
			}
			if a.lease.calls != tt.limit {
				t.Fatalf("call charge %d want %d", a.lease.calls, tt.limit)
			}
		})
	}
}

func TestNativeContextSharedPruneCancellation(t *testing.T) {
	for _, tt := range []struct {
		stage  string
		calls  int
		events []string
	}{
		{stage: "before", calls: 0},
		{stage: "reservation", calls: 1},
		{stage: "setter", calls: 2, events: []string{"setter"}},
		{stage: "query", calls: 2, events: []string{"setter"}},
		{stage: "publication", calls: 2, events: []string{"setter", "query"}},
	} {
		t.Run(tt.stage, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			a := contextAdapterTest(t, ctx)
			w := &contextPruneWork{spendHook: a.lease.spend, callHook: func(ctx context.Context) error {
				if err := a.lease.authorizeAX(ctx); err != nil {
					return err
				}
				if tt.stage == "reservation" {
					cancel()
				}
				return nil
			}}
			var events []string
			a.axReads.timeout = func(uintptr, float32) int32 {
				events = append(events, "setter")
				if tt.stage == "setter" {
					cancel()
				}
				return 0
			}
			r := contextPruneReads{settable: func(ctx context.Context, ref uintptr, key string) (bool, contextPruneSourceOutcome, error) {
				if err := a.prepareAXTimeout(ctx, ref); err != nil {
					return false, 0, err
				}
				if tt.stage == "query" {
					cancel()
				}
				if err := a.lease.check(ctx); err != nil {
					return false, 0, err
				}
				events = append(events, "query")
				if tt.stage == "publication" {
					cancel()
				}
				return true, contextPruneSuccess, nil
			}}
			s := pruneTestSnapshot()
			s.p = []string{"AXSelected"}
			if tt.stage == "before" {
				cancel()
			}
			out, err := readContextPruneState(ctx, s, r, w)
			if !errors.Is(err, context.Canceled) || out != (contextPruneFlags{}) {
				t.Fatalf("canceled publish %+v,%v", out, err)
			}
			if a.lease.calls != tt.calls || !reflect.DeepEqual(events, tt.events) {
				t.Fatalf("calls/events %d/%v", a.lease.calls, events)
			}
		})
	}
}
