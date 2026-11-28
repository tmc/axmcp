package appstate

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	cf "github.com/tmc/apple/corefoundation"
)

func batchEntries(r nativeAXBatchResult) []nativeAXBatchEntry {
	if r.owner == nil {
		return nil
	}
	return r.owner.entries
}

func TestNativeBatchObjects(t *testing.T) {
	ctx := context.Background()
	l, lib := leaseTest(t, ctx)
	f, err := loadContextTitleFunctions()
	if err != nil {
		t.Fatal(err)
	}
	ax, err := loadNativeAXFunctions()
	if err != nil {
		t.Fatal(err)
	}
	loader := contextTitleLoader{purego.Dlopen, purego.Dlsym, purego.RegisterFunc, purego.Dlclose}
	h, err := loader.open("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	defer loader.close(h)
	var create func(uint32, *int32) uintptr
	if err := bindContextTitleFunction(loader, h, "AXValueCreate", &create); err != nil {
		t.Fatal(err)
	}
	refs := []uintptr{leaseString(t, lib, ""), uintptr(cf.KCFNull)}
	for _, code := range []int32{0, -25212, -25205, -25204} {
		raw := create(5, &code)
		runtime.KeepAlive(&code)
		if raw == 0 {
			t.Fatal("create AX error")
		}
		t.Cleanup(func() { lib.Release(raw) })
		refs = append(refs, raw)
	}
	number := int32(-25212)
	rawNumber := uintptr(cf.CFNumberCreate(0, cf.KCFNumberSInt32Type, unsafe.Pointer(&number)))
	if rawNumber == 0 {
		t.Fatal("create number")
	}
	t.Cleanup(func() { lib.Release(rawNumber) })
	refs = append(refs, rawNumber)
	array := childTestArray(t, f, refs)
	requested := []string{"AXDescription", "AXValue", "AXTitle", "AXHelp", "AXIdentifier", "AXSelected", "AXEnabled"}
	before := make([]int, len(refs))
	for i, r := range refs {
		before[i] = leaseRetains(r)
	}
	out, err := nativeNormalizeBatch(ctx, l, requested, array, f, ax)
	if err != nil {
		t.Fatal(err)
	}
	defer out.close()
	if len(batchEntries(out)) != len(requested) {
		t.Fatal("positional length")
	}
	for i, e := range batchEntries(out) {
		admitted := i != 5
		if e.key != requested[i] || e.index != i || e.admitted != admitted || admitted && e.raw != refs[i] || !admitted && e.raw != 0 {
			t.Fatalf("entry%d=%+v", i, e)
		}
		if i >= 2 && i <= 5 {
			if !e.errorPresent || e.valueKind != 5 || e.embeddedError != []int32{0, -25212, -25205, -25204}[i-2] {
				t.Fatalf("wrapper%d=%+v", i, e)
			}
		} else if e.errorPresent {
			t.Fatalf("ordinary object interpreted as AX error: %+v", e)
		}
		// CFNull/tagged objects may have sentinel retain counts. Mutable strings,
		// AXValue wrappers must balance exactly.
		if i != 1 && i != 6 && admitted && leaseRetains(refs[i]) != before[i]+1 {
			t.Fatalf("retain%d", i)
		}
	}
	if l.calls != 0 {
		t.Fatal("normalization queried provider")
	}
	out.close()
	out.close()
	for i, r := range refs {
		if leaseRetains(r) != before[i] {
			t.Fatalf("release%d", i)
		}
	}
}

func batchFake(t *testing.T, ctx context.Context) (*nativeLease, *contextTitleFunctions, *nativeAXFunctions, *[]uintptr, *[]uintptr) {
	t.Helper()
	var retained, released []uintptr
	l, err := newNativeLease(ctx, stage0Budget(), nativeLeaseLimits{100, 100, 20, 1000, 1000, 100000, 100, 1000}, nativeLeaseFunctions{
		hash: func(r uintptr) uintptr { return r }, equal: func(a, b uintptr) bool { return a == b }, retain: func(r uintptr) { retained = append(retained, r) }, release: func(r uintptr) { released = append(released, r) },
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &contextTitleFunctions{arrayType: func() uintptr { return 1 }, typeID: func(r uintptr) uintptr {
		if r == 50 {
			return 1
		}
		return 3
	}, arrayCount: func(uintptr) int { return 2 }, arrayValue: func(_ uintptr, i int) uintptr { return uintptr(10 + i) }}
	ax := &nativeAXFunctions{valueType: func() uintptr { return 2 }, valueKind: func(uintptr) uint32 { return 5 }, valueError: func(_ uintptr, _ uint32, p *int32) uint8 { *p = -25212; return 1 }}
	return l, f, ax, &retained, &released
}

func TestNativeBatchAdmission(t *testing.T) {
	for _, name := range []string{"short", "long", "negative", "nonarray", "zero array", "zero member", "duplicate", "empty key", "failed extraction", "zero value type", "zero object type", "nil function", "ref limit", "entry limit", "work limit", "closed lease"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			l, f, ax, retained, released := batchFake(t, ctx)
			request := []string{"AXTitle", "AXValue"}
			array := uintptr(50)
			switch name {
			case "short":
				f.arrayCount = func(uintptr) int { return 1 }
			case "long":
				f.arrayCount = func(uintptr) int { return 3 }
			case "negative":
				f.arrayCount = func(uintptr) int { return -1 }
			case "nonarray":
				f.typeID = func(uintptr) uintptr { return 3 }
			case "zero array":
				array = 0
			case "zero member":
				f.arrayValue = func(_ uintptr, i int) uintptr {
					if i == 1 {
						return 0
					}
					return 10
				}
			case "duplicate":
				request[1] = request[0]
			case "empty key":
				request[1] = ""
			case "failed extraction":
				f.typeID = func(r uintptr) uintptr {
					if r == 50 {
						return 1
					}
					return 2
				}
				ax.valueError = func(uintptr, uint32, *int32) uint8 { return 0 }
			case "zero value type":
				ax.valueType = func() uintptr { return 0 }
			case "zero object type":
				f.typeID = func(r uintptr) uintptr {
					if r == 50 {
						return 1
					}
					return 0
				}
			case "nil function":
				ax.valueError = nil
			case "ref limit":
				l.limits.maxOwnedRefs = 1
			case "entry limit":
				l.limits.maxProducerEntries = 1
			case "work limit":
				l.budget.work = l.budget.limits.maxWork
			case "closed lease":
				l.close()
			}
			out, err := nativeNormalizeBatch(ctx, l, request, array, f, ax)
			if err == nil || len(batchEntries(out)) != 0 || out.owner != nil {
				t.Fatalf("out=%+v err=%v", out, err)
			}
			if len(*retained) != len(*released) {
				t.Fatalf("retained=%v released=%v", *retained, *released)
			}
		})
	}
}

func TestNativeBatchCancellation(t *testing.T) {
	for _, phase := range []string{"array type", "array kind", "count", "value type", "member", "object kind", "value kind", "extract", "retain", "second retain"} {
		t.Run(phase, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			l, f, ax, retained, released := batchFake(t, ctx)
			f.typeID = func(r uintptr) uintptr {
				if r == 50 {
					if phase == "array kind" {
						cancel()
					}
					return 1
				}
				if phase == "object kind" {
					cancel()
				}
				return 2
			}
			f.arrayType = func() uintptr {
				if phase == "array type" {
					cancel()
				}
				return 1
			}
			f.arrayCount = func(uintptr) int {
				if phase == "count" {
					cancel()
				}
				return 2
			}
			f.arrayValue = func(_ uintptr, i int) uintptr {
				if phase == "member" {
					cancel()
				}
				return uintptr(10 + i)
			}
			ax.valueType = func() uintptr {
				if phase == "value type" {
					cancel()
				}
				return 2
			}
			ax.valueKind = func(uintptr) uint32 {
				if phase == "value kind" {
					cancel()
				}
				return 5
			}
			ax.valueError = func(_ uintptr, _ uint32, p *int32) uint8 {
				if phase == "extract" {
					cancel()
					return 0
				}
				*p = 0
				return 1
			}
			old := l.f.retain
			l.f.retain = func(r uintptr) {
				old(r)
				if phase == "retain" || phase == "second retain" && r == 11 {
					cancel()
				}
			}
			out, err := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, f, ax)
			if !errors.Is(err, context.Canceled) || len(batchEntries(out)) != 0 {
				t.Fatalf("out=%+v err=%v", out, err)
			}
			want := append([]uintptr(nil), (*retained)...)
			for i, j := 0, len(want)-1; i < j; i, j = i+1, j-1 {
				want[i], want[j] = want[j], want[i]
			}
			if !reflect.DeepEqual(*released, want) {
				t.Fatalf("retained=%v released=%v", *retained, *released)
			}
		})
	}
}

