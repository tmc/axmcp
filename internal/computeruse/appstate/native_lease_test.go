package appstate

import (
	"context"
	"errors"
	"testing"

	"github.com/ebitengine/purego"
	cf "github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

var leaseRetainCount = func() func(uintptr) int {
	h, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil
	}
	p, err := purego.Dlsym(h, "CFGetRetainCount")
	if err != nil {
		return nil
	}
	var f func(uintptr) int
	purego.RegisterFunc(&f, p)
	return f
}()

func leaseRetains(value uintptr) int { return leaseRetainCount(value) }

func leaseTest(t *testing.T, ctx context.Context) (*nativeLease, *cfhandle.Library) {
	t.Helper()
	if leaseRetainCount == nil {
		t.Fatal("retain-count binding unavailable")
	}
	lib, e := cfhandle.Open()
	if e != nil {
		t.Fatal(e)
	}
	l, e := newNativeLease(ctx, stage0Budget(), nativeLeaseLimits{100, 100, 20, 1000, 1000, 100000, 100, 1000}, nativeLeaseFunctions{lib.Hash, lib.Equal, lib.Retain, lib.Release})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(l.close)
	return l, lib
}
func leaseString(t *testing.T, lib *cfhandle.Library, text string) uintptr {
	t.Helper()
	s := cf.CFStringCreateMutable(0, 0)
	if s == 0 {
		t.Fatal("create string")
	}
	ref := uintptr(s)
	t.Cleanup(func() { lib.Release(ref) })
	cf.CFStringAppendCString(s, text, cf.CFStringEncoding(cf.KCFStringEncodingUTF8))
	return ref
}
func leaseOrigin(t *testing.T, l *nativeLease, ref uintptr) uintptr {
	t.Helper()
	o, e := l.origin(context.Background(), ref)
	if e != nil {
		t.Fatal(e)
	}
	return o
}
func TestNativeLeaseIdentityOwnership(t *testing.T) {
	ctx := context.Background()
	l, lib := leaseTest(t, ctx)
	a := leaseString(t, lib, "a")
	alias := leaseString(t, lib, "a")
	b := leaseString(t, lib, "b")
	ba, bb := leaseRetains(a), leaseRetains(b)
	l.f.hash = func(uintptr) uintptr { return 7 }
	oa := leaseOrigin(t, l, a)
	if alias == a {
		t.Fatal("fixture aliases identical pointer")
	}
	if got := leaseOrigin(t, l, alias); got != oa {
		t.Fatal("equal origins split")
	}
	ob := leaseOrigin(t, l, b)
	if ob == oa {
		t.Fatal("hash collision aliased")
	}
	if leaseRetains(a) != ba+1 || leaseRetains(b) != bb+1 {
		t.Fatal("origin retain ownership")
	}
	if ref, e := l.receiver(ctx, oa); e != nil || ref != a {
		t.Fatal("origin is not canonical receiver")
	}
	if equal, e := l.equal(ctx, oa, ob); e != nil || equal {
		t.Fatal("equality substituted hash/pointer")
	}
	l.close()
	l.close()
	if e := l.authorizeAX(ctx); !errors.Is(e, ErrContextTreeUnavailable) {
		t.Fatal("closed lease authorized native call")
	}
	if leaseRetains(a) != ba || leaseRetains(b) != bb {
		t.Fatal("origin leaked")
	}
	if _, e := l.receiver(ctx, oa); !errors.Is(e, ErrContextTreeUnavailable) {
		t.Fatal("closed origin accepted")
	}
}
func TestNativeLeasePerAdd(t *testing.T) {
	ctx := context.Background()
	l, lib := leaseTest(t, ctx)
	refs := []uintptr{}
	for _, s := range []string{"root", "A", "B", "shared", "shared", "leaf", "alternate"} {
		refs = append(refs, leaseString(t, lib, s))
	}
	tokens := []uintptr{}
	for _, ref := range refs {
		tokens = append(tokens, leaseOrigin(t, l, ref))
	}
	type node struct {
		origin   uintptr
		children []node
	}
	shared := node{tokens[3], []node{{tokens[5], nil}}}
	alternate := node{tokens[4], []node{{tokens[6], nil}}}
	root := node{tokens[0], []node{{tokens[1], []node{shared, {tokens[0], nil}}}, {tokens[2], []node{alternate}}}}
	constructors, children := map[uintptr]int{}, map[uintptr]int{}
	var occurrences []uint64
	run := func() {
		constructed := make(map[uintptr]bool)
		add, e := l.newAdd(ctx)
		if e != nil {
			t.Fatal(e)
		}
		var walk func(node, int)
		walk = func(n node, depth int) {
			insert, e := add.enter(ctx, n.origin, depth)
			if e != nil {
				t.Fatal(e)
			}
			if !insert {
				return
			}
			if constructed[n.origin] {
				t.Fatal("repeated constructor within one add")
			}
			constructed[n.origin] = true
			constructors[n.origin]++
			id, e := l.occurrence(ctx, n.origin)
			if e != nil {
				t.Fatal(e)
			}
			occurrences = append(occurrences, id)
			children[n.origin]++
			for _, child := range n.children {
				walk(child, depth+1)
			}
		}
		walk(root, 0)
	}
	run()
	if constructors[tokens[3]] != 1 || children[tokens[3]] != 1 || constructors[tokens[6]] != 0 || constructors[tokens[0]] != 1 {
		t.Fatalf("constructors=%v children=%v", constructors, children)
	}
	before := l.budget.work
	run()
	if constructors[tokens[3]] != 2 || constructors[tokens[0]] != 2 || l.budget.work <= before {
		t.Fatal("independent add failed to reset visited or ledger renewed")
	}
	seen := map[uint64]bool{}
	for _, id := range occurrences {
		if id == 0 || seen[id] {
			t.Fatal("occurrence reused origin")
		}
		seen[id] = true
	}
	add, _ := l.newAdd(ctx)
	add.enter(ctx, tokens[0], 0)
	if _, e := add.enter(ctx, tokens[0], l.budget.limits.maxDepth+1); !errors.Is(e, ErrCaptureResourceLimit) {
		t.Fatal("duplicate bypassed depth")
	}
}
func TestNativeLeaseMemoAndCache(t *testing.T) {
	ctx := context.Background()
	l, lib := leaseTest(t, ctx)
	ref := leaseString(t, lib, "receiver")
	raw := leaseString(t, lib, "value")
	baseline := leaseRetains(raw)
	origin := leaseOrigin(t, l, ref)
	calls := 0
	acquire := func(_ context.Context, receiver uintptr) (nativeLeaseFreshResult, error) {
		calls++
		if receiver != ref {
			t.Fatal("wrong receiver")
		}
		lib.Retain(raw)
		return nativeLeaseFreshResult{p: []string{"AXValue", "AXTitle"}, d: []nativeLeaseAttribute{{key: "AXValue", raw: raw}}}, nil
	}
	tx, e := l.newTransaction(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	first, e := tx.producer(ctx, origin, acquire)
	if e != nil {
		t.Fatal(e)
	}
	first.p[0] = "mutated"
	first.d[0].key = "mutated"
	second, e := tx.producer(ctx, origin, acquire)
	if e != nil || calls != 1 || len(second.p) != 2 || second.p[0] != "AXValue" || second.d[0].key != "AXValue" || second.qPresent || second.producer != contextPruneFresh {
		t.Fatalf("second=%+v calls=%d err=%v", second, calls, e)
	}
	other, _ := l.newTransaction(ctx, nil)
	other.producer(ctx, origin, acquire)
	if calls != 2 {
		t.Fatal("memo crossed transaction")
	}
	for _, q := range []struct {
		present bool
		names   []string
	}{{false, nil}, {true, []string{}}, {true, []string{"AXValue"}}} {
		cached, e := l.newTransaction(ctx, []nativeLeaseCachedInput{{origin: origin, d: []nativeLeaseAttribute{}, q: q.names, qPresent: q.present}})
		if e != nil {
			t.Fatal(e)
		}
		snapshot, e := cached.producer(ctx, origin, acquire)
		if e != nil || snapshot.producer != contextPruneCached || len(snapshot.p) != 0 || snapshot.qPresent != q.present || len(snapshot.q) != len(q.names) || calls != 2 {
			t.Fatalf("cached=%+v calls=%d err=%v", snapshot, calls, e)
		}
	}
	cache, e := l.newTransaction(ctx, []nativeLeaseCachedInput{{origin: origin, d: []nativeLeaseAttribute{{key: "AXChildren", raw: raw, count: 499, countPresent: true}}}})
	if e != nil {
		t.Fatal(e)
	}
	cache.memo[origin] = nativeLeaseProducer{producer: contextPruneFresh, p: []string{"bad"}}
	snapshot, e := cache.producer(ctx, origin, acquire)
	if e != nil || snapshot.producer != contextPruneCached || len(snapshot.p) != 1 || snapshot.p[0] != "AXChildren" || snapshot.d[0].count != 499 || calls != 2 {
		t.Fatalf("cache precedence snapshot=%+v err=%v", snapshot, e)
	}
	l.close()
	if leaseRetains(raw) != baseline {
		t.Fatal("memo/cache raw objects leaked")
	}
}
func TestNativeLeaseFreshFailureOwnership(t *testing.T) {
	for _, phase := range []string{"error", "cancel", "duplicate", "resource", "copy resource", "reentrant"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			l, lib := leaseTest(t, ctx)
			ref := leaseString(t, lib, "receiver")
			raw := leaseString(t, lib, "value")
			baseline := leaseRetains(raw)
			origin := leaseOrigin(t, l, ref)
			tx, _ := l.newTransaction(ctx, nil)
			if phase == "resource" {
				l.limits.maxProducerEntries = 0
			}
			if phase == "copy resource" {
				l.limits.maxTextBytes = 14
			}
			calls := 0
			var acquire nativeLeaseFreshAcquire
			acquire = func(ctx context.Context, receiver uintptr) (nativeLeaseFreshResult, error) {
				calls++
				lib.Retain(raw)
				result := nativeLeaseFreshResult{p: []string{"AXValue"}, d: []nativeLeaseAttribute{{key: "AXValue", raw: raw}}}
				switch phase {
				case "error":
					return result, ErrContextTreeUnavailable
				case "cancel":
					cancel()
				case "duplicate":
					lib.Retain(raw)
					result.d = append(result.d, result.d[0])
				case "reentrant":
					if _, e := tx.producer(ctx, origin, acquire); e == nil {
						t.Fatal("reentrant memo accepted")
					}
				}
				return result, nil
			}
			out, e := tx.producer(ctx, origin, acquire)
			if phase == "reentrant" {
				if e != nil || calls != 1 || out.producer != contextPruneFresh {
					t.Fatalf("out=%+v err=%v calls=%d", out, e, calls)
				}
				l.close()
			} else {
				if e == nil || len(out.d) != 0 || len(tx.memo) != 0 {
					t.Fatalf("out=%+v err=%v memo=%v", out, e, tx.memo)
				}
				if phase == "cancel" && !errors.Is(e, context.Canceled) {
					t.Fatal(e)
				}
			}
			if leaseRetains(raw) != baseline {
				t.Fatalf("fresh failed ownership retains=%d baseline=%d", leaseRetains(raw), baseline)
			}
		})
	}
}
func TestNativeLeaseCancelIdentity(t *testing.T) {
	for _, phase := range []string{"hash", "equal", "retain"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			l, lib := leaseTest(t, ctx)
			first := leaseString(t, lib, "a")
			second := leaseString(t, lib, "b")
			base := leaseRetains(second)
			leaseOrigin(t, l, first)
			l.f.hash = func(uintptr) uintptr {
				if ctx.Err() != nil {
					t.Fatal("hash after cancellation")
				}
				if phase == "hash" {
					cancel()
				}
				return lib.Hash(first)
			}
			l.f.equal = func(a, b uintptr) bool {
				if ctx.Err() != nil {
					t.Fatal("equal after cancellation")
				}
				if phase == "equal" {
					cancel()
				}
				return lib.Equal(a, b)
			}
			l.f.retain = func(ref uintptr) {
				if ctx.Err() != nil {
					t.Fatal("retain after cancellation")
				}
				lib.Retain(ref)
				if phase == "retain" {
					cancel()
				}
			}
			token, e := l.origin(ctx, second)
			if token != 0 || !errors.Is(e, context.Canceled) {
				t.Fatalf("token=%d err=%v", token, e)
			}
			l.close()
			if leaseRetains(second) != base {
				t.Fatal("cancel retained origin leaked")
			}
		})
	}
}
func TestNativeLeaseSharedBudget(t *testing.T) {
	ctx := context.Background()
	l, lib := leaseTest(t, ctx)
	ref := leaseString(t, lib, "receiver")
	origin := leaseOrigin(t, l, ref)
	l.limits.maxAXCalls = 2
	if e := l.spend(ctx, 2); e != nil {
		t.Fatal(e)
	}
	before := l.budget.work
	if e := l.authorizeAX(ctx); e != nil {
		t.Fatal(e)
	}
	if l.budget.work != before {
		t.Fatal("AX allowance double charged work")
	}
	l.authorizeAX(ctx)
	if e := l.authorizeAX(ctx); !errors.Is(e, ErrCaptureResourceLimit) {
		t.Fatal("calls renewed")
	}
	l.budget.work = l.budget.limits.maxWork
	if _, e := l.newAdd(ctx); !errors.Is(e, ErrCaptureResourceLimit) {
		t.Fatal("add renewed stage work")
	}
	if _, e := l.occurrence(ctx, origin); !errors.Is(e, ErrCaptureResourceLimit) {
		t.Fatal("occurrence renewed stage work")
	}
}

