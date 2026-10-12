package appstate

import "context"

// Only an owning normalized producer may supply these profiles. Public single
// copies do not establish either profile's D membership or placeholder objects.
type nativeFlagsProfile uint8

const (
	nativeFlagsBatch nativeFlagsProfile = iota + 1
	nativeFlagsHierarchy
)

type nativeFlagsEvidence struct {
	profile     nativeFlagsProfile
	origin      uintptr
	transaction *nativeLeaseTransaction
	producer    nativeLeaseProducer
	facts       map[string]nativeAcquireFact
}

// evidence returns the owning adapter's immutable origin ledger, independently
// of the callback inputs. It must attest actual batch/cached normalization; a
// successful callback or scalar AX status is not that attestation.
type nativeFlagsMapper struct {
	context     *nativeContextAdapter
	tx          *nativeLeaseTransaction
	policy      nativeContextPolicy
	unsigned    *contextUnsignedFunctions
	placeholder *contextPlaceholderFunctions
	ax          *nativeAXFunctions
	evidence    func(context.Context, uintptr) (nativeFlagsEvidence, error)
	work        contextPruneWork
}

func newNativeFlagsMapper(a *nativeContextAdapter, tx *nativeLeaseTransaction, policy nativeContextPolicy, evidence func(context.Context, uintptr) (nativeFlagsEvidence, error)) (*nativeFlagsMapper, error) {
	if a == nil || a.lease == nil || tx == nil || tx.lease != a.lease || !policy.qualified || policy.lease != a.lease || evidence == nil {
		return nil, ErrContextTreeUnavailable
	}
	if err := a.check(a.lease.ctx); err != nil {
		return nil, err
	}
	u, err := loadContextUnsignedFunctions()
	if err != nil {
		return nil, err
	}
	ax, err := loadNativeAXFunctions()
	if err != nil {
		return nil, err
	}
	m := &nativeFlagsMapper{context: a, tx: tx, policy: policy, unsigned: u, ax: ax, evidence: evidence,
		work: contextPruneWork{spendHook: a.lease.spend, callHook: a.lease.authorizeAX}}
	m.placeholder, err = newContextPlaceholderFunctions(a.lease.ctx, a.functions.scalar, ax, m.work.spend)
	if err != nil {
		return nil, err
	}
	return m, nil
}

// comparisonText funds both operands before a containing comparison runs.
func (m *nativeFlagsMapper) comparisonText(ctx context.Context, a, b string) error {
	if len(a) > m.context.lease.limits.maxTextBytes || len(b) > m.context.lease.limits.maxTextBytes {
		return ErrCaptureResourceLimit
	}
	if err := m.work.spend(ctx, len(a)); err != nil {
		return err
	}
	return m.work.spend(ctx, len(b))
}

func (m *nativeFlagsMapper) comparisonFact(ctx context.Context, a, b nativeAcquireFact) error {
	for _, pair := range [][2]string{
		{a.text.text, b.text.text},
		{a.scalar.text, b.scalar.text},
		{a.scalar.valueType.Name, b.scalar.valueType.Name},
		{a.scalar.observation.payload.text, b.scalar.observation.payload.text},
	} {
		if err := m.comparisonText(ctx, pair[0], pair[1]); err != nil {
			return err
		}
	}
	return nil
}

func (m *nativeFlagsMapper) sameProducer(ctx context.Context, p, q nativeLeaseProducer) (bool, error) {
	if p.producer != q.producer || p.qPresent != q.qPresent || len(p.p) != len(q.p) || len(p.q) != len(q.q) || len(p.d) != len(q.d) {
		return false, nil
	}
	for i, k := range p.p {
		if err := m.work.spend(ctx, 1); err != nil {
			return false, err
		}
		if err := m.comparisonText(ctx, k, q.p[i]); err != nil {
			return false, err
		}
		if k != q.p[i] {
			return false, nil
		}
	}
	for i, k := range p.q {
		if err := m.work.spend(ctx, 1); err != nil {
			return false, err
		}
		if err := m.comparisonText(ctx, k, q.q[i]); err != nil {
			return false, err
		}
		if k != q.q[i] {
			return false, nil
		}
	}
	for i, d := range p.d {
		if err := m.work.spend(ctx, 1); err != nil {
			return false, err
		}
		if err := m.comparisonText(ctx, d.key, q.d[i].key); err != nil {
			return false, err
		}
		if d != q.d[i] {
			return false, nil
		}
	}
	return true, nil
}

