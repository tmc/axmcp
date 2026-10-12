package appstate

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func pruneTestSnapshot() contextPruneSnapshot {
	return contextPruneSnapshot{receiver: 321, producer: contextPruneCached, status: scalarObserved, role: contextOptionalPayload{status: scalarObserved}, selected: contextPruneBool{keyPresent: true, value: contextOptionalBool{status: scalarObserved}}}
}
func pruneTestWork() *contextPruneWork { return &contextPruneWork{remaining: 100000, calls: 5} }
func TestContextPruneEligibility(t *testing.T) {
	for _, tt := range []struct {
		name       string
		p, q, live []string
		want       bool
		calls      []string
	}{
		{"absent-supported", []string{"AXFocused", "AXSelected"}, nil, nil, true, []string{"AXSelected", "AXFocused"}},
		{"absent-denied", nil, nil, nil, false, nil},
		{"q-in-p-missing", nil, []string{"AXFocused", "AXSelected"}, nil, false, nil},
		{"q-out-live", nil, []string{}, []string{"AXFocused", "AXSelected"}, true, []string{"support", "AXSelected", "support", "AXFocused"}},
		{"q-out-denied", []string{"AXFocused", "AXSelected"}, []string{}, nil, false, []string{"support", "support"}},
		{"cached-p-partial", []string{"AXRole"}, nil, []string{"AXFocused"}, false, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := pruneTestSnapshot()
			s.p, s.q = tt.p, tt.q
			var calls []string
			r := contextPruneReads{supported: func(ctx context.Context, receiver uintptr) ([]string, error) {
				if receiver != 321 {
					t.Fatal(receiver)
				}
				calls = append(calls, "support")
				return tt.live, nil
			}, settable: func(ctx context.Context, receiver uintptr, key string) (bool, contextPruneSourceOutcome, error) {
				if receiver != 321 {
					t.Fatal(receiver)
				}
				calls = append(calls, key)
				return true, contextPruneSuccess, nil
			}}
			got, err := readContextPruneState(context.Background(), s, r, pruneTestWork())
			if err != nil || !got.qualified || got.focusable != tt.want || got.selectable != tt.want || !reflect.DeepEqual(calls, tt.calls) {
				t.Fatalf("got=%+v err=%v calls=%v want=%v", got, err, calls, tt.calls)
			}
		})
	}
}
func TestContextPruneSettableFallback(t *testing.T) {
	for _, tt := range []struct {
		name, role string
		success    bool
		outcome    contextPruneSourceOutcome
		enabled    contextPruneBool
		want       bool
	}{
		{"false-enabled-true", "AXTextField", false, contextPruneSuccess, contextPruneBool{keyPresent: true, value: contextOptionalBool{present: true, value: true, status: scalarObserved}}, false},
		{"true-enabled-false", "AXTextArea", true, contextPruneSuccess, contextPruneBool{keyPresent: true, value: contextOptionalBool{present: true, status: scalarObserved}}, true},
		{"throw-missing", "AXDateTimeArea", false, contextPruneSourceThrow, contextPruneBool{}, true},
		{"throw-nil", "AXTextField", false, contextPruneSourceThrow, contextPruneBool{keyPresent: true, value: contextOptionalBool{status: scalarObserved}}, true},
		{"throw-false", "AXTextField", false, contextPruneSourceThrow, contextPruneBool{keyPresent: true, value: contextOptionalBool{present: true, status: scalarObserved}}, false},
		{"throw-conversion", "AXTextArea", false, contextPruneSourceThrow, contextPruneBool{keyPresent: true, sourceError: true}, true},
		{"generic-throw", "AXButton", false, contextPruneSourceThrow, contextPruneBool{}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := pruneTestSnapshot()
			s.p = []string{"AXFocused"}
			s.role.text = tt.role
			s.role.present = true
			s.enabled = tt.enabled
			r := contextPruneReads{settable: func(context.Context, uintptr, string) (bool, contextPruneSourceOutcome, error) {
				return tt.success, tt.outcome, nil
			}}
			got, err := readContextPruneState(context.Background(), s, r, pruneTestWork())
			if err != nil || !got.qualified || got.focusable != tt.want {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
}
func TestContextPruneSelectedPrecedence(t *testing.T) {
	for _, b := range []contextPruneBool{{keyPresent: true, value: contextOptionalBool{present: true, status: scalarObserved}}, {keyPresent: true, value: contextOptionalBool{status: scalarObserved}}, {keyPresent: true, sourceError: true}, {keyPresent: true, value: contextOptionalBool{present: true, value: true, status: scalarObserved}}} {
		s := pruneTestSnapshot()
		s.selected = b
		s.traits = contextPruneTraits{keyPresent: true, value: contextOptionalUnsigned{present: true, value: 8, status: scalarObserved}}
		r := contextPruneReads{traits: func(context.Context, uintptr) (contextOptionalUnsigned, error) {
			t.Fatal("unexpected traits read")
			return contextOptionalUnsigned{}, nil
		}}
		got, err := readContextPruneState(context.Background(), s, r, pruneTestWork())
		want := b.value.present && b.value.value && !b.sourceError
		if err != nil || got.selected != want || !got.qualified {
			t.Fatalf("got=%+v err=%v want=%v", got, err, want)
		}
	}
}
func TestContextPruneTraitsGates(t *testing.T) {
	for _, tt := range []struct {
		name   string
		p, q   []string
		cached contextPruneTraits
		live   bool
	}{
		{"cached-bypass", nil, []string{"AXTraits"}, contextPruneTraits{keyPresent: true, value: contextOptionalUnsigned{present: true, value: 8, status: scalarObserved}}, false},
		{"nil-q-empty-p", nil, nil, contextPruneTraits{}, true},
		{"nil-q-nonempty-deny", []string{"AXRole"}, nil, contextPruneTraits{}, false},
		{"nil-q-nonempty-allow", []string{"AXTraits"}, nil, contextPruneTraits{}, true},
		{"q-in-deny", nil, []string{"AXTraits"}, contextPruneTraits{}, false},
		{"q-in-allow", []string{"AXTraits"}, []string{"AXTraits"}, contextPruneTraits{}, true},
		{"q-out-direct", nil, []string{}, contextPruneTraits{}, true},
		{"cached-nil-live", nil, nil, contextPruneTraits{keyPresent: true, value: contextOptionalUnsigned{status: scalarObserved}}, true},
		{"cached-error-live", nil, nil, contextPruneTraits{keyPresent: true, sourceError: true}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := pruneTestSnapshot()
			s.selected = contextPruneBool{}
			s.p, s.q, s.traits = tt.p, tt.q, tt.cached
			calls := 0
			r := contextPruneReads{traits: func(_ context.Context, receiver uintptr) (contextOptionalUnsigned, error) {
				if receiver != 321 {
					t.Fatal(receiver)
				}
				calls++
				return contextOptionalUnsigned{present: true, value: 8, status: scalarObserved}, nil
			}, supported: func(context.Context, uintptr) ([]string, error) { return nil, nil }}
			got, err := readContextPruneState(context.Background(), s, r, pruneTestWork())
			want := tt.live || tt.cached.value.present
			if err != nil || !got.qualified || got.selected != want || calls != map[bool]int{false: 0, true: 1}[tt.live] {
				t.Fatalf("got=%+v err=%v calls=%d", got, err, calls)
			}
		})
	}
	for _, bits := range []uint64{0, 4, 8, 16, 12, 24} {
		s := pruneTestSnapshot()
		s.selected = contextPruneBool{}
		s.traits = contextPruneTraits{keyPresent: true, value: contextOptionalUnsigned{present: true, value: bits, status: scalarObserved}}
		got, err := readContextPruneState(context.Background(), s, contextPruneReads{}, pruneTestWork())
		if err != nil || got.selected != (bits&8 != 0) {
			t.Fatalf("bits=%d got=%+v err=%v", bits, got, err)
		}
	}
}
func TestContextPruneFailuresZeroFlags(t *testing.T) {
	for _, tt := range []string{"status", "role", "enabled", "missing-callback", "host-error", "unknown-outcome", "work", "calls", "cancel"} {
		t.Run(tt, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := pruneTestSnapshot()
			s.focused = contextPruneBool{keyPresent: true, value: contextOptionalBool{present: true, value: true, status: scalarObserved}}
			s.p = []string{"AXFocused"}
			s.role.text = "AXTextField"
			s.role.present = true
			w := pruneTestWork()
			r := contextPruneReads{settable: func(context.Context, uintptr, string) (bool, contextPruneSourceOutcome, error) {
				switch tt {
				case "host-error":
					return false, contextPruneSourceThrow, errors.New("host unavailable")
				case "unknown-outcome":
					return true, 0, nil
				case "cancel":
					cancel()
					return true, contextPruneSuccess, nil
				default:
					return false, contextPruneSourceThrow, nil
				}
			}}
			switch tt {
			case "status":
				s.status = scalarUnavailable
			case "role":
				s.role.status = scalarWithheld
			case "enabled":
				s.enabled = contextPruneBool{keyPresent: true, value: contextOptionalBool{status: scalarUnavailable}}
			case "missing-callback":
				r.settable = nil
			case "work":
				w.remaining = 0
			case "calls":
				w.calls = 0
			}
			got, err := readContextPruneState(ctx, s, r, w)
			if err == nil || got != (contextPruneFlags{}) {
				t.Fatalf("got=%+v err=%v", got, err)
			}
			if tt == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		})
	}
}
func TestContextPruneMenuAndCachedFlags(t *testing.T) {
	for _, role := range []string{"AXMenuItem", "AXMenuBarItem"} {
		s := pruneTestSnapshot()
		s.role.text = role
		s.role.present = true
		s.p = []string{"AXSelected"}
		s.focused = contextPruneBool{keyPresent: true, value: contextOptionalBool{present: true, status: scalarObserved}}
		s.disclosing = contextPruneBool{keyPresent: true, value: contextOptionalBool{status: scalarObserved}}
		got, err := readContextPruneState(context.Background(), s, contextPruneReads{}, pruneTestWork())
		if err != nil || !got.qualified || got.selectable || got.focused || got.disclosing {
			t.Fatalf("got=%+v err=%v", got, err)
		}
	}
}

func TestContextPruneBoundedCallsAndCancellation(t *testing.T) {
	for _, phase := range []string{"none", "traits", "support", "settable"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			s := pruneTestSnapshot()
			s.selected = contextPruneBool{}
			s.q = []string{}
			w := pruneTestWork()
			calls := 0
			check := func(p string) {
				if ctx.Err() != nil {
					t.Fatal("read after cancellation")
				}
				calls++
				if phase == p {
					cancel()
				}
			}
			r := contextPruneReads{traits: func(context.Context, uintptr) (contextOptionalUnsigned, error) {
				check("traits")
				return contextOptionalUnsigned{present: true, value: 8, status: scalarObserved}, nil
			}, supported: func(context.Context, uintptr) ([]string, error) {
				check("support")
				return []string{"AXFocused", "AXSelected"}, nil
			}, settable: func(context.Context, uintptr, string) (bool, contextPruneSourceOutcome, error) {
				check("settable")
				return true, contextPruneSuccess, nil
			}}
			got, err := readContextPruneState(ctx, s, r, w)
			if phase == "none" {
				if err != nil || !got.qualified || !got.selected || !got.focusable || !got.selectable || calls != 5 || w.calls != 0 {
					t.Fatalf("got=%+v err=%v calls=%d pending=%d", got, err, calls, w.calls)
				}
			} else if !errors.Is(err, context.Canceled) || got != (contextPruneFlags{}) {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
}
func TestContextPruneInputAdmission(t *testing.T) {
	for _, phase := range []string{"too-many-keys", "long-key", "empty-key", "bad-role-presence", "unavailable-bool", "unavailable-traits", "nil-ledger", "bad-producer", "zero-receiver"} {
		t.Run(phase, func(t *testing.T) {
			s := pruneTestSnapshot()
			w := pruneTestWork()
			switch phase {
			case "too-many-keys":
				s.p = make([]string, 4097)
			case "long-key":
				s.p = []string{string(make([]byte, 1025))}
			case "empty-key":
				s.p = []string{""}
			case "bad-role-presence":
				s.role.text = "AXMenuItem"
			case "unavailable-bool":
				s.focused = contextPruneBool{keyPresent: true, value: contextOptionalBool{status: scalarWithheld}}
			case "unavailable-traits":
				s.selected = contextPruneBool{}
				s.traits = contextPruneTraits{keyPresent: true, value: contextOptionalUnsigned{status: scalarUnavailable}}
			case "nil-ledger":
				w = nil
			case "bad-producer":
				s.producer = 0
			case "zero-receiver":
				s.receiver = 0
			}
			got, err := readContextPruneState(context.Background(), s, contextPruneReads{}, w)
			if err == nil || got != (contextPruneFlags{}) {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
}

func TestContextPruneMalformedObservations(t *testing.T) {
	for _, phase := range []string{"bool-absent-true", "bool-withheld-present", "bool-bad-status", "enabled-bad-status", "enabled-withheld-present", "bool-missing-present", "bool-error-present", "traits-absent-nonzero", "traits-withheld-present", "traits-bad-status", "traits-missing-present", "traits-error-present", "callback-absent-nonzero", "callback-withheld-present", "callback-bad-status", "fresh-q"} {
		t.Run(phase, func(t *testing.T) {
			s := pruneTestSnapshot()
			r := contextPruneReads{}
			switch phase {
			case "bool-absent-true":
				s.focused = contextPruneBool{keyPresent: true, value: contextOptionalBool{value: true, status: scalarObserved}}
			case "bool-withheld-present":
				s.focused = contextPruneBool{keyPresent: true, value: contextOptionalBool{present: true, status: scalarWithheld}}
			case "bool-bad-status":
				s.focused = contextPruneBool{keyPresent: true, value: contextOptionalBool{status: 255}}
			case "enabled-bad-status":
				s.enabled = contextPruneBool{keyPresent: true, value: contextOptionalBool{status: 255}}
			case "enabled-withheld-present":
				s.enabled = contextPruneBool{keyPresent: true, value: contextOptionalBool{present: true, status: scalarWithheld}}
			case "bool-missing-present":
				s.focused = contextPruneBool{value: contextOptionalBool{present: true, status: scalarObserved}}
			case "bool-error-present":
				s.focused = contextPruneBool{keyPresent: true, sourceError: true, value: contextOptionalBool{present: true, status: scalarObserved}}
			case "traits-absent-nonzero":
				s.traits = contextPruneTraits{keyPresent: true, value: contextOptionalUnsigned{value: 8, status: scalarObserved}}
			case "traits-withheld-present":
				s.traits = contextPruneTraits{keyPresent: true, value: contextOptionalUnsigned{present: true, status: scalarWithheld}}
			case "traits-bad-status":
				s.traits = contextPruneTraits{keyPresent: true, value: contextOptionalUnsigned{status: 255}}
			case "traits-missing-present":
				s.traits = contextPruneTraits{value: contextOptionalUnsigned{present: true, status: scalarObserved}}
			case "traits-error-present":
				s.traits = contextPruneTraits{keyPresent: true, sourceError: true, value: contextOptionalUnsigned{present: true, status: scalarObserved}}
			case "callback-absent-nonzero", "callback-withheld-present", "callback-bad-status":
				s.selected = contextPruneBool{}
				r.traits = func(context.Context, uintptr) (contextOptionalUnsigned, error) {
					switch phase {
					case "callback-absent-nonzero":
						return contextOptionalUnsigned{value: 8, status: scalarObserved}, nil
					case "callback-withheld-present":
						return contextOptionalUnsigned{present: true, status: scalarWithheld}, nil
					default:
						return contextOptionalUnsigned{status: 255}, nil
					}
				}
			case "fresh-q":
				s.producer = contextPruneFresh
				s.q = []string{}
				r.supported = func(context.Context, uintptr) ([]string, error) { return nil, nil }
			}
			got, err := readContextPruneState(context.Background(), s, r, pruneTestWork())
			if err == nil || got != (contextPruneFlags{}) {
				t.Fatalf("got=%+v err=%v", got, err)
			}
		})
	}
	s := pruneTestSnapshot()
	s.producer = contextPruneFresh
	got, err := readContextPruneState(context.Background(), s, contextPruneReads{}, pruneTestWork())
	if err != nil || !got.qualified {
		t.Fatalf("fresh nilQ got=%+v err=%v", got, err)
	}
}

type prunePublicationContext struct {
	context.Context
	cancel context.CancelFunc
	armed  bool
	checks int
}

func (c *prunePublicationContext) Err() error {
	if c.armed {
		c.checks++
		if c.checks == 2 {
			c.cancel()
		}
	}
	return c.Context.Err()
}
func TestContextPrunePublicationCancellation(t *testing.T) {
	base, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx := &prunePublicationContext{Context: base, cancel: cancel}
	s := pruneTestSnapshot()
	s.p = []string{"AXFocused"}
	r := contextPruneReads{settable: func(_ context.Context, _ uintptr, key string) (bool, contextPruneSourceOutcome, error) {
		if key != "AXFocused" {
			t.Fatal(key)
		}
		ctx.armed = true
		return true, contextPruneSuccess, nil
	}}
	got, err := readContextPruneState(ctx, s, r, pruneTestWork())
	if !errors.Is(err, context.Canceled) || got != (contextPruneFlags{}) {
		t.Fatalf("publication got=%+v err=%v checks=%d", got, err, ctx.checks)
	}
}

func TestContextPruneWorkHookModes(t *testing.T) {
	calls := 0
	spend := func(context.Context, int) error { calls++; return nil }
	call := func(context.Context) error { calls++; return nil }
	for _, w := range []*contextPruneWork{
		nil,
		{spendHook: spend},
		{callHook: call},
		{spendHook: spend, callHook: call, remaining: 1},
		{spendHook: spend, callHook: call, calls: 1},
	} {
		if err := w.spend(context.Background(), 1); !errors.Is(err, errContextPruneUnavailable) {
			t.Fatalf("mixed mode spend: %v", err)
		}
		if err := w.call(context.Background()); !errors.Is(err, errContextPruneUnavailable) {
			t.Fatalf("mixed mode call: %v", err)
		}
	}
	if calls != 0 {
		t.Fatal("invalid mode invoked hook")
	}
	w := &contextPruneWork{spendHook: spend, callHook: call}
	if err := w.spend(nil, 1); !errors.Is(err, errContextPruneUnavailable) {
		t.Fatal(err)
	}
	if err := w.spend(context.Background(), -1); !errors.Is(err, errContextPruneUnavailable) {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatal("invalid work invoked hook")
	}
	var events []string
	sentinel := errors.New("controlled spend failure")
	w.spendHook = func(_ context.Context, n int) error {
		if n != 1 {
			t.Fatal(n)
		}
		events = append(events, "work")
		return sentinel
	}
	w.callHook = func(context.Context) error { events = append(events, "call"); return nil }
	if err := w.call(context.Background()); !errors.Is(err, sentinel) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(events, []string{"work"}) {
		t.Fatal(events)
	}
	w.spendHook = func(_ context.Context, n int) error { events = append(events, "work"); return nil }
	events = nil
	if err := w.call(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(events, []string{"work", "call"}) {
		t.Fatal(events)
	}
}

func TestContextPruneNilHookContext(t *testing.T) {
	called := false
	w := &contextPruneWork{spendHook: func(context.Context, int) error { called = true; return nil }, callHook: func(context.Context) error { called = true; return nil }}
	out, err := readContextPruneState(nil, pruneTestSnapshot(), contextPruneReads{}, w)
	if !errors.Is(err, errContextPruneUnavailable) || out != (contextPruneFlags{}) || called {
		t.Fatalf("nil context: %+v,%v called=%v", out, err, called)
	}
}
