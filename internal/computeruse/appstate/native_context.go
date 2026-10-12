package appstate

import (
	"context"
	"math"
	"runtime"
	"time"

	cf "github.com/tmc/apple/corefoundation"
)

// Receiver observations name an already admitted producer in the owning lease.
// A nil transaction and zero origin mean positively observed absence.
type nativeContextReceiver struct {
	transaction *nativeLeaseTransaction
	origin      uintptr
}
type nativeContextPolicy struct {
	first, second, byte3 bool
	qualified            bool
	lease                *nativeLease
}

// These callbacks are supplied by the single checked AX table owner. They do
// not load symbols or create a competing native API table.
type nativeContextAXReads struct {
	pid         func(uintptr, *int32) int32
	count       func(uintptr, uintptr, *int) int32
	children    func(uintptr, uintptr, int, int, *uintptr) int32
	supported   func(uintptr, *uintptr) int32
	settable    func(uintptr, uintptr, *uint8) int32
	timeout     func(uintptr, float32) int32
	elementType func() uintptr
}
type nativeContextAdapter struct {
	lease          *nativeLease
	functions      *nativeContextFunctions
	defaultBackend bool
	axReads        nativeContextAXReads
}

func newNativeContextAdapter(lease *nativeLease) (*nativeContextAdapter, error) {
	if lease == nil {
		return nil, ErrContextTreeUnavailable
	}
	if err := lease.check(lease.ctx); err != nil {
		return nil, err
	}
	functions, err := loadNativeContextFunctions()
	if err != nil {
		return nil, err
	}
	ax, err := loadNativeAXFunctions()
	if err != nil {
		return nil, err
	}
	return &nativeContextAdapter{lease: lease, functions: functions, defaultBackend: true,
		axReads: nativeContextAXReads{pid: ax.pid, count: ax.count, children: ax.values,
			supported: ax.names, settable: ax.settable, timeout: ax.timeout, elementType: ax.elementType}}, nil
}

func (a *nativeContextAdapter) check(ctx context.Context) error {
	if a == nil || a.lease == nil || a.functions == nil || !a.defaultBackend {
		return ErrContextTreeUnavailable
	}
	return a.lease.check(ctx)
}
func (a *nativeContextAdapter) receiver(ctx context.Context, r nativeContextReceiver) (uintptr, nativeLeaseProducer, error) {
	if err := a.check(ctx); err != nil {
		return 0, nativeLeaseProducer{}, err
	}
	if r.transaction == nil && r.origin == 0 {
		return 0, nativeLeaseProducer{}, nil
	}
	if r.transaction == nil || r.transaction.lease != a.lease || r.origin == 0 {
		return 0, nativeLeaseProducer{}, ErrContextTreeUnavailable
	}
	p, err := r.transaction.producer(ctx, r.origin, nil)
	if err != nil {
		return 0, nativeLeaseProducer{}, err
	}
	ref, err := a.lease.receiver(ctx, r.origin)
	return ref, p, err
}

// prepareAXTimeout funds only the timeout setter. A reader callback with a
// pre-reserved query uses this method; internally funded callers use ax.
func (a *nativeContextAdapter) prepareAXTimeout(ctx context.Context, ref uintptr) error {
	if err := a.check(ctx); err != nil {
		return err
	}
	d, ok := ctx.Deadline()
	if leaseDeadline, leaseOK := a.lease.ctx.Deadline(); leaseOK && (!ok || leaseDeadline.Before(d)) {
		d, ok = leaseDeadline, true
	}
	if !ok || ref == 0 || a.axReads.timeout == nil {
		return ErrContextTreeUnavailable
	}
	if err := a.lease.spend(ctx, 1); err != nil {
		return err
	}
	if err := a.lease.authorizeAX(ctx); err != nil {
		return err
	}
	remaining := time.Until(d)
	if remaining <= 0 {
		return context.DeadlineExceeded
	}
	seconds, valid := nativeContextTimeout(remaining.Seconds())
	if !valid {
		return ErrContextTreeUnavailable
	}
	status := a.axReads.timeout(ref, seconds)
	if err := a.lease.check(ctx); err != nil {
		return err
	}
	if status != 0 {
		return ErrContextTreeUnavailable
	}
	return nil
}

