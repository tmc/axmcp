package appstate

import (
	"context"
	cf "github.com/tmc/apple/corefoundation"
	"runtime"
)

// stringValue uses the complete CF string, including embedded NULs. Raw-row
// first-NUL projection is a separate constructor operation.
func (a *nativeBatchAcquire) stringValue(ctx context.Context, raw uintptr) (contextOptionalPayload, error) {
	l := a.lease
	if err := l.spend(ctx, 5); err != nil {
		return contextOptionalPayload{}, err
	}
	if raw == 0 {
		return contextOptionalPayload{}, ErrContextTreeUnavailable
	}
	kind := a.cf.typeID(raw)
	if err := l.check(ctx); err != nil {
		return contextOptionalPayload{}, err
	}
	stringType := a.cf.stringType()
	if err := l.check(ctx); err != nil {
		return contextOptionalPayload{}, err
	}
	if kind != stringType {
		ordinary, err := a.ordinary(ctx, raw, kind)
		if err != nil {
			return contextOptionalPayload{}, err
		}
		if !ordinary {
			return contextOptionalPayload{}, ErrContextTreeUnavailable
		}
		return contextOptionalPayload{status: scalarObserved}, l.check(ctx)
	}
	n := a.cf.stringLength(raw)
	if err := l.check(ctx); err != nil {
		return contextOptionalPayload{}, err
	}
	if n < 0 || n > l.limits.maxTextBytes {
		return contextOptionalPayload{}, ErrCaptureResourceLimit
	}
	if err := l.spend(ctx, n+1); err != nil {
		return contextOptionalPayload{}, err
	}
	var used int
	converted := a.cf.stringBytes(raw, cf.CFRange{Length: n}, 0x08000100, 0, false, nil, 0, &used)
	if err := l.check(ctx); err != nil {
		return contextOptionalPayload{}, err
	}
	if converted != n || used < 0 || used > l.limits.maxTextBytes {
		return contextOptionalPayload{}, ErrContextTreeUnavailable
	}
	// Both temporary bytes and immutable string storage are genuine allocations.
	if err := l.reserve(ctx, &l.text, used, l.limits.maxTextBytes); err != nil {
		return contextOptionalPayload{}, err
	}
	if err := l.reserve(ctx, &l.text, used, l.limits.maxTextBytes); err != nil {
		return contextOptionalPayload{}, err
	}
	if err := l.spend(ctx, n+used+1); err != nil {
		return contextOptionalPayload{}, err
	}
	b := make([]byte, used)
	var ptr *byte
	if len(b) > 0 {
		ptr = &b[0]
	}
	actual := 0
	converted = a.cf.stringBytes(raw, cf.CFRange{Length: n}, 0x08000100, 0, false, ptr, len(b), &actual)
	runtime.KeepAlive(b)
	if err := l.check(ctx); err != nil {
		return contextOptionalPayload{}, err
	}
	if converted != n || actual != used {
		return contextOptionalPayload{}, ErrContextTreeUnavailable
	}
	return contextOptionalPayload{text: string(b), present: true, status: scalarObserved}, nil
}

// ordinary positively qualifies finite supported cast failures. An arbitrary
// object sharing neither the checked CF type nor its admitted class is unknown.
func (a *nativeBatchAcquire) ordinary(ctx context.Context, raw, kind uintptr) (bool, error) {
	l := a.lease
	s := a.adapter.functions.scalar
	if err := l.spend(ctx, 16); err != nil {
		return false, err
	}
	p, err := a.placeholder.classify(ctx, raw, l.spend)
	if err != nil {
		return false, err
	}
	if p.kind != contextPlaceholderUnavailable {
		return true, l.check(ctx)
	}
	switch kind {
	case s.booleanType(), s.stringType(), s.dateType(), s.urlType(), s.dataType():
		return true, l.check(ctx)
	case s.numberType():
		// The checked ordinary-number oracle may create nine bounded exemplars.
		if err := l.reserve(ctx, &l.refs, 9, l.limits.maxOwnedRefs); err != nil {
			return false, err
		}
		if err := l.spend(ctx, 64); err != nil {
			return false, err
		}
		return s.ordinaryNumber(ctx, raw)
	}
	return false, l.check(ctx)
}