func (m *nativeFlagsMapper) flags(ctx context.Context, origin, ref uintptr, p nativeLeaseProducer, facts map[string]nativeAcquireFact) (flags contextPruneFlags, valueSettable bool, err error) {
	if m == nil || m.context == nil || m.tx == nil || m.evidence == nil {
		return flags, false, ErrContextTreeUnavailable
	}
	defer func() {
		if e := m.context.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			flags = contextPruneFlags{}
			valueSettable = false
		}
	}()
	if err = m.context.check(ctx); err != nil {
		return
	}
	if m.tx.lease != m.context.lease {
		return flags, false, ErrContextTreeUnavailable
	}
	actual, e := m.context.lease.receiver(ctx, origin)
	if e != nil {
		return flags, false, e
	}
	if actual != ref {
		return flags, false, ErrContextTreeUnavailable
	}
	authoritative, ok := m.tx.cache[origin]
	if !ok {
		authoritative, ok = m.tx.memo[origin]
	}
	if !ok {
		return flags, false, ErrContextTreeUnavailable
	}
	if ok, e = m.sameProducer(ctx, p, authoritative); e != nil || !ok {
		if e == nil {
			e = ErrContextTreeUnavailable
		}
		return flags, false, e
	}
	evidence, e := m.evidence(ctx, origin)
	if e != nil {
		return flags, false, e
	}
	if evidence.origin != origin || evidence.transaction != m.tx ||
		(evidence.profile != nativeFlagsBatch && evidence.profile != nativeFlagsHierarchy) ||
		(evidence.profile == nativeFlagsBatch && p.producer != contextPruneFresh) ||
		(evidence.profile == nativeFlagsHierarchy && p.producer != contextPruneCached) {
		return flags, false, ErrContextTreeUnavailable
	}
	if ok, e = m.sameProducer(ctx, p, evidence.producer); e != nil || !ok {
		if e == nil {
			e = ErrContextTreeUnavailable
		}
		return flags, false, e
	}
	if len(facts) != len(evidence.facts) {
		return flags, false, ErrContextTreeUnavailable
	}
	for key, fact := range facts {
		if len(key) > m.context.lease.limits.maxTextBytes {
			return flags, false, ErrCaptureResourceLimit
		}
		if err = m.work.spend(ctx, 1); err != nil {
			return
		}
		if err = m.work.spend(ctx, len(key)); err != nil {
			return
		}
		original, exists := evidence.facts[key]
		if !exists {
			return flags, false, ErrContextTreeUnavailable
		}
		if err = m.comparisonFact(ctx, fact, original); err != nil {
			return
		}
		if fact != original {
			return flags, false, ErrContextTreeUnavailable
		}
	}
	text := func(key string) (contextOptionalPayload, error) {
		f, ok := facts[key]
		if !ok || f.status != scalarObserved || f.text.status != scalarObserved || !f.text.present && f.text.text != "" {
			return contextOptionalPayload{}, ErrContextTreeUnavailable
		}
		return f.text, nil
	}
	role, e := text("AXRole")
	if e != nil {
		return flags, false, e
	}
	title, e := text("AXTitle")
	if e != nil {
		return flags, false, e
	}
	subrole, e := text("AXSubrole")
	if e != nil {
		return flags, false, e
	}
	s := contextPruneSnapshot{receiver: ref, producer: p.producer, status: scalarObserved, p: p.p, role: role}
	if p.qPresent {
		s.q = make([]string, len(p.q))
		copy(s.q, p.q)
	}
	bools := map[string]*contextPruneBool{"AXFocused": &s.focused, "AXSelected": &s.selected, "AXDisclosing": &s.disclosing, "AXEnabled": &s.enabled}
	for _, v := range bools {
		v.value.status = scalarObserved
	}
	s.traits.value.status = scalarObserved
	seen := make(map[string]bool, len(p.d))
	for _, d := range p.d {
		if err = m.work.spend(ctx, len(d.key)+1); err != nil {
			return
		}
		if seen[d.key] {
			return flags, false, ErrContextTreeUnavailable
		}
		seen[d.key] = true
		if b := bools[d.key]; b != nil {
			b.keyPresent = true
			if d.raw == 0 {
				return flags, false, ErrContextTreeUnavailable
			}
			if err = m.work.spend(ctx, 1); err != nil {
				return
			}
			b.value, e = m.cachedBool(ctx, d.raw)
			if e != nil {
				return flags, false, e
			}
			if b.value.status != scalarObserved {
				return flags, false, ErrContextTreeUnavailable
			}
		}
		if d.key == "AXTraits" {
			s.traits.keyPresent = true
			if d.raw == 0 {
				return flags, false, ErrContextTreeUnavailable
			}
			if err = m.work.spend(ctx, 1); err != nil {
				return
			}
			s.traits.value, _, e = m.consumerUnsigned(ctx, d.raw, false)
			if e != nil {
				return flags, false, e
			}
			if s.traits.value.status != scalarObserved {
				return flags, false, ErrContextTreeUnavailable
			}
		}
	}
	reads := contextPruneReads{supported: m.supported, settable: m.settable, traits: m.traits}
	flags, err = readContextPruneState(ctx, s, reads, &m.work)
	if err != nil {
		return
	}
	value, e := m.context.valueSettable(ctx, nativeContextReceiver{transaction: m.tx, origin: origin}, m.policy, 2, role, title, subrole)
	if e != nil {
		return contextPruneFlags{}, false, e
	}
	if value.status != scalarObserved || !value.present {
		return contextPruneFlags{}, false, ErrContextTreeUnavailable
	}
	return flags, value.value, nil
}

