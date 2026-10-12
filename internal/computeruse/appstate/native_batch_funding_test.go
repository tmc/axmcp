package appstate

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func fundingTest(t *testing.T, ctx context.Context) (*nativeLease, *nativeLeaseTransaction, uintptr, *contextTitleFunctions, *nativeAXFunctions, *[]uintptr, *[]uintptr) {
	t.Helper()
	l, cf, ax, retained, released := batchFake(t, ctx)
	t.Cleanup(l.close)
	origin, err := l.origin(ctx, 99)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := l.newTransaction(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	return l, tx, origin, cf, ax, retained, released
}

func TestNativeBatchFundingAccounting(t *testing.T) {
	ctx := context.Background()
	l, tx, origin, cf, ax, retained, released := fundingTest(t, ctx)
	// Exactly two requested positions and references, plus one owned origin.
	l.limits.maxProducerEntries = 2
	l.limits.maxOwnedRefs = 3
	l.limits.maxKeyEntries = 4 // D normalization and separate P; no repeated D.
	keys := []string{"AXTitle", "AXValue"}
	var alias nativeAXBatchResult
	published := false
	var ticket *nativeBatchFunding
	out, err := tx.producer(ctx, origin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
		result, e := nativeNormalizeBatch(ctx, l, keys, 50, cf, ax)
		if e != nil {
			return nativeLeaseFreshResult{}, e
		}
		alias = result
		ticket, e = tx.fundBatch(ctx, &result)
		result.close()
		alias.close() // pending ownership must survive aliases.
		return nativeLeaseFreshResult{p: keys, funding: ticket, publish: func(ctx context.Context, p nativeLeaseProducer) (func(), error) {
			if l.calls != 0 || len(p.d) != 2 || !l.publicationBusy {
				t.Fatal("publication phase")
			}
			if e := l.authorizeAX(ctx); !errors.Is(e, ErrContextTreeUnavailable) {
				t.Fatal("publication authorized AX", e)
			}
			if _, e := tx.producer(ctx, origin, nil); !errors.Is(e, ErrContextTreeUnavailable) {
				t.Fatal("publication reentry", e)
			}
			if _, e := nativeNormalizeBatch(ctx, l, keys, 50, cf, ax); !errors.Is(e, ErrContextTreeUnavailable) {
				t.Fatal("publication normalization", e)
			}
			if _, e := tx.fundBatch(ctx, &alias); !errors.Is(e, ErrContextTreeUnavailable) {
				t.Fatal("publication mint", e)
			}
			published = true
			return func() { published = false }, nil
		}}, e
	})
	if err != nil {
		t.Fatal(err)
	}
	if !published || len(out.d) != 2 || l.entries != 2 || l.keys != 4 || l.refs != 3 || l.text != 56 || l.calls != 0 {
		t.Fatalf("funding deltas: entries=%d keys=%d refs=%d text=%d calls=%d out=%+v", l.entries, l.keys, l.refs, l.text, l.calls, out)
	}
	if !reflect.DeepEqual(*retained, []uintptr{99, 10, 11}) || len(*released) != 0 {
		t.Fatalf("ownership %v/%v", *retained, *released)
	}
	if _, e := ticket.copyEntries(ctx); !errors.Is(e, ErrContextTreeUnavailable) {
		t.Fatal("adopted ticket view", e)
	}
	alias.close()
	l.close()
	if !reflect.DeepEqual(*released, []uintptr{11, 10, 99}) {
		t.Fatal("release", *released)
	}
}

func TestNativeBatchFundingFailures(t *testing.T) {
	for _, name := range []string{"callback", "missing hook", "copy resource", "hook error", "hook cancel", "nil undo", "invalid P", "extra pending", "extra ready"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			l, tx, origin, cf, ax, _, released := fundingTest(t, ctx)
			published := false
			sentinel := errors.New("publication failed")
			_, err := tx.producer(ctx, origin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
				result, e := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, cf, ax)
				if e != nil {
					return nativeLeaseFreshResult{}, e
				}
				ticket, e := tx.fundBatch(ctx, &result)
				if e != nil {
					return nativeLeaseFreshResult{}, e
				}
				p := []string{"AXTitle", "AXValue"}
				hook := nativeLeasePublish(func(context.Context, nativeLeaseProducer) (func(), error) {
					published = true
					undo := func() { published = false }
					switch name {
					case "hook error":
						return undo, sentinel
					case "hook cancel":
						cancel()
					case "nil undo":
						published = false
						return nil, nil
					}
					return undo, nil
				})
				switch name {
				case "callback":
					return nativeLeaseFreshResult{funding: ticket}, sentinel
				case "missing hook":
					hook = nil
				case "copy resource":
					l.limits.maxTextBytes = l.text + 14 // P fits, defensive copy doesn't.
				case "invalid P":
					p = []string{"AXTitle"}
				case "extra pending", "extra ready":
					extra, e := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, cf, ax)
					if e != nil {
						return nativeLeaseFreshResult{}, e
					}
					if name == "extra pending" {
						if _, e = tx.fundBatch(ctx, &extra); e != nil {
							return nativeLeaseFreshResult{}, e
						}
					}
				}
				return nativeLeaseFreshResult{p: p, funding: ticket, publish: hook}, nil
			})
			success := name == "extra pending" || name == "extra ready"
			if success {
				if err != nil || !published || len(tx.memo) != 1 {
					t.Fatal("success", err)
				}
			} else if err == nil || published || len(tx.memo) != 0 {
				t.Fatal("failure publication", err, published, len(tx.memo))
			}
			if len(l.batchOwners) != 0 {
				t.Fatal("pending owner leak")
			}
			want := 2
			if success {
				want = 2
			} // extras close now; adopted pair closes with lease.
			if len(*released) != want {
				t.Fatalf("immediate cleanup=%v", *released)
			}
			l.close()
			expected := 3
			if success {
				expected = 5
			}
			if len(*released) != expected {
				t.Fatalf("final cleanup=%v", *released)
			}
		})
	}
}

