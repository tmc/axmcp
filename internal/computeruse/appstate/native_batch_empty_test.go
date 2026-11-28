package appstate

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestNativeBatchSourceEmpty(t *testing.T) {
	for _, name := range []string{"success", "empty P", "wrong P", "verify error", "cancel", "hook cancel", "credits"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			l, tx, origin, _, _, retained, released := fundingTest(t, ctx)
			p := []string{"AXRole", "AXTitle"}
			if name == "empty P" {
				p = nil
			}
			l.limits.maxKeyEntries = len(p)
			l.limits.maxProducerEntries = 0
			published, verified := false, 0
			var alias nativeAXBatchResult
			out, err := tx.producer(ctx, origin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
				r := l.batchOperation()
				proof := &nativeBatchEmptyProof{p: append([]string(nil), p...)}
				issued := map[*nativeBatchEmptyProof]bool{proof: true}
				proof.verify = func(ctx context.Context, self *nativeBatchEmptyProof, got nativeBatchReceipt, keys []string) error {
					verified++
					if self != proof || got.lease != l || got.transaction != tx || got.origin != origin || got.nonce != r.nonce || !issued[proof] || !reflect.DeepEqual(keys, p) {
						return ErrContextTreeUnavailable
					}
					delete(issued, proof)
					if name == "verify error" {
						return ErrContextTreeUnavailable
					}
					if name == "cancel" {
						cancel()
					}
					return ctx.Err()
				}
				forged := *proof
				if _, e := nativeSourceEmptyBatch(ctx, l, &forged); !errors.Is(e, ErrContextTreeUnavailable) {
					t.Fatalf("copied proof: %v", e)
				}
				result, e := nativeSourceEmptyBatch(ctx, l, proof)
				if e != nil {
					return nativeLeaseFreshResult{}, e
				}
				alias = *result
				if _, e := nativeSourceEmptyBatch(ctx, l, proof); !errors.Is(e, ErrContextTreeUnavailable) {
					t.Fatalf("reused proof: %v", e)
				}
				if name == "credits" {
					result.owner.receipt.positions = 1
				}
				ticket, e := tx.fundBatch(ctx, result)
				alias.close()
				actual := p
				if name == "wrong P" {
					actual = []string{"AXTitle", "AXRole"}
				}
				return nativeLeaseFreshResult{p: actual, funding: ticket, publish: func(context.Context, nativeLeaseProducer) (func(), error) {
					published = true
					if name == "hook cancel" {
						cancel()
					}
					return func() { published = false }, nil
				}}, e
			})
			if name == "success" || name == "empty P" {
				if err != nil || !published || !reflect.DeepEqual(out.p, p) || len(out.d) != 0 || out.qPresent || l.keys != len(p) || l.entries != 0 || l.refs != 1 || l.calls != 0 || len(l.batchOwners) != 0 {
					t.Fatalf("empty outcome %+v err=%v keys=%d entries=%d refs=%d calls=%d", out, err, l.keys, l.entries, l.refs, l.calls)
				}
			} else if err == nil || published || len(tx.memo) != 0 || len(l.batchOwners) != 0 {
				t.Fatalf("failure published state: err=%v published=%v memo=%v owners=%v", err, published, tx.memo, l.batchOwners)
			}
			if verified == 0 || !reflect.DeepEqual(*retained, []uintptr{99}) || len(*released) != 0 {
				t.Fatalf("unexpected native work verified=%d retains=%v releases=%v", verified, *retained, *released)
			}
		})
	}
}

func TestNativeBatchSourceEmptyEntryGuards(t *testing.T) {
	ctx := context.Background()
	if _, err := nativeSourceEmptyBatch(ctx, nil, nil); !errors.Is(err, ErrContextTreeUnavailable) {
		t.Fatal(err)
	}
	l, _, _, _, _, _, _ := fundingTest(t, ctx)
	called := false
	proof := &nativeBatchEmptyProof{verify: func(context.Context, *nativeBatchEmptyProof, nativeBatchReceipt, []string) error {
		called = true
		return nil
	}}
	if _, err := nativeSourceEmptyBatch(ctx, l, proof); !errors.Is(err, ErrContextTreeUnavailable) || called {
		t.Fatalf("outside operation: %v called=%v", err, called)
	}
}

