package appstate

import "context"

// A batch entry describes one requested position. Filtered AX-error wrappers
// have admitted=false and raw=0; they are not present nil values in D.
type nativeAXBatchEntry struct {
	key           string
	index         int
	raw           uintptr
	admitted      bool
	valueKind     uint32
	errorPresent  bool
	embeddedError int32
}

// Positional owners attest normalization; source-empty owners require a distinct
// factory-issued proof of the original caller branch. Zero remains positional.
type nativeBatchOwnerKind uint8

const (
	nativeBatchPositional nativeBatchOwnerKind = iota
	nativeBatchSourceEmpty
)

type nativeBatchOwnerState uint8

const (
	nativeBatchReady nativeBatchOwnerState = iota
	nativeBatchPending
	nativeBatchAdopted
	nativeBatchClosed
)

// This receipt records successful logical funding, not AX top-level status or
// source provenance. Its operation identity is captured before native calls.
type nativeBatchReceipt struct {
	lease                        *nativeLease
	transaction                  *nativeLeaseTransaction
	origin                       uintptr
	nonce                        uint64
	keys, bytes, positions, refs int
}

type nativeBatchOwner struct {
	lease      *nativeLease
	kind       nativeBatchOwnerKind
	emptyProof *nativeBatchEmptyProof
	entries    []nativeAXBatchEntry
	release    func(uintptr)
	state      nativeBatchOwnerState
	receipt    nativeBatchReceipt
}

// Value copies share ownership. Only the issued ready result may close its
// references; after minting, the pending ticket owns them instead.
type nativeAXBatchResult struct{ owner *nativeBatchOwner }

func (r *nativeAXBatchResult) close() {
	if r == nil || r.owner == nil {
		return
	}
	o := r.owner
	r.owner = nil
	if o.state != nativeBatchReady || o.lease == nil {
		return
	}
	ticket, issued := o.lease.batchOwners[o]
	if issued && ticket == nil {
		o.releaseOwned()
	}
}

// releaseOwned is used for local normalization failure and authenticated lease
// cleanup. State changes precede releases so aliases cannot release twice.
func (o *nativeBatchOwner) releaseOwned() {
	if o == nil || o.state != nativeBatchReady && o.state != nativeBatchPending {
		return
	}
	o.state = nativeBatchClosed
	if o.lease != nil {
		delete(o.lease.batchOwners, o)
		delete(o.lease.batchIssues, o)
	}
	entries, release := o.entries, o.release
	o.entries, o.release = nil, nil
	for i := len(entries) - 1; i >= 0; i-- {
		raw := entries[i].raw
		entries[i].raw = 0
		if raw != 0 && release != nil {
			release(raw)
		}
	}
}

func (r nativeAXBatchResult) copyEntries(ctx context.Context) ([]nativeAXBatchEntry, error) {
	if r.owner == nil || r.owner.state != nativeBatchReady {
		return nil, ErrContextTreeUnavailable
	}
	return r.owner.copyEntries(ctx)
}

// Copies own storage but borrow raw references from their live owner. They do
// not grant funding or transfer rights and cannot mutate canonical positions.
func (o *nativeBatchOwner) copyEntries(ctx context.Context) (out []nativeAXBatchEntry, err error) {
	if o == nil || o.lease == nil {
		return nil, ErrContextTreeUnavailable
	}
	l := o.lease
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			out = nil
		}
	}()
	if err = l.check(ctx); err != nil {
		return
	}
	ticket, issued := l.batchOwners[o]
	if !issued || !l.batchIssued(o) || o.state != nativeBatchReady && o.state != nativeBatchPending || o.state == nativeBatchReady && ticket != nil || o.state == nativeBatchPending && ticket == nil {
		return nil, ErrContextTreeUnavailable
	}
	if err = l.spend(ctx, len(o.entries)+1); err != nil {
		return
	}
	if err = l.reserve(ctx, &l.text, o.receipt.bytes, l.limits.maxTextBytes); err != nil {
		return
	}
	out = append([]nativeAXBatchEntry(nil), o.entries...)
	return
}

