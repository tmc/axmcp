package appstate

import (
	"context"
	"errors"
)

// These observations belong to one supplied receiver and producer. Missing keys
// differ from present keys whose qualified conversion produced nil.
type contextPruneBool struct {
	keyPresent  bool
	value       contextOptionalBool
	sourceError bool
}
type contextPruneTraits struct {
	keyPresent  bool
	value       contextOptionalUnsigned
	sourceError bool
}
type contextPruneProducer uint8

const (
	contextPruneFresh contextPruneProducer = iota + 1
	contextPruneCached
)

type contextPruneSnapshot struct {
	receiver                               uintptr
	producer                               contextPruneProducer
	status                                 scalarObservationStatus
	p, q                                   []string // nil Q is absent; an empty nonnil Q is present.
	role                                   contextOptionalPayload
	focused, selected, disclosing, enabled contextPruneBool
	traits                                 contextPruneTraits
}
type contextPruneSourceOutcome uint8

const (
	contextPruneSuccess contextPruneSourceOutcome = iota + 1
	contextPruneSourceThrow
)

type contextPruneFlags struct {
	focused, selected, disclosing, focusable, selectable bool
	qualified                                            bool
}

// Callback implementations must account their native calls against the same
// acquisition deadline. In hook mode the reader reserves one query before each
// callback; the callback funds its timeout setter separately and executes only
// that reserved query. The reader never renews a deadline or reads AXValue.
type contextPruneReads struct {
	supported func(context.Context, uintptr) ([]string, error)
	settable  func(context.Context, uintptr, string) (bool, contextPruneSourceOutcome, error)
	traits    func(context.Context, uintptr) (contextOptionalUnsigned, error)
}
type contextPruneWork struct {
	remaining int
	calls     int
	spendHook func(context.Context, int) error
	callHook  func(context.Context) error
}

var errContextPruneUnavailable = errors.New("prune state unavailable")

