package appstate

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"testing"
	"time"

	"github.com/ebitengine/purego"
	cf "github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/foundation"
)

func nativeFlagsNumber(t *testing.T, n int64) uintptr {
	t.Helper()
	loader := contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}
	h, err := loader.open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	var create func(uintptr, int, *int64) uintptr
	if err := bindContextTitleFunction(loader, h, "CFNumberCreate", &create); err != nil {
		loader.close(h)
		t.Fatal(err)
	}
	f, err := loadNativeContextFunctions()
	if err != nil {
		loader.close(h)
		t.Fatal(err)
	}
	value := create(0, 4, &n) // kCFNumberSInt64Type
	if value == 0 {
		loader.close(h)
		t.Fatal("number")
	}
	t.Cleanup(func() {
		f.title.release(value)
		if err := loader.close(h); err != nil {
			t.Error(err)
		}
	})
	return value
}

func nativeFlagsTest(t *testing.T, d []nativeLeaseAttribute, pkeys []string) (*nativeFlagsMapper, uintptr, uintptr, nativeLeaseProducer, map[string]nativeAcquireFact) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	a := contextAdapterTest(t, ctx)
	_, lib := leaseTest(t, ctx)
	ref := leaseString(t, lib, "flags receiver")
	origin := leaseOrigin(t, a.lease, ref)
	tx, err := a.lease.newTransaction(ctx, []nativeLeaseCachedInput{{origin: origin, d: d}})
	if err != nil {
		t.Fatal(err)
	}
	// Controlled source seam: actual retained D objects, explicit cached profile.
	cached := tx.cache[origin]
	cached.p = append([]string(nil), pkeys...)
	tx.cache[origin] = cached
	p, err := tx.producer(ctx, origin, nil)
	if err != nil {
		t.Fatal(err)
	}
	facts := map[string]nativeAcquireFact{"AXRole": nativeAcquireAbsent(), "AXTitle": nativeAcquireAbsent(), "AXSubrole": nativeAcquireAbsent()}
	facts["AXRole"] = nativeAcquireFact{status: scalarObserved, axStatus: -25204, queried: true, text: contextOptionalPayload{status: scalarObserved, present: true, text: "AXMenuItem"}}
	evidence := nativeFlagsEvidence{profile: nativeFlagsHierarchy, origin: origin, transaction: tx, producer: p, facts: nativeCopyAcquireFacts(facts)}
	policy := nativeContextPolicy{qualified: true, lease: a.lease}
	m, err := newNativeFlagsMapper(a, tx, policy, func(context.Context, uintptr) (nativeFlagsEvidence, error) { return evidence, nil })
	if err != nil {
		t.Fatal(err)
	}
	m.ax = &nativeAXFunctions{}
	a.axReads.timeout = func(uintptr, float32) int32 { t.Fatal("unexpected timeout"); return 0 }
	return m, origin, ref, p, facts
}

func TestNativeFlagsRetainedConsumers(t *testing.T) {
	for _, tt := range []struct {
		name     string
		selected *int64
		traits   int64
		want     bool
	}{
		{name: "missing selected traits eight", traits: 8, want: true},
		{name: "selected false suppresses traits", selected: func() *int64 { n := int64(0); return &n }(), traits: 8},
		{name: "selected true", selected: func() *int64 { n := int64(1); return &n }(), traits: 0, want: true},
		{name: "selected invalid suppresses traits", selected: func() *int64 { n := int64(2); return &n }(), traits: 8},
		{name: "cached traits zero", traits: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := []nativeLeaseAttribute{{key: "AXTraits", raw: nativeFlagsNumber(t, tt.traits)}}
			if tt.selected != nil {
				d = append(d, nativeLeaseAttribute{key: "AXSelected", raw: nativeFlagsNumber(t, *tt.selected)})
			}
			m, o, r, p, f := nativeFlagsTest(t, d, nil)
			// Acquisition status is independent of the retained consumer object.
			for _, key := range []string{"AXSelected", "AXTraits"} {
				f[key] = nativeAcquireFact{status: scalarInvalid, axStatus: -25204, queried: true}
			}
			original := m.evidence
			m.evidence = func(ctx context.Context, o uintptr) (nativeFlagsEvidence, error) {
				e, err := original(ctx, o)
				e.facts = nativeCopyAcquireFacts(f)
				return e, err
			}
			flags, value, err := m.flags(m.context.lease.ctx, o, r, p, f)
			if err != nil || !flags.qualified || flags.selected != tt.want || value {
				t.Fatalf("flags=%+v value=%v err=%v", flags, value, err)
			}
			if m.context.lease.calls != 0 {
				t.Fatalf("cached query calls=%d", m.context.lease.calls)
			}
		})
	}
}