func (a *nativeContextAdapter) ax(ctx context.Context, ref uintptr) error {
	if err := a.prepareAXTimeout(ctx, ref); err != nil {
		return err
	}
	if err := a.lease.spend(ctx, 1); err != nil {
		return err
	}
	return a.lease.authorizeAX(ctx)
}

// Conversion rounds down so the native timeout cannot extend the lease.
func nativeContextTimeout(remaining float64) (float32, bool) {
	seconds := float32(remaining)
	if float64(seconds) > remaining {
		seconds = math.Nextafter32(seconds, 0)
	}
	return seconds, remaining > 0 && seconds > 0 && !math.IsInf(float64(seconds), 0) && !math.IsNaN(float64(seconds))
}
func (a *nativeContextAdapter) key(ctx context.Context, text string) (uintptr, error) {
	if err := a.lease.spend(ctx, len(text)+1); err != nil {
		return 0, err
	}
	b := []byte(text)
	p := a.functions.title.stringCreate(0, &b[0], len(b), uint32(cf.KCFStringEncodingUTF8), false)
	if err := a.lease.check(ctx); err != nil {
		a.functions.title.release(p)
		return 0, err
	}
	if p == 0 {
		return 0, ErrContextTreeUnavailable
	}
	return p, nil
}
func (a *nativeContextAdapter) text(ctx context.Context, p uintptr) (string, bool, error) {
	f := a.functions.title
	if err := a.lease.spend(ctx, 1); err != nil {
		return "", false, err
	}
	if p == 0 || f.typeID(p) != f.stringType() {
		return "", false, a.lease.check(ctx)
	}
	n := f.stringLength(p)
	if n < 0 || n > a.lease.limits.maxTextBytes/4 {
		return "", false, ErrCaptureResourceLimit
	}
	if err := a.lease.reserve(ctx, &a.lease.text, n*4, a.lease.limits.maxTextBytes); err != nil {
		return "", false, err
	}
	if err := a.lease.spend(ctx, n*4+1); err != nil {
		return "", false, err
	}
	b := make([]byte, n*4+1)
	used := 0
	done := f.stringBytes(p, cf.CFRange{Location: 0, Length: n}, uint32(cf.KCFStringEncodingUTF8), 0, false, &b[0], len(b), &used)
	if err := a.lease.check(ctx); err != nil {
		return "", false, err
	}
	if done != n || used < 0 || used > len(b) {
		return "", false, ErrContextTreeUnavailable
	}
	return string(b[:used]), true, nil
}
func (a *nativeContextAdapter) array(ctx context.Context, p uintptr) (int, bool, error) {
	f := a.functions.title
	if err := a.lease.spend(ctx, 1); err != nil {
		return 0, false, err
	}
	if p == 0 || f.typeID(p) != f.arrayType() {
		return 0, false, a.lease.check(ctx)
	}
	n := f.arrayCount(p)
	if n < 0 || n > a.lease.limits.maxKeyEntries {
		return 0, false, ErrCaptureResourceLimit
	}
	return n, true, a.lease.check(ctx)
}