func (a *nativeBatchAcquire) decode(ctx context.Context, entries []nativeAXBatchEntry) (map[string]nativeAcquireFact, error) {
	l := a.lease
	if err := l.reserve(ctx, &l.budget.temporaryNodes, len(entries)+len(nativeBatchOrdinaryKeys)+len(nativeBatchExtraKeys)+1, l.budget.limits.maxTemporaryNodes); err != nil {
		return nil, err
	}
	if err := l.spend(ctx, len(entries)+1); err != nil {
		return nil, err
	}
	facts := make(map[string]nativeAcquireFact, len(entries)+len(nativeBatchOrdinaryKeys)+len(nativeBatchExtraKeys)+1)
	// These absent keys are qualified by the exact request/position record, not
	// inferred from a raw zero. Empty D still gives source default getters.
	for _, keys := range [][]string{nativeBatchOrdinaryKeys[:], nativeBatchExtraKeys[:]} {
		for _, k := range keys {
			if err := l.spend(ctx, len(k)+1); err != nil {
				return nil, err
			}
			facts[k] = nativeAcquireAbsent()
		}
	}
	for _, e := range entries {
		if err := l.spend(ctx, len(e.key)+1); err != nil {
			return nil, err
		}
		if !e.admitted {
			facts[e.key] = nativeAcquireAbsent()
			continue
		}
		fact := nativeAcquireAbsent()
		fact.queried = true
		if err := l.spend(ctx, 8); err != nil {
			return nil, err
		}
		kind := a.cf.typeID(e.raw)
		switch e.key {
		case "AXRole", "AXSubrole", "AXRoleDescription", "AXTitle", "AXDescription", "AXValueDescription", "AXPlaceholderValue", "AXHelp", "AXIdentifier":
			var err error
			fact.text, err = a.stringValue(ctx, e.raw)
			if err != nil {
				return nil, err
			}
		case "AXSelected", "AXFocused", "AXEnabled", "AXDisclosing":
			placeholder, err := a.placeholder.classify(ctx, e.raw, l.spend)
			if err != nil {
				return nil, err
			}
			if placeholder.kind != contextPlaceholderUnavailable {
				facts[e.key] = fact
				continue
			}
			ordinary, err := a.ordinary(ctx, e.raw, kind)
			if err != nil {
				return nil, err
			}
			if !ordinary {
				return nil, ErrContextTreeUnavailable
			}
			fact.boolean, err = a.adapter.functions.scalar.boolean(ctx, e.raw)
			if err != nil {
				return nil, err
			}
			if fact.boolean.status != scalarObserved {
				return nil, ErrContextTreeUnavailable
			}
		case "AXTraits":
			placeholder, err := a.placeholder.classify(ctx, e.raw, l.spend)
			if err != nil {
				return nil, err
			}
			if placeholder.kind != contextPlaceholderUnavailable {
				facts[e.key] = fact
				continue
			}
			ordinary, err := a.ordinary(ctx, e.raw, kind)
			if err != nil {
				return nil, err
			}
			if !ordinary {
				return nil, ErrContextTreeUnavailable
			}
			fact.unsigned, err = a.unsigned.unsigned(ctx, e.raw)
			if err != nil {
				return nil, err
			}
			if fact.unsigned.status != scalarObserved {
				return nil, ErrContextTreeUnavailable
			}
		}
		facts[e.key] = fact
	}
	// AXValue is decoded only after the same D's role and subrole are known.
	if err := l.spend(ctx, len("AXRole")+len("AXSubrole")+2); err != nil {
		return nil, err
	}
	role, subrole := facts["AXRole"].text.text, facts["AXSubrole"].text.text
	for _, e := range entries {
		if err := l.spend(ctx, len(e.key)+1); err != nil {
			return nil, err
		}
		if e.key != "AXValue" || !e.admitted {
			continue
		}
		f := facts[e.key]
		var err error
		if err = l.spend(ctx, len(role)+len(subrole)+16); err != nil {
			return nil, err
		}
		f.scalar.valueType, err = a.valueType.classify(ctx, e.raw, role, subrole)
		if err != nil {
			return nil, err
		}
		kind := a.cf.typeID(e.raw)
		s := a.adapter.functions.scalar
		if kind == s.dateType() {
			f.date = true
			facts[e.key] = f
			continue
		}
		p, err := a.placeholder.classify(ctx, e.raw, l.spend)
		if err != nil {
			return nil, err
		}
		if p.kind != contextPlaceholderUnavailable {
			facts[e.key] = f
			continue
		}
		ordinary, err := a.ordinary(ctx, e.raw, kind)
		if err != nil {
			return nil, err
		}
		if !ordinary {
			return nil, ErrContextTreeUnavailable
		}
		switch kind {
		case s.stringType():
			f.scalar.observation.payload, err = a.stringValue(ctx, e.raw)
		case s.booleanType():
			text := "off"
			if s.booleanValue(e.raw) {
				text = "on"
			}
			f.scalar.observation.payload = contextOptionalPayload{text: text, present: true, status: scalarObserved}
		case s.numberType():
			if f.scalar.valueType.Name == "boolean" {
				return nil, ErrContextTreeUnavailable
			}
			if err = l.spend(ctx, 4); err != nil {
				return nil, err
			}
			pool := a.adapter.functions.poolPush()
			text := a.adapter.functions.object(e.raw, a.numberString)
			f.scalar.observation.payload, err = a.stringValue(ctx, text)
			a.adapter.functions.poolPop(pool)
			if err != nil {
				return nil, err
			}
			f.scalar.floating = s.numberFloat(e.raw)
		}
		if err != nil {
			return nil, err
		}
		f.scalar.text = f.scalar.observation.payload.text
		f.scalar.observation.boolean, err = s.boolean(ctx, e.raw)
		if err != nil {
			return nil, err
		}
		facts[e.key] = f
	}
	return facts, l.check(ctx)
}