func TestNativeBatchSourceEmptyStorageLimit(t *testing.T) {
	ctx := context.Background()
	l, tx, origin, _, _, _, _ := fundingTest(t, ctx)
	_, err := tx.producer(ctx, origin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
		l.budget.limits.maxTemporaryNodes = l.budget.temporaryNodes
		proof := &nativeBatchEmptyProof{verify: func(context.Context, *nativeBatchEmptyProof, nativeBatchReceipt, []string) error { return nil }}
		result, e := nativeSourceEmptyBatch(ctx, l, proof)
		if result != nil || len(l.batchOwners) != 0 {
			t.Fatal("allocated empty owner before storage admission")
		}
		return nativeLeaseFreshResult{}, e
	})
	if !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatal(err)
	}
}

func TestNativeBatchIssuanceMutation(t *testing.T) {
	for _, name := range []string{"before fund kind", "after fund kind", "proof", "receipt"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			l, tx, origin, cf, ax, _, released := fundingTest(t, ctx)
			cf.arrayCount = func(uintptr) int { return 0 }
			_, err := tx.producer(ctx, origin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
				result, e := nativeNormalizeBatch(ctx, l, nil, 50, cf, ax)
				if e != nil {
					return nativeLeaseFreshResult{}, e
				}
				if name == "before fund kind" {
					result.owner.kind = nativeBatchSourceEmpty
					result.owner.emptyProof = &nativeBatchEmptyProof{p: []string{"AXTitle"}, verify: func(context.Context, *nativeBatchEmptyProof, nativeBatchReceipt, []string) error { return nil }}
				}
				ticket, e := tx.fundBatch(ctx, &result)
				if e != nil {
					return nativeLeaseFreshResult{}, e
				}
				switch name {
				case "after fund kind":
					result.owner.kind = nativeBatchSourceEmpty
					result.owner.emptyProof = &nativeBatchEmptyProof{p: []string{"AXTitle"}, verify: func(context.Context, *nativeBatchEmptyProof, nativeBatchReceipt, []string) error { return nil }}
				case "proof":
					result.owner.emptyProof = &nativeBatchEmptyProof{}
				case "receipt":
					result.owner.receipt.nonce++
				}
				return nativeLeaseFreshResult{p: []string{"AXTitle"}, funding: ticket, publish: func(context.Context, nativeLeaseProducer) (func(), error) {
					t.Fatal("mutated issue published")
					return func() {}, nil
				}}, nil
			})
			if !errors.Is(err, ErrContextTreeUnavailable) || len(tx.memo) != 0 || len(l.batchOwners) != 0 || len(l.batchIssues) != 0 || len(*released) != 0 {
				t.Fatalf("mutation outcome %v owners=%v issues=%v releases=%v", err, l.batchOwners, l.batchIssues, *released)
			}
		})
	}
}

func TestNativeBatchIssuanceStorageLimit(t *testing.T) {
	ctx := context.Background()
	l, cf, ax, _, _ := batchFake(t, ctx)
	defer l.close()
	cf.arrayCount = func(uintptr) int { return 0 }
	l.budget.limits.maxTemporaryNodes = l.budget.temporaryNodes + 3 // Two entries and two new maps require four.
	result, err := nativeNormalizeBatch(ctx, l, nil, 50, cf, ax)
	if !errors.Is(err, ErrCaptureResourceLimit) || result.owner != nil || l.batchOwners != nil || l.batchIssues != nil {
		t.Fatalf("registered before complete storage admission: %v owner=%v maps=%v/%v", err, result.owner, l.batchOwners, l.batchIssues)
	}
}