func TestNativeFlagsAssociationGuards(t *testing.T) {
	for _, name := range []string{"origin", "ref", "producer", "facts", "profile", "evidence origin", "evidence transaction", "evidence producer", "raw zero", "exceptional", "duplicate"} {
		t.Run(name, func(t *testing.T) {
			d := []nativeLeaseAttribute{{key: "AXSelected", raw: nativeFlagsNumber(t, 0)}}
			if name == "raw zero" {
				d[0].raw = 0
			}
			if name == "exceptional" {
				h, err := nativeContextTestCF(t)
				if err != nil {
					t.Fatal(err)
				}
				d[0].raw = h.arrayCreate(0, nil, 0, h.arrayCallbacks)
				t.Cleanup(func() { h.release(d[0].raw) })
			}
			if name == "duplicate" {
				d = append(d, d[0])
			}
			// Duplicate D is rejected by the owning lease before mapper construction.
			if name == "duplicate" {
				ctx := context.Background()
				l, lib := leaseTest(t, ctx)
				o := leaseOrigin(t, l, leaseString(t, lib, "dup"))
				if _, err := l.newTransaction(ctx, []nativeLeaseCachedInput{{origin: o, d: d}}); err == nil {
					t.Fatal("duplicate admitted")
				}
				return
			}
			m, o, r, p, f := nativeFlagsTest(t, d, nil)
			original := m.evidence
			m.evidence = func(ctx context.Context, origin uintptr) (nativeFlagsEvidence, error) {
				e, err := original(ctx, origin)
				switch name {
				case "profile":
					e.profile = 0
				case "evidence origin":
					e.origin++
				case "evidence transaction":
					e.transaction = nil
				case "evidence producer":
					e.producer.qPresent = true
				}
				return e, err
			}
			switch name {
			case "origin":
				o++
			case "ref":
				r++
			case "producer":
				p.qPresent = true
			case "facts":
				fact := f["AXTitle"]
				fact.axStatus = -25204
				f["AXTitle"] = fact
			}
			flags, value, err := m.flags(m.context.lease.ctx, o, r, p, f)
			if err == nil || flags != (contextPruneFlags{}) || value {
				t.Fatalf("accepted incoherent inputs: %+v %v %v", flags, value, err)
			}
			if m.context.lease.calls != 0 {
				t.Fatal("guard queried")
			}
		})
	}
}