// Hook mode uses the owning lease; local mode preserves standalone bounds.
func (w *contextPruneWork) hooked() (bool, error) {
	if w == nil {
		return false, errContextPruneUnavailable
	}
	hooked := w.spendHook != nil || w.callHook != nil
	if hooked && (w.spendHook == nil || w.callHook == nil || w.remaining != 0 || w.calls != 0) {
		return false, errContextPruneUnavailable
	}
	return hooked, nil
}
func (w *contextPruneWork) spend(ctx context.Context, n int) error {
	if ctx == nil {
		return errContextPruneUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	hooked, err := w.hooked()
	if err != nil {
		return err
	}
	if n < 0 {
		return errContextPruneUnavailable
	}
	if hooked {
		return w.spendHook(ctx, n)
	}
	if w.remaining < n {
		return errContextPruneUnavailable
	}
	w.remaining -= n
	return nil
}
func (w *contextPruneWork) call(ctx context.Context) error {
	if err := w.spend(ctx, 1); err != nil {
		return err
	}
	hooked, err := w.hooked()
	if err != nil {
		return err
	}
	if hooked {
		return w.callHook(ctx)
	}
	if w.calls <= 0 {
		return errContextPruneUnavailable
	}
	w.calls--
	return nil
}
func contextPruneKeys(ctx context.Context, keys []string, w *contextPruneWork) error {
	if len(keys) > 4096 {
		return errContextPruneUnavailable
	}
	for _, k := range keys {
		if len(k) == 0 || len(k) > 1024 {
			return errContextPruneUnavailable
		}
		if err := w.spend(ctx, len(k)+1); err != nil {
			return err
		}
	}
	return ctx.Err()
}
func contextPruneMember(ctx context.Context, keys []string, key string, w *contextPruneWork) (bool, error) {
	for _, k := range keys {
		if err := w.spend(ctx, len(k)+1); err != nil {
			return false, err
		}
		if k == key {
			return true, ctx.Err()
		}
	}
	return false, ctx.Err()
}
func contextPruneCachedBool(b contextPruneBool, fallback bool) (bool, error) {
	if !contextPruneBoolValid(b) {
		return false, errContextPruneUnavailable
	}
	if !b.keyPresent || b.sourceError {
		return fallback, nil
	}
	if b.value.status != scalarObserved {
		return false, errContextPruneUnavailable
	}
	if !b.value.present {
		return fallback, nil
	}
	return b.value.value, nil
}

func contextPruneBoolValid(b contextPruneBool) bool {
	v := b.value
	return v.status <= scalarInvalid && (!v.value || v.present) &&
		(v.status == scalarObserved || !v.present && !v.value) &&
		(!b.sourceError || b.keyPresent && !v.present) &&
		(b.keyPresent || !v.present)
}

func contextPruneUnsignedValid(v contextOptionalUnsigned) bool {
	return v.status <= scalarInvalid && (v.present || v.value == 0) &&
		(v.status == scalarObserved || !v.present && v.value == 0)
}

func readContextPruneState(ctx context.Context, s contextPruneSnapshot, r contextPruneReads, w *contextPruneWork) (flags contextPruneFlags, err error) {
	if ctx == nil {
		return flags, errContextPruneUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			err = e
		}
		if err != nil {
			flags = contextPruneFlags{}
		}
	}()
	if err = ctx.Err(); err != nil {
		return
	}
	if s.receiver == 0 || s.status != scalarObserved || (s.producer != contextPruneFresh && s.producer != contextPruneCached) || s.role.status != scalarObserved {
		return flags, errContextPruneUnavailable
	}
	if s.producer == contextPruneFresh && s.q != nil {
		return flags, errContextPruneUnavailable
	}
	for _, b := range []contextPruneBool{s.focused, s.selected, s.disclosing, s.enabled} {
		if !contextPruneBoolValid(b) {
			return flags, errContextPruneUnavailable
		}
	}
	if !contextPruneUnsignedValid(s.traits.value) ||
		!s.traits.keyPresent && (s.traits.value.present || s.traits.sourceError) ||
		s.traits.sourceError && s.traits.value.present {
		return flags, errContextPruneUnavailable
	}
	if len(s.role.text) > 1024 || !s.role.present && s.role.text != "" {
		return flags, errContextPruneUnavailable
	}
	if err = w.spend(ctx, len(s.role.text)+1); err != nil {
		return
	}
	if err = contextPruneKeys(ctx, s.p, w); err != nil {
		return
	}
	if err = contextPruneKeys(ctx, s.q, w); err != nil {
		return
	}
	if flags.focused, err = contextPruneCachedBool(s.focused, false); err != nil {
		return
	}
	if flags.disclosing, err = contextPruneCachedBool(s.disclosing, false); err != nil {
		return
	}
	if s.selected.keyPresent {
		if flags.selected, err = contextPruneCachedBool(s.selected, false); err != nil {
			return
		}
	} else {
		var traits contextOptionalUnsigned
		traits, err = contextPruneReadTraits(ctx, s, r, w)
		if err != nil {
			return
		}
		flags.selected = traits.present && traits.value&(1<<3) != 0
	}
	if s.role.text != "AXMenuItem" && s.role.text != "AXMenuBarItem" {
		flags.selectable, err = contextPruneSettable(ctx, s, r, w, "AXSelected", false)
		if err != nil {
			return
		}
	}
	textual := s.role.text == "AXTextArea" || s.role.text == "AXTextField" || s.role.text == "AXDateTimeArea"
	flags.focusable, err = contextPruneSettable(ctx, s, r, w, "AXFocused", textual)
	if err != nil {
		return
	}
	flags.qualified = true
	return
}
func contextPruneEligible(ctx context.Context, s contextPruneSnapshot, r contextPruneReads, w *contextPruneWork, key string) (bool, error) {
	inQ, err := contextPruneMember(ctx, s.q, key, w)
	if err != nil {
		return false, err
	}
	if s.q == nil || inQ {
		return contextPruneMember(ctx, s.p, key, w)
	}
	if r.supported == nil {
		return false, errContextPruneUnavailable
	}
	if err := w.call(ctx); err != nil {
		return false, err
	}
	p, err := r.supported(ctx, s.receiver)
	if e := ctx.Err(); e != nil {
		return false, e
	}
	if err != nil {
		return false, err
	}
	if err := contextPruneKeys(ctx, p, w); err != nil {
		return false, err
	}
	return contextPruneMember(ctx, p, key, w)
}
func contextPruneSettable(ctx context.Context, s contextPruneSnapshot, r contextPruneReads, w *contextPruneWork, key string, textual bool) (bool, error) {
	eligible, err := contextPruneEligible(ctx, s, r, w, key)
	if err != nil || !eligible {
		return false, err
	}
	if r.settable == nil {
		return false, errContextPruneUnavailable
	}
	if err := w.call(ctx); err != nil {
		return false, err
	}
	b, outcome, err := r.settable(ctx, s.receiver, key)
	if e := ctx.Err(); e != nil {
		return false, e
	}
	if err != nil {
		return false, err
	}
	switch outcome {
	case contextPruneSuccess:
		return b, nil
	case contextPruneSourceThrow:
		if textual {
			return contextPruneCachedBool(s.enabled, true)
		}
		return false, nil
	default:
		return false, errContextPruneUnavailable
	}
}
func contextPruneReadTraits(ctx context.Context, s contextPruneSnapshot, r contextPruneReads, w *contextPruneWork) (contextOptionalUnsigned, error) {
	absent := contextOptionalUnsigned{status: scalarObserved}
	if s.traits.keyPresent && !s.traits.sourceError {
		if s.traits.value.status != scalarObserved {
			return contextOptionalUnsigned{}, errContextPruneUnavailable
		}
		if s.traits.value.present {
			return s.traits.value, nil
		}
	}
	inQ, err := contextPruneMember(ctx, s.q, "AXTraits", w)
	if err != nil {
		return contextOptionalUnsigned{}, err
	}
	if s.q != nil && inQ || s.q == nil && len(s.p) != 0 {
		inP, err := contextPruneMember(ctx, s.p, "AXTraits", w)
		if err != nil {
			return contextOptionalUnsigned{}, err
		}
		if !inP {
			return absent, nil
		}
	}
	if r.traits == nil {
		return contextOptionalUnsigned{}, errContextPruneUnavailable
	}
	if err := w.call(ctx); err != nil {
		return contextOptionalUnsigned{}, err
	}
	v, err := r.traits(ctx, s.receiver)
	if e := ctx.Err(); e != nil {
		return contextOptionalUnsigned{}, e
	}
	if err != nil {
		return contextOptionalUnsigned{}, err
	}
	if !contextPruneUnsignedValid(v) || v.status != scalarObserved {
		return contextOptionalUnsigned{}, errContextPruneUnavailable
	}
	return v, nil
}
