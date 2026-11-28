package appstate

import (
	"context"
	"runtime"
	"unsafe"
)

var nativeBatchOrdinaryKeys = [...]string{
	"AXRole", "AXSubrole", "AXRoleDescription", "AXTitle", "AXDescription", "AXValue",
	"AXValueDescription", "AXPlaceholderValue", "AXNumberOfCharacters", "AXHelp", "AXIdentifier",
	"AXSelected", "AXFocused", "AXEnabled", "AXDisclosing", "AXURL", "AXTraits",
	"AXServesAsTitleForUIElements", "AXRowIndexRange", "AXColumnIndexRange",
}
var nativeBatchExtraKeys = [...]string{"AXVisibleRows", "AXVisibleChildren", "AXSelectedRows", "AXSelectedCells", "AXSelectedChildren"}

type nativeBatchSource uint8

const (
	nativeBatchEmptyRequest nativeBatchSource = iota
	nativeBatchPublicFailedEmpty
	nativeBatchExecuted
)

type nativeBatchCall struct {
	source                                nativeBatchSource
	performed, statusKnown, outputPresent bool
	status                                int32
}

// selectRequest preserves our deterministic positional order. Native uses Set
// iteration order. This local order is an explicit known query-order divergence.
func (a *nativeBatchAcquire) selectRequest(ctx context.Context, p []string, special bool) ([]string, error) {
	l := a.lease
	if err := l.spend(ctx, len(p)+1); err != nil {
		return nil, err
	}
	if err := l.reserve(ctx, &l.budget.temporaryNodes, len(p), l.budget.limits.maxTemporaryNodes); err != nil {
		return nil, err
	}
	supported := make(map[string]bool, len(p))
	for _, k := range p {
		if err := l.spend(ctx, len(k)+1); err != nil {
			return nil, err
		}
		if supported[k] {
			return nil, ErrContextTreeUnavailable
		}
		supported[k] = true
	}
	if err := l.reserve(ctx, &l.budget.temporaryNodes, len(nativeBatchOrdinaryKeys)+len(nativeBatchExtraKeys)+1, l.budget.limits.maxTemporaryNodes); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(nativeBatchOrdinaryKeys)+len(nativeBatchExtraKeys)+1)
	add := func(k string) error {
		if err := l.spend(ctx, len(k)+1); err != nil {
			return err
		}
		if supported[k] {
			if err := l.reserve(ctx, &l.text, len(k), l.limits.maxTextBytes); err != nil {
				return err
			}
			out = append(out, k)
		}
		return nil
	}
	for _, k := range nativeBatchOrdinaryKeys {
		if err := add(k); err != nil {
			return nil, err
		}
	}
	if special {
		if err := add("AXDOMClassList"); err != nil {
			return nil, err
		}
	}
	for _, k := range nativeBatchExtraKeys {
		if err := add(k); err != nil {
			return nil, err
		}
	}
	return out, l.check(ctx)
}

func (a *nativeBatchAcquire) key(ctx context.Context, s string) (uintptr, error) {
	l := a.lease
	if err := l.spend(ctx, len(s)+1); err != nil {
		return 0, err
	}
	if err := l.reserve(ctx, &l.text, len(s), l.limits.maxTextBytes); err != nil {
		return 0, err
	}
	if err := l.reserve(ctx, &l.refs, 1, l.limits.maxOwnedRefs); err != nil {
		return 0, err
	}
	b := []byte(s)
	var ptr *byte
	if len(b) > 0 {
		ptr = &b[0]
	}
	raw := a.cf.stringCreate(0, ptr, len(b), 0x08000100, false)
	runtime.KeepAlive(b)
	if raw == 0 {
		return 0, ErrContextTreeUnavailable
	}
	if err := l.check(ctx); err != nil {
		a.cf.release(raw)
		return 0, err
	}
	return raw, nil
}

