package appstate

import (
	"context"
	"errors"
	"github.com/ebitengine/purego"
	"reflect"
	"testing"
	"time"
)

// Only copied public tables are replaced. CF, casts, funding, publication, and
// immutable evidence use the real implementation; no AX provider is contacted.
func batchAcquireFixture(t *testing.T) (context.Context, *nativeBatchAcquire, uintptr) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	l, lib := leaseTest(t, ctx)
	l.limits.maxOwnedRefs = 10000
	l.limits.maxTextBytes = 1 << 20
	tx, err := l.newTransaction(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := newNativeContextAdapter(l)
	if err != nil {
		t.Fatal(err)
	}
	adapter.axReads.timeout = func(uintptr, float32) int32 { return 0 }
	a, err := newNativeBatchAcquire(ctx, l, tx, adapter)
	if err != nil {
		t.Fatal(err)
	}
	table := *a.ax
	a.ax = &table
	table.names = func(uintptr, *uintptr) int32 { t.Fatal("unexpected real names path"); return -1 }
	table.value = func(uintptr, uintptr, *uintptr) int32 { t.Fatal("unexpected value query"); return -1 }
	table.pid = func(uintptr, *int32) int32 { t.Fatal("unexpected PID query"); return -1 }
	table.multiple = func(uintptr, uintptr, uint32, *uintptr) int32 { t.Fatal("unexpected multiple query"); return -1 }
	ref := leaseString(t, lib, "receiver")
	return ctx, a, leaseOrigin(t, l, ref)
}

func batchAcquireSupported(t *testing.T, a *nativeBatchAcquire, keys []string) {
	t.Helper()
	refs := make([]uintptr, len(keys))
	for i, k := range keys {
		r, e := a.key(a.lease.ctx, k)
		if e != nil {
			t.Fatal(e)
		}
		refs[i] = r
		t.Cleanup(func() { a.cf.release(r) })
	}
	array := childTestArray(t, a.cf, refs)
	a.ax.names = func(_ uintptr, out *uintptr) int32 { a.lease.f.retain(array); *out = array; return 0 }
}
func batchAcquireError(t *testing.T, code int32) uintptr {
	t.Helper()
	loader := contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}
	h, e := loader.open("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { loader.close(h) })
	var create func(uint32, *int32) uintptr
	if e = bindContextTitleFunction(loader, h, "AXValueCreate", &create); e != nil {
		t.Fatal(e)
	}
	raw := create(5, &code)
	if raw == 0 {
		t.Fatal("create error wrapper")
	}
	cf, e := loadContextTitleFunctions()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { cf.release(raw) })
	return raw
}

