package appstate

import (
	"context"
	"testing"
)

func TestNativeAcquireDateReplay(t *testing.T) {
	lib, date := dateOwnedFixture(t)
	x := newAcquireFixture(t, t.Context(), "AXTextField", true)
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
	if !x.a.facts[token]["AXValue"].date {
		t.Fatal("constructor mutated memo")
	}
	p, err := x.a.tx.producer(t.Context(), token, nil)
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