func TestNativeFlagsLiveCallbacks(t *testing.T) {
	for _, status := range []int32{0, -25212, -25205, -25204} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			m, _, ref, _, _ := nativeFlagsTest(t, nil, nil)
			raw := nativeFlagsNumber(t, 8)
			before := leaseRetains(raw)
			events := []string{}
			m.context.axReads.timeout = func(uintptr, float32) int32 { events = append(events, "setter"); return 0 }
			m.ax.value = func(r, key uintptr, out *uintptr) int32 {
				events = append(events, "traits")
				text, ok, err := m.context.text(m.context.lease.ctx, key)
				if err != nil || !ok || text != "AXTraits" {
					t.Fatal("wrong key")
				}
				*out = m.context.functions.retain(raw)
				return status
			}
			ctx := m.context.lease.ctx
			if err := m.work.call(ctx); err != nil {
				t.Fatal(err)
			}
			v, err := m.traits(ctx, ref)
			want := status == 0 || status == -25212 || status == -25205
			if err != nil || v.status != scalarObserved || v.present != want || want && v.value != 8 {
				t.Fatalf("v=%+v err=%v", v, err)
			}
			if leaseRetains(raw) != before {
				t.Fatal("copy leaked")
			}
			if len(events) != 2 || events[0] != "setter" || events[1] != "traits" || m.context.lease.calls != 2 {
				t.Fatalf("events=%v calls=%d", events, m.context.lease.calls)
			}
		})
	}
	for _, status := range []int32{0, -25212, -25205, -25204} {
		m, _, ref, _, _ := nativeFlagsTest(t, nil, nil)
		m.context.axReads.timeout = func(uintptr, float32) int32 { return 0 }
		m.ax.settable = func(uintptr, uintptr, *uint8) int32 { return status }
		ctx := m.context.lease.ctx
		if err := m.work.call(ctx); err != nil {
			t.Fatal(err)
		}
		_, outcome, err := m.settable(ctx, ref, "AXFocused")
		if err != nil || (outcome == contextPruneSuccess) != (status == 0) {
			t.Fatalf("status=%d outcome=%d err=%v", status, outcome, err)
		}
	}
}

func TestNativeFlagsCancellationAndSharedCalls(t *testing.T) {
	m, o, r, p, f := nativeFlagsTest(t, []nativeLeaseAttribute{{key: "AXSelected", raw: nativeFlagsNumber(t, 1)}}, []string{"AXFocused"})
	ctx, cancel := context.WithCancel(m.context.lease.ctx)
	calls := 0
	m.context.axReads.timeout = func(uintptr, float32) int32 { calls++; cancel(); return 0 }
	m.ax.settable = func(uintptr, uintptr, *uint8) int32 { t.Fatal("query after cancel"); return 0 }
	flags, value, err := m.flags(ctx, o, r, p, f)
	if !errors.Is(err, context.Canceled) || flags != (contextPruneFlags{}) || value || calls != 1 || m.context.lease.calls != 2 {
		t.Fatalf("flags=%+v value=%v err=%v setters=%d calls=%d", flags, value, err, calls, m.context.lease.calls)
	}
}

func TestNativeFlagsInvalidTraitsFallback(t *testing.T) {
	m, o, r, p, f := nativeFlagsTest(t, []nativeLeaseAttribute{{key: "AXTraits", raw: nativeFlagsNumber(t, -1)}}, []string{"AXTraits"})
	raw := nativeFlagsNumber(t, 8)
	m.context.axReads.timeout = func(uintptr, float32) int32 { return 0 }
	queried := 0
	m.ax.value = func(_ uintptr, _ uintptr, out *uintptr) int32 {
		queried++
		*out = m.context.functions.retain(raw)
		return 0
	}
	flags, _, err := m.flags(m.context.lease.ctx, o, r, p, f)
	if err != nil || !flags.selected || queried != 1 || m.context.lease.calls != 2 {
		t.Fatalf("flags=%+v queried=%d calls=%d err=%v", flags, queried, m.context.lease.calls, err)
	}
}

