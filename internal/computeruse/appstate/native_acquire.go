package appstate

import (
	"context"
	cf "github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
	"time"
)

// Facts are copied values from one actual producer acquisition. A raw nil entry
// does not determine status. The map is private to its transaction adapter.
type nativeAcquireFact struct {
	date     bool
	status   scalarObservationStatus
	axStatus int32
	queried  bool
	text     contextOptionalPayload
	boolean  contextOptionalBool
	unsigned contextOptionalUnsigned
	scalar   contextScalar
}

type nativeAcquireFunctions struct {
	supported func(context.Context, uintptr) ([]string, error)
	// copy transfers one owned reference for every nonzero result, even on error.
	copy         func(context.Context, uintptr, string) (uintptr, int32, error)
	string       func(context.Context, uintptr, int32) (contextOptionalPayload, error)
	boolean      func(context.Context, uintptr, int32) (contextOptionalBool, error)
	unsigned     func(context.Context, uintptr, int32) (contextOptionalUnsigned, error)
	deferredDate func(context.Context, uintptr, int32, string, string) (bool, error)
	scalar       func(context.Context, uintptr, uintptr, int32, string, string) (contextScalar, error)
	flags        func(context.Context, uintptr, uintptr, nativeLeaseProducer, map[string]nativeAcquireFact) (contextPruneFlags, bool, error)
	row          func(context.Context, uintptr, map[string]nativeAcquireFact) (ContextNode, error)
	children     func(context.Context, uintptr, nativeLeaseProducer) (nativeChildren, error)
}

type nativeAcquire struct {
	lease      *nativeLease
	tx         *nativeLeaseTransaction
	f          nativeAcquireFunctions
	facts      map[uintptr]map[string]nativeAcquireFact
	pending    bool
	childFacts map[uint64]nativeChildren
}

func newNativeAcquire(l *nativeLease, tx *nativeLeaseTransaction, f nativeAcquireFunctions) (*nativeAcquire, error) {
	if l == nil || tx == nil || tx.lease != l || f.supported == nil || f.copy == nil || f.string == nil || f.boolean == nil || f.unsigned == nil || f.scalar == nil || f.flags == nil || f.row == nil || f.children == nil {
		return nil, ErrContextTreeUnavailable
	}
	if err := l.check(l.ctx); err != nil {
		return nil, err
	}
	return &nativeAcquire{lease: l, tx: tx, f: f, facts: make(map[uintptr]map[string]nativeAcquireFact), childFacts: make(map[uint64]nativeChildren)}, nil
}

func (a *nativeAcquire) call(ctx context.Context) error {
	if err := a.lease.spend(ctx, 1); err != nil {
		return err
	}
	return a.lease.authorizeAX(ctx)
}

func nativeAcquireAbsent() nativeAcquireFact {
	return nativeAcquireFact{status: scalarObserved, text: contextOptionalPayload{status: scalarObserved}, boolean: contextOptionalBool{status: scalarObserved}, unsigned: contextOptionalUnsigned{status: scalarObserved}, scalar: contextScalar{valueType: computeruse.ValueType{Known: true}, observation: contextScalarObservation{payload: contextOptionalPayload{status: scalarObserved}, boolean: contextOptionalBool{status: scalarObserved}}}}
}

func nativeAcquireValueAllowed(role, subrole string) bool {
	allowed := false
	_, secure := contextValue(role, subrole, func() string { allowed = true; return "" })
	// Whole-document values are outside the initial complete fresh profile.
	return allowed && !secure && role != "AXTextArea" && role != "AXWebArea"
}

func nativeCopyAcquireFacts(in map[string]nativeAcquireFact) map[string]nativeAcquireFact {
	out := make(map[string]nativeAcquireFact, len(in))
	for key, fact := range in {
		out[key] = fact
	}
	return out
}