func TestNativeBatchEmptyAndLeaseDeadline(t *testing.T) {
	ctx := context.Background()
	l, f, ax, retained, released := batchFake(t, ctx)
	f.arrayCount = func(uintptr) int { return 0 }
	out, err := nativeNormalizeBatch(ctx, l, nil, 50, f, ax)
	if err != nil || len(batchEntries(out)) != 0 || len(*retained) != 0 || len(*released) != 0 {
		t.Fatalf("empty out=%+v err=%v", out, err)
	}
	out.close()
	leaseCtx, cancel := context.WithCancel(ctx)
	l, f, ax, _, _ = batchFake(t, leaseCtx)
	cancel()
	out, err = nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, f, ax)
	if !errors.Is(err, context.Canceled) || len(batchEntries(out)) != 0 {
		t.Fatalf("lease cancellation out=%+v err=%v", out, err)
	}
}

func TestNativeBatchOtherAXValue(t *testing.T) {
	ctx := context.Background()
	l, f, ax, retained, released := batchFake(t, ctx)
	f.typeID = func(r uintptr) uintptr {
		if r == 50 {
			return 1
		}
		return 2
	}
	ax.valueKind = func(uintptr) uint32 { return 3 }
	ax.valueError = func(uintptr, uint32, *int32) uint8 { t.Fatal("nonerror AXValue extracted as error"); return 0 }
	out, err := nativeNormalizeBatch(ctx, l, []string{"AXPosition", "AXSize"}, 50, f, ax)
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range batchEntries(out) {
		if !e.admitted || e.raw != uintptr(10+i) || e.valueKind != 3 || e.errorPresent {
			t.Fatalf("entry=%+v", e)
		}
	}
	out.close()
	if len(*retained) != 2 || len(*released) != 2 {
		t.Fatalf("retained=%v released=%v", *retained, *released)
	}
}

