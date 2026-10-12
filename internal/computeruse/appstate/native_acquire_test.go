package appstate

import (
	"context"
	"errors"
	cf "github.com/tmc/apple/corefoundation"
	"testing"

	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

type acquireFixture struct {
	a          *nativeAcquire
	l          *nativeLease
	lib        *cfhandle.Library
	refs       []uintptr
	copies     map[string]int
	supports   int
	rows       int
	childCalls int
	tree       map[uintptr][]uintptr
	values     map[string]uintptr
}

func newAcquireFixture(t *testing.T, ctx context.Context, role string, withValue bool) *acquireFixture {
	t.Helper()
	l, lib := leaseTest(t, ctx)
	x := &acquireFixture{l: l, lib: lib, copies: map[string]int{}, tree: map[uintptr][]uintptr{}, values: map[string]uintptr{}}
	for _, name := range []string{"receiver-root", "receiver-child", "receiver-other"} {
		x.refs = append(x.refs, leaseString(t, lib, name))
	}
	for key, text := range map[string]string{"AXRole": role, "AXSubrole": "", "AXTitle": "title", "AXDescription": "", "AXValue": "value"} {
		x.values[key] = leaseString(t, lib, text)
	}
	tx, err := l.newTransaction(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := nativeAcquireFunctions{
		supported: func(context.Context, uintptr) ([]string, error) {
			x.supports++
			p := []string{"AXRole", "AXSubrole", "AXTitle", "AXDescription"}
			if withValue {
				p = append(p, "AXValue")
			}
			return p, nil
		},
		copy: func(_ context.Context, _ uintptr, key string) (uintptr, int32, error) {
			x.copies[key]++
			v := x.values[key]
			lib.Retain(v)
			return v, 0, nil
		},
		string: func(ctx context.Context, v uintptr, status int32) (contextOptionalPayload, error) {
			if status == int32(contextAXAttributeUnsupported) || status == int32(contextAXNoValue) || status == 0 && v == 0 {
				return contextOptionalPayload{status: scalarObserved}, nil
			}
			if status != 0 {
				return contextOptionalPayload{status: scalarUnavailable}, nil
			}
			text, present, err := roleDescriptionString(ctx, v)
			return contextOptionalPayload{text: text, present: present, status: scalarObserved}, err
		},
		boolean: func(context.Context, uintptr, int32) (contextOptionalBool, error) {
			return contextOptionalBool{status: scalarObserved}, nil
		},
		unsigned: func(context.Context, uintptr, int32) (contextOptionalUnsigned, error) {
			return contextOptionalUnsigned{status: scalarObserved}, nil
		},
		scalar: func(ctx context.Context, _ uintptr, v uintptr, status int32, _ string, _ string) (contextScalar, error) {
			if status != 0 {
				return nativeAcquireAbsent().scalar, nil
			}
			text, present, err := roleDescriptionString(ctx, v)
			return contextScalar{text: text, observation: contextScalarObservation{payload: contextOptionalPayload{text: text, present: present, status: scalarObserved}, boolean: contextOptionalBool{status: scalarObserved}}}, err
		},
		flags: func(context.Context, uintptr, uintptr, nativeLeaseProducer, map[string]nativeAcquireFact) (contextPruneFlags, bool, error) {
			return contextPruneFlags{qualified: true}, false, nil
		},
		row: func(context.Context, uintptr, map[string]nativeAcquireFact) (ContextNode, error) {
			x.rows++
			return ContextNode{}, nil
		},
		children: func(_ context.Context, ref uintptr, _ nativeLeaseProducer) (nativeChildren, error) {
			x.childCalls++
			receiver, e := x.l.receiver(t.Context(), ref)
			if e != nil {
				return nativeChildren{}, e
			}
			var origins []uintptr
			for _, child := range x.tree[receiver] {
				token, e := x.l.origin(t.Context(), child)
				if e != nil {
					return nativeChildren{}, e
				}
				origins = append(origins, token)
			}
			return nativeChildren{origins: origins, rawCount: len(origins)}, nil
		},
	}
	x.a, err = newNativeAcquire(l, tx, f)
	if err != nil {
		t.Fatal(err)
	}
	return x
}
func TestNativeAcquireProducerMemoAndOwnership(t *testing.T) {
	x := newAcquireFixture(t, t.Context(), "AXStaticText", true)
	origin := leaseOrigin(t, x.l, x.refs[0])
	base := acquireTestRetains(t, x.values["AXTitle"])
	p, facts, err := x.a.producer(t.Context(), origin)
	if err != nil || p.producer != contextPruneFresh || p.qPresent || facts["AXDescription"].text.present != true {
		t.Fatalf("producer=%+v facts=%+v err=%v", p, facts, err)
	}
	if acquireTestRetains(t, x.values["AXTitle"]) != base+1 {
		t.Fatal("owned raw copy not retained")
	}
	facts["AXTitle"] = nativeAcquireFact{}
	p.p[0] = "mutated"
	p.d[0].key = "mutated"
	_, again, err := x.a.producer(t.Context(), origin)
	if err != nil || again["AXTitle"].text.text != "title" || x.supports != 1 || x.copies["AXTitle"] != 1 {
		t.Fatal("memo reacquired or mutated", err, x.supports, x.copies)
	}
	x.l.close()
	if acquireTestRetains(t, x.values["AXTitle"]) != base {
		t.Fatal("producer reference leaked")
	}
}
func TestNativeAcquireValueReadPolicy(t *testing.T) {
	for _, tt := range []struct {
		name, role              string
		support, read, complete bool
	}{
		{"permitted", "AXStaticText", true, true, true}, {"unsupported", "AXGroup", false, false, true}, {"outside allowlist", "AXGroup", true, false, false}, {"secure", "AXSecureTextField", true, false, false}, {"textarea", "AXTextArea", true, false, false}, {"web", "AXWebArea", true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := newAcquireFixture(t, t.Context(), tt.role, tt.support)
			origin := leaseOrigin(t, x.l, x.refs[0])
			visit, err := x.l.newAdd(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			item, keep, err := x.a.add(t.Context(), origin, 0, visit)
			if keep != tt.complete || tt.complete && err != nil || !tt.complete && !errors.Is(err, ErrContextTreeUnavailable) {
				t.Fatalf("keep=%v err=%v", keep, err)
			}
			if tt.complete && !tt.support {
				f := x.a.facts[origin]["AXValue"]
				if !f.scalar.valueType.Known || f.scalar.valueType.Present || !item.row.ValueType.Known || item.row.ValueType.Present {
					t.Fatal("unsupported value type absence unknown")
				}
			}
			if (x.copies["AXValue"] != 0) != tt.read {
				t.Fatal("AXValue policy changed", x.copies)
			}
			if !tt.complete && x.childCalls != 0 {
				t.Fatal("incomplete profile published children")
			}
		})
	}
}
func TestNativeAcquireFailureOwnershipAndLedger(t *testing.T) {
	for _, phase := range []string{"copy error", "copy cancel", "decode error", "lease admission"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			x := newAcquireFixture(t, ctx, "AXStaticText", true)
			origin := leaseOrigin(t, x.l, x.refs[0])
			v := x.values["AXTitle"]
			base := acquireTestRetains(t, v)
			old := x.a.f.copy
			sentinel := errors.New("copy failed")
			x.a.f.copy = func(ctx context.Context, ref uintptr, key string) (uintptr, int32, error) {
				raw, status, err := old(ctx, ref, key)
				if key == "AXTitle" {
					switch phase {
					case "copy error":
						return raw, -25204, sentinel
					case "copy cancel":
						cancel()
					case "lease admission":
						x.l.limits.maxOwnedRefs = x.l.refs
					}
				}
				return raw, status, err
			}
			if phase == "decode error" {
				oldString := x.a.f.string
				x.a.f.string = func(ctx context.Context, raw uintptr, status int32) (contextOptionalPayload, error) {
					if raw == v {
						return contextOptionalPayload{}, sentinel
					}
					return oldString(ctx, raw, status)
				}
			}
			_, facts, err := x.a.producer(ctx, origin)
			if err == nil || facts != nil || len(x.a.facts) != 0 || len(x.a.tx.memo) != 0 {
				t.Fatal("partial ledger/memo published", err, facts)
			}
			if acquireTestRetains(t, v) != base {
				t.Fatal("error copy leaked")
			}
		})
	}
}
func TestNativeAcquireMissingLedgerAndBinding(t *testing.T) {
	x := newAcquireFixture(t, t.Context(), "AXGroup", false)
	origin := leaseOrigin(t, x.l, x.refs[0])
	if _, _, err := x.a.producer(t.Context(), origin); err != nil {
		t.Fatal(err)
	}
	delete(x.a.facts, origin)
	before := x.supports
	if _, _, err := x.a.producer(t.Context(), origin); !errors.Is(err, ErrContextTreeUnavailable) || x.supports != before {
		t.Fatal("missing memo ledger repaired", err)
	}
	other, _ := leaseTest(t, t.Context())
	if _, err := newNativeAcquire(other, x.a.tx, x.a.f); !errors.Is(err, ErrContextTreeUnavailable) {
		t.Fatal("foreign transaction accepted")
	}
}
func TestNativeAcquirePerAddAndRebuild(t *testing.T) {
	x := newAcquireFixture(t, t.Context(), "AXStaticText", true)
	x.tree[x.refs[0]] = []uintptr{x.refs[1], x.refs[2]}
	x.tree[x.refs[1]] = []uintptr{x.refs[2], x.refs[0]}
	origin := leaseOrigin(t, x.l, x.refs[0])
	visit, err := x.l.newAdd(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	root, keep, err := x.a.add(t.Context(), origin, 0, visit)
	if err != nil || !keep || len(root.children) != 1 || len(root.children[0].children) != 1 || x.rows != 3 || x.childCalls != 3 {
		t.Fatalf("topology=%+v rows=%d children=%d err=%v", root, x.rows, x.childCalls, err)
	}
	oldOccurrence := root.occurrence
	root.children = nil
	x.tree[x.refs[0]] = []uintptr{x.refs[2]}
	x.tree[x.refs[2]] = nil
	x.l.budget.depth = 1
	out, err := x.a.rebuild(t.Context(), nil, root, 2, x.l.budget)
	if err != nil || len(out) != 1 || len(out[0].children) != 1 || out[0].occurrence == oldOccurrence || x.supports != 3 {
		t.Fatal("rebuild transplanted/refetched/reset", err, x.supports)
	}
	if out[0].hasRawPosition || len(out[0].actions) != 0 {
		t.Fatal("rebuilt action address inherited")
	}
	if _, err = x.a.rebuild(t.Context(), nil, root, 1, x.l.budget); !errors.Is(err, ErrContextTreeUnavailable) {
		t.Fatal("foreign context accepted")
	}
}

func TestNativeAcquireAXCopiedOutputs(t *testing.T) {
	for _, phase := range []string{"success", "names error", "value error", "value cancel", "timeout error"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			x := newAcquireFixture(t, ctx, "AXStaticText", true)
			titleFunctions, err := loadContextTitleFunctions()
			if err != nil {
				t.Fatal(err)
			}
			names := []uintptr{}
			for _, key := range []string{"AXRole", "AXSubrole", "AXTitle", "AXDescription", "AXValue"} {
				names = append(names, leaseString(t, x.lib, key))
			}
			array := childTestArray(t, titleFunctions, names)
			base := acquireTestRetains(t, array)
			titleBase := acquireTestRetains(t, x.values["AXTitle"])
			timeouts, values, namesCalls := 0, 0, 0
			ax := &nativeAXFunctions{
				timeout: func(uintptr, float32) int32 {
					timeouts++
					if phase == "timeout error" {
						return -25204
					}
					return 0
				},
				names: func(_ uintptr, out *uintptr) int32 {
					namesCalls++
					x.lib.Retain(array)
					*out = array
					if phase == "names error" {
						return -25204
					}
					return 0
				},
				value: func(_ uintptr, key uintptr, out *uintptr) int32 {
					values++
					name := contextStringValue(key)
					value := x.values[name]
					x.lib.Retain(value)
					*out = value
					if name == "AXTitle" {
						if phase == "value cancel" {
							cancel()
						}
						if phase == "value error" {
							return -25204
						}
					}
					return 0
				},
			}
			f, err := nativeAcquireAX(x.l, x.lib, ax)
			if err != nil {
				t.Fatal(err)
			}
			f.flags, f.row, f.children = x.a.f.flags, x.a.f.row, x.a.f.children
			x.a, err = newNativeAcquire(x.l, x.a.tx, f)
			if err != nil {
				t.Fatal(err)
			}
			origin := leaseOrigin(t, x.l, x.refs[0])
			_, facts, err := x.a.producer(ctx, origin)
			if phase == "success" {
				if err != nil || facts["AXTitle"].text.text != "title" || timeouts != values+namesCalls {
					t.Fatal("actual adapter failed", err, timeouts, values, namesCalls)
				}
			} else if phase == "value error" {
				if err != nil || facts["AXTitle"].status != scalarUnavailable {
					t.Fatal("AX status lost", err, facts)
				}
			} else if err == nil || facts != nil {
				t.Fatal("failure published typed ledger", err, facts)
			}
			if acquireTestRetains(t, array) != base {
				t.Fatal("names copied-output leaked")
			}
			x.l.close()
			if acquireTestRetains(t, x.values["AXTitle"]) != titleBase {
				t.Fatal("copied scalar leaked")
			}
		})
	}
}