// copyMultiple owns the request keys, request array, and copied output locally.
// Normalization retains admitted elements separately before the output closes.
func (a *nativeBatchAcquire) copyMultiple(ctx context.Context, ref uintptr, request []string) (result *nativeAXBatchResult, call nativeBatchCall, err error) {
	if len(request) == 0 {
		return nil, nativeBatchCall{source: nativeBatchEmptyRequest}, a.lease.check(ctx)
	}
	l := a.lease
	if err = l.spend(ctx, len(request)+1); err != nil {
		return
	}
	if err = l.reserve(ctx, &l.budget.temporaryNodes, len(request), l.budget.limits.maxTemporaryNodes); err != nil {
		return
	}
	keys := make([]uintptr, 0, len(request))
	defer func() {
		for i := len(keys) - 1; i >= 0; i-- {
			a.cf.release(keys[i])
		}
	}()
	for _, k := range request {
		raw, e := a.key(ctx, k)
		if e != nil {
			return nil, call, e
		}
		keys = append(keys, raw)
	}
	if err = l.reserve(ctx, &l.refs, 2, l.limits.maxOwnedRefs); err != nil {
		return
	}
	array := a.cf.arrayCreate(0, unsafe.Pointer(&keys[0]), len(keys), nil)
	if array == 0 {
		return nil, call, ErrContextTreeUnavailable
	}
	defer a.cf.release(array)
	runtime.KeepAlive(keys)
	if err = a.adapter.ax(ctx, ref); err != nil {
		return
	}
	var output uintptr
	call.performed, call.statusKnown = true, true
	call.status = a.ax.multiple(ref, array, 0, &output)
	call.outputPresent = output != 0
	if output != 0 {
		defer a.cf.release(output)
	}
	if err = l.check(ctx); err != nil {
		return
	}
	if call.status != 0 || output == 0 {
		call.source = nativeBatchPublicFailedEmpty
		return
	}
	call.source = nativeBatchExecuted
	normalized, e := nativeNormalizeBatch(ctx, l, request, output, a.cf, a.ax)
	if e != nil {
		return nil, call, e
	}
	return &normalized, call, nil
}

func (a *nativeBatchAcquire) supported(ctx context.Context, ref uintptr) ([]string, error) {
	if err := a.lease.reserve(ctx, &a.lease.refs, 1, a.lease.limits.maxOwnedRefs); err != nil {
		return nil, err
	}
	if err := a.adapter.ax(ctx, ref); err != nil {
		return nil, err
	}
	var raw uintptr
	status := a.ax.names(ref, &raw)
	if raw != 0 {
		defer a.cf.release(raw)
	}
	if err := a.lease.check(ctx); err != nil {
		return nil, err
	}
	if status != 0 || raw == 0 {
		return nil, ErrContextTreeUnavailable
	}
	if err := a.lease.spend(ctx, 3); err != nil {
		return nil, err
	}
	if a.cf.typeID(raw) != a.cf.arrayType() {
		return nil, ErrContextTreeUnavailable
	}
	n := a.cf.arrayCount(raw)
	if n < 0 || n > a.lease.limits.maxKeyEntries {
		return nil, ErrCaptureResourceLimit
	}
	if err := a.lease.reserve(ctx, &a.lease.budget.temporaryNodes, n*2, a.lease.budget.limits.maxTemporaryNodes); err != nil {
		return nil, err
	}
	if err := a.lease.spend(ctx, n+1); err != nil {
		return nil, err
	}
	out := make([]string, 0, n)
	seen := make(map[string]bool, n)
	for i := 0; i < n; i++ {
		if err := a.lease.spend(ctx, 1); err != nil {
			return nil, err
		}
		value := a.cf.arrayValue(raw, i)
		text, err := a.stringValue(ctx, value)
		if err != nil {
			return nil, err
		}
		if !text.present {
			return nil, ErrContextTreeUnavailable
		}
		if err := a.lease.spend(ctx, len(text.text)+1); err != nil {
			return nil, err
		}
		if !seen[text.text] {
			seen[text.text] = true
			out = append(out, text.text)
		}
	}
	return out, a.lease.check(ctx)
}
func (a *nativeBatchAcquire) special(ctx context.Context, ref uintptr, p []string) (bool, error) {
	supported := false
	for _, k := range p {
		if err := a.lease.spend(ctx, len(k)+len("AXDOMClassList")+1); err != nil {
			return false, err
		}
		if k == "AXDOMClassList" {
			supported = true
			break
		}
	}
	if !supported {
		return false, nil
	}
	if err := a.adapter.ax(ctx, ref); err != nil {
		return false, err
	}
	var pid int32
	status := a.ax.pid(ref, &pid)
	if err := a.lease.check(ctx); err != nil {
		return false, err
	}
	if status != 0 {
		return false, nil
	}
	if err := a.lease.spend(ctx, 4); err != nil {
		return false, err
	}
	f := a.adapter.functions
	pool := f.poolPush()
	defer f.poolPop(pool)
	app := f.pidObject(f.applicationClass, f.application, pid)
	if err := a.lease.check(ctx); err != nil {
		return false, err
	}
	if app == 0 {
		return false, nil
	}
	bundle := f.object(app, a.bundleID)
	if err := a.lease.check(ctx); err != nil {
		return false, err
	}
	if bundle == 0 {
		return false, nil
	}
	s, err := a.stringValue(ctx, bundle)
	if err != nil {
		return false, err
	}
	if !s.present {
		return false, nil
	}
	first, err := a.lease.textFacts(ctx, s.text)
	if err != nil {
		return false, err
	}
	second, err := a.lease.textFacts(ctx, "com.kishanbagaria.jack")
	if err != nil {
		return false, err
	}
	return a.lease.textEqual(ctx, first, second)
}