func TestNativeFlagsSupportedOwnership(t *testing.T) {
	for _, status := range []int32{0, -25204} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			m, _, r, _, _ := nativeFlagsTest(t, nil, nil)
			h, err := nativeContextTestCF(t)
			if err != nil {
				t.Fatal(err)
			}
			_, lib := leaseTest(t, m.context.lease.ctx)
			key := leaseString(t, lib, "AXFocused")
			raw := h.arrayCreate(0, &key, 1, h.arrayCallbacks)
			if raw == 0 {
				t.Fatal("array")
			}
			defer h.release(raw)
			before := h.retainCount(raw)
			m.context.axReads.timeout = func(uintptr, float32) int32 { return 0 }
			m.ax.names = func(_ uintptr, out *uintptr) int32 { *out = h.retain(raw); return status }
			if err := m.work.call(m.context.lease.ctx); err != nil {
				t.Fatal(err)
			}
			keys, err := m.supported(m.context.lease.ctx, r)
			if status == 0 {
				if err != nil || len(keys) != 1 || keys[0] != "AXFocused" {
					t.Fatalf("keys=%v err=%v", keys, err)
				}
			} else if err == nil {
				t.Fatal("status accepted")
			}
			if h.retainCount(raw) != before {
				t.Fatal("owned names leaked")
			}
		})
	}
}

func TestNativeFlagsSetterBudget(t *testing.T) {
	for _, limit := range []int{1, 2} {
		t.Run(fmt.Sprint(limit), func(t *testing.T) {
			m, _, r, _, _ := nativeFlagsTest(t, nil, nil)
			m.context.lease.limits.maxAXCalls = limit
			setters, queries := 0, 0
			m.context.axReads.timeout = func(uintptr, float32) int32 { setters++; return 0 }
			m.ax.settable = func(_ uintptr, _ uintptr, out *uint8) int32 { queries++; *out = 7; return 0 }
			ctx := m.context.lease.ctx
			if err := m.work.call(ctx); err != nil {
				t.Fatal(err)
			}
			value, outcome, err := m.settable(ctx, r, "AXFocused")
			if limit == 1 {
				if err == nil || setters != 0 || queries != 0 {
					t.Fatalf("unfunded setter/query %d/%d err=%v", setters, queries, err)
				}
			} else if err != nil || !value || outcome != contextPruneSuccess || setters != 1 || queries != 1 {
				t.Fatalf("value=%v outcome=%v %d/%d err=%v", value, outcome, setters, queries, err)
			}
			if m.context.lease.calls != limit {
				t.Fatalf("calls=%d", m.context.lease.calls)
			}
		})
	}
}

func TestNativeFlagsHighBits(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	functions, err := loadNativeContextFunctions()
	if err != nil {
		t.Fatal(err)
	}
	pool := functions.poolPush()
	defer functions.poolPop(pool)
	raw := uintptr(foundation.NewNumberWithUnsignedLongLong(math.MaxUint64).ID)
	m, o, r, p, f := nativeFlagsTest(t, []nativeLeaseAttribute{{key: "AXTraits", raw: raw}}, nil)
	flags, _, err := m.flags(m.context.lease.ctx, o, r, p, f)
	if err != nil || !flags.selected || m.context.lease.calls != 0 {
		t.Fatalf("flags=%+v calls=%d err=%v", flags, m.context.lease.calls, err)
	}
	m.context.axReads.timeout = func(uintptr, float32) int32 { return 0 }
	m.ax.value = func(_ uintptr, _ uintptr, out *uintptr) int32 { *out = functions.retain(raw); return 0 }
	if err := m.work.call(m.context.lease.ctx); err != nil {
		t.Fatal(err)
	}
	value, err := m.traits(m.context.lease.ctx, r)
	if err != nil || !value.present || value.value != math.MaxUint64 {
		t.Fatalf("value=%+v err=%v", value, err)
	}
}

