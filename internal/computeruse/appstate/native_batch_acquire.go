package appstate

import "context"

type nativeBatchRecord struct {
	operation nativeBatchReceipt
	producer  nativeLeaseProducer
	request   []string
	entries   []nativeAXBatchEntry
	call      nativeBatchCall
	facts     map[string]nativeAcquireFact
}
type nativeBatchIssuedEmpty struct {
	p         []string
	operation nativeBatchReceipt
	request   []string
	call      nativeBatchCall
}

type nativeBatchAcquire struct {
	lease                  *nativeLease
	tx                     *nativeLeaseTransaction
	adapter                *nativeContextAdapter
	cf                     *contextTitleFunctions
	ax                     *nativeAXFunctions
	unsigned               *contextUnsignedFunctions
	placeholder            *contextPlaceholderFunctions
	valueType              *contextValueTypeFunctions
	bundleID, numberString uintptr
	records                map[uintptr]*nativeBatchRecord
	issued                 map[*nativeBatchEmptyProof]nativeBatchIssuedEmpty
	pending                bool
}

func newNativeBatchAcquire(ctx context.Context, l *nativeLease, tx *nativeLeaseTransaction, adapter *nativeContextAdapter) (*nativeBatchAcquire, error) {
	if l == nil || tx == nil || tx.lease != l || adapter == nil || adapter.lease != l {
		return nil, ErrContextTreeUnavailable
	}
	if err := adapter.check(ctx); err != nil {
		return nil, err
	}
	ax, err := loadNativeAXFunctions()
	if err != nil {
		return nil, err
	}
	u, err := loadContextUnsignedFunctions()
	if err != nil {
		return nil, err
	}
	v, err := loadContextValueTypeFunctions()
	if err != nil {
		return nil, err
	}
	if err = l.spend(ctx, 8); err != nil {
		return nil, err
	}
	if err = l.reserve(ctx, &l.budget.temporaryNodes, 2, l.budget.limits.maxTemporaryNodes); err != nil {
		return nil, err
	}
	a := &nativeBatchAcquire{lease: l, tx: tx, adapter: adapter, cf: adapter.functions.title, ax: ax, unsigned: u, valueType: v, records: make(map[uintptr]*nativeBatchRecord), issued: make(map[*nativeBatchEmptyProof]nativeBatchIssuedEmpty)}
	a.placeholder, err = newContextPlaceholderFunctions(ctx, adapter.functions.scalar, ax, l.spend)
	if err != nil {
		return nil, err
	}
	f := adapter.functions
	a.bundleID = f.selector("bundleIdentifier")
	a.numberString = f.selector("stringValue")
	if a.bundleID == 0 || a.numberString == 0 || f.instanceMethod(f.applicationClass, a.bundleID) == 0 || f.instanceMethod(f.class("NSNumber"), a.numberString) == 0 {
		return nil, ErrContextTreeUnavailable
	}
	return a, l.check(ctx)
}