// bundleHTTP models the whole [[String: Any]] cast before searching, and the
// whole [String] cast for each scheme entry before testing any string.
func (a *nativeContextAdapter) bundleHTTP(ctx context.Context, p uintptr) (bool, error) {
	n, ok, err := a.array(ctx, p)
	if err != nil || !ok {
		return false, err
	}
	f := a.functions
	for i := 0; i < n; i++ {
		if err := a.lease.spend(ctx, 1); err != nil {
			return false, err
		}
		d := f.title.arrayValue(p, i)
		if d == 0 || f.title.typeID(d) != f.title.dictionaryType() {
			return false, a.lease.check(ctx)
		}
		count := f.dictionaryCount(d)
		if count < 0 || count > a.lease.limits.maxKeyEntries {
			return false, ErrCaptureResourceLimit
		}
		if err := a.lease.spend(ctx, count+1); err != nil {
			return false, err
		}
		keys := make([]uintptr, count)
		if count != 0 {
			f.dictionaryKeys(d, &keys[0], nil)
		}
		for _, k := range keys {
			if _, ok, err := a.text(ctx, k); err != nil || !ok {
				return false, err
			}
		}
	}
	key, err := a.key(ctx, "CFBundleURLSchemes")
	if err != nil {
		return false, err
	}
	defer f.title.release(key)
	for i := 0; i < n; i++ {
		if err := a.lease.spend(ctx, 1); err != nil {
			return false, err
		}
		d := f.title.arrayValue(p, i)
		schemes := f.title.dictionaryValue(d, key)
		count, ok, err := a.array(ctx, schemes)
		if err != nil {
			return false, err
		}
		if !ok {
			continue
		}
		match, valid := false, true
		for j := 0; j < count; j++ {
			text, ok, err := a.text(ctx, f.title.arrayValue(schemes, j))
			if err != nil {
				return false, err
			}
			if !ok {
				valid = false
				break
			}
			if text == "http" {
				match = true
			}
		}
		if valid && match {
			return true, a.lease.check(ctx)
		}
	}
	return false, a.lease.check(ctx)
}
func (a *nativeContextAdapter) bundleInfo(ctx context.Context, bundle uintptr, key string) (uintptr, error) {
	k, err := a.key(ctx, key)
	if err != nil {
		return 0, err
	}
	defer a.functions.title.release(k)
	if err := a.lease.spend(ctx, 1); err != nil {
		return 0, err
	}
	p := a.functions.objectArg(bundle, a.functions.info, k)
	if err := a.lease.check(ctx); err != nil {
		return 0, err
	}
	return p, nil // borrowed, within the calling native-thread pool
}
func (a *nativeContextAdapter) bundle(ctx context.Context, bundle uintptr) (bool, error) {
	p, err := a.bundleInfo(ctx, bundle, "CFBundleURLTypes")
	if err != nil {
		return false, err
	}
	yes, err := a.bundleHTTP(ctx, p)
	if err != nil || yes {
		return yes, err
	}
	for _, want := range []string{"AtomApplication", "BrowserCrApplication"} {
		p, err := a.bundleInfo(ctx, bundle, "NSPrincipalClass")
		if err != nil {
			return false, err
		}
		text, ok, err := a.text(ctx, p)
		if err != nil {
			return false, err
		}
		if ok && text == want {
			return true, a.lease.check(ctx)
		}
	}
	return false, a.lease.check(ctx)
}
func (a *nativeContextAdapter) objectKind(ctx context.Context, p, want uintptr) (bool, error) {
	if p == 0 {
		return false, a.lease.check(ctx)
	}
	for c := a.functions.scalar.objectClass(p); c != 0; c = a.functions.superclass(c) {
		if err := a.lease.spend(ctx, 1); err != nil {
			return false, err
		}
		if c == want {
			return true, a.lease.check(ctx)
		}
	}
	return false, a.lease.check(ctx)
}
func (a *nativeContextAdapter) application(ctx context.Context, ref uintptr) (bool, error) {
	f := a.functions
	if a.axReads.pid == nil {
		return false, ErrContextTreeUnavailable
	}
	if err := a.ax(ctx, ref); err != nil {
		return false, err
	}
	var pid int32
	status := a.axReads.pid(ref, &pid)
	if err := a.lease.check(ctx); err != nil {
		return false, err
	}
	if status != 0 {
		return false, nil
	}
	if err := a.lease.spend(ctx, 1); err != nil {
		return false, err
	}
	app := f.pidObject(f.applicationClass, f.application, pid)
	if ok, err := a.objectKind(ctx, app, f.applicationClass); err != nil || !ok {
		if app != 0 && err == nil {
			err = ErrContextTreeUnavailable
		}
		return false, err
	}
	if err := a.lease.spend(ctx, 1); err != nil {
		return false, err
	}
	url := f.object(app, f.bundleURL)
	if err := a.lease.check(ctx); err != nil {
		return false, err
	}
	if url == 0 {
		return false, nil
	}
	if f.scalar.typeID(url) != f.scalar.urlType() {
		return false, ErrContextTreeUnavailable
	}
	if err := a.lease.spend(ctx, 2); err != nil {
		return false, err
	}
	allocated := f.object(f.bundleClass, f.alloc)
	if allocated == 0 {
		return false, ErrContextTreeUnavailable
	}
	bundle := f.objectArg(allocated, f.initURL, url) // init consumes allocated, including nil
	if bundle == 0 {
		return false, a.lease.check(ctx)
	}
	defer f.title.release(bundle)
	if ok, err := a.objectKind(ctx, bundle, f.bundleClass); err != nil || !ok {
		if err == nil {
			err = ErrContextTreeUnavailable
		}
		return false, err
	}
	return a.bundle(ctx, bundle)
}
func (a *nativeContextAdapter) childChrome(ctx context.Context, ref uintptr) (bool, error) {
	if a.axReads.count == nil || a.axReads.children == nil || a.axReads.elementType == nil {
		return false, ErrContextTreeUnavailable
	}
	f := a.functions
	key, err := a.key(ctx, "AXChildren")
	if err != nil {
		return false, err
	}
	defer f.title.release(key)
	if err := a.ax(ctx, ref); err != nil {
		return false, err
	}
	var count int
	status := a.axReads.count(ref, key, &count)
	if err := a.lease.check(ctx); err != nil {
		return false, err
	}
	if status != 0 {
		return false, nil
	}
	if count < 0 {
		return false, ErrContextTreeUnavailable
	}
	if err := a.ax(ctx, ref); err != nil {
		return false, err
	}
	var raw uintptr
	_ = a.axReads.children(ref, key, 0, 1, &raw)
	if raw != 0 {
		defer f.title.release(raw)
	}
	if err := a.lease.check(ctx); err != nil {
		return false, err
	}
	if raw == 0 {
		return false, nil
	}
	n, ok, err := a.array(ctx, raw)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, ErrContextTreeUnavailable
	}
	if n > 1 {
		return false, ErrContextTreeUnavailable
	}
	if n == 0 {
		return false, nil
	}
	child := f.title.arrayValue(raw, 0)
	if err := a.lease.spend(ctx, 1); err != nil {
		return false, err
	}
	if child == 0 || f.title.typeID(child) != a.axReads.elementType() {
		return false, a.lease.check(ctx)
	}
	child = f.retain(child)
	if child == 0 {
		return false, ErrContextTreeUnavailable
	}
	defer f.title.release(child)
	return a.hasSupported(ctx, child, "ChromeAXNodeId")
}
func (a *nativeContextAdapter) hasSupported(ctx context.Context, ref uintptr, key string) (bool, error) {
	if a.axReads.supported == nil {
		return false, ErrContextTreeUnavailable
	}
	if err := a.ax(ctx, ref); err != nil {
		return false, err
	}
	var raw uintptr
	status := a.axReads.supported(ref, &raw)
	if raw != 0 {
		defer a.functions.title.release(raw)
	}
	if err := a.lease.check(ctx); err != nil {
		return false, err
	}
	if status != 0 || raw == 0 {
		return false, ErrContextTreeUnavailable
	}
	n, ok, err := a.array(ctx, raw)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, ErrContextTreeUnavailable
	}
	for i := 0; i < n; i++ {
		text, ok, err := a.text(ctx, a.functions.title.arrayValue(raw, i))
		if err != nil {
			return false, err
		}
		if !ok {
			return false, ErrContextTreeUnavailable
		}
		if text == key {
			return true, a.lease.check(ctx)
		}
	}
	return false, a.lease.check(ctx)
}
func (a *nativeContextAdapter) policy(ctx context.Context, r1, r2 nativeContextReceiver) (out nativeContextPolicy, err error) {
	defer func() {
		if e := a.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			out = nativeContextPolicy{}
		}
	}()
	first, _, err := a.receiver(ctx, r1)
	if err != nil {
		return out, err
	}
	second, _, err := a.receiver(ctx, r2)
	if err != nil {
		return out, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := a.functions.poolPush()
	if pool == 0 {
		return out, ErrContextTreeUnavailable
	}
	defer a.functions.poolPop(pool)
	if first != 0 {
		if out.first, err = a.application(ctx, first); err != nil {
			return out, err
		}
		if out.second, err = a.application(ctx, first); err != nil {
			return out, err
		}
		if out.second && second != 0 {
			out.byte3, err = a.childChrome(ctx, second)
			if err != nil {
				return out, err
			}
		}
	}
	out.qualified = true
	out.lease = a.lease
	return out, nil
}

