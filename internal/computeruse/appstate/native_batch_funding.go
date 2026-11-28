package appstate

import "context"

// Publication runs after the defensive producer copy and before memo insertion.
// It may spend the shared budget, but must not query AX or reenter the lease.
// Its undo removes only the exact immutable record published by this operation.
type nativeLeasePublish func(context.Context, nativeLeaseProducer) (undo func(), err error)

type nativeBatchIssue struct {
	kind    nativeBatchOwnerKind
	proof   *nativeBatchEmptyProof
	receipt nativeBatchReceipt
}

func (l *nativeLease) batchIssued(owner *nativeBatchOwner) bool {
	issue, ok := l.batchIssues[owner]
	return ok && owner.lease == l && issue.kind == owner.kind && issue.proof == owner.emptyProof && issue.receipt == owner.receipt
}

type nativeBatchFunding struct {
	owner *nativeBatchOwner
}

func (l *nativeLease) batchOperation() nativeBatchReceipt {
	if l == nil {
		return nativeBatchReceipt{}
	}
	return nativeBatchReceipt{lease: l, transaction: l.activeTransaction, origin: l.activeOrigin, nonce: l.activeNonce}
}

func (l *nativeLease) registerBatch(ctx context.Context, owner *nativeBatchOwner) error {
	if err := l.spend(ctx, 1); err != nil {
		return err
	}
	if l.publicationBusy || owner == nil || owner.state != nativeBatchReady || owner.kind != nativeBatchPositional || owner.emptyProof != nil || owner.receipt.lease != l {
		return ErrContextTreeUnavailable
	}
	r := owner.receipt
	if r.transaction != l.activeTransaction || r.origin != l.activeOrigin || r.nonce != l.activeNonce {
		return ErrContextTreeUnavailable
	}
	if r.transaction != nil && (!l.producerBusy || !l.callbackBusy) {
		return ErrContextTreeUnavailable
	}
	if _, exists := l.batchOwners[owner]; exists {
		return ErrContextTreeUnavailable
	}
	storage := 2
	if l.batchOwners == nil {
		storage++
	}
	if l.batchIssues == nil {
		storage++
	}
	if err := l.budget.reserve(ctx, &l.budget.temporaryNodes, storage, l.budget.limits.maxTemporaryNodes); err != nil {
		return err
	}
	if l.batchOwners == nil {
		l.batchOwners = make(map[*nativeBatchOwner]*nativeBatchFunding)
	}
	if l.batchIssues == nil {
		l.batchIssues = make(map[*nativeBatchOwner]nativeBatchIssue)
	}
	owner.lease = l
	l.batchIssues[owner] = nativeBatchIssue{kind: owner.kind, proof: owner.emptyProof, receipt: r}
	l.batchOwners[owner] = nil
	return l.check(ctx)
}

func (l *nativeLease) closeBatchOwners() {
	for owner := range l.batchOwners {
		owner.releaseOwned()
	}
}

func (l *nativeLease) closeOperationBatches(tx *nativeLeaseTransaction, origin uintptr, nonce uint64) {
	for owner := range l.batchOwners {
		r := l.batchIssues[owner].receipt
		if r.transaction == tx && r.origin == origin && r.nonce == nonce {
			owner.releaseOwned()
		}
	}
}

func (tx *nativeLeaseTransaction) fundBatch(ctx context.Context, result *nativeAXBatchResult) (*nativeBatchFunding, error) {
	if tx == nil || tx.lease == nil {
		return nil, ErrContextTreeUnavailable
	}
	l := tx.lease
	if err := l.spend(ctx, 1); err != nil {
		return nil, err
	}
	if l.publicationBusy || !l.producerBusy || !l.callbackBusy || l.activeTransaction != tx || result == nil || result.owner == nil {
		return nil, ErrContextTreeUnavailable
	}
	owner := result.owner
	r := owner.receipt
	ticket, exists := l.batchOwners[owner]
	if !exists || !l.batchIssued(owner) || ticket != nil || owner.state != nativeBatchReady || r.lease != l || r.transaction != tx || r.origin != l.activeOrigin || r.nonce != l.activeNonce {
		return nil, ErrContextTreeUnavailable
	}
	funding := &nativeBatchFunding{owner: owner}
	owner.state = nativeBatchPending
	l.batchOwners[owner] = funding
	return funding, nil
}