// producer stages facts privately until the lease has admitted its matching
// tuple. An existing memo without facts is unavailable; it is never reacquired.
func (a *nativeAcquire) producer(ctx context.Context, origin uintptr) (producer nativeLeaseProducer, facts map[string]nativeAcquireFact, err error) {
	if a == nil || a.lease == nil || a.tx == nil || a.tx.lease != a.lease {
		return producer, nil, ErrContextTreeUnavailable
	}
	if err := a.lease.check(ctx); err != nil {
		return producer, nil, err
	}
	if a.pending {
		return producer, nil, ErrContextTreeUnavailable
	}
	a.pending = true
	defer func() {
		a.pending = false
		if e := a.lease.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			delete(a.facts, origin)
			producer, facts = nativeLeaseProducer{}, nil
		}
	}()
	var staged map[string]nativeAcquireFact
	producer, err = a.tx.producer(ctx, origin, func(ctx context.Context, ref uintptr) (nativeLeaseFreshResult, error) {
		result, observations, e := a.fresh(ctx, ref)
		if e == nil {
			staged = observations
		}
		return result, e
	})
	if err != nil {
		return
	}
	if err = a.lease.check(ctx); err != nil {
		return
	}
	if staged != nil {
		a.facts[origin] = staged
	}
	observations, ok := a.facts[origin]
	if !ok {
		return nativeLeaseProducer{}, nil, ErrContextTreeUnavailable
	}
	facts, err = a.copyFacts(ctx, observations)
	return producer, facts, err
}

func (a *nativeAcquire) fresh(ctx context.Context, ref uintptr) (result nativeLeaseFreshResult, facts map[string]nativeAcquireFact, err error) {
	// Lease consumes every result raw reference even when this method errors.
	defer func() {
		if e := a.lease.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			facts = nil
		}
	}()
	if err = a.call(ctx); err != nil {
		return
	}
	result.p, err = a.f.supported(ctx, ref)
	if err != nil {
		return
	}
	if err = a.lease.check(ctx); err != nil {
		return
	}
	// Validate bounded supported names before membership work or any value read.
	if err = a.lease.names(ctx, result.p); err != nil {
		return
	}
	supported := make(map[string]bool, len(result.p))
	for _, key := range result.p {
		if supported[key] {
			return result, nil, ErrContextTreeUnavailable
		}
		supported[key] = true
	}
	facts = make(map[string]nativeAcquireFact)
	read := func(key string) (raw uintptr, status int32, e error) {
		if !supported[key] {
			facts[key] = nativeAcquireAbsent()
			return 0, int32(contextAXAttributeUnsupported), nil
		}
		if e = a.call(ctx); e != nil {
			return
		}
		raw, status, e = a.f.copy(ctx, ref, key)
		// Install ownership before checking error/cancellation. Even zero means
		// an actual requested entry, with status retained separately in facts.
		result.d = append(result.d, nativeLeaseAttribute{key: key, raw: raw})
		if ce := a.lease.check(ctx); ce != nil {
			e = ce
		}
		return
	}
	for _, key := range []string{"AXRole", "AXSubrole", "AXTitle", "AXDescription"} {
		raw, status, e := read(key)
		if e != nil {
			return result, nil, e
		}
		text, e := a.f.string(ctx, raw, status)
		if e != nil {
			return result, nil, e
		}
		if e = a.lease.reserve(ctx, &a.lease.text, len(text.text), a.lease.limits.maxTextBytes); e != nil {
			return result, nil, e
		}
		facts[key] = nativeAcquireFact{status: text.status, axStatus: status, queried: supported[key], text: text}
		if e = a.lease.check(ctx); e != nil {
			return result, nil, e
		}
	}
	role, subrole := facts["AXRole"].text, facts["AXSubrole"].text
	if role.status != scalarObserved || !role.present || role.text == "" || subrole.status != scalarObserved {
		return result, nil, ErrContextTreeUnavailable
	}
	for _, key := range []string{"AXFocused", "AXSelected", "AXDisclosing", "AXEnabled", "AXTraits"} {
		raw, status, e := read(key)
		if e != nil {
			return result, nil, e
		}
		fact := nativeAcquireFact{axStatus: status, queried: supported[key]}
		if key == "AXTraits" {
			fact.unsigned, e = a.f.unsigned(ctx, raw, status)
			fact.status = fact.unsigned.status
		} else {
			fact.boolean, e = a.f.boolean(ctx, raw, status)
			fact.status = fact.boolean.status
		}
		if e != nil {
			return result, nil, e
		}
		facts[key] = fact
		if e = a.lease.check(ctx); e != nil {
			return result, nil, e
		}
	}
	if !supported["AXValue"] {
		facts["AXValue"] = nativeAcquireAbsent()
	} else if !nativeAcquireValueAllowed(role.text, subrole.text) {
		facts["AXValue"] = nativeAcquireFact{status: scalarWithheld}
	} else {
		raw, status, e := read("AXValue")
		if e != nil {
			return result, nil, e
		}
		if a.f.deferredDate != nil {
			deferred, e := a.f.deferredDate(ctx, raw, status, role.text, subrole.text)
			if e != nil {
				return result, nil, e
			}
			if deferred {
				facts["AXValue"] = nativeAcquireFact{status: scalarObserved, axStatus: status, queried: true, date: true}
				return result, facts, a.lease.check(ctx)
			}
		}
		value, e := a.f.scalar(ctx, ref, raw, status, role.text, subrole.text)
		if e != nil {
			return result, nil, e
		}
		if e = a.lease.reserve(ctx, &a.lease.text, len(value.observation.payload.text), a.lease.limits.maxTextBytes); e != nil {
			return result, nil, e
		}
		facts["AXValue"] = nativeAcquireFact{status: value.observation.payload.status, axStatus: status, queried: true, scalar: value}
	}
	return result, facts, a.lease.check(ctx)
}