func TestNativeFlagsOriginsShareBudget(t *testing.T) {
	m, o, r, p, f := nativeFlagsTest(t, []nativeLeaseAttribute{{key: "AXSelected", raw: nativeFlagsNumber(t, 1)}}, []string{"AXFocused"})
	_, lib := leaseTest(t, m.context.lease.ctx)
	otherRef := leaseString(t, lib, "second flags receiver")
	otherOrigin := leaseOrigin(t, m.context.lease, otherRef)
	m.tx.cache[otherOrigin] = m.tx.cache[o]
	original := m.evidence
	m.evidence = func(ctx context.Context, origin uintptr) (nativeFlagsEvidence, error) {
		e, err := original(ctx, origin)
		e.origin = origin
		return e, err
	}
	m.context.lease.limits.maxAXCalls = 3
	setters, queries := 0, 0
	m.context.axReads.timeout = func(uintptr, float32) int32 { setters++; return 0 }
	m.ax.settable = func(_ uintptr, _ uintptr, out *uint8) int32 { queries++; *out = 1; return 0 }
	flags, _, err := m.flags(m.context.lease.ctx, o, r, p, f)
	if err != nil || !flags.qualified || !flags.focusable {
		t.Fatalf("first=%+v err=%v", flags, err)
	}
	flags, value, err := m.flags(m.context.lease.ctx, otherOrigin, otherRef, p, f)
	if err == nil || flags != (contextPruneFlags{}) || value || setters != 1 || queries != 1 || m.context.lease.calls != 3 {
		t.Fatalf("second=%+v value=%v err=%v operations=%d/%d calls=%d", flags, value, err, setters, queries, m.context.lease.calls)
	}
}

func nativeFlagsPlaceholders(t *testing.T) []struct {
	name  string
	raw   uintptr
	throw bool
} {
	t.Helper()
	return []struct {
		name  string
		raw   uintptr
		throw bool
	}{
		{"null", uintptr(cf.KCFNull), true},
		{"error zero", placeholderError(t, 0), true},
		{"no value", placeholderError(t, -25212), false},
		{"unsupported", placeholderError(t, -25205), true},
	}
}

func TestNativeFlagsCachedPlaceholders(t *testing.T) {
	for _, tt := range nativeFlagsPlaceholders(t) {
		t.Run(tt.name, func(t *testing.T) {
			d := []nativeLeaseAttribute{{key: "AXTraits", raw: nativeFlagsNumber(t, 8)}}
			for _, key := range []string{"AXSelected", "AXFocused", "AXDisclosing", "AXEnabled"} {
				d = append(d, nativeLeaseAttribute{key: key, raw: tt.raw})
			}
			m, o, r, p, f := nativeFlagsTest(t, d, nil)
			before := leaseRetains(tt.raw)
			flags, value, err := m.flags(m.context.lease.ctx, o, r, p, f)
			if err != nil || !flags.qualified || flags.selected || flags.focused || flags.disclosing || value || m.context.lease.calls != 0 {
				t.Fatalf("flags=%+v value=%v err=%v calls=%d", flags, value, err, m.context.lease.calls)
			}
			boolean, err := m.cachedBool(m.context.lease.ctx, tt.raw)
			enabled, defaultErr := contextPruneCachedBool(contextPruneBool{keyPresent: true, value: boolean}, true)
			if err != nil || defaultErr != nil || !enabled || boolean.status != scalarObserved || boolean.present {
				t.Fatalf("bool=%+v enabled=%v err=%v/%v", boolean, enabled, err, defaultErr)
			}
			if leaseRetains(tt.raw) != before {
				t.Fatal("borrowed placeholder released/retained")
			}
		})
	}
}

func TestNativeFlagsPlaceholderTraitsFallback(t *testing.T) {
	for _, tt := range nativeFlagsPlaceholders(t) {
		t.Run(tt.name, func(t *testing.T) {
			m, o, r, p, f := nativeFlagsTest(t, []nativeLeaseAttribute{{key: "AXTraits", raw: tt.raw}}, []string{"AXTraits"})
			raw := nativeFlagsNumber(t, 8)
			queries := 0
			m.context.axReads.timeout = func(uintptr, float32) int32 { return 0 }
			m.ax.value = func(_ uintptr, _ uintptr, out *uintptr) int32 {
				queries++
				*out = m.context.functions.retain(raw)
				return 0
			}
			flags, _, err := m.flags(m.context.lease.ctx, o, r, p, f)
			if err != nil || !flags.selected || queries != 1 || m.context.lease.calls != 2 {
				t.Fatalf("flags=%+v err=%v queries=%d calls=%d", flags, err, queries, m.context.lease.calls)
			}
		})
	}
}

