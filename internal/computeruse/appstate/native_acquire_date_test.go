package appstate

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestNativeAcquireDateReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	lib, date := dateOwnedFixture(t)
	x := newAcquireFixture(t, ctx, "AXTextField", true)
	x.values["AXValue"] = date
	native, err := nativeAcquireAX(x.l, lib, &nativeAXFunctions{names: func(uintptr, *uintptr) int32 { return 0 }, value: func(uintptr, uintptr, *uintptr) int32 { return 0 }, timeout: func(uintptr, float32) int32 { return 0 }})
	if err != nil {
		t.Fatal(err)
	}
	x.a.f.deferredDate = native.deferredDate
	oldSupported := x.a.f.supported
	x.a.f.supported = func(ctx context.Context, ref uintptr) ([]string, error) {
		p, e := oldSupported(ctx, ref)
		return append(p, "AXDateTimeComponents"), e
	}
	oldCopy := x.a.f.copy
	components := []uintptr{dateOwnedComponent(t, lib, 12), dateOwnedComponent(t, lib, 224)}
	calls := 0
	x.a.f.copy = func(ctx context.Context, ref uintptr, key string) (uintptr, int32, error) {
		if key != "AXDateTimeComponents" {
			return oldCopy(ctx, ref, key)
		}
		v := components[calls]
		calls++
		lib.Retain(v)
		return v, int32(contextAXNoValue), nil
	}
	token, err := x.l.origin(t.Context(), x.refs[0])
	if err != nil {
		t.Fatal(err)
	}
	// Admit an explicit controlled cached producer. Single attribute copies do
	// not attest a normalized batch profile for the actual flags mapper.
	p, original, err := x.a.producer(t.Context(), token)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := x.l.newTransaction(t.Context(), []nativeLeaseCachedInput{{origin: token, d: p.d}})
	if err != nil {
		t.Fatal(err)
	}
	cached := tx.cache[token]
	cached.p = append([]string(nil), p.p...)
	tx.cache[token] = cached
	x.a.tx = tx
	adapter, err := newNativeContextAdapter(x.l)
	if err != nil {
		t.Fatal(err)
	}
	adapter.axReads.timeout = func(uintptr, float32) int32 { return 0 }
	adapter.axReads.settable = func(uintptr, uintptr, *uint8) int32 { return 0 }
	mapper, err := newNativeFlagsMapper(adapter, tx, nativeContextPolicy{qualified: true, lease: x.l},
		func(context.Context, uintptr) (nativeFlagsEvidence, error) {
			return nativeFlagsEvidence{profile: nativeFlagsHierarchy, origin: token, transaction: tx,
				producer: cached, facts: original}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	flagCalls, rowCalls := 0, 0
	x.a.f.flags = func(ctx context.Context, origin, ref uintptr, producer nativeLeaseProducer, facts map[string]nativeAcquireFact) (contextPruneFlags, bool, error) {
		flagCalls++
		if !facts["AXValue"].date || facts["AXValue"] != original["AXValue"] {
			t.Fatal("flags received constructor-local date facts")
		}
		flags, settable, err := mapper.flags(ctx, origin, ref, producer, facts)
		facts["AXValue"] = nativeAcquireAbsent()
		return flags, settable, err
	}
	x.a.f.row = func(_ context.Context, _ uintptr, facts map[string]nativeAcquireFact) (ContextNode, error) {
		rowCalls++
		if facts["AXValue"].date || !facts["AXValue"].scalar.observation.payload.present {
			t.Fatal("row did not receive formatted date")
		}
		return ContextNode{}, nil
	}
	visit, _ := x.l.newAdd(t.Context())
	first, keep, err := x.a.add(t.Context(), token, 0, visit)
	if err != nil || !keep {
		t.Fatal(err)
	}
	rebuilt, err := x.a.rebuild(t.Context(), nil, first, 2, x.l.budget)
	if err != nil || len(rebuilt) != 1 {
		t.Fatal(err)
	}
	f := dateTestFunctions(t)
	timePayload, _ := f.formatObservation(t.Context(), date, 1)
	datePayload, _ := f.formatObservation(t.Context(), date, 0)
	if first.value.text != timePayload.text || rebuilt[0].value.text != datePayload.text || calls != 2 || x.copies["AXValue"] != 1 {
		t.Fatal("date was not replayed", calls, x.copies, first.value, rebuilt[0].value)
	}
	if flagCalls != 2 || rowCalls != 2 || x.a.facts[token]["AXValue"] != original["AXValue"] {
		t.Fatal("constructor mutated memo")
	}
	p, err = x.a.tx.producer(t.Context(), token, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range p.d {
		if entry.key == "AXDateTimeComponents" {
			t.Fatal("transient components memoized")
		}
	}
}

func TestNativeAcquireDateGate(t *testing.T) {
	for _, tt := range []struct {
		name   string
		p, q   []string
		qp     bool
		cached bool
		want   int
	}{
		{name: "nil empty", want: 2}, {name: "nil unsupported", p: []string{"AXValue"}, want: 0},
		{name: "nil supported", p: []string{"AXDateTimeComponents"}, want: 2},
		{name: "empty Q", p: []string{"AXValue"}, q: []string{}, qp: true, want: 2},
		{name: "Q key P missing", p: []string{"AXValue"}, q: []string{"AXDateTimeComponents"}, qp: true, want: 0},
		{name: "Q key P present", p: []string{"AXDateTimeComponents"}, q: []string{"AXDateTimeComponents"}, qp: true, want: 2},
		{name: "cached", p: []string{"AXValue"}, cached: true, want: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lib, date := dateOwnedFixture(t)
			x := newAcquireFixture(t, t.Context(), "AXTextField", true)
			component := dateOwnedComponent(t, lib, 12)
			p := nativeLeaseProducer{p: tt.p, q: tt.q, qPresent: tt.qp, d: []nativeLeaseAttribute{{key: "AXValue", raw: date}}}
			if tt.cached {
				p.d = append(p.d, nativeLeaseAttribute{key: "AXDateTimeComponents", raw: component})
			}
			baseline, dateBaseline := acquireTestRetains(t, component), acquireTestRetains(t, date)
			calls := 0
			x.a.f.copy = func(context.Context, uintptr, string) (uintptr, int32, error) {
				calls++
				lib.Retain(component)
				return component, int32(contextAXAttributeUnsupported), nil
			}
			facts := map[string]nativeAcquireFact{"AXRole": {text: contextOptionalPayload{text: "AXTextField"}}, "AXValue": {date: true}}
			for range 2 {
				if _, err := x.a.dateScalar(t.Context(), 321, p, facts); err != nil {
					t.Fatal(err)
				}
			}
			if acquireTestRetains(t, component) != baseline || acquireTestRetains(t, date) != dateBaseline {
				t.Fatal("borrowed date/cache ownership changed")
			}
			if calls != tt.want {
				t.Fatal("wrong date-specific gate", calls, tt.want)
			}
		})
	}
}

func TestNativeDateAcceptedStatuses(t *testing.T) {
	lib, date := dateOwnedFixture(t)
	components := dateOwnedComponent(t, lib, 224)
	f := dateTestFunctions(t)
	for _, status := range []int32{0, -25212, -25205, -25204} {
		before := acquireTestRetains(t, components)
		copy := func(context.Context, uintptr) (uintptr, int32, error) {
			lib.Retain(components)
			return components, status, nil
		}
		got, err := captureContextDateObservationWithStatus(t.Context(), 321, date, lib, copy, func(s int32) bool {
			return s == 0 || s == int32(contextAXNoValue) || s == int32(contextAXAttributeUnsupported)
		})
		policy := 0
		if status == -25204 {
			policy = 2
		}
		want, _ := f.formatObservation(t.Context(), date, policy)
		if err != nil || got != want || acquireTestRetains(t, components) != before {
			t.Fatal("native status or ownership changed", status, got, want, err)
		}
		raw, err := captureContextDateObservationWithCopy(t.Context(), 321, date, lib, copy)
		if status != 0 {
			want, _ = f.formatObservation(t.Context(), date, 2)
		}
		if err != nil || raw != want {
			t.Fatal("raw status gate changed", status, raw, want, err)
		}
	}
}

func TestNativeAcquireDateEligibility(t *testing.T) {
	lib, date := dateOwnedFixture(t)
	x := newAcquireFixture(t, t.Context(), "AXTextField", true)
	f, err := nativeAcquireAX(x.l, lib, &nativeAXFunctions{names: func(uintptr, *uintptr) int32 { return 0 }, value: func(uintptr, uintptr, *uintptr) int32 { return 0 }, timeout: func(uintptr, float32) int32 { return 0 }})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		role, subrole string
		want          bool
	}{{"AXTextField", "", true}, {"AXCheckBox", "", true}, {"AXCheckBox", "AXSwitch", false}, {"AXCheckBox", "AXToggle", false}, {"AXToggle", "", true}} {
		got, err := f.deferredDate(t.Context(), date, 0, tt.role, tt.subrole)
		if err != nil || got != tt.want {
			t.Fatal("wrong date category", tt, got, err)
		}
	}
}