func TestNativeBatchInvalidLease(t *testing.T) {
	out, err := nativeNormalizeBatch(context.Background(), nil, nil, 0, nil, nil)
	if !errors.Is(err, ErrContextTreeUnavailable) || batchEntries(out) != nil {
		t.Fatalf("nil lease out=%+v err=%v", out, err)
	}
	l, f, ax, _, _ := batchFake(t, context.Background())
	out, err = nativeNormalizeBatch(nil, l, nil, 50, f, ax)
	if !errors.Is(err, ErrContextTreeUnavailable) || batchEntries(out) != nil {
		t.Fatalf("nil context out=%+v err=%v", out, err)
	}
}

func TestNativeBatchSharedReadyOwner(t *testing.T) {
	for _, first := range []string{"original", "alias", "lease"} {
		t.Run(first, func(t *testing.T) {
			ctx := context.Background()
			l, f, ax, retained, released := batchFake(t, ctx)
			out, err := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, f, ax)
			if err != nil {
				t.Fatal(err)
			}
			alias := out
			owner := out.owner
			if owner == nil || len(l.batchOwners) != 1 || owner.receipt.lease != l || owner.receipt.transaction != nil || owner.receipt.origin != 0 || owner.receipt.nonce != 0 {
				t.Fatalf("receipt=%+v", owner)
			}
			switch first {
			case "original":
				out.close()
			case "alias":
				alias.close()
			case "lease":
				l.close()
			}
			out.close()
			alias.close()
			l.close()
			if owner.state != nativeBatchClosed || len(l.batchOwners) != 0 || len(*retained) != 2 || len(*released) != 2 {
				t.Fatalf("state=%v retained=%v released=%v", owner.state, *retained, *released)
			}
		})
	}
}

func TestNativeBatchCanonicalRequestAndViews(t *testing.T) {
	ctx := context.Background()
	l, f, ax, _, released := batchFake(t, ctx)
	requested := []string{"AXTitle", "AXValue"}
	f.arrayType = func() uintptr { requested[0] = "mutated"; requested[1] = "also-mutated"; return 1 }
	out, err := nativeNormalizeBatch(ctx, l, requested, 50, f, ax)
	if err != nil {
		t.Fatal(err)
	}
	defer out.close()
	owner := out.owner
	if owner.receipt.keys != 2 || owner.receipt.positions != 2 || owner.receipt.refs != 2 || owner.receipt.bytes != len("AXTitleAXValue") {
		t.Fatalf("receipt=%+v", owner.receipt)
	}
	beforeKeys, beforeEntries, beforeRefs, beforeText, beforeWork := l.keys, l.entries, l.refs, l.text, l.budget.work
	view, err := out.copyEntries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if view[0].key != "AXTitle" || view[1].key != "AXValue" {
		t.Fatalf("canonical=%v", view)
	}
	view[0].key = "forged"
	view[0].raw = 99
	view[1].admitted = false
	if owner.entries[0].key != "AXTitle" || owner.entries[0].raw != 10 || !owner.entries[1].admitted {
		t.Fatalf("canonical mutated=%v", owner.entries)
	}
	if l.keys != beforeKeys || l.entries != beforeEntries || l.refs != beforeRefs || l.text-beforeText != owner.receipt.bytes || l.budget.work-beforeWork != 3 {
		t.Fatalf("view funding keys=%d entries=%d refs=%d text=%d work=%d", l.keys, l.entries, l.refs, l.text, l.budget.work)
	}
	l.limits.maxTextBytes = l.text
	if bad, err := out.copyEntries(ctx); !errors.Is(err, ErrCaptureResourceLimit) || bad != nil {
		t.Fatalf("view limit=%v,%v", bad, err)
	}
	if len(*released) != 0 {
		t.Fatal("borrowed view released owner")
	}
}

