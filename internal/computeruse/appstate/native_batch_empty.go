package appstate

import "context"

// The factory owns p and the one-use verifier. Neither may alias caller data.
type nativeBatchEmptyProof struct {
	p      []string
	verify func(context.Context, *nativeBatchEmptyProof, nativeBatchReceipt, []string) error
}

func nativeSourceEmptyBatch(ctx context.Context, l *nativeLease, proof *nativeBatchEmptyProof) (out *nativeAXBatchResult, err error) {
	if l == nil {
		return nil, ErrContextTreeUnavailable
	}
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil && out != nil {
			out.close()
			out = nil
		}
	}()
	if err = l.spend(ctx, 1); err != nil {
		return
	}
	r := l.batchOperation()
	if l.publicationBusy || !l.producerBusy || !l.callbackBusy || r.transaction == nil || r.origin == 0 || r.nonce == 0 || proof == nil || proof.verify == nil {
		return nil, ErrContextTreeUnavailable
	}
	if err = proof.verify(ctx, proof, r, proof.p); err != nil {
		return
	}
	if err = l.check(ctx); err != nil {
		return
	}
	if l.publicationBusy || !l.producerBusy || !l.callbackBusy || l.batchOperation() != r {
		return nil, ErrContextTreeUnavailable
	}
	if err = l.spend(ctx, 1); err != nil {
		return
	}
	// Owner, both registry entries, and result are new physical storage, not D credits.
	storage := 4
	if l.batchOwners == nil {
		storage++
	}
	if l.batchIssues == nil {
		storage++
	}
	if err = l.budget.reserve(ctx, &l.budget.temporaryNodes, storage, l.budget.limits.maxTemporaryNodes); err != nil {
		return
	}
	owner := &nativeBatchOwner{kind: nativeBatchSourceEmpty, emptyProof: proof, state: nativeBatchReady, receipt: r}
	if l.batchOwners == nil {
		l.batchOwners = make(map[*nativeBatchOwner]*nativeBatchFunding)
	}
	if l.batchIssues == nil {
		l.batchIssues = make(map[*nativeBatchOwner]nativeBatchIssue)
	}
	owner.lease = l
	l.batchIssues[owner] = nativeBatchIssue{kind: owner.kind, proof: proof, receipt: r}
	l.batchOwners[owner] = nil
	return &nativeAXBatchResult{owner: owner}, nil
}

func nativeBatchEmptyMatches(ctx context.Context, l *nativeLease, owner *nativeBatchOwner, p []string) error {
	if owner.emptyProof == nil || owner.emptyProof.verify == nil || len(owner.entries) != 0 || owner.receipt.keys != 0 || owner.receipt.bytes != 0 || owner.receipt.positions != 0 || owner.receipt.refs != 0 {
		return ErrContextTreeUnavailable
	}
	want := owner.emptyProof.p
	if err := l.spend(ctx, len(p)); err != nil {
		return err
	}
	if err := l.spend(ctx, len(want)); err != nil {
		return err
	}
	if err := l.spend(ctx, 1); err != nil {
		return err
	}
	if len(p) != len(want) {
		return ErrContextTreeUnavailable
	}
	for i, key := range p {
		if len(key) == 0 || len(key) > 1024 || len(want[i]) == 0 || len(want[i]) > 1024 {
			return ErrContextTreeUnavailable
		}
		if err := l.spend(ctx, len(key)); err != nil {
			return err
		}
		if err := l.spend(ctx, len(want[i])); err != nil {
			return err
		}
		if err := l.spend(ctx, 1); err != nil {
			return err
		}
		if key != want[i] {
			return ErrContextTreeUnavailable
		}
	}
	return l.check(ctx)
}