func TestNativeBatchAcquireOutcomes(t *testing.T) {
	for _, name := range []string{"empty request", "failed status", "nil output", "executed", "filtered", "short"} {
		t.Run(name, func(t *testing.T) {
			ctx, a, origin := batchAcquireFixture(t)
			keys := []string{"AXTitle"}
			if name == "empty request" {
				keys = []string{"AXChildren"}
			}
			batchAcquireSupported(t, a, keys)
			title, e := a.key(ctx, "distinctive title")
			if e != nil {
				t.Fatal(e)
			}
			defer a.cf.release(title)
			values := []uintptr{title}
			if name == "filtered" {
				values = []uintptr{batchAcquireError(t, -25204)}
			}
			if name == "short" {
				values = nil
			}
			array := childTestArray(t, a.cf, values)
			copies := 0
			a.ax.multiple = func(_ uintptr, _ uintptr, options uint32, out *uintptr) int32 {
				copies++
				if options != 0 {
					t.Fatal("options")
				}
				if name == "nil output" {
					return 0
				}
				a.lease.f.retain(array)
				*out = array
				if name == "failed status" {
					return -25204
				}
				return 0
			}
			before := leaseRetains(array)
			p, facts, err := a.producer(ctx, origin)
			if name == "short" {
				if !errors.Is(err, ErrContextTreeUnavailable) || len(a.records) != 0 || len(a.tx.memo) != 0 {
					t.Fatalf("malformed publication: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			r := a.records[origin]
			if r == nil {
				t.Fatal("no canonical record")
			}
			expected := nativeBatchExecuted
			if name == "empty request" {
				expected = nativeBatchEmptyRequest
			}
			if name == "failed status" || name == "nil output" {
				expected = nativeBatchPublicFailedEmpty
			}
			if r.call.source != expected || r.call.performed != (name != "empty request") || copies != map[bool]int{true: 0, false: 1}[name == "empty request"] {
				t.Fatalf("call: %+v copies=%d", r.call, copies)
			}
			if leaseRetains(array) != before {
				t.Fatal("copied output leaked")
			}
			if name == "filtered" {
				if len(p.d) != 0 || facts["AXTitle"].text.present || r.call.source != nativeBatchExecuted || len(r.entries) != 1 || r.entries[0].admitted || r.entries[0].embeddedError != -25204 || len(r.request) != 1 {
					t.Fatalf("filtered executed provenance: %+v", r)
				}
			} else if expected == nativeBatchExecuted {
				if len(p.d) != 1 || facts["AXTitle"].text.text != "distinctive title" {
					t.Fatalf("projection: %+v", facts)
				}
			} else if len(p.d) != 0 {
				t.Fatal("nonempty empty-source D")
			}
			facts["AXTitle"] = nativeAcquireAbsent()
			again, e := a.originalFacts(ctx, origin)
			if e != nil {
				t.Fatal(e)
			}
			if expected == nativeBatchExecuted && name != "filtered" && !again["AXTitle"].text.present {
				t.Fatal("caller mutated canonical facts")
			}
			evidence, e := a.evidence(ctx, origin)
			if e != nil {
				t.Fatal(e)
			}
			if evidence.profile != nativeFlagsBatch || evidence.transaction != a.tx || !reflect.DeepEqual(evidence.producer, p) {
				t.Fatal("evidence lineage")
			}
		})
	}
}
func TestNativeBatchAcquireMemoFailurePreservesRecord(t *testing.T) {
	ctx, a, origin := batchAcquireFixture(t)
	batchAcquireSupported(t, a, []string{"AXChildren"})
	if _, _, err := a.producer(ctx, origin); err != nil {
		t.Fatal(err)
	}
	original := a.records[origin]
	memo := a.tx.memo[origin]
	a.lease.limits.maxTextBytes = a.lease.text
	if _, _, err := a.producer(ctx, origin); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatal(err)
	}
	if a.records[origin] != original || !reflect.DeepEqual(a.tx.memo[origin], memo) {
		t.Fatal("failed memo view deleted canonical state")
	}
}
func TestNativeBatchAcquireCancelledPublication(t *testing.T) {
	ctx, a, origin := batchAcquireFixture(t)
	batchAcquireSupported(t, a, []string{"AXChildren"})
	local, cancel := context.WithCancel(ctx)
	a.ax.names = func(_ uintptr, out *uintptr) int32 { cancel(); return 0 }
	if _, _, err := a.producer(local, origin); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(a.records) != 0 || len(a.tx.memo) != 0 || len(a.issued) != 0 {
		t.Fatal("cancelled acquisition published")
	}
}

func TestNativeBatchAcquireFirstViewFailureIsAtomic(t *testing.T) {
	ctx, a, origin := batchAcquireFixture(t)
	batchAcquireSupported(t, a, []string{"AXChildren"})
	var view map[string]nativeAcquireFact
	reached := false
	_, err := a.tx.producer(ctx, origin, func(ctx context.Context, ref uintptr) (nativeLeaseFreshResult, error) {
		result, e := a.freshView(ctx, ref, &view)
		if e != nil {
			return result, e
		}
		publish := result.publish
		result.publish = func(ctx context.Context, p nativeLeaseProducer) (func(), error) {
			reached = true
			// Allow the canonical facts copy, but fail the second, first-return copy.
			bytes := 0
			for _, key := range nativeBatchOrdinaryKeys {
				bytes += len(key)
			}
			for _, key := range nativeBatchExtraKeys {
				bytes += len(key)
			}
			originalBytes := 0
			for _, key := range p.p {
				originalBytes += len(key)
			}
			a.lease.limits.maxTextBytes = a.lease.text + originalBytes + bytes*2 - 1
			return publish(ctx, p)
		}
		return result, nil
	})
	if !reached || !errors.Is(err, ErrCaptureResourceLimit) || view != nil || len(a.records) != 0 || len(a.tx.memo) != 0 || len(a.lease.batchOwners) != 0 {
		t.Fatalf("atomic first view err=%v reached=%v view=%v", err, reached, view)
	}
}

func TestNativeBatchAcquireCopiedOutputCancellation(t *testing.T) {
	ctx, a, origin := batchAcquireFixture(t)
	batchAcquireSupported(t, a, []string{"AXTitle"})
	title, e := a.key(ctx, "title")
	if e != nil {
		t.Fatal(e)
	}
	defer a.cf.release(title)
	array := childTestArray(t, a.cf, []uintptr{title})
	before := leaseRetains(array)
	local, cancel := context.WithCancel(ctx)
	defer cancel()
	a.ax.multiple = func(_ uintptr, _ uintptr, _ uint32, out *uintptr) int32 {
		a.lease.f.retain(array)
		*out = array
		cancel()
		return 0
	}
	if _, _, err := a.producer(local, origin); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if leaseRetains(array) != before || len(a.records) != 0 || len(a.tx.memo) != 0 || len(a.lease.batchOwners) != 0 {
		t.Fatal("cancelled copied output leaked or published")
	}
}
func TestNativeBatchAcquireLateCancellationUndo(t *testing.T) {
	ctx, a, origin := batchAcquireFixture(t)
	batchAcquireSupported(t, a, []string{"AXChildren"})
	local, cancel := context.WithCancel(ctx)
	defer cancel()
	var view map[string]nativeAcquireFact
	_, err := a.tx.producer(local, origin, func(ctx context.Context, ref uintptr) (nativeLeaseFreshResult, error) {
		result, e := a.freshView(ctx, ref, &view)
		if e != nil {
			return result, e
		}
		publish := result.publish
		result.publish = func(ctx context.Context, p nativeLeaseProducer) (func(), error) {
			undo, e := publish(ctx, p)
			if e == nil {
				cancel()
			}
			return undo, e
		}
		return result, nil
	})
	if !errors.Is(err, context.Canceled) || view != nil || len(a.records) != 0 || len(a.tx.memo) != 0 || len(a.lease.batchOwners) != 0 {
		t.Fatalf("late undo err=%v view=%v", err, view)
	}
}