// add reconstructs from the retained receiver and its producer, never from the
// target's old children. Its visited set is shared by all recursion in ONE add.
func (a *nativeAcquire) add(ctx context.Context, origin uintptr, depth int, visit *nativeLeaseAdd) (item nativeItem, keep bool, err error) {
	if a == nil || a.lease == nil || visit == nil || visit.lease != a.lease {
		return item, false, ErrContextTreeUnavailable
	}
	defer func() {
		if e := a.lease.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			item, keep = nativeItem{}, false
		}
	}()
	entered, err := visit.enter(ctx, origin, depth)
	if err != nil || !entered {
		return item, false, err
	}
	b := a.lease.budget
	if err = b.reserve(ctx, &b.constructionAttempts, 1, b.limits.maxConstructionAttempts); err != nil {
		return
	}
	producer, facts, err := a.producer(ctx, origin)
	if err != nil {
		return item, false, err
	}
	for _, key := range []string{"AXRole", "AXSubrole", "AXTitle", "AXDescription", "AXValue"} {
		if facts[key].status != scalarObserved {
			return item, false, ErrContextTreeUnavailable
		}
	}
	ref, err := a.lease.receiver(ctx, origin)
	if err != nil {
		return item, false, err
	}
	if facts["AXValue"].date {
		value, e := a.dateScalar(ctx, ref, producer, facts)
		if e != nil {
			return item, false, e
		}
		fact := facts["AXValue"]
		fact.scalar, fact.date = value, false
		fact.status = value.observation.payload.status
		facts["AXValue"] = fact
		if fact.status != scalarObserved {
			return item, false, ErrContextTreeUnavailable
		}
	}
	observations, ok := a.facts[origin]
	if !ok {
		return item, false, ErrContextTreeUnavailable
	}
	flagsFacts, err := a.copyFacts(ctx, observations)
	if err != nil {
		return item, false, err
	}
	flags, valueSettable, err := a.f.flags(ctx, origin, ref, producer, flagsFacts)
	if err != nil || !flags.qualified {
		if err == nil {
			err = ErrContextTreeUnavailable
		}
		return item, false, err
	}
	if err = a.lease.check(ctx); err != nil {
		return item, false, err
	}
	rowFacts, err := a.copyFacts(ctx, facts)
	if err != nil {
		return item, false, err
	}
	item.row, err = a.f.row(ctx, ref, rowFacts)
	if err != nil {
		return item, false, err
	}
	if err = a.lease.check(ctx); err != nil {
		return item, false, err
	}
	item.origin = origin
	item.occurrence, err = a.lease.occurrence(ctx, origin)
	if err != nil {
		return item, false, err
	}
	item.title = nativeOptionalString{facts["AXTitle"].text.text, facts["AXTitle"].text.present}
	item.description = nativeOptionalString{facts["AXDescription"].text.text, facts["AXDescription"].text.present}
	value := facts["AXValue"].scalar
	item.value = nativeOptionalString{value.observation.payload.text, value.observation.payload.present}
	item.row.Role, item.row.Subrole = facts["AXRole"].text.text, facts["AXSubrole"].text.text
	item.row.Title, item.row.Description, item.row.Value = item.title.text, item.description.text, item.value.text
	item.row.scalarObservation = value.observation
	item.row.titleObservation, item.row.descriptionObservation = facts["AXTitle"].text, facts["AXDescription"].text
	item.row.FloatValue, item.row.ValueType = value.floating, value.valueType
	item.focused, item.selected, item.disclosing = flags.focused, flags.selected, flags.disclosing
	item.focusable, item.selectable, item.valueSettable = flags.focusable, flags.selectable, valueSettable
	// Metadata/raw-position mapping is supplied separately; rebuilt occurrences
	// have no inherited action address and default context2 actions are empty.
	children, err := a.f.children(ctx, origin, producer)
	if err != nil {
		return item, false, err
	}
	if err = a.lease.check(ctx); err != nil {
		return item, false, err
	}
	if len(children.origins) > b.limits.maxNodes {
		return item, false, ErrCaptureResourceLimit
	}
	for _, token := range children.origins {
		node, admitted, e := a.add(ctx, token, depth+1, visit)
		if e != nil {
			return item, false, e
		}
		if admitted {
			if e = b.reserve(ctx, &b.temporaryNodes, 1, b.limits.maxTemporaryNodes); e != nil {
				return item, false, e
			}
			item.children = append(item.children, node)
		}
	}
	if err = nativeInspectItem(ctx, item, depth, b); err != nil {
		return item, false, err
	}
	if err = a.lease.spend(ctx, len(children.origins)+1); err != nil {
		return item, false, err
	}
	children.origins = append([]uintptr(nil), children.origins...)
	a.childFacts[item.occurrence] = children
	return item, true, nil
}