func TestNativeBatchPendingAliases(t *testing.T) {
	ctx := context.Background()
	l, f, ax, _, released := batchFake(t, ctx)
	out, err := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, f, ax)
	if err != nil {
		t.Fatal(err)
	}
	alias := out
	spare := out
	owner := out.owner
	// This test isolates shared close state. FundBatch tests qualify the actual
	// operation-authenticated ticket creation and transfer.
	owner.state = nativeBatchPending
	l.batchOwners[owner] = new(nativeBatchFunding)
	out.close()
	alias.close()
	if len(*released) != 0 || owner.state != nativeBatchPending {
		t.Fatal("result alias stole pending owner")
	}
	if view, err := spare.copyEntries(ctx); err == nil || view != nil {
		t.Fatal("moved result exposed a view")
	}
	owner.releaseOwned()
	owner.releaseOwned()
	if len(*released) != 2 || owner.state != nativeBatchClosed || len(l.batchOwners) != 0 {
		t.Fatalf("pending cleanup=%v", *released)
	}
}

func TestNativeBatchForgedOwner(t *testing.T) {
	l, _, _, _, released := batchFake(t, context.Background())
	forged := nativeAXBatchResult{owner: &nativeBatchOwner{receipt: nativeBatchReceipt{lease: l}, state: nativeBatchReady, entries: []nativeAXBatchEntry{{raw: 77, admitted: true}}, release: l.f.release}}
	if view, err := forged.copyEntries(context.Background()); err == nil || view != nil {
		t.Fatal("unissued owner accepted")
	}
	forged.close()
	if len(*released) != 0 {
		t.Fatal("unissued owner stole reference")
	}
}

func TestNativeBatchPublicationGuard(t *testing.T) {
	ctx := context.Background()
	l, f, ax, retained, released := batchFake(t, ctx)
	l.publicationBusy = true
	f.arrayType = func() uintptr { t.Fatal("publication invoked native callback"); return 1 }
	out, err := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, f, ax)
	if !errors.Is(err, ErrContextTreeUnavailable) || out.owner != nil || l.keys != 0 || l.text != 0 || l.entries != 0 || l.refs != 0 || l.budget.work != 0 || len(*retained) != 0 || len(*released) != 0 || len(l.batchOwners) != 0 {
		t.Fatalf("publication mutation out=%+v err=%v lease=%+v", out, err, l)
	}
}

// A generic zero-request normalizer remains positional, not source-empty proof.
func TestNativeBatchPositionalKind(t *testing.T) {
	if nativeBatchPositional != 0 || nativeBatchSourceEmpty != 1 {
		t.Fatal("closed owner kinds changed zero-value meaning")
	}
	for _, empty := range []bool{false, true} {
		for _, first := range []string{"original", "alias", "lease"} {
			l, f, ax, retained, released := batchFake(t, t.Context())
			request := []string{"AXTitle", "AXValue"}
			calls := 0
			f.arrayType = func() uintptr { calls++; return 1 }
			if empty {
				request = nil
				f.arrayCount = func(uintptr) int { return 0 }
			}
			result, err := nativeNormalizeBatch(t.Context(), l, request, 50, f, ax)
			if err != nil {
				t.Fatal(err)
			}
			owner := result.owner
			if owner == nil || owner.kind != nativeBatchPositional || owner.emptyProof != nil || calls != 1 || owner.receipt.positions != len(request) || len(owner.entries) != len(request) {
				t.Fatalf("normalizer fabricated source outcome: owner=%+v arrayCalls=%d", owner, calls)
			}
			if ticket, issued := l.batchOwners[owner]; !issued || ticket != nil {
				t.Fatal("positional result not registered ready")
			}
			release := owner.release
			owner.release = func(raw uintptr) {
				if _, ok := l.batchOwners[owner]; ok {
					t.Error("release retained mutable registration")
				}
				if _, ok := l.batchIssues[owner]; ok {
					t.Error("release retained immutable issuance")
				}
				release(raw)
			}
			alias := result
			switch first {
			case "original":
				result.close()
			case "alias":
				alias.close()
			case "lease":
				l.close()
			}
			result.close()
			alias.close()
			l.close()
			if owner.state != nativeBatchClosed || len(l.batchOwners) != 0 || len(l.batchIssues) != 0 || len(*retained) != len(request) || len(*released) != len(request) {
				t.Fatal("kind amendment changed alias cleanup")
			}
		}
	}
}