// valueSettable consumes the producer's AXValue key presence, independently of
// payload conversion. It never reads AXValue or uses row.Settable/Enabled.
func (a *nativeContextAdapter) valueSettable(ctx context.Context, r nativeContextReceiver, policy nativeContextPolicy, contextType byte, role, title, subrole contextOptionalPayload) (out contextOptionalBool, err error) {
	defer func() {
		if e := a.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			out = contextOptionalBool{}
		}
	}()
	ref, p, err := a.receiver(ctx, r)
	if err != nil || ref == 0 {
		if err == nil {
			err = ErrContextTreeUnavailable
		}
		return out, err
	}
	if contextType != 2 || !policy.qualified || policy.lease != a.lease || policy.byte3 && !policy.second {
		return out, ErrContextTreeUnavailable
	}
	present := false
	for _, d := range p.d {
		if err := a.lease.spend(ctx, len(d.key)+1); err != nil {
			return out, err
		}
		if d.key == "AXValue" {
			present = true
			break
		}
	}
	out = contextOptionalBool{present: true, status: scalarObserved}
	if !present {
		return out, nil
	}
	if policy.byte3 {
		valid := func(v contextOptionalPayload) bool {
			return v.status == scalarObserved && (v.present || v.text == "") && len(v.text) <= a.lease.limits.maxTextBytes
		}
		if err := a.lease.spend(ctx, len(role.text)+1); err != nil {
			return out, err
		}
		if !valid(role) {
			return out, ErrContextTreeUnavailable
		}
		allowed := role.text == "AXComboBox" || role.text == "AXIncrementor" || role.text == "AXTextArea" || role.text == "AXTextField"
		if role.text == "AXIncrementor" {
			if err := a.lease.spend(ctx, len(subrole.text)+1); err != nil {
				return out, err
			}
			if !valid(subrole) {
				return out, ErrContextTreeUnavailable
			}
			if subrole.text == "AXDateField" || subrole.text == "AXDateTimeArea" || subrole.text == "AXTimeField" {
				allowed = false
			}
		}
		if role.text == "AXRadioButton" {
			if err := a.lease.spend(ctx, len(title.text)+1); err != nil {
				return out, err
			}
			if !valid(title) {
				return out, ErrContextTreeUnavailable
			}
			allowed = title.present && title.text == "AXTabButton"
		}
		if !allowed {
			return out, nil
		}
	}
	member := func(keys []string) (bool, error) {
		for _, key := range keys {
			if err := a.lease.spend(ctx, len(key)+1); err != nil {
				return false, err
			}
			if key == "AXValue" {
				return true, nil
			}
		}
		return false, nil
	}
	inQ, err := member(p.q)
	if err != nil {
		return out, err
	}
	allowed := false
	if !p.qPresent || inQ {
		allowed, err = member(p.p)
	} else {
		allowed, err = a.hasSupported(ctx, ref, "AXValue")
	}
	if err != nil || !allowed {
		return out, err
	}
	key, err := a.key(ctx, "AXValue")
	if err != nil {
		return out, err
	}
	defer a.functions.title.release(key)
	if a.axReads.settable == nil {
		return out, ErrContextTreeUnavailable
	}
	if err := a.ax(ctx, ref); err != nil {
		return out, err
	}
	var yes uint8
	status := a.axReads.settable(ref, key, &yes)
	if status == 0 {
		out.value = yes != 0
	}
	return out, nil
}