func TestNativeBatchFundingCapabilities(t *testing.T) {
	ctx := context.Background()
	l, tx, origin, cf, ax, _, _ := fundingTest(t, ctx)
	standalone, e := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, cf, ax)
	if e != nil {
		t.Fatal(e)
	}
	defer standalone.close()
	if _, e = tx.fundBatch(ctx, &standalone); !errors.Is(e, ErrContextTreeUnavailable) {
		t.Fatal("outside callback", e)
	}
	_, e = tx.producer(ctx, origin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
		if _, e := tx.fundBatch(ctx, &standalone); !errors.Is(e, ErrContextTreeUnavailable) {
			t.Fatal("standalone provenance", e)
		}
		result, e := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, cf, ax)
		if e != nil {
			return nativeLeaseFreshResult{}, e
		}
		ticket, e := tx.fundBatch(ctx, &result)
		if e != nil {
			return nativeLeaseFreshResult{}, e
		}
		if _, e = tx.fundBatch(ctx, &result); !errors.Is(e, ErrContextTreeUnavailable) {
			t.Fatal("double mint", e)
		}
		forged := &nativeBatchFunding{owner: ticket.owner}
		if _, e = forged.copyEntries(ctx); !errors.Is(e, ErrContextTreeUnavailable) {
			t.Fatal("forged ticket", e)
		}
		entries, e := ticket.copyEntries(ctx)
		if e != nil || len(entries) != 2 {
			t.Fatal("pending view", e)
		}
		entries[0].key = "mutated"
		return nativeLeaseFreshResult{p: []string{"AXTitle", "AXValue"}, funding: ticket, publish: func(context.Context, nativeLeaseProducer) (func(), error) { return func() {}, nil }}, nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if tx.memo[origin].d[0].key != "AXTitle" {
		t.Fatal("view alias mutated producer")
	}
}

func TestNativeBatchFundingOwnedMixedResults(t *testing.T) {
	for _, name := range []string{"mixed", "mixed error", "ordinary hook"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			l, lib := leaseTest(t, ctx)
			origin := leaseOrigin(t, l, leaseString(t, lib, "origin"))
			raw := leaseString(t, lib, "owned")
			tx, e := l.newTransaction(ctx, nil)
			if e != nil {
				t.Fatal(e)
			}
			cf, e := loadContextTitleFunctions()
			if e != nil {
				t.Fatal(e)
			}
			ax, e := loadNativeAXFunctions()
			if e != nil {
				t.Fatal(e)
			}
			array := childTestArray(t, cf, []uintptr{raw})
			before := leaseRetains(raw)
			invoked := false
			_, e = tx.producer(ctx, origin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
				var funding *nativeBatchFunding
				if name != "ordinary hook" {
					result, err := nativeNormalizeBatch(ctx, l, []string{"AXTitle"}, array, cf, ax)
					if err != nil {
						return nativeLeaseFreshResult{}, err
					}
					funding, err = tx.fundBatch(ctx, &result)
					if err != nil {
						return nativeLeaseFreshResult{}, err
					}
				}
				lib.Retain(raw) // Independent d ownership, even when pointer equals ticket ref.
				out := nativeLeaseFreshResult{p: []string{"AXTitle"}, d: []nativeLeaseAttribute{{key: "AXTitle", raw: raw}}, funding: funding, publish: func(context.Context, nativeLeaseProducer) (func(), error) { invoked = true; return func() {}, nil }}
				if name == "mixed error" {
					return out, ErrContextTreeUnavailable
				}
				return out, nil
			})
			if e == nil || invoked || len(tx.memo) != 0 || len(l.batchOwners) != 0 || leaseRetains(raw) != before {
				t.Fatalf("mixed result cleanup err=%v hook=%v retain=%d want=%d", e, invoked, leaseRetains(raw), before)
			}
		})
	}
}

