package appstate

import (
	"context"
	"errors"
	"testing"
	"unsafe"

	cf "github.com/tmc/apple/corefoundation"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func dateOwnedFixture(t *testing.T) (*cfhandle.Library, uintptr) {
	t.Helper()
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	date := uintptr(cf.CFDateCreate(0, 0))
	if date == 0 {
		t.Fatal("create date")
	}
	lib.Retain(date)
	t.Cleanup(func() { lib.Release(date); lib.Release(date) })
	return lib, date
}
func dateOwnedComponent(t *testing.T, lib *cfhandle.Library, n int64) uintptr {
	t.Helper()
	value := uintptr(cf.CFNumberCreate(0, cf.KCFNumberSInt64Type, unsafe.Pointer(&n)))
	if value == 0 {
		t.Fatal("create components")
	}
	t.Cleanup(func() { lib.Release(value) })
	return value
}
func TestContextDateOwnedCopyPolicies(t *testing.T) {
	lib, date := dateOwnedFixture(t)
	f := dateTestFunctions(t)
	oldValue, oldDate := contextValueCopy, contextDateCopy
	t.Cleanup(func() { contextValueCopy = oldValue; contextDateCopy = oldDate })
	contextValueCopy = func(uintptr, uintptr, *uintptr) axuiautomation.AXError {
		t.Fatal("date decoder reread AXValue")
		return 0
	}
	for _, tt := range []struct {
		name                          string
		component                     int64
		status                        int32
		nilValue, wrongType, negative bool
		policy                        int
	}{
		{name: "time12", component: 0x0c, policy: 1}, {name: "time14", component: 0x0e, policy: 1}, {name: "month", component: 0xc0, policy: 3}, {name: "date", component: 0xe0, policy: 0}, {name: "other", component: 7, policy: 2}, {name: "nil", nilValue: true, policy: 2}, {name: "error owned", status: -25204, wrongType: true, policy: 2},
		{name: "error negative", component: -1, status: -25204, policy: 2},
		{name: "unsupported date", component: 0xe0, status: -25205, policy: 2}, {name: "no value", status: -25212, wrongType: true, policy: 2}, {name: "wrong type", wrongType: true, policy: 2}, {name: "negative", component: -1, negative: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			components := dateOwnedComponent(t, lib, tt.component)
			if tt.wrongType {
				components = optionalStringValue(t, "wrong components")
			}
			baseline, dateBaseline := acquireTestRetains(t, components), acquireTestRetains(t, date)
			calls := 0
			copy := func(ctx context.Context, ref uintptr) (uintptr, int32, error) {
				calls++
				if ref != 321 {
					t.Fatal("wrong date receiver")
				}
				if tt.nilValue {
					return 0, tt.status, nil
				}
				lib.Retain(components)
				return components, tt.status, nil
			}
			contextDateCopy = func(ref, key uintptr, out *uintptr) axuiautomation.AXError {
				if contextStringValue(key) != "AXDateTimeComponents" {
					t.Fatal("wrong ordinary key")
				}
				v, status, err := copy(t.Context(), ref)
				if err != nil {
					t.Fatal(err)
				}
				*out = v
				return axuiautomation.AXError(status)
			}
			want, err := f.formatObservation(t.Context(), date, tt.policy)
			if err != nil {
				t.Fatal(err)
			}
			got, err := captureContextDateObservationWithCopy(t.Context(), 321, date, lib, copy)
			if tt.negative {
				if !errors.Is(err, ErrContextTreeUnavailable) {
					t.Fatal("negative components allowed", err)
				}
			} else if err != nil || got != want {
				t.Fatal("date policy changed", got, want, err)
			}
			legacy, legacyErr := captureContextDateObservation(t.Context(), 321, date, lib)
			if tt.negative {
				if !errors.Is(legacyErr, ErrContextTreeUnavailable) {
					t.Fatal("legacy negative changed", legacyErr)
				}
			} else if legacyErr != nil || legacy != got {
				t.Fatal("raw wrapper differs", legacy, got, legacyErr)
			}
			if calls != 2 || acquireTestRetains(t, components) != baseline || borrowedRetainCount(t, lib, date, dateBaseline) != dateBaseline {
				t.Fatal("components/date ownership or query count changed", calls)
			}
			if !tt.negative {
				before := calls
				scalar, e := decodeContextValueWithDateCopy(t.Context(), 321, date, 0, "AXTextField", "", lib, copy)
				if e != nil || scalar.text != want.text || scalar.observation.payload != want || calls != before+1 || acquireTestRetains(t, components) != baseline || borrowedRetainCount(t, lib, date, dateBaseline) != dateBaseline {
					t.Fatal("scalar date callback forwarding changed", scalar, e, calls)
				}
			}
		})
	}
}
func TestContextDateOwnedCopyErrors(t *testing.T) {
	for _, phase := range []string{"cancel before", "cancel copied", "resource", "ordinary error"} {
		t.Run(phase, func(t *testing.T) {
			lib, date := dateOwnedFixture(t)
			components := optionalStringValue(t, "invalid components")
			base := acquireTestRetains(t, components)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			if phase == "cancel before" {
				cancel()
			}
			copy := func(context.Context, uintptr) (uintptr, int32, error) {
				calls++
				lib.Retain(components)
				switch phase {
				case "cancel copied":
					cancel()
					return components, 0, nil
				case "resource":
					return components, 0, ErrCaptureResourceLimit
				case "ordinary error":
					return components, -25204, nil
				}
				return components, 0, nil
			}
			got, err := captureContextDateObservationWithCopy(ctx, 321, date, lib, copy)
			switch phase {
			case "cancel before", "cancel copied":
				if !errors.Is(err, context.Canceled) || got != (contextOptionalPayload{}) {
					t.Fatal("cancel published", got, err)
				}
			case "resource":
				if !errors.Is(err, ErrCaptureResourceLimit) {
					t.Fatal("resource downgraded", got, err)
				}
			case "ordinary error":
				want, e := dateTestFunctions(t).formatObservation(t.Context(), date, 2)
				if e != nil || err != nil || got != want {
					t.Fatal("AXerror policy2 changed", got, want, err)
				}
			}
			if phase == "cancel before" && calls != 0 || phase != "cancel before" && calls != 1 || acquireTestRetains(t, components) != base {
				t.Fatal("query count/error output leak", calls)
			}
		})
	}
}
func TestNativeAcquireDateCopyLedger(t *testing.T) {
	for _, phase := range []string{"success", "AXerror", "copycancel", "budget"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			x := newAcquireFixture(t, ctx, "AXTextField", true)
			components := optionalStringValue(t, "components")
			base := acquireTestRetains(t, components)
			timeouts, copies := 0, 0
			ax := &nativeAXFunctions{names: func(uintptr, *uintptr) int32 { t.Fatal("unexpected names"); return 0 }, timeout: func(uintptr, float32) int32 { timeouts++; return 0 }, value: func(ref, key uintptr, out *uintptr) int32 {
				copies++
				if ref != 321 || contextStringValue(key) != "AXDateTimeComponents" {
					t.Fatal("wrong ordinary components copy")
				}
				x.lib.Retain(components)
				*out = components
				if phase == "copycancel" {
					cancel()
				}
				if phase == "AXerror" {
					return -25204
				}
				return 0
			}}
			f, err := nativeAcquireAX(x.l, x.lib, ax)
			if err != nil {
				t.Fatal(err)
			}
			x.a.f.copy = f.copy
			if phase == "budget" {
				x.l.limits.maxAXCalls = x.l.calls
			}
			beforeCalls, beforeWork := x.l.calls, x.l.budget.work
			raw, status, err := x.a.dateCopy(ctx, 321)
			x.lib.Release(raw)
			if phase == "budget" {
				if !errors.Is(err, ErrCaptureResourceLimit) || copies != 0 || timeouts != 0 {
					t.Fatal("date copy bypassed callbudget", err)
				}
			} else {
				if copies != 1 || timeouts != 1 || x.l.calls != beforeCalls+2 || x.l.budget.work <= beforeWork {
					t.Fatal("date copy unfunded", copies, timeouts, x.l.calls)
				}
				if phase == "copycancel" && !errors.Is(err, context.Canceled) {
					t.Fatal("cancel lost", err)
				}
				if phase == "AXerror" && (status != -25204 || err != nil) {
					t.Fatal("AXstatus converted to resource error", status, err)
				}
			}
			if acquireTestRetains(t, components) != base {
				t.Fatal("callback owned result leaked")
			}
		})
	}
}