// Privacy preflight is an explicit safe divergence from native's batch order.
// It never manufactures D facts and never reads AXValue. A forbidden selected
// key rejects the whole candidate rather than deleting that request position.
type nativeBatchPreflight struct{ role, subrole contextOptionalPayload }

func (a *nativeBatchAcquire) privacy(ctx context.Context, ref uintptr, request []string) (pre nativeBatchPreflight, err error) {
	relevant := false
	for _, k := range request {
		if err := a.lease.spend(ctx, len(k)+1); err != nil {
			return pre, err
		}
		switch k {
		case "AXValue", "AXURL", "AXHelp", "AXValueDescription", "AXPlaceholderValue":
			relevant = true
		}
	}
	if !relevant {
		return pre, nil
	}
	read := func(name string) (contextOptionalPayload, error) {
		key, err := a.key(ctx, name)
		if err != nil {
			return contextOptionalPayload{}, err
		}
		defer a.cf.release(key)
		if err = a.lease.reserve(ctx, &a.lease.refs, 1, a.lease.limits.maxOwnedRefs); err != nil {
			return contextOptionalPayload{}, err
		}
		if err = a.adapter.ax(ctx, ref); err != nil {
			return contextOptionalPayload{}, err
		}
		var value uintptr
		status := a.ax.value(ref, key, &value)
		if value != 0 {
			defer a.cf.release(value)
		}
		if err = a.lease.check(ctx); err != nil {
			return contextOptionalPayload{}, err
		}
		if status == int32(contextAXNoValue) || status == int32(contextAXAttributeUnsupported) || status == 0 && value == 0 {
			return contextOptionalPayload{}, nil
		}
		if status != 0 {
			return contextOptionalPayload{}, ErrContextTreeUnavailable
		}
		text, err := a.stringValue(ctx, value)
		if err != nil {
			return contextOptionalPayload{}, err
		}
		return text, nil
	}
	pre.role, err = read("AXRole")
	if err != nil {
		return pre, err
	}
	pre.subrole, err = read("AXSubrole")
	if err != nil {
		return pre, err
	}
	role, subrole := pre.role.text, pre.subrole.text
	if err = a.lease.spend(ctx, len(role)+len(subrole)+1); err != nil {
		return pre, err
	}
	secure := role == "AXSecureTextField" || subrole == "AXSecureTextField"
	for _, k := range request {
		if err = a.lease.spend(ctx, len(k)+len(role)+len(subrole)+1); err != nil {
			return pre, err
		}
		switch k {
		case "AXValue":
			if !nativeAcquireValueAllowed(role, subrole) {
				return pre, ErrContextTreeUnavailable
			}
		case "AXURL":
			if secure || role != "AXLink" && role != "AXWebArea" {
				return pre, ErrContextTreeUnavailable
			}
		case "AXHelp", "AXValueDescription", "AXPlaceholderValue":
			if secure && role != "AXSecureTextField" && subrole != "AXSecureTextField" {
				return pre, ErrContextTreeUnavailable
			}
		}
	}
	return pre, a.lease.check(ctx)
}
