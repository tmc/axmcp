package appstate

import "context"

// Origins are lease-local tokens, never AX handles or action addresses.
type nativeLeaseFunctions struct {
	hash            func(uintptr) uintptr
	equal           func(uintptr, uintptr) bool
	retain, release func(uintptr)
}
type nativeLeaseLimits struct {
	maxOrigins, maxOwnedRefs, maxTransactions, maxProducerEntries, maxKeyEntries, maxTextBytes, maxAXCalls, maxOccurrences int
}

// A lease has one owner goroutine. Callbacks must not close it or reenter its
// identity/lifecycle methods; the outer capture owner closes it after callbacks.
// Dense tokens require that callers preserve the owning lease association.
type nativeLease struct {
	ctx                                                         context.Context
	budget                                                      *nativeStage0Budget
	limits                                                      nativeLeaseLimits
	f                                                           nativeLeaseFunctions
	closed                                                      bool
	producerBusy, callbackBusy, publicationBusy                 bool
	batchOwners                                                 map[*nativeBatchOwner]*nativeBatchFunding
	batchIssues                                                 map[*nativeBatchOwner]nativeBatchIssue
	activeTransaction                                           *nativeLeaseTransaction
	activeOrigin                                                uintptr
	activeNonce                                                 uint64
	origins, owned                                              []uintptr
	buckets                                                     map[uintptr][]uintptr
	refs, transactions, entries, keys, text, calls, occurrences int
}
type nativeLeaseAdd struct {
	lease   *nativeLease
	visited map[uintptr]bool
}
type nativeLeaseAttribute struct {
	key   string
	raw   uintptr
	count int64
	// rangePresent records a qualified normalizer range-object branch.
	// It is independent of the reported count and never inferred from raw.
	rangePresent bool
	countPresent bool
}
type nativeLeaseProducer struct {
	producer contextPruneProducer
	p        []string
	d        []nativeLeaseAttribute
	q        []string
	qPresent bool
}
type nativeLeaseCachedInput struct {
	origin   uintptr
	d        []nativeLeaseAttribute
	q        []string
	qPresent bool
}

// Every nonzero raw entry owns one reference, including when acquire returns an error.
type nativeLeaseFreshResult struct {
	p       []string
	d       []nativeLeaseAttribute
	funding *nativeBatchFunding
	publish nativeLeasePublish
}
type nativeLeaseFreshAcquire func(context.Context, uintptr) (nativeLeaseFreshResult, error)
type nativeLeaseTransaction struct {
	lease       *nativeLease
	cache, memo map[uintptr]nativeLeaseProducer
}