func (a *nativeBatchAcquire) copyFacts(ctx context.Context, in map[string]nativeAcquireFact) (map[string]nativeAcquireFact, error) {
	l := a.lease
	if err := l.reserve(ctx, &l.budget.temporaryNodes, len(in), l.budget.limits.maxTemporaryNodes); err != nil {
		return nil, err
	}
	if err := l.spend(ctx, len(in)+1); err != nil {
		return nil, err
	}
	for k, f := range in {
		for _, s := range []string{k, f.text.text, f.scalar.text, f.scalar.observation.payload.text, f.scalar.valueType.Name} {
			if err := l.spend(ctx, len(s)+1); err != nil {
				return nil, err
			}
			if err := l.reserve(ctx, &l.text, len(s), l.limits.maxTextBytes); err != nil {
				return nil, err
			}
		}
	}
	return nativeCopyAcquireFacts(in), l.check(ctx)
}
func (a *nativeBatchAcquire) originalFacts(ctx context.Context, origin uintptr) (map[string]nativeAcquireFact, error) {
	if a == nil || a.lease == nil {
		return nil, ErrContextTreeUnavailable
	}
	if err := a.lease.spend(ctx, 1); err != nil {
		return nil, err
	}
	r := a.records[origin]
	if r == nil || r.operation.lease != a.lease || r.operation.transaction != a.tx || r.operation.origin != origin {
		return nil, ErrContextTreeUnavailable
	}
	return a.copyFacts(ctx, r.facts)
}
func (a *nativeBatchAcquire) evidence(ctx context.Context, origin uintptr) (nativeFlagsEvidence, error) {
	facts, err := a.originalFacts(ctx, origin)
	if err != nil {
		return nativeFlagsEvidence{}, err
	}
	if err = a.lease.spend(ctx, 1); err != nil {
		return nativeFlagsEvidence{}, err
	}
	r := a.records[origin]
	p, err := a.lease.copyProducer(ctx, r.producer)
	if err != nil {
		return nativeFlagsEvidence{}, err
	}
	return nativeFlagsEvidence{profile: nativeFlagsBatch, origin: origin, transaction: a.tx, producer: p, facts: facts}, nil
}
func (a *nativeBatchAcquire) producer(ctx context.Context, origin uintptr) (p nativeLeaseProducer, facts map[string]nativeAcquireFact, err error) {
	if a == nil || a.pending || a.tx == nil || a.tx.lease != a.lease {
		return p, nil, ErrContextTreeUnavailable
	}
	a.pending = true
	defer func() {
		a.pending = false
		if e := a.lease.check(ctx); e != nil {
			p, facts, err = nativeLeaseProducer{}, nil, e
		}
	}()
	var first map[string]nativeAcquireFact
	p, err = a.tx.producer(ctx, origin, func(ctx context.Context, ref uintptr) (nativeLeaseFreshResult, error) {
		return a.freshView(ctx, ref, &first)
	})
	if err != nil {
		return nativeLeaseProducer{}, nil, err
	}
	if first != nil {
		return p, first, nil
	}
	facts, err = a.originalFacts(ctx, origin)
	if err != nil {
		return nativeLeaseProducer{}, nil, err
	}
	return
}
func (a *nativeBatchAcquire) fresh(ctx context.Context, ref uintptr) (nativeLeaseFreshResult, error) {
	return a.freshView(ctx, ref, nil)
}

func (a *nativeBatchAcquire) empty(ctx context.Context, p, request []string, call nativeBatchCall) (*nativeAXBatchResult, error) {
	l := a.lease
	op := l.batchOperation()
	if op.transaction != a.tx || op.origin == 0 || op.nonce == 0 {
		return nil, ErrContextTreeUnavailable
	}
	if err := l.spend(ctx, len(p)+len(request)+2); err != nil {
		return nil, err
	}
	if err := l.reserve(ctx, &l.budget.temporaryNodes, len(p)*2+len(request)+1, l.budget.limits.maxTemporaryNodes); err != nil {
		return nil, err
	}
	for _, names := range [][]string{p, p, request} {
		for _, k := range names {
			if err := l.spend(ctx, len(k)+1); err != nil {
				return nil, err
			}
			if err := l.reserve(ctx, &l.text, len(k), l.limits.maxTextBytes); err != nil {
				return nil, err
			}
		}
	}
	proof := &nativeBatchEmptyProof{p: append([]string(nil), p...)}
	issued := nativeBatchIssuedEmpty{p: append([]string(nil), p...), operation: op, request: append([]string(nil), request...), call: call}
	proof.verify = func(ctx context.Context, self *nativeBatchEmptyProof, actual nativeBatchReceipt, names []string) error {
		if err := l.spend(ctx, 2); err != nil {
			return err
		}
		got, ok := a.issued[self]
		if self != proof || !ok || got.operation != op || actual != op {
			return ErrContextTreeUnavailable
		}
		if len(names) != len(got.p) {
			return ErrContextTreeUnavailable
		}
		for i, k := range names {
			if err := l.spend(ctx, len(k)+len(got.p[i])+1); err != nil {
				return err
			}
			if k != got.p[i] {
				return ErrContextTreeUnavailable
			}
		}
		valid := got.call.source == nativeBatchEmptyRequest && len(got.request) == 0 && !got.call.performed && !got.call.statusKnown && !got.call.outputPresent || got.call.source == nativeBatchPublicFailedEmpty && len(got.request) > 0 && got.call.performed && got.call.statusKnown && (got.call.status != 0 || !got.call.outputPresent)
		if !valid {
			return ErrContextTreeUnavailable
		}
		delete(a.issued, self)
		return l.check(ctx)
	}
	a.issued[proof] = issued
	defer delete(a.issued, proof)
	return nativeSourceEmptyBatch(ctx, l, proof)
}