func TestNativeFlagsLivePlaceholderOutcomes(t *testing.T) {
	for _, tt := range nativeFlagsPlaceholders(t) {
		t.Run(tt.name, func(t *testing.T) {
			m, _, r, _, _ := nativeFlagsTest(t, nil, nil)
			ctx := m.context.lease.ctx
			before := leaseRetains(tt.raw)
			for _, live := range []bool{false, true} {
				value, throw, err := m.consumerUnsigned(ctx, tt.raw, live)
				if err != nil || value.status != scalarObserved || value.present || value.value != 0 || throw != (live && tt.throw) {
					t.Fatalf("live=%v value=%+v throw=%v want=%v err=%v", live, value, throw, live && tt.throw, err)
				}
			}
			m.context.axReads.timeout = func(uintptr, float32) int32 { return 0 }
			m.ax.value = func(_ uintptr, _ uintptr, out *uintptr) int32 { *out = m.context.functions.retain(tt.raw); return 0 }
			if err := m.work.call(ctx); err != nil {
				t.Fatal(err)
			}
			value, err := m.traits(ctx, r)
			if err != nil || value.status != scalarObserved || value.present || m.context.lease.calls != 2 {
				t.Fatalf("caught=%+v err=%v calls=%d", value, err, m.context.lease.calls)
			}
			if leaseRetains(tt.raw) != before {
				t.Fatal("live copy leaked")
			}
		})
	}
}

func TestNativeFlagsPlaceholderMalformedAndBudget(t *testing.T) {
	raw := placeholderError(t, -25212)
	m, _, _, _, _ := nativeFlagsTest(t, nil, nil)
	ax := *m.placeholder.ax
	ax.valueError = func(uintptr, uint32, *int32) uint8 { return 0 }
	placeholder := *m.placeholder
	placeholder.ax = &ax
	m.placeholder = &placeholder
	value, throw, err := m.consumerUnsigned(m.context.lease.ctx, raw, true)
	if err == nil || value.present || throw {
		t.Fatalf("malformed=%+v throw=%v err=%v", value, throw, err)
	}
	for stop := 1; stop <= 4; stop++ {
		t.Run(fmt.Sprint(stop), func(t *testing.T) {
			m, o, r, p, f := nativeFlagsTest(t, []nativeLeaseAttribute{{key: "AXSelected", raw: raw}}, nil)
			original := m.work.spendHook
			steps := 0
			// Target the classifier's own step charges, independently of earlier scans.
			ph := *m.placeholder
			scalar := *ph.scalar
			originalType := scalar.typeID
			scalar.typeID = func(ref uintptr) uintptr { steps++; return originalType(ref) }
			ph.scalar = &scalar
			m.placeholder = &ph
			m.work.spendHook = func(ctx context.Context, n int) error {
				if steps > 0 {
					steps++
					if steps >= stop+1 {
						return ErrCaptureResourceLimit
					}
				}
				return original(ctx, n)
			}
			flags, value, err := m.flags(m.context.lease.ctx, o, r, p, f)
			if err == nil || flags != (contextPruneFlags{}) || value || m.context.lease.calls != 0 {
				t.Fatalf("budget flags=%+v value=%v err=%v calls=%d", flags, value, err, m.context.lease.calls)
			}
		})
	}
}