func newNativeLease(ctx context.Context, b *nativeStage0Budget, limits nativeLeaseLimits, f nativeLeaseFunctions) (*nativeLease, error) {
	if ctx == nil {
		return nil, ErrContextTreeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b == nil || !b.valid() {
		return nil, ErrCaptureResourceLimit
	}
	for _, n := range []int{limits.maxOrigins, limits.maxOwnedRefs, limits.maxTransactions, limits.maxProducerEntries, limits.maxKeyEntries, limits.maxTextBytes, limits.maxAXCalls, limits.maxOccurrences} {
		if n <= 0 {
			return nil, ErrCaptureResourceLimit
		}
	}
	if f.hash == nil || f.equal == nil || f.retain == nil || f.release == nil {
		return nil, ErrContextTreeUnavailable
	}
	return &nativeLease{ctx: ctx, budget: b, limits: limits, f: f, buckets: make(map[uintptr][]uintptr)}, nil
}
func (l *nativeLease) check(ctx context.Context) error {
	if l == nil || ctx == nil || l.ctx == nil || l.budget == nil {
		return ErrContextTreeUnavailable
	}
	if err := l.ctx.Err(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if l.closed {
		return ErrContextTreeUnavailable
	}
	return nil
}
func (l *nativeLease) spend(ctx context.Context, n int) error {
	if err := l.check(ctx); err != nil {
		return err
	}
	return l.budget.spend(ctx, n)
}
func (l *nativeLease) reserve(ctx context.Context, counter *int, n, limit int) error {
	if err := l.check(ctx); err != nil {
		return err
	}
	return l.budget.reserve(ctx, counter, n, limit)
}
func (l *nativeLease) authorizeAX(ctx context.Context) error {
	if err := l.check(ctx); err != nil {
		return err
	}
	if l.publicationBusy {
		return ErrContextTreeUnavailable
	}
	return l.reserve(ctx, &l.calls, 1, l.limits.maxAXCalls)
}
func (l *nativeLease) rollback(start int) {
	if start > len(l.owned) {
		start = len(l.owned)
	}
	for i := len(l.owned) - 1; i >= start; i-- {
		l.f.release(l.owned[i])
	}
	l.owned = l.owned[:start]
}
func (l *nativeLease) close() {
	if l == nil || l.closed {
		return
	}
	l.closeBatchOwners()
	l.rollback(0)
	l.closed = true
	l.origins = nil
	l.buckets = nil
}
func (l *nativeLease) own(ctx context.Context, ref uintptr) error {
	if err := l.check(ctx); err != nil {
		return err
	}
	if l.callbackBusy {
		return ErrContextTreeUnavailable
	}
	if ref == 0 {
		return ErrContextTreeUnavailable
	}
	if err := l.spend(ctx, 1); err != nil {
		return err
	}
	if err := l.reserve(ctx, &l.refs, 1, l.limits.maxOwnedRefs); err != nil {
		return err
	}
	l.f.retain(ref)
	l.owned = append(l.owned, ref)
	return l.check(ctx)
}
func (l *nativeLease) origin(ctx context.Context, ref uintptr) (uintptr, error) {
	if err := l.check(ctx); err != nil {
		return 0, err
	}
	if l.callbackBusy {
		return 0, ErrContextTreeUnavailable
	}
	if ref == 0 {
		return 0, ErrContextTreeUnavailable
	}
	if err := l.spend(ctx, 1); err != nil {
		return 0, err
	}
	hash := l.f.hash(ref)
	if err := l.check(ctx); err != nil {
		return 0, err
	}
	for _, token := range l.buckets[hash] {
		if err := l.spend(ctx, 1); err != nil {
			return 0, err
		}
		equal := l.f.equal(l.origins[int(token)-1], ref)
		if err := l.check(ctx); err != nil {
			return 0, err
		}
		if equal {
			return token, nil
		}
	}
	if len(l.origins) >= l.limits.maxOrigins {
		return 0, ErrCaptureResourceLimit
	}
	if err := l.own(ctx, ref); err != nil {
		return 0, err
	}
	token := uintptr(len(l.origins) + 1)
	if token == 0 {
		return 0, ErrCaptureResourceLimit
	}
	l.origins = append(l.origins, ref)
	l.buckets[hash] = append(l.buckets[hash], token)
	return token, nil
}
func (l *nativeLease) receiver(ctx context.Context, token uintptr) (uintptr, error) {
	if err := l.check(ctx); err != nil {
		return 0, err
	}
	if token == 0 || token > uintptr(len(l.origins)) {
		return 0, ErrContextTreeUnavailable
	}
	return l.origins[int(token)-1], nil
}
func (l *nativeLease) equal(ctx context.Context, a, b uintptr) (bool, error) {
	ra, e := l.receiver(ctx, a)
	if e != nil {
		return false, e
	}
	rb, e := l.receiver(ctx, b)
	if e != nil {
		return false, e
	}
	if e = l.spend(ctx, 1); e != nil {
		return false, e
	}
	same := l.f.equal(ra, rb)
	if e = l.check(ctx); e != nil {
		return false, e
	}
	return same, nil
}
func (l *nativeLease) newAdd(ctx context.Context) (*nativeLeaseAdd, error) {
	if err := l.spend(ctx, 1); err != nil {
		return nil, err
	}
	return &nativeLeaseAdd{lease: l, visited: make(map[uintptr]bool)}, nil
}
func (a *nativeLeaseAdd) enter(ctx context.Context, origin uintptr, depth int) (bool, error) {
	if a == nil || a.lease == nil || a.visited == nil {
		return false, ErrContextTreeUnavailable
	}
	l := a.lease
	if err := l.check(ctx); err != nil {
		return false, err
	}
	if depth < 0 || depth > l.budget.limits.maxDepth {
		return false, ErrCaptureResourceLimit
	}
	if err := l.spend(ctx, 1); err != nil {
		return false, err
	}
	if _, err := l.receiver(ctx, origin); err != nil {
		return false, err
	}
	if a.visited[origin] {
		return false, nil
	}
	a.visited[origin] = true
	return true, nil
}
func (l *nativeLease) occurrence(ctx context.Context, origin uintptr) (uint64, error) {
	if _, e := l.receiver(ctx, origin); e != nil {
		return 0, e
	}
	if e := l.spend(ctx, 1); e != nil {
		return 0, e
	}
	if e := l.reserve(ctx, &l.occurrences, 1, l.limits.maxOccurrences); e != nil {
		return 0, e
	}
	return uint64(l.occurrences), nil
}

func (l *nativeLease) names(ctx context.Context, names []string) error {
	if err := l.reserve(ctx, &l.keys, len(names), l.limits.maxKeyEntries); err != nil {
		return err
	}
	for _, name := range names {
		if len(name) == 0 || len(name) > 1024 {
			return ErrContextTreeUnavailable
		}
		if err := l.spend(ctx, len(name)+1); err != nil {
			return err
		}
		if err := l.reserve(ctx, &l.text, len(name), l.limits.maxTextBytes); err != nil {
			return err
		}
	}
	return l.check(ctx)
}
func (l *nativeLease) snapshot(ctx context.Context, p []string, d []nativeLeaseAttribute, q []string, qPresent bool, cached bool, owned bool) (out nativeLeaseProducer, err error) {
	start := len(l.owned)
	transferred := false
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			l.rollback(start)
			out = nativeLeaseProducer{}
		}
		if owned && !transferred {
			for _, entry := range d {
				if entry.raw != 0 {
					l.f.release(entry.raw)
				}
			}
		}
	}()
	if !qPresent && len(q) != 0 {
		return out, ErrContextTreeUnavailable
	}
	if err = l.reserve(ctx, &l.entries, len(d), l.limits.maxProducerEntries); err != nil {
		return
	}
	keys := make([]string, len(d))
	seen := make(map[string]bool)
	for i, entry := range d {
		if seen[entry.key] {
			return out, ErrContextTreeUnavailable
		}
		seen[entry.key] = true
		keys[i] = entry.key
		if entry.countPresent && entry.count < 0 {
			return out, ErrContextTreeUnavailable
		}
	}
	if err = l.names(ctx, keys); err != nil {
		return
	}
	if cached {
		p = keys
	} else {
		if err = l.names(ctx, p); err != nil {
			return
		}
		supported := make(map[string]bool)
		for _, key := range p {
			supported[key] = true
		}
		for _, key := range keys {
			if !supported[key] {
				return out, ErrContextTreeUnavailable
			}
		}
	}
	if err = l.names(ctx, q); err != nil {
		return
	}
	refs := 0
	for _, entry := range d {
		if entry.raw != 0 {
			refs++
		}
	}
	if owned {
		if err = l.reserve(ctx, &l.refs, refs, l.limits.maxOwnedRefs); err != nil {
			return
		}
		if err = l.spend(ctx, refs); err != nil {
			return
		}
		for _, entry := range d {
			if entry.raw != 0 {
				l.owned = append(l.owned, entry.raw)
			}
		}
		transferred = true
	} else {
		for _, entry := range d {
			if entry.raw != 0 {
				if err = l.own(ctx, entry.raw); err != nil {
					return
				}
			}
		}
	}
	producer := contextPruneFresh
	if cached {
		producer = contextPruneCached
	}
	out = nativeLeaseProducer{producer: producer, p: append([]string(nil), p...), d: append([]nativeLeaseAttribute(nil), d...), q: append([]string(nil), q...), qPresent: qPresent}
	return
}
func (l *nativeLease) newTransaction(ctx context.Context, cache []nativeLeaseCachedInput) (tx *nativeLeaseTransaction, err error) {
	if err := l.check(ctx); err != nil {
		return nil, err
	}
	if l.callbackBusy {
		return nil, ErrContextTreeUnavailable
	}
	start := len(l.owned)
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			l.rollback(start)
			tx = nil
		}
	}()
	if err = l.reserve(ctx, &l.transactions, 1, l.limits.maxTransactions); err != nil {
		return
	}
	tx = &nativeLeaseTransaction{lease: l, cache: make(map[uintptr]nativeLeaseProducer), memo: make(map[uintptr]nativeLeaseProducer)}
	for _, input := range cache {
		if _, err = l.receiver(ctx, input.origin); err != nil {
			return
		}
		if _, exists := tx.cache[input.origin]; exists {
			return nil, ErrContextTreeUnavailable
		}
		var snapshot nativeLeaseProducer
		snapshot, err = l.snapshot(ctx, nil, input.d, input.q, input.qPresent, true, false)
		if err != nil {
			return
		}
		tx.cache[input.origin] = snapshot
	}
	return
}
func (l *nativeLease) copyProducer(ctx context.Context, in nativeLeaseProducer) (out nativeLeaseProducer, err error) {
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			out = nativeLeaseProducer{}
		}
	}()
	count := len(in.p) + len(in.d) + len(in.q)
	if err = l.spend(ctx, count+1); err != nil {
		return
	}
	bytes := 0
	for _, names := range [][]string{in.p, in.q} {
		for _, name := range names {
			if len(name) > l.limits.maxTextBytes-bytes {
				return out, ErrCaptureResourceLimit
			}
			bytes += len(name)
		}
	}
	for _, entry := range in.d {
		if len(entry.key) > l.limits.maxTextBytes-bytes {
			return out, ErrCaptureResourceLimit
		}
		bytes += len(entry.key)
	}
	if err = l.reserve(ctx, &l.text, bytes, l.limits.maxTextBytes); err != nil {
		return
	}
	out = in
	out.p = append([]string(nil), in.p...)
	out.d = append([]nativeLeaseAttribute(nil), in.d...)
	out.q = append([]string(nil), in.q...)
	return
}
func (tx *nativeLeaseTransaction) producer(ctx context.Context, origin uintptr, acquire nativeLeaseFreshAcquire) (out nativeLeaseProducer, err error) {
	if tx == nil || tx.lease == nil {
		return out, ErrContextTreeUnavailable
	}
	l := tx.lease
	if err := l.check(ctx); err != nil {
		return out, err
	}
	if l.producerBusy {
		return out, ErrContextTreeUnavailable
	}
	l.producerBusy = true
	defer func() { l.producerBusy, l.callbackBusy, l.publicationBusy = false, false, false }()
	start := len(l.owned)
	fresh, published := false, false
	var undo func()
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			if undo != nil {
				undo()
			}
			if fresh {
				l.rollback(start)
			}
			if published {
				delete(tx.memo, origin)
			}
			out = nativeLeaseProducer{}
		}
		l.closeOperationBatches(tx, origin, l.activeNonce)
		l.activeTransaction, l.activeOrigin = nil, 0
	}()
	ref, e := l.receiver(ctx, origin)
	if e != nil {
		return out, e
	}
	if snapshot, ok := tx.cache[origin]; ok {
		return l.copyProducer(ctx, snapshot)
	}
	if snapshot, ok := tx.memo[origin]; ok {
		return l.copyProducer(ctx, snapshot)
	}
	if acquire == nil {
		return out, ErrContextTreeUnavailable
	}
	if err = l.spend(ctx, 1); err != nil {
		return
	}
	fresh = true
	if l.activeNonce == ^uint64(0) {
		return out, ErrCaptureResourceLimit
	}
	l.activeNonce++
	l.activeTransaction, l.activeOrigin = tx, origin
	l.callbackBusy = true
	result, acquireErr := acquire(ctx, ref)
	l.callbackBusy = false
	if e = l.check(ctx); e != nil {
		acquireErr = e
	}
	releaseResult := func() {
		for _, entry := range result.d {
			if entry.raw != 0 {
				l.f.release(entry.raw)
			}
		}
	}
	if acquireErr != nil {
		releaseResult()
		return out, acquireErr
	}
	if (result.funding == nil && result.publish != nil) || (result.funding != nil && (len(result.d) != 0 || result.publish == nil)) {
		releaseResult()
		return out, ErrContextTreeUnavailable
	}
	var snapshot nativeLeaseProducer
	if result.funding != nil {
		snapshot, e = tx.adoptBatch(ctx, result.funding, result.p)
	} else {
		snapshot, e = l.snapshot(ctx, result.p, result.d, nil, false, false, true)
	}
	if e != nil {
		return out, e
	}
	if out, e = l.copyProducer(ctx, snapshot); e != nil {
		return out, e
	}
	if result.publish != nil {
		l.callbackBusy, l.publicationBusy = true, true
		undo, e = result.publish(ctx, out)
		l.callbackBusy, l.publicationBusy = false, false
		if e != nil {
			return out, e
		}
		if undo == nil {
			return out, ErrContextTreeUnavailable
		}
		if e = l.check(ctx); e != nil {
			return out, e
		}
	}
	tx.memo[origin] = snapshot
	published = true
	return out, nil
}