func (f *nativeBatchFunding) copyEntries(ctx context.Context) ([]nativeAXBatchEntry, error) {
	if f == nil || f.owner == nil || f.owner.receipt.lease == nil {
		return nil, ErrContextTreeUnavailable
	}
	owner := f.owner
	l := owner.receipt.lease
	if err := l.check(ctx); err != nil {
		return nil, err
	}
	if owner.state != nativeBatchPending || l.batchOwners[owner] != f {
		return nil, ErrContextTreeUnavailable
	}
	return owner.copyEntries(ctx)
}

func (tx *nativeLeaseTransaction) adoptBatch(ctx context.Context, funding *nativeBatchFunding, p []string) (out nativeLeaseProducer, err error) {
	if tx == nil || tx.lease == nil {
		return out, ErrContextTreeUnavailable
	}
	l := tx.lease
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			out = nativeLeaseProducer{}
		}
	}()
	if err = l.check(ctx); err != nil {
		return
	}
	if !l.producerBusy || l.callbackBusy || l.activeTransaction != tx || funding == nil || funding.owner == nil {
		return out, ErrContextTreeUnavailable
	}
	owner := funding.owner
	r := owner.receipt
	if !l.batchIssued(owner) || owner.state != nativeBatchPending || l.batchOwners[owner] != funding || r.lease != l || r.transaction != tx || r.origin != l.activeOrigin || r.nonce != l.activeNonce {
		return out, ErrContextTreeUnavailable
	}
	switch owner.kind {
	case nativeBatchPositional:
		if owner.emptyProof != nil {
			return out, ErrContextTreeUnavailable
		}
	case nativeBatchSourceEmpty:
		if err = nativeBatchEmptyMatches(ctx, l, owner, p); err != nil {
			return
		}
	default:
		return out, ErrContextTreeUnavailable
	}
	// P is a separate actual supported inventory; normalization did not fund it.
	if err = l.names(ctx, p); err != nil {
		return
	}
	if err = l.spend(ctx, len(p)+len(owner.entries)+1); err != nil {
		return
	}
	supported := make(map[string]bool, len(p))
	for _, key := range p {
		supported[key] = true
	}
	seen := make(map[string]bool, len(owner.entries))
	refs, bytes := 0, 0
	for i, entry := range owner.entries {
		if entry.index != i || len(entry.key) == 0 || len(entry.key) > 1024 || seen[entry.key] || !supported[entry.key] {
			return out, ErrContextTreeUnavailable
		}
		seen[entry.key] = true
		if len(entry.key) > l.limits.maxTextBytes-bytes {
			return out, ErrCaptureResourceLimit
		}
		bytes += len(entry.key)
		if entry.admitted {
			if entry.raw == 0 {
				return out, ErrContextTreeUnavailable
			}
			refs++
		} else if entry.raw != 0 {
			return out, ErrContextTreeUnavailable
		}
		if entry.errorPresent {
			if entry.valueKind != 5 {
				return out, ErrContextTreeUnavailable
			}
			allowed := entry.embeddedError == 0 || entry.embeddedError == -25212 || entry.embeddedError == -25205
			if allowed != entry.admitted {
				return out, ErrContextTreeUnavailable
			}
		} else if !entry.admitted {
			return out, ErrContextTreeUnavailable
		}
	}
	if r.keys != len(owner.entries) || r.positions != len(owner.entries) || r.bytes != bytes || r.refs != refs {
		return out, ErrContextTreeUnavailable
	}
	// Canonical immutable names are shared. Only new records/work are funded here.
	if err = l.spend(ctx, refs+len(p)+1); err != nil {
		return
	}
	d := make([]nativeLeaseAttribute, 0, refs)
	for _, entry := range owner.entries {
		if entry.admitted {
			d = append(d, nativeLeaseAttribute{key: entry.key, raw: entry.raw})
		}
	}
	if err = l.check(ctx); err != nil {
		return
	}
	for _, entry := range d {
		l.owned = append(l.owned, entry.raw)
	}
	owner.state = nativeBatchAdopted
	delete(l.batchOwners, owner)
	delete(l.batchIssues, owner)
	out = nativeLeaseProducer{producer: contextPruneFresh, p: append([]string(nil), p...), d: d}
	return
}