// These callbacks consume the reader's reserved query, funding only its setter.
func (m *nativeFlagsMapper) supported(ctx context.Context, ref uintptr) ([]string, error) {
	if err := m.context.prepareAXTimeout(ctx, ref); err != nil {
		return nil, err
	}
	var raw uintptr
	status := m.ax.names(ref, &raw)
	if raw != 0 {
		defer m.context.functions.title.release(raw)
	}
	if err := m.context.check(ctx); err != nil {
		return nil, err
	}
	if status != 0 || raw == 0 {
		return nil, ErrContextTreeUnavailable
	}
	n, ok, err := m.context.array(ctx, raw)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrContextTreeUnavailable
	}
	keys := make([]string, n)
	for i := range keys {
		text, ok, err := m.context.text(ctx, m.context.functions.title.arrayValue(raw, i))
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrContextTreeUnavailable
		}
		keys[i] = text
	}
	return keys, m.context.check(ctx)
}
func (m *nativeFlagsMapper) settable(ctx context.Context, ref uintptr, key string) (bool, contextPruneSourceOutcome, error) {
	attribute, err := m.context.key(ctx, key)
	if err != nil {
		return false, 0, err
	}
	defer m.context.functions.title.release(attribute)
	if err = m.context.prepareAXTimeout(ctx, ref); err != nil {
		return false, 0, err
	}
	var value uint8
	status := m.ax.settable(ref, attribute, &value)
	if err = m.context.check(ctx); err != nil {
		return false, 0, err
	}
	if status != 0 {
		return false, contextPruneSourceThrow, nil
	}
	return value != 0, contextPruneSuccess, nil
}
func (m *nativeFlagsMapper) traits(ctx context.Context, ref uintptr) (contextOptionalUnsigned, error) {
	attribute, err := m.context.key(ctx, "AXTraits")
	if err != nil {
		return contextOptionalUnsigned{}, err
	}
	defer m.context.functions.title.release(attribute)
	if err = m.context.prepareAXTimeout(ctx, ref); err != nil {
		return contextOptionalUnsigned{}, err
	}
	var raw uintptr
	status := m.ax.value(ref, attribute, &raw)
	if raw != 0 {
		defer m.context.functions.title.release(raw)
	}
	if err = m.context.check(ctx); err != nil {
		return contextOptionalUnsigned{}, err
	}
	if status != 0 && status != -25212 && status != -25205 {
		return contextOptionalUnsigned{status: scalarObserved}, nil
	}
	if raw == 0 {
		return contextOptionalUnsigned{}, ErrContextTreeUnavailable
	}
	if err = m.work.spend(ctx, 1); err != nil {
		return contextOptionalUnsigned{}, err
	}
	value, sourceThrow, err := m.consumerUnsigned(ctx, raw, true)
	if err != nil {
		return contextOptionalUnsigned{}, err
	}
	if sourceThrow {
		value = contextOptionalUnsigned{status: scalarObserved}
	}
	return value, m.context.check(ctx)
}

func (m *nativeFlagsMapper) cachedBool(ctx context.Context, raw uintptr) (contextOptionalBool, error) {
	if raw == 0 {
		return contextOptionalBool{}, ErrContextTreeUnavailable
	}
	placeholder, err := m.placeholder.classify(ctx, raw, m.work.spend)
	if err != nil {
		return contextOptionalBool{}, err
	}
	if placeholder.kind == contextPlaceholderNull || placeholder.kind == contextPlaceholderAXError {
		return contextOptionalBool{status: scalarObserved}, m.context.check(ctx)
	}
	value, err := m.context.functions.scalar.boolean(ctx, raw)
	if err != nil {
		return contextOptionalBool{}, err
	}
	if value.status != scalarObserved {
		return contextOptionalBool{}, ErrContextTreeUnavailable
	}
	return value, m.context.check(ctx)
}

// consumerUnsigned preserves flag1's conversion throw until the Traits reader
// catches it. The borrowed object stays owned by the producer or copy caller.
func (m *nativeFlagsMapper) consumerUnsigned(ctx context.Context, raw uintptr, live bool) (contextOptionalUnsigned, bool, error) {
	if raw == 0 {
		return contextOptionalUnsigned{}, false, ErrContextTreeUnavailable
	}
	placeholder, err := m.placeholder.classify(ctx, raw, m.work.spend)
	if err != nil {
		return contextOptionalUnsigned{}, false, err
	}
	if placeholder.kind == contextPlaceholderNull || placeholder.kind == contextPlaceholderAXError {
		return contextOptionalUnsigned{status: scalarObserved}, placeholder.sourceThrow(live), m.context.check(ctx)
	}
	value, err := m.unsigned.unsigned(ctx, raw)
	if err != nil {
		return contextOptionalUnsigned{}, false, err
	}
	if value.status != scalarObserved {
		return contextOptionalUnsigned{}, false, ErrContextTreeUnavailable
	}
	return value, live && !value.present, m.context.check(ctx)
}