func TestNativeLeaseCacheFailureOwnership(t *testing.T) {
	ctx := context.Background()
	l, lib := leaseTest(t, ctx)
	ref := leaseString(t, lib, "receiver")
	raw := leaseString(t, lib, "raw")
	baseline := leaseRetains(raw)
	origin := leaseOrigin(t, l, ref)
	tx, e := l.newTransaction(ctx, []nativeLeaseCachedInput{{origin: origin, d: []nativeLeaseAttribute{{key: "AXValue", raw: raw}}}, {origin: origin}})
	if tx != nil || e == nil || leaseRetains(raw) != baseline {
		t.Fatalf("tx=%v err=%v retains=%d", tx, e, leaseRetains(raw))
	}
}
func TestNativeLeaseMalformedAndBounds(t *testing.T) {
	ctx := context.Background()
	l, lib := leaseTest(t, ctx)
	ref := leaseString(t, lib, "receiver")
	origin := leaseOrigin(t, l, ref)
	if _, e := l.origin(ctx, 0); e == nil {
		t.Fatal("zero origin accepted")
	}
	if _, e := l.receiver(ctx, origin+100); e == nil {
		t.Fatal("foreign origin accepted")
	}
	for _, input := range []nativeLeaseCachedInput{{origin: origin, q: []string{"x"}}, {origin: origin, d: []nativeLeaseAttribute{{key: "x", count: -1, countPresent: true}}}, {origin: origin, d: []nativeLeaseAttribute{{key: ""}}}} {
		if tx, e := l.newTransaction(ctx, []nativeLeaseCachedInput{input}); tx != nil || e == nil {
			t.Fatalf("malformed tx=%v err=%v", tx, e)
		}
	}
	l.limits.maxOrigins = len(l.origins)
	if _, e := l.origin(ctx, leaseString(t, lib, "new")); !errors.Is(e, ErrCaptureResourceLimit) {
		t.Fatal("origin cap bypassed")
	}
	l.limits.maxOccurrences = 1
	l.occurrence(ctx, origin)
	if _, e := l.occurrence(ctx, origin); !errors.Is(e, ErrCaptureResourceLimit) {
		t.Fatal("occurrence cap renewed")
	}
	bad := l.f
	bad.hash = nil
	if _, e := newNativeLease(ctx, stage0Budget(), l.limits, bad); !errors.Is(e, ErrContextTreeUnavailable) {
		t.Fatal("setup ignored missing identity")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := newNativeLease(canceled, stage0Budget(), l.limits, l.f); !errors.Is(e, context.Canceled) {
		t.Fatal("setup cancellation lost")
	}
}

func TestNativeLeaseNilAndZero(t *testing.T) {
	ctx := context.Background()
	for _, lease := range []*nativeLease{nil, new(nativeLease)} {
		if e := lease.authorizeAX(ctx); !errors.Is(e, ErrContextTreeUnavailable) {
			t.Fatal(e)
		}
		if _, e := lease.origin(ctx, 1); !errors.Is(e, ErrContextTreeUnavailable) {
			t.Fatal(e)
		}
		if _, e := lease.newAdd(ctx); !errors.Is(e, ErrContextTreeUnavailable) {
			t.Fatal(e)
		}
		if _, e := lease.newTransaction(ctx, nil); !errors.Is(e, ErrContextTreeUnavailable) {
			t.Fatal(e)
		}
		lease.close()
	}
	for _, add := range []*nativeLeaseAdd{nil, new(nativeLeaseAdd)} {
		if _, e := add.enter(ctx, 1, 0); !errors.Is(e, ErrContextTreeUnavailable) {
			t.Fatal(e)
		}
	}
	for _, tx := range []*nativeLeaseTransaction{nil, new(nativeLeaseTransaction)} {
		if _, e := tx.producer(ctx, 1, nil); !errors.Is(e, ErrContextTreeUnavailable) {
			t.Fatal(e)
		}
	}
}

// This controlled context observes the publication boundary without a timer.
type leaseMemoCancelContext struct {
	context.Context
	transaction *nativeLeaseTransaction
	canceled    bool
}

func (c *leaseMemoCancelContext) Err() error {
	if c.transaction != nil && len(c.transaction.memo) != 0 {
		c.canceled = true
	}
	if c.canceled {
		return context.Canceled
	}
	return nil
}
func TestNativeLeaseCancelMemoPublication(t *testing.T) {
	ctx := &leaseMemoCancelContext{Context: context.Background()}
	l, lib := leaseTest(t, ctx)
	receiver := leaseString(t, lib, "receiver")
	raw := leaseString(t, lib, "value")
	baseline := leaseRetains(raw)
	origin := leaseOrigin(t, l, receiver)
	tx, e := l.newTransaction(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	ctx.transaction = tx
	out, e := tx.producer(ctx, origin, func(context.Context, uintptr) (nativeLeaseFreshResult, error) {
		lib.Retain(raw)
		return nativeLeaseFreshResult{p: []string{"AXValue"}, d: []nativeLeaseAttribute{{key: "AXValue", raw: raw}}}, nil
	})
	if !errors.Is(e, context.Canceled) || out.producer != 0 || len(tx.memo) != 0 || leaseRetains(raw) != baseline {
		t.Fatalf("out=%+v err=%v memo=%v retains=%d baseline=%d", out, e, tx.memo, leaseRetains(raw), baseline)
	}
}

func TestNativeLeaseProducerReentry(t *testing.T) {
	for _, phase := range []string{"different origin", "different transaction", "cache hit", "memo hit", "origin", "own", "transaction", "close"} {
		t.Run(phase, func(t *testing.T) {
			ctx := context.Background()
			l, lib := leaseTest(t, ctx)
			a := leaseString(t, lib, "a")
			b := leaseString(t, lib, "b")
			extra := leaseString(t, lib, "new")
			raw := leaseString(t, lib, "raw")
			baseline := leaseRetains(raw)
			oa, ob := leaseOrigin(t, l, a), leaseOrigin(t, l, b)
			originCount := len(l.origins)
			tx, _ := l.newTransaction(ctx, nil)
			inner := tx
			if phase == "different transaction" {
				inner, _ = l.newTransaction(ctx, nil)
			}
			if phase == "cache hit" {
				inner, _ = l.newTransaction(ctx, []nativeLeaseCachedInput{{origin: ob}})
			}
			if phase == "memo hit" {
				_, e := inner.producer(ctx, ob, func(context.Context, uintptr) (nativeLeaseFreshResult, error) {
					return nativeLeaseFreshResult{p: []string{"AXValue"}}, nil
				})
				if e != nil {
					t.Fatal(e)
				}
			}
			innerCalls := 0
			_, e := tx.producer(ctx, oa, func(context.Context, uintptr) (nativeLeaseFreshResult, error) {
				// Actual acquisition can spend/authorize, but cannot mutate ownership or enter a producer.
				if e := l.spend(ctx, 1); e != nil {
					t.Error(e)
				}
				if e := l.authorizeAX(ctx); e != nil {
					t.Error(e)
				}
				switch phase {
				case "origin":
					if token, e := l.origin(ctx, extra); token != 0 || !errors.Is(e, ErrContextTreeUnavailable) {
						t.Errorf("origin reentry token=%d err=%v", token, e)
					}
				case "own":
					if e := l.own(ctx, extra); !errors.Is(e, ErrContextTreeUnavailable) {
						t.Errorf("own reentry err=%v", e)
					}
				case "transaction":
					if nested, e := l.newTransaction(ctx, []nativeLeaseCachedInput{{origin: ob}}); nested != nil || !errors.Is(e, ErrContextTreeUnavailable) {
						t.Errorf("transaction reentry=%v err=%v", nested, e)
					}
				case "close":
					l.close()
				default:
					if out, e := inner.producer(ctx, ob, func(context.Context, uintptr) (nativeLeaseFreshResult, error) {
						innerCalls++
						lib.Retain(raw)
						return nativeLeaseFreshResult{p: []string{"AXValue"}, d: []nativeLeaseAttribute{{key: "AXValue", raw: raw}}}, nil
					}); out.producer != 0 || !errors.Is(e, ErrContextTreeUnavailable) {
						t.Errorf("producer reentry out=%+v err=%v", out, e)
					}
				}
				lib.Retain(raw)
				return nativeLeaseFreshResult{p: []string{"AXValue"}, d: []nativeLeaseAttribute{{key: "AXValue", raw: raw}}}, ErrContextTreeUnavailable
			})
			if e == nil || innerCalls != 0 || len(l.origins) != originCount && phase != "close" {
				t.Fatalf("err=%v innercalls=%d origins=%d", e, innerCalls, len(l.origins))
			}
			if phase != "memo hit" && len(inner.memo) != 0 {
				t.Fatal("nested memo survived rejected producer")
			}
			if leaseRetains(raw) != baseline {
				t.Fatalf("producer error raw retains=%d baseline=%d", leaseRetains(raw), baseline)
			}
		})
	}
}

func TestNativeLeaseRangePresence(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		countPresent, rangePresent bool
		rawPresent                 bool
	}{
		{"neither", false, false, true},
		{"count only", true, false, true},
		{"range only", false, true, true},
		{"both", true, true, true},
		{"range with nil raw", true, true, false},
		{"count with nil raw", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			l, lib := leaseTest(t, ctx)
			origin := leaseOrigin(t, l, leaseString(t, lib, "receiver"))
			var raw uintptr
			if tc.rawPresent {
				raw = leaseString(t, lib, "value")
			}
			input := []nativeLeaseAttribute{{key: "AXChildren", raw: raw, count: 499, countPresent: tc.countPresent, rangePresent: tc.rangePresent}}
			tx, err := l.newTransaction(ctx, []nativeLeaseCachedInput{{origin: origin, d: input}})
			if err != nil {
				t.Fatal(err)
			}
			input[0].rangePresent = !tc.rangePresent
			acquire := func(context.Context, uintptr) (nativeLeaseFreshResult, error) {
				t.Fatal("cache hit reacquired")
				return nativeLeaseFreshResult{}, nil
			}
			first, err := tx.producer(ctx, origin, acquire)
			if err != nil {
				t.Fatal(err)
			}
			first.d[0].rangePresent = !tc.rangePresent
			second, err := tx.producer(ctx, origin, acquire)
			if err != nil || len(second.d) != 1 || second.d[0].rangePresent != tc.rangePresent || second.d[0].countPresent != tc.countPresent || second.d[0].count != 499 || second.d[0].raw != raw {
				t.Fatalf("copied metadata=%+v err=%v", second, err)
			}
		})
	}
	ctx := context.Background()
	l, lib := leaseTest(t, ctx)
	origin := leaseOrigin(t, l, leaseString(t, lib, "receiver"))
	tx, err := l.newTransaction(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	acquire := func(context.Context, uintptr) (nativeLeaseFreshResult, error) {
		calls++
		return nativeLeaseFreshResult{p: []string{"AXChildren"}, d: []nativeLeaseAttribute{{key: "AXChildren", count: 499, countPresent: true}}}, nil
	}
	first, err := tx.producer(ctx, origin, acquire)
	if err != nil {
		t.Fatal(err)
	}
	first.d[0].rangePresent = true
	second, err := tx.producer(ctx, origin, acquire)
	if err != nil || calls != 1 || second.d[0].rangePresent {
		t.Fatalf("fresh default inferred range: %+v calls=%d err=%v", second, calls, err)
	}
}
