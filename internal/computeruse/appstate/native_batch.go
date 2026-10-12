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

// The result owns every admitted raw reference until released or transferred.
// It borrows neither its input array nor that array's storage.
type nativeAXBatchResult struct {
	entries []nativeAXBatchEntry
	release func(uintptr)
}

func (r *nativeAXBatchResult) close() {
	if r == nil || r.release == nil {
		return
	}
	for i := len(r.entries) - 1; i >= 0; i-- {
		if r.entries[i].raw != 0 {
			r.release(r.entries[i].raw)
		}
	}
	r.entries = nil
	r.release = nil
}

// nativeNormalizeBatch borrows a successful CopyMultiple result. Its caller
// owns the copied array, including on AX errors, and supplies the same lease
// used to admit and fund the query. This function performs no AX queries and
// does not publish P, D, Q, facts, or transactions. Caller order is preserved.
// Transient references and request work consume cumulative lease limits;
// future ownership transfer must not reserve these references a second time.
func nativeNormalizeBatch(ctx context.Context, l *nativeLease, requested []string, array uintptr, cf *contextTitleFunctions, ax *nativeAXFunctions) (out nativeAXBatchResult, err error) {
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			out.close()
		}
	}()
	if err = l.check(ctx); err != nil {
		return
	}
	if cf == nil || ax == nil || cf.typeID == nil || cf.arrayType == nil || cf.arrayCount == nil || cf.arrayValue == nil || ax.valueType == nil || ax.valueKind == nil || ax.valueError == nil || l.f.retain == nil || l.f.release == nil || array == 0 {
		return out, ErrContextTreeUnavailable
	}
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
	if err = l.spend(ctx, 1); err != nil {
		return
	}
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
	if count < 0 || count != len(requested) {
		return out, ErrContextTreeUnavailable
	}
	if err = l.reserve(ctx, &l.entries, count, l.limits.maxProducerEntries); err != nil {
		return
	}
	valueType := ax.valueType()
	if err = l.check(ctx); err != nil {
		return
	}
	if valueType == 0 {
		return out, ErrContextTreeUnavailable
	}
	out.release = l.f.release
	out.entries = make([]nativeAXBatchEntry, 0, count)
	for i, key := range requested {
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
		entry := nativeAXBatchEntry{key: key, index: i, admitted: true}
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
			if entry.valueKind == 5 { // kAXValueAXErrorType
				entry.errorPresent = true
				ok := ax.valueError(raw, 5, &entry.embeddedError)
				if err = l.check(ctx); err != nil {
					return
				}
				// Native ignores this Boolean after initializing error=0. We
				// reject a failed extraction instead of inventing success.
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
		}
		// Append before the cancellation guard so a late retain is released.
		out.entries = append(out.entries, entry)
		if err = l.check(ctx); err != nil {
			return
		}
	}
	return
}