func TestNativeAcquireDateFlagsBoundary(t *testing.T) {
	for _, name := range []string{"missing ledger", "copy budget", "date error", "cancel"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			lib, date := dateOwnedFixture(t)
			x := newAcquireFixture(t, ctx, "AXTextField", true)
			x.values["AXValue"] = date
			native, err := nativeAcquireAX(x.l, lib, &nativeAXFunctions{
				names:   func(uintptr, *uintptr) int32 { return 0 },
				value:   func(uintptr, uintptr, *uintptr) int32 { return 0 },
				timeout: func(uintptr, float32) int32 { return 0 },
			})
			if err != nil {
				t.Fatal(err)
			}
			x.a.f.deferredDate = native.deferredDate
			oldSupported := x.a.f.supported
			x.a.f.supported = func(ctx context.Context, ref uintptr) ([]string, error) {
				p, err := oldSupported(ctx, ref)
				return append(p, "AXDateTimeComponents"), err
			}
			origin := leaseOrigin(t, x.l, x.refs[0])
			component := dateOwnedComponent(t, lib, 12)
			baseline := acquireTestRetains(t, component)
			oldCopy := x.a.f.copy
			dateCalls, flagCalls := 0, 0
			sourceError := errors.New("date source")
			x.a.f.copy = func(ctx context.Context, ref uintptr, key string) (uintptr, int32, error) {
				if key != "AXDateTimeComponents" {
					return oldCopy(ctx, ref, key)
				}
				dateCalls++
				lib.Retain(component)
				switch name {
				case "missing ledger":
					delete(x.a.facts, origin)
				case "copy budget":
					x.l.budget.limits.maxWork = x.l.budget.work
				case "date error":
					return component, 0, sourceError
				case "cancel":
					cancel()
				}
				return component, 0, nil
			}
			x.a.f.flags = func(context.Context, uintptr, uintptr, nativeLeaseProducer, map[string]nativeAcquireFact) (contextPruneFlags, bool, error) {
				flagCalls++
				return contextPruneFlags{qualified: true}, false, nil
			}
			visit, err := x.l.newAdd(ctx)
			if err != nil {
				t.Fatal(err)
			}
			item, keep, err := x.a.add(ctx, origin, 0, visit)
			want := ErrContextTreeUnavailable
			switch name {
			case "copy budget":
				want = ErrCaptureResourceLimit
			case "date error":
				want = sourceError
			case "cancel":
				want = context.Canceled
			}
			if !errors.Is(err, want) || keep || item.origin != 0 || flagCalls != 0 || x.rows != 0 || x.childCalls != 0 || dateCalls != 1 || x.copies["AXValue"] != 1 {
				t.Fatal("partial date/flags result", item, keep, err, flagCalls, x.rows, x.childCalls, dateCalls, x.copies)
			}
			if acquireTestRetains(t, component) != baseline {
				t.Fatal("components output leaked")
			}
		})
	}
}