func TestNativeFlagsPlaceholderCancellation(t *testing.T) {
	raw := placeholderError(t, -25212)
	m, o, r, p, f := nativeFlagsTest(t, []nativeLeaseAttribute{{key: "AXSelected", raw: raw}}, nil)
	ctx, cancel := context.WithCancel(m.context.lease.ctx)
	defer cancel()
	ax := *m.placeholder.ax
	original := ax.valueError
	ax.valueError = func(ref uintptr, kind uint32, out *int32) uint8 {
		result := original(ref, kind, out)
		cancel()
		return result
	}
	ph := *m.placeholder
	ph.ax = &ax
	m.placeholder = &ph
	flags, value, err := m.flags(ctx, o, r, p, f)
	if !errors.Is(err, context.Canceled) || flags != (contextPruneFlags{}) || value || m.context.lease.calls != 0 {
		t.Fatalf("flags=%+v value=%v err=%v calls=%d", flags, value, err, m.context.lease.calls)
	}
}

func TestNativeFlagsPlaceholderFunding(t *testing.T) {
	m, _, _, _, _ := nativeFlagsTest(t, nil, nil)
	before := m.context.lease.budget.work
	value, err := m.cachedBool(m.context.lease.ctx, uintptr(cf.KCFNull))
	if err != nil || value.status != scalarObserved || value.present || m.context.lease.budget.work <= before {
		t.Fatalf("value=%+v err=%v work=%d/%d", value, err, before, m.context.lease.budget.work)
	}
	m.context.lease.budget.limits.maxWork = m.context.lease.budget.work
	next, err := newNativeFlagsMapper(m.context, m.tx, m.policy, m.evidence)
	if !errors.Is(err, ErrCaptureResourceLimit) || next != nil || m.context.lease.calls != 0 {
		t.Fatalf("unfunded initialization mapper=%v err=%v calls=%d", next, err, m.context.lease.calls)
	}
}

// These controls use the real comparison callers with a bounded supplied ledger.
func TestNativeFlagsComparisonBudget(t *testing.T) {
	for _, field := range []string{"text", "scalar", "type", "payload"} {
		for _, second := range []string{"equal", "unequal", "shorter"} {
			t.Run(field+"/"+second, func(t *testing.T) {
				set := func(f *nativeAcquireFact, s string) {
					switch field {
					case "text":
						f.text.text = s
					case "scalar":
						f.scalar.text = s
					case "type":
						f.scalar.valueType.Name = s
					case "payload":
						f.scalar.observation.payload.text = s
					}
				}
				a, b := nativeAcquireFact{}, nativeAcquireFact{}
				set(&a, "abcdefgh")
				other := "abcdefgh"
				if second == "unequal" {
					other = "abcdefgX"
				}
				if second == "shorter" {
					other = "a"
				}
				set(&b, other)
				for _, limit := range []int{8 + len(other), 8 + len(other) - 1} {
					used := 0
					m := &nativeFlagsMapper{context: &nativeContextAdapter{lease: &nativeLease{limits: nativeLeaseLimits{maxTextBytes: 8}}}}
					m.work.callHook = func(context.Context) error { t.Fatal("unexpected comparison query"); return nil }
					m.work.spendHook = func(_ context.Context, n int) error {
						if n > limit-used {
							return ErrCaptureResourceLimit
						}
						used += n
						return nil
					}
					err := m.comparisonFact(context.Background(), a, b)
					if limit == 8+len(other) {
						if err != nil || used != limit {
							t.Fatalf("used=%d err=%v", used, err)
						}
					} else if !errors.Is(err, ErrCaptureResourceLimit) || used != 8 {
						t.Fatalf("partial used=%d err=%v", used, err)
					}
				}
				for _, pair := range [][2]nativeAcquireFact{{a, b}, {b, a}} {
					m := &nativeFlagsMapper{context: &nativeContextAdapter{lease: &nativeLease{limits: nativeLeaseLimits{maxTextBytes: 7}}}}
					m.work.callHook = func(context.Context) error { t.Fatal("unexpected comparison query"); return nil }
					m.work.spendHook = func(_ context.Context, n int) error {
						if n != 0 {
							t.Fatal("length rejection spent")
						}
						return nil
					}
					if !errors.Is(m.comparisonFact(context.Background(), pair[0], pair[1]), ErrCaptureResourceLimit) {
						t.Fatal("oversized operand admitted")
					}
				}
			})
		}
	}
}