func TestNativeBatchFundingForeignAndStale(t *testing.T) {
	ctx := context.Background()
	l, tx, origin, cf, ax, _, _ := fundingTest(t, ctx)
	other, otherTX, otherOrigin, otherCF, otherAX, _, released := fundingTest(t, ctx)
	var foreign *nativeBatchFunding
	// Keep a genuinely issued pending foreign owner in its owning operation.
	_, e := otherTX.producer(ctx, otherOrigin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
		result, err := nativeNormalizeBatch(ctx, other, []string{"AXTitle", "AXValue"}, 50, otherCF, otherAX)
		if err != nil {
			return nativeLeaseFreshResult{}, err
		}
		foreign, err = otherTX.fundBatch(ctx, &result)
		if err != nil {
			return nativeLeaseFreshResult{}, err
		}
		_, err = tx.producer(ctx, origin, func(context.Context, uintptr) (nativeLeaseFreshResult, error) {
			return nativeLeaseFreshResult{p: []string{"AXTitle", "AXValue"}, funding: foreign, publish: func(context.Context, nativeLeaseProducer) (func(), error) { return func() {}, nil }}, nil
		})
		if !errors.Is(err, ErrContextTreeUnavailable) || len(*released) != 0 || foreign.owner.state != nativeBatchPending {
			t.Fatal("foreign ownership stolen", err, *released)
		}
		return nativeLeaseFreshResult{p: []string{"AXTitle", "AXValue"}, funding: foreign, publish: func(context.Context, nativeLeaseProducer) (func(), error) { return func() {}, nil }}, nil
	})
	if e != nil {
		t.Fatal(e)
	}
	var stale *nativeBatchFunding
	_, e = tx.producer(ctx, origin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
		result, err := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, cf, ax)
		if err != nil {
			return nativeLeaseFreshResult{}, err
		}
		stale, err = tx.fundBatch(ctx, &result)
		return nativeLeaseFreshResult{funding: stale}, ErrContextTreeUnavailable
	})
	if e == nil {
		t.Fatal("failed operation succeeded")
	}
	_, e = tx.producer(ctx, origin, func(context.Context, uintptr) (nativeLeaseFreshResult, error) {
		return nativeLeaseFreshResult{p: []string{"AXTitle", "AXValue"}, funding: stale, publish: func(context.Context, nativeLeaseProducer) (func(), error) { return func() {}, nil }}, nil
	})
	if !errors.Is(e, ErrContextTreeUnavailable) || len(tx.memo) != 0 {
		t.Fatal("stale ticket", e)
	}
}

func TestNativeBatchFundingCancelMemoPublication(t *testing.T) {
	ctx := &leaseMemoCancelContext{Context: context.Background()}
	l, tx, origin, cf, ax, _, released := fundingTest(t, ctx)
	ctx.transaction = tx
	published := false
	out, e := tx.producer(ctx, origin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
		result, err := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, cf, ax)
		if err != nil {
			return nativeLeaseFreshResult{}, err
		}
		ticket, err := tx.fundBatch(ctx, &result)
		return nativeLeaseFreshResult{p: []string{"AXTitle", "AXValue"}, funding: ticket, publish: func(context.Context, nativeLeaseProducer) (func(), error) {
			published = true
			return func() { published = false }, nil
		}}, err
	})
	if !errors.Is(e, context.Canceled) || published || len(out.d) != 0 || len(tx.memo) != 0 || len(l.batchOwners) != 0 || !reflect.DeepEqual(*released, []uintptr{11, 10}) {
		t.Fatalf("late cancel: %v published=%v out=%+v releases=%v", e, published, out, *released)
	}
}

func TestNativeBatchFundingFilteredPositions(t *testing.T) {
	ctx := context.Background()
	l, tx, origin, cf, ax, retained, _ := fundingTest(t, ctx)
	cf.typeID = func(raw uintptr) uintptr {
		if raw == 50 {
			return 1
		}
		if raw == 11 {
			return 2
		}
		return 3
	}
	ax.valueError = func(_ uintptr, _ uint32, p *int32) uint8 { *p = -25204; return 1 }
	l.limits.maxProducerEntries = 2
	l.limits.maxOwnedRefs = 2
	l.limits.maxKeyEntries = 4
	out, e := tx.producer(ctx, origin, func(ctx context.Context, _ uintptr) (nativeLeaseFreshResult, error) {
		result, err := nativeNormalizeBatch(ctx, l, []string{"AXTitle", "AXValue"}, 50, cf, ax)
		if err != nil {
			return nativeLeaseFreshResult{}, err
		}
		ticket, err := tx.fundBatch(ctx, &result)
		return nativeLeaseFreshResult{p: []string{"AXTitle", "AXValue"}, funding: ticket, publish: func(context.Context, nativeLeaseProducer) (func(), error) { return func() {}, nil }}, err
	})
	if e != nil || len(out.d) != 1 || out.d[0].key != "AXTitle" || l.entries != 2 || l.keys != 4 || l.refs != 2 || l.text != 49 || !reflect.DeepEqual(*retained, []uintptr{99, 10}) {
		t.Fatalf("filtered funding out=%+v err=%v entries/keys/refs/text=%d/%d/%d/%d retained=%v", out, e, l.entries, l.keys, l.refs, l.text, *retained)
	}
}