func TestNativeAcquireDateProfileGate(t *testing.T) {
	x := newAcquireFixture(t, t.Context(), "AXStaticText", true)
	ax := &nativeAXFunctions{names: func(uintptr, *uintptr) int32 { t.Fatal("unexpected names"); return 0 }, value: func(uintptr, uintptr, *uintptr) int32 { t.Fatal("unexpected value"); return 0 }, timeout: func(uintptr, float32) int32 { t.Fatal("unexpected timeout"); return 0 }}
	f, err := nativeAcquireAX(x.l, x.lib, ax)
	if err != nil {
		t.Fatal(err)
	}
	value := uintptr(cf.CFDateCreate(0, 0))
	if value == 0 {
		t.Fatal("create date")
	}
	defer x.lib.Release(value)
	if _, err = f.scalar(t.Context(), 123, value, 0, "AXTextField", ""); !errors.Is(err, ErrContextTreeUnavailable) {
		t.Fatal("date query ledger gate bypassed", err)
	}
}

func TestNativeAcquireCopyFactsBudget(t *testing.T) {
	x := newAcquireFixture(t, t.Context(), "AXGroup", false)
	x.l.budget.work = x.l.budget.limits.maxWork
	if out, err := x.a.copyFacts(t.Context(), map[string]nativeAcquireFact{"AXTitle": {text: contextOptionalPayload{text: "value", present: true, status: scalarObserved}}}); !errors.Is(err, ErrCaptureResourceLimit) || out != nil {
		t.Fatal("copy allocated past shared work budget", err, out)
	}
}
func TestNativeAcquireCallbackCancellation(t *testing.T) {
	for _, phase := range []string{"flags", "row", "children"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			x := newAcquireFixture(t, ctx, "AXGroup", false)
			switch phase {
			case "flags":
				x.a.f.flags = func(context.Context, uintptr, uintptr, nativeLeaseProducer, map[string]nativeAcquireFact) (contextPruneFlags, bool, error) {
					cancel()
					return contextPruneFlags{qualified: true}, false, nil
				}
			case "row":
				x.a.f.row = func(context.Context, uintptr, map[string]nativeAcquireFact) (ContextNode, error) {
					cancel()
					return ContextNode{}, nil
				}
			case "children":
				x.a.f.children = func(context.Context, uintptr, nativeLeaseProducer) (nativeChildren, error) {
					cancel()
					return nativeChildren{}, nil
				}
			}
			origin := leaseOrigin(t, x.l, x.refs[0])
			visit, err := x.l.newAdd(ctx)
			if err != nil {
				t.Fatal(err)
			}
			out, keep, err := x.a.add(ctx, origin, 0, visit)
			if !errors.Is(err, context.Canceled) || keep || out.origin != 0 || len(x.a.childFacts) != 0 {
				t.Fatal("callback cancellation published output", out, keep, err)
			}
			if phase == "flags" && x.rows != 0 || phase != "children" && x.childCalls != 0 {
				t.Fatal("later native callback after cancellation", x.rows, x.childCalls)
			}
		})
	}
}

func TestNativeAcquireFlagsOrigin(t *testing.T) {
	x := newAcquireFixture(t, t.Context(), "AXTextField", true)
	origin, err := x.l.origin(t.Context(), x.refs[0])
	if err != nil {
		t.Fatal(err)
	}
	old := x.a.f.flags
	calls := 0
	x.a.f.flags = func(ctx context.Context, token, ref uintptr, p nativeLeaseProducer, facts map[string]nativeAcquireFact) (contextPruneFlags, bool, error) {
		calls++
		if token != origin || ref != x.refs[0] {
			t.Fatal("flags receiver lineage changed", token, ref)
		}
		return old(ctx, token, ref, p, facts)
	}
	visit, _ := x.l.newAdd(t.Context())
	item, keep, err := x.a.add(t.Context(), origin, 0, visit)
	if err != nil || !keep {
		t.Fatal(err)
	}
	if _, err := x.a.rebuild(t.Context(), nil, item, 2, x.l.budget); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || x.supports != 1 {
		t.Fatal("flags origin re-admitted producer", calls, x.supports)
	}
}