func (a *nativeAcquire) rebuild(ctx context.Context, destination []nativeItem, target nativeItem, contextType byte, b *nativeStage0Budget) ([]nativeItem, error) {
	if a == nil || a.lease == nil || b != a.lease.budget || contextType != 2 {
		return nil, ErrContextTreeUnavailable
	}
	visit, err := a.lease.newAdd(ctx)
	if err != nil {
		return nil, err
	}
	item, keep, err := a.add(ctx, target.origin, b.depth, visit)
	if err != nil {
		return nil, err
	}
	out, err := nativeCloneForest(ctx, destination, b.depth, b)
	if err != nil {
		return nil, err
	}
	if keep {
		out = append(out, item)
	}
	if err = a.lease.check(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// These decoders borrow the producer's original copied object. They issue no
// attribute copy and never release it; status absence is qualified separately.
func nativeAcquireString(ctx context.Context, value uintptr, status int32) (contextOptionalPayload, error) {
	result, err := decodeContextOptionalString(ctx, value, status)
	return result.observation, err
}
func nativeAcquireBoolean(ctx context.Context, value uintptr, status int32) (contextOptionalBool, error) {
	if err := ctx.Err(); err != nil {
		return contextOptionalBool{}, err
	}
	if status == int32(contextAXNoValue) || status == int32(contextAXAttributeUnsupported) || status == 0 && value == 0 {
		return contextOptionalBool{status: scalarObserved}, nil
	}
	if status != 0 {
		return contextOptionalBool{status: scalarUnavailable}, nil
	}
	f, err := loadContextScalarObservationFunctions()
	if e := ctx.Err(); e != nil {
		return contextOptionalBool{}, e
	}
	if err != nil {
		return contextOptionalBool{status: scalarUnavailable}, nil
	}
	return f.boolean(ctx, value)
}
func nativeAcquireUnsigned(ctx context.Context, value uintptr, status int32) (contextOptionalUnsigned, error) {
	if err := ctx.Err(); err != nil {
		return contextOptionalUnsigned{}, err
	}
	if status == int32(contextAXNoValue) || status == int32(contextAXAttributeUnsupported) || status == 0 && value == 0 {
		return contextOptionalUnsigned{status: scalarObserved}, nil
	}
	if status != 0 {
		return contextOptionalUnsigned{status: scalarUnavailable}, nil
	}
	f, err := loadContextUnsignedFunctions()
	if e := ctx.Err(); e != nil {
		return contextOptionalUnsigned{}, e
	}
	if err != nil {
		return contextOptionalUnsigned{status: scalarUnavailable}, nil
	}
	return f.unsigned(ctx, value)
}

func (a *nativeAcquire) copyFacts(ctx context.Context, facts map[string]nativeAcquireFact) (map[string]nativeAcquireFact, error) {
	if err := a.lease.spend(ctx, len(facts)+1); err != nil {
		return nil, err
	}
	for key, fact := range facts {
		for _, text := range []string{key, fact.text.text, fact.scalar.observation.payload.text} {
			if err := a.lease.spend(ctx, len(text)); err != nil {
				return nil, err
			}
			if err := a.lease.reserve(ctx, &a.lease.text, len(text), a.lease.limits.maxTextBytes); err != nil {
				return nil, err
			}
		}
	}
	result := nativeCopyAcquireFacts(facts)
	if err := a.lease.check(ctx); err != nil {
		return nil, err
	}
	return result, nil
}

// nativeAcquireAX supplies real public supported-name and copied-value adapters.
// The constructor's outer call reservation covers names/value; timeout is an
// additional charged AX call. Flags/rows/children require their qualified owners.
func nativeAcquireAX(l *nativeLease, lib *cfhandle.Library, ax *nativeAXFunctions) (nativeAcquireFunctions, error) {
	loadAXBindings()
	if l == nil || lib == nil || ax == nil || ax.names == nil || ax.value == nil || ax.timeout == nil {
		return nativeAcquireFunctions{}, ErrContextTreeUnavailable
	}
	timeout := func(ctx context.Context, ref uintptr) error {
		if err := l.check(ctx); err != nil {
			return err
		}
		seconds := float64(axTimeout)
		for _, scope := range []context.Context{ctx, l.ctx} {
			if deadline, ok := scope.Deadline(); ok {
				remaining := time.Until(deadline).Seconds()
				if remaining < seconds {
					seconds = remaining
				}
			}
		}
		if seconds <= 0 {
			return context.DeadlineExceeded
		}
		if err := l.spend(ctx, 1); err != nil {
			return err
		}
		if err := l.authorizeAX(ctx); err != nil {
			return err
		}
		status := ax.timeout(ref, float32(seconds))
		if err := l.check(ctx); err != nil {
			return err
		}
		if status != 0 {
			return ErrContextTreeUnavailable
		}
		return nil
	}
	f := nativeAcquireFunctions{string: nativeAcquireString, boolean: nativeAcquireBoolean, unsigned: nativeAcquireUnsigned}
	f.deferredDate = func(ctx context.Context, value uintptr, status int32, role, subrole string) (bool, error) {
		if err := l.check(ctx); err != nil {
			return false, err
		}
		if status != 0 || value == 0 {
			return false, nil
		}
		if contextCFTypeID == nil {
			return false, ErrContextTreeUnavailable
		}
		kind := contextCFTypeID(value)
		dateType := uintptr(cf.CFDateGetTypeID())
		if err := l.check(ctx); err != nil {
			return false, err
		}
		if kind != dateType {
			return false, nil
		}
		types, err := loadContextValueTypeFunctions()
		if err != nil {
			return false, ErrContextTreeUnavailable
		}
		observed, err := types.classify(ctx, value, role, subrole)
		return observed.Name == "date", err
	}
	f.scalar = func(ctx context.Context, ref, value uintptr, status int32, role, subrole string) (contextScalar, error) {
		if err := l.check(ctx); err != nil {
			return contextScalar{}, err
		}
		// Date payloads are deferred to each constructor. The producer decoder
		// must not perform or memoize their ordinary components query.
		if status == 0 && value != 0 {
			if contextCFTypeID == nil {
				return contextScalar{}, ErrContextTreeUnavailable
			}
			kind := contextCFTypeID(value)
			if err := l.check(ctx); err != nil {
				return contextScalar{}, err
			}
			dateType := uintptr(cf.CFDateGetTypeID())
			if err := l.check(ctx); err != nil {
				return contextScalar{}, err
			}
			if kind == dateType {
				return contextScalar{}, ErrContextTreeUnavailable
			}
		}
		return decodeContextValue(ctx, ref, value, status, role, subrole, lib)
	}
	f.copy = func(ctx context.Context, ref uintptr, key string) (raw uintptr, status int32, err error) {
		if err = timeout(ctx, ref); err != nil {
			return
		}
		name := cf.CFStringCreateWithCString(0, key, cf.CFStringEncoding(cf.KCFStringEncodingUTF8))
		defer lib.Release(uintptr(name))
		if name == 0 {
			return 0, 0, ErrContextTreeUnavailable
		}
		if err = l.check(ctx); err != nil {
			return
		}
		status = ax.value(ref, uintptr(name), &raw)
		err = l.check(ctx)
		return
	}
	f.supported = func(ctx context.Context, ref uintptr) (names []string, err error) {
		if err = timeout(ctx, ref); err != nil {
			return
		}
		var raw uintptr
		status := ax.names(ref, &raw)
		defer lib.Release(raw)
		if err = l.check(ctx); err != nil {
			return nil, err
		}
		if status != 0 || raw == 0 || contextCFTypeID == nil {
			return nil, ErrContextTreeUnavailable
		}
		if contextCFTypeID(raw) != uintptr(cf.CFArrayGetTypeID()) {
			return nil, ErrContextTreeUnavailable
		}
		if err = l.check(ctx); err != nil {
			return nil, err
		}
		array := cf.CFArrayRef(raw)
		count := cf.CFArrayGetCount(array)
		if count < 0 || count > 4096 {
			return nil, ErrCaptureResourceLimit
		}
		if err = l.spend(ctx, count+1); err != nil {
			return nil, err
		}
		for i := 0; i < count; i++ {
			if err = l.check(ctx); err != nil {
				return nil, err
			}
			value := uintptr(cf.CFArrayGetValueAtIndex(array, i))
			text, present, e := roleDescriptionString(ctx, value)
			if e != nil {
				return nil, e
			}
			if !present || text == "" || len(text) > 1024 {
				return nil, ErrContextTreeUnavailable
			}
			if e = l.spend(ctx, len(text)+1); e != nil {
				return nil, e
			}
			names = append(names, text)
		}
		if err = l.check(ctx); err != nil {
			return nil, err
		}
		return names, nil
	}
	return f, nil
}

// dateCopy is prepared for the approved ordinary components-copy seam. The
// actual date profile remains gated separately in nativeAcquireAX.scalar.
func (a *nativeAcquire) dateCopy(ctx context.Context, ref uintptr) (uintptr, int32, error) {
	if a == nil || a.lease == nil || a.f.copy == nil {
		return 0, 0, ErrContextTreeUnavailable
	}
	if err := a.call(ctx); err != nil {
		return 0, 0, err
	}
	raw, status, err := a.f.copy(ctx, ref, "AXDateTimeComponents")
	if e := a.lease.check(ctx); e != nil {
		err = e
	}
	return raw, status, err
}

// dateScalar consumes the original producer anew for each constructor. Live
// components are transient: neither their raw object nor formatted text is memoized.
func (a *nativeAcquire) dateScalar(ctx context.Context, ref uintptr, p nativeLeaseProducer, facts map[string]nativeAcquireFact) (out contextScalar, err error) {
	loadAXBindings()
	defer func() {
		if e := a.lease.check(ctx); e != nil {
			out, err = contextScalar{}, e
		}
	}()
	if err = a.lease.spend(ctx, len(p.d)+len(p.p)+len(p.q)+1); err != nil {
		return
	}
	var value, components uintptr
	for _, entry := range p.d {
		if entry.key == "AXValue" {
			value = entry.raw
		}
		if entry.key == "AXDateTimeComponents" {
			components = entry.raw
		}
	}
	if value == 0 || facts["AXValue"].axStatus != 0 {
		return out, ErrContextTreeUnavailable
	}
	lib, err := cfhandle.Open()
	if err != nil {
		return out, err
	}
	f, err := loadContextDateFunctions()
	if err != nil {
		return out, ErrContextTreeUnavailable
	}
	if contextCFTypeID == nil || contextCFTypeID(value) != uintptr(cf.CFDateGetTypeID()) {
		return out, ErrContextTreeUnavailable
	}
	if err = a.lease.check(ctx); err != nil {
		return out, err
	}
	types, err := loadContextValueTypeFunctions()
	if err != nil {
		return out, ErrContextTreeUnavailable
	}
	out.valueType, err = types.classify(ctx, value, facts["AXRole"].text.text, facts["AXSubrole"].text.text)
	if err != nil {
		return out, err
	}
	if out.valueType.Name != "date" {
		return out, ErrContextTreeUnavailable
	}
	var payload contextOptionalPayload
	cached := false
	if components != 0 {
		integer, present, e := f.components(ctx, components)
		if e != nil {
			return out, e
		}
		if present {
			if integer < 0 {
				return out, ErrContextTreeUnavailable
			}
			payload, err = f.formatObservation(ctx, value, contextDatePolicy(integer))
			cached = true
		}
	}
	if !cached {
		member := func(keys []string) bool {
			for _, key := range keys {
				if key == "AXDateTimeComponents" {
					return true
				}
			}
			return false
		}
		allowed := p.qPresent && !member(p.q) || !p.qPresent && len(p.p) == 0 || member(p.p)
		if allowed {
			payload, err = captureContextDateObservationWithStatus(ctx, ref, value, lib, a.dateCopy, func(status int32) bool {
				return status == 0 || status == int32(contextAXNoValue) || status == int32(contextAXAttributeUnsupported)
			})
		} else {
			payload, err = f.formatObservation(ctx, value, 2)
		}
	}
	if err != nil {
		return out, err
	}
	if err = a.lease.reserve(ctx, &a.lease.text, len(payload.text), a.lease.limits.maxTextBytes); err != nil {
		return out, err
	}
	out.text = payload.text
	out.observation.payload = payload
	out.observation.boolean = contextOptionalBool{status: scalarObserved}
	return out, err
}