// nativeNormalizeBatch borrows a successful CopyMultiple result. Its caller
// owns the copied array, including on AX errors, and supplies the same lease
// used to admit and fund the query. This function performs no AX queries and
// does not publish P, D, Q, facts, or transactions. Caller order is preserved.
// Transient references and request work consume cumulative lease limits;
// future ownership transfer must not reserve these resources a second time.
func nativeNormalizeBatch(ctx context.Context, l *nativeLease, requested []string, array uintptr, cf *contextTitleFunctions, ax *nativeAXFunctions) (out nativeAXBatchResult, err error) {
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			if out.owner != nil {
				out.owner.releaseOwned()
			}
			out.owner = nil
		}
	}()
	if err = l.check(ctx); err != nil {
		return
	}
	if l.publicationBusy {
		return out, ErrContextTreeUnavailable
	}
	if cf == nil || ax == nil || cf.typeID == nil || cf.arrayType == nil || cf.arrayCount == nil || cf.arrayValue == nil || ax.valueType == nil || ax.valueKind == nil || ax.valueError == nil || l.f.retain == nil || l.f.release == nil || array == 0 {
		return out, ErrContextTreeUnavailable
	}
	receipt := l.batchOperation()
	if err = l.names(ctx, requested); err != nil {
		return
	}
	seen := make(map[string]bool, len(requested))
	for _, key := range requested {
		if seen[key] {
			return out, ErrContextTreeUnavailable
		}
		seen[key] = true
	}
	if err = l.reserve(ctx, &l.entries, len(requested), l.limits.maxProducerEntries); err != nil {
		return
	}
	if err = l.spend(ctx, len(requested)+1); err != nil {
		return
	}
	o := &nativeBatchOwner{kind: nativeBatchPositional, entries: make([]nativeAXBatchEntry, len(requested)), release: l.f.release, state: nativeBatchReady, receipt: receipt}
	out.owner = o
	for i, key := range requested {
		o.entries[i] = nativeAXBatchEntry{key: key, index: i}
		o.receipt.bytes += len(key)
	}
	o.receipt.keys, o.receipt.positions = len(requested), len(requested)
	// The canonical request store is complete before any injected native call.
	arrayType := cf.arrayType()
	if err = l.check(ctx); err != nil {
		return
	}
	kind := cf.typeID(array)
	if err = l.check(ctx); err != nil {
		return
	}
	if arrayType == 0 || kind != arrayType {
		return out, ErrContextTreeUnavailable
	}
	count := cf.arrayCount(array)
	if err = l.check(ctx); err != nil {
		return
	}
	// Native traps on short results. Rejecting longer arrays is our bounded
	// input policy; it is not an assertion about the native long-array branch.
	if count < 0 || count != len(o.entries) {
		return out, ErrContextTreeUnavailable
	}
	valueType := ax.valueType()
	if err = l.check(ctx); err != nil {
		return
	}
	if valueType == 0 {
		return out, ErrContextTreeUnavailable
	}
	for i := range o.entries {
		if err = l.spend(ctx, 1); err != nil {
			return
		}
		raw := cf.arrayValue(array, i)
		if err = l.check(ctx); err != nil {
			return
		}
		if raw == 0 {
			return out, ErrContextTreeUnavailable
		}
		entry := o.entries[i]
		entry.admitted = true
		kind := cf.typeID(raw)
		if err = l.check(ctx); err != nil {
			return
		}
		if kind == 0 {
			return out, ErrContextTreeUnavailable
		}
		if kind == valueType {
			entry.valueKind = ax.valueKind(raw)
			if err = l.check(ctx); err != nil {
				return
			}
			if entry.valueKind == 5 {
				entry.errorPresent = true
				ok := ax.valueError(raw, 5, &entry.embeddedError)
				if err = l.check(ctx); err != nil {
					return
				}
				// Native ignores this Boolean after initializing error=0. We
				// reject failed extraction instead of inventing success.
				if ok == 0 {
					return out, ErrContextTreeUnavailable
				}
				switch entry.embeddedError {
				case 0, -25212, -25205:
				default:
					entry.admitted = false
				}
			}
		}
		if entry.admitted {
			if err = l.reserve(ctx, &l.refs, 1, l.limits.maxOwnedRefs); err != nil {
				return
			}
			l.f.retain(raw)
			entry.raw = raw
			o.receipt.refs++
		}
		// Install before cancellation guard so a late retain is released.
		o.entries[i] = entry
		if err = l.check(ctx); err != nil {
			return
		}
	}
	if err = l.registerBatch(ctx, o); err != nil {
		return
	}
	return
}