func (a *nativeBatchAcquire) freshView(ctx context.Context, ref uintptr, view *map[string]nativeAcquireFact) (result nativeLeaseFreshResult, err error) {
	l := a.lease
	if err = l.check(ctx); err != nil {
		return
	}
	op := l.batchOperation()
	if op.lease != l || op.transaction != a.tx || op.origin == 0 || op.nonce == 0 {
		return result, ErrContextTreeUnavailable
	}
	p, err := a.supported(ctx, ref)
	if err != nil {
		return result, err
	}
	special, err := a.special(ctx, ref, p)
	if err != nil {
		return result, err
	}
	request, err := a.selectRequest(ctx, p, special)
	if err != nil {
		return result, err
	}
	preflight, err := a.privacy(ctx, ref, request)
	if err != nil {
		return result, err
	}
	batch, call, err := a.copyMultiple(ctx, ref, request)
	if err != nil {
		return result, err
	}
	if call.source != nativeBatchExecuted {
		batch, err = a.empty(ctx, p, request, call)
		if err != nil {
			return result, err
		}
	}
	defer batch.close()
	entries, err := batch.copyEntries(ctx)
	if err != nil {
		return result, err
	}
	facts, err := a.decode(ctx, entries)
	if err != nil {
		return result, err
	}
	for _, pair := range []struct {
		key string
		pre contextOptionalPayload
	}{{"AXRole", preflight.role}, {"AXSubrole", preflight.subrole}} {
		if err = l.spend(ctx, len(pair.key)+1); err != nil {
			return result, err
		}
		observed := facts[pair.key].text
		if pair.pre.present && observed.present {
			if err = l.spend(ctx, len(pair.pre.text)+len(observed.text)+1); err != nil {
				return result, err
			}
			if pair.pre.text != observed.text {
				return result, ErrCaptureUnstable
			}
		}
	}
	ticket, err := a.tx.fundBatch(ctx, batch)
	if err != nil {
		return result, err
	}
	result.p = p
	result.funding = ticket
	result.publish = func(ctx context.Context, producer nativeLeaseProducer) (func(), error) {
		if err := l.spend(ctx, 1); err != nil {
			return nil, err
		}
		if a.records[op.origin] != nil {
			return nil, ErrContextTreeUnavailable
		}
		original, err := l.copyProducer(ctx, producer)
		if err != nil {
			return nil, err
		}
		copied, err := a.copyFacts(ctx, facts)
		if err != nil {
			return nil, err
		}
		var returned map[string]nativeAcquireFact
		if view != nil {
			returned, err = a.copyFacts(ctx, copied)
			if err != nil {
				return nil, err
			}
		}
		if err = l.spend(ctx, len(entries)+len(request)+2); err != nil {
			return nil, err
		}
		if err = l.reserve(ctx, &l.budget.temporaryNodes, len(entries)+len(request)+1, l.budget.limits.maxTemporaryNodes); err != nil {
			return nil, err
		}
		for _, k := range request {
			if err = l.spend(ctx, len(k)+1); err != nil {
				return nil, err
			}
			if err = l.reserve(ctx, &l.text, len(k), l.limits.maxTextBytes); err != nil {
				return nil, err
			}
		}
		for _, e := range entries {
			if err = l.spend(ctx, len(e.key)+1); err != nil {
				return nil, err
			}
			if err = l.reserve(ctx, &l.text, len(e.key), l.limits.maxTextBytes); err != nil {
				return nil, err
			}
		}
		record := &nativeBatchRecord{operation: op, producer: original, request: append([]string(nil), request...), entries: append([]nativeAXBatchEntry(nil), entries...), call: call, facts: copied}
		a.records[op.origin] = record
		if view != nil {
			*view = returned
		}
		undo := func() {
			if a.records[op.origin] == record {
				delete(a.records, op.origin)
				if view != nil {
					*view = nil
				}
			}
		}
		return undo, l.check(ctx)
	}
	return result, nil
}