func TestNativeBatchOrdinaryRegistrationKind(t *testing.T) {
	for _, tt := range []struct {
		name  string
		kind  nativeBatchOwnerKind
		proof bool
	}{
		{"source empty", nativeBatchSourceEmpty, false},
		{"unknown", nativeBatchOwnerKind(2), false},
		{"positional proof", nativeBatchPositional, true},
		{"source empty proof", nativeBatchSourceEmpty, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l, _, _, retained, released := batchFake(t, t.Context())
			o := &nativeBatchOwner{kind: tt.kind, state: nativeBatchReady, receipt: l.batchOperation()}
			if tt.proof {
				o.emptyProof = &nativeBatchEmptyProof{verify: func(context.Context, *nativeBatchEmptyProof, nativeBatchReceipt, []string) error {
					t.Fatal("ordinary registrar invoked forged proof")
					return nil
				}}
			}
			if err := l.registerBatch(t.Context(), o); !errors.Is(err, ErrContextTreeUnavailable) {
				t.Fatalf("ordinary registrar accepted kind/proof: %v", err)
			}
			if _, issued := l.batchOwners[o]; issued || len(*retained) != 0 || len(*released) != 0 {
				t.Fatal("forged source outcome acquired capability/ownership")
			}
			l.close()
		})
	}
}

func TestNativeBatchViewIssuedMetadata(t *testing.T) {
	for _, name := range []string{"kind", "proof", "receipt"} {
		t.Run(name, func(t *testing.T) {
			l, f, ax, _, _ := batchFake(t, t.Context())
			out, err := nativeNormalizeBatch(t.Context(), l, []string{"AXTitle", "AXValue"}, 50, f, ax)
			if err != nil {
				t.Fatal(err)
			}
			defer l.close()
			o := out.owner
			kind, proof, receipt := o.kind, o.emptyProof, o.receipt
			defer func() { o.kind, o.emptyProof, o.receipt = kind, proof, receipt }()
			switch name {
			case "kind":
				o.kind = nativeBatchSourceEmpty
			case "proof":
				o.emptyProof = &nativeBatchEmptyProof{}
			case "receipt":
				o.receipt.bytes++
			}
			work, text := l.budget.work, l.text
			if view, err := out.copyEntries(t.Context()); !errors.Is(err, ErrContextTreeUnavailable) || view != nil {
				t.Fatalf("mutated issuance view=%v error=%v", view, err)
			}
			if l.budget.work != work || l.text != text {
				t.Fatal("unauthenticated view consumed copy credits")
			}
		})
	}
}

func TestNativeBatchReceiptLeaseCleanup(t *testing.T) {
	for _, foreign := range []bool{false, true} {
		l, f, ax, _, released := batchFake(t, t.Context())
		out, err := nativeNormalizeBatch(t.Context(), l, []string{"AXTitle", "AXValue"}, 50, f, ax)
		if err != nil {
			t.Fatal(err)
		}
		owner := out.owner
		var other *nativeLease
		owner.receipt.lease = nil
		if foreign {
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			other = &nativeLease{ctx: ctx, batchOwners: map[*nativeBatchOwner]*nativeBatchFunding{owner: nil}, batchIssues: map[*nativeBatchOwner]nativeBatchIssue{owner: {}}}
			owner.receipt.lease = other
		}
		if view, err := out.copyEntries(t.Context()); !errors.Is(err, ErrContextTreeUnavailable) || view != nil {
			t.Fatalf("foreign=%v: corrupted receipt view=%v error=%v", foreign, view, err)
		}
		alias := out
		out.close()
		alias.close()
		l.close()
		if len(l.batchOwners) != 0 || len(l.batchIssues) != 0 || owner.state != nativeBatchClosed || len(*released) != 2 {
			t.Fatalf("foreign=%v: corrupted receipt leaked original owner", foreign)
		}
		if other != nil && (len(other.batchOwners) != 1 || len(other.batchIssues) != 1) {
			t.Fatal("cleanup touched foreign lease registries")
		}
	}
}