func TestNativeFlagsProducerComparisonBudget(t *testing.T) {
	for _, kind := range []string{"P", "Q", "D"} {
		t.Run(kind, func(t *testing.T) {
			makeProducer := func(key string) nativeLeaseProducer {
				p := nativeLeaseProducer{}
				switch kind {
				case "P":
					p.p = []string{key}
				case "Q":
					p.q = []string{key}
				case "D":
					p.d = []nativeLeaseAttribute{{key: key}}
				}
				return p
			}
			for _, other := range []string{"abcdefgh", "abcdefgX", "a"} {
				for _, limit := range []int{1 + 8 + len(other), 8 + len(other)} {
					used := 0
					m := &nativeFlagsMapper{context: &nativeContextAdapter{lease: &nativeLease{limits: nativeLeaseLimits{maxTextBytes: 8}}}}
					m.work.callHook = func(context.Context) error { t.Fatal("unexpected comparison query"); return nil }
					m.work.spendHook = func(_ context.Context, n int) error {
						if n > limit-used {
							return ErrCaptureResourceLimit
						}
						used += n
						return nil
					}
					ok, err := m.sameProducer(context.Background(), makeProducer("abcdefgh"), makeProducer(other))
					if limit == 1+8+len(other) {
						if err != nil || ok != (other == "abcdefgh") || used != limit {
							t.Fatalf("ok=%v used=%d err=%v", ok, used, err)
						}
					} else if !errors.Is(err, ErrCaptureResourceLimit) || used != 9 {
						t.Fatalf("partial ok=%v used=%d err=%v", ok, used, err)
					}
				}
			}
			for _, keys := range [][2]string{{"abcdefghi", "a"}, {"a", "abcdefghi"}} {
				used := 0
				m := &nativeFlagsMapper{context: &nativeContextAdapter{lease: &nativeLease{limits: nativeLeaseLimits{maxTextBytes: 8}}}}
				m.work.callHook = func(context.Context) error { t.Fatal("unexpected comparison query"); return nil }
				m.work.spendHook = func(_ context.Context, n int) error { used += n; return nil }
				ok, err := m.sameProducer(context.Background(), makeProducer(keys[0]), makeProducer(keys[1]))
				if ok || !errors.Is(err, ErrCaptureResourceLimit) || used != 1 {
					t.Fatalf("oversize ok=%v used=%d err=%v", ok, used, err)
				}
			}
		})
	}
}

func TestNativeFlagsFactComparisonCaller(t *testing.T) {
	for _, field := range []string{"text", "scalar", "type", "payload"} {
		t.Run(field, func(t *testing.T) {
			m, o, r, p, f := nativeFlagsTest(t, nil, nil)
			fact := nativeAcquireAbsent()
			switch field {
			case "text":
				fact.text.text = "oversized"
			case "scalar":
				fact.scalar.text = "oversized"
			case "type":
				fact.scalar.valueType.Name = "oversized"
			case "payload":
				fact.scalar.observation.payload.text = "oversized"
			}
			f = map[string]nativeAcquireFact{"x": fact}
			m.evidence = func(context.Context, uintptr) (nativeFlagsEvidence, error) {
				return nativeFlagsEvidence{profile: nativeFlagsHierarchy, origin: o, transaction: m.tx, producer: p, facts: map[string]nativeAcquireFact{"x": fact}}, nil
			}
			m.context.lease.limits.maxTextBytes = 8
			flags, value, err := m.flags(m.context.lease.ctx, o, r, p, f)
			if !errors.Is(err, ErrCaptureResourceLimit) || flags != (contextPruneFlags{}) || value || m.context.lease.calls != 0 {
				t.Fatalf("flags=%+v value=%v err=%v", flags, value, err)
			}
		})
	}
}
