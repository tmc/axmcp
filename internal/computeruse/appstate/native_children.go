package appstate

import (
	"context"
	cf "github.com/tmc/apple/corefoundation"
)

// A source observation preserves native failure separately from an empty array.
// Tokens belong to the supplied lease; source positions are never deduplicated.
type nativeChildren struct {
	origins                       []uintptr
	reported                      int64
	reportedPresent               bool
	rawCount                      int
	start, end                    int
	ranged, absent, sourceFailure bool
}
type nativeChildRect struct{ x, y, width, height float64 }
type nativeChildFunctions struct {
	prepare    func(context.Context, uintptr) error
	count      func(context.Context, uintptr, string) (int64, int32, error)
	copy       func(context.Context, uintptr, string) (uintptr, int32, error)
	subset     func(context.Context, uintptr, string, int, int) (uintptr, int32, error)
	arrayCount func(context.Context, uintptr) (int, error)
	array      func(context.Context, uintptr, int) ([]uintptr, int, error)
	rect       func(context.Context, uintptr, int) (nativeChildRect, bool, error)
}
type nativeChildReader struct {
	sourceFailures int
	lease          *nativeLease
	tx             *nativeLeaseTransaction
	fresh          nativeLeaseFreshAcquire
	f              nativeChildFunctions
}

// A supplied prepare callback owns funding inside each acquisition callback,
// after key preparation; otherwise call funds the injected query directly.
// Each native adapter funds its timeout-setting call separately and uses the
// minimum of its ctx deadline and lease.ctx deadline. No deadline is renewed.
func (r *nativeChildReader) call(ctx context.Context, ref uintptr) error {
	if r.f.prepare != nil {
		return r.f.prepare(ctx, ref)
	}
	if e := r.lease.spend(ctx, 1); e != nil {
		return e
	}
	return r.lease.authorizeAX(ctx)
}

func (r *nativeChildReader) producer(ctx context.Context, origin uintptr) (nativeLeaseProducer, error) {
	if r == nil || r.lease == nil || r.tx == nil || r.tx.lease != r.lease {
		return nativeLeaseProducer{}, ErrContextTreeUnavailable
	}
	return r.tx.producer(ctx, origin, r.fresh)
}
func (r *nativeChildReader) member(ctx context.Context, keys []string, key string) (bool, error) {
	for _, k := range keys {
		if e := r.lease.spend(ctx, len(k)+1); e != nil {
			return false, e
		}
		if k == key {
			return true, nil
		}
	}
	return false, r.lease.check(ctx)
}
func (r *nativeChildReader) supported(ctx context.Context, p nativeLeaseProducer, key string) (bool, error) {
	if p.qPresent {
		found, e := r.member(ctx, p.q, key)
		if e != nil || !found {
			return !found, e
		}
	} else if len(p.p) == 0 {
		return true, r.lease.check(ctx)
	}
	return r.member(ctx, p.p, key)
}
func (r *nativeChildReader) cached(ctx context.Context, p nativeLeaseProducer, key string) (nativeLeaseAttribute, bool, error) {
	for _, d := range p.d {
		if e := r.lease.spend(ctx, len(d.key)+1); e != nil {
			return nativeLeaseAttribute{}, false, e
		}
		if d.key == key {
			return d, true, nil
		}
	}
	return nativeLeaseAttribute{}, false, r.lease.check(ctx)
}
func (r *nativeChildReader) count(ctx context.Context, origin uintptr, p nativeLeaseProducer, key string) (int64, bool, bool, error) {
	ok, e := r.supported(ctx, p, key)
	if e != nil || !ok {
		return 0, false, false, e
	}
	d, hit, e := r.cached(ctx, p, key)
	if e != nil {
		return 0, false, false, e
	}
	if hit {
		if d.countPresent {
			return d.count, true, false, nil
		}
		if d.raw == 0 {
			return 0, true, false, nil
		}
		if r.f.arrayCount == nil {
			return 0, false, false, ErrContextTreeUnavailable
		}
		if e := r.lease.spend(ctx, 1); e != nil {
			return 0, false, false, e
		}
		n, e := r.f.arrayCount(ctx, d.raw)
		return int64(n), true, false, e
	}
	ref, e := r.lease.receiver(ctx, origin)
	if e != nil {
		return 0, false, false, e
	}
	if r.f.count == nil {
		return 0, false, false, ErrContextTreeUnavailable
	}
	if e = r.call(ctx, ref); e != nil {
		return 0, false, false, e
	}
	n, status, e := r.f.count(ctx, ref, key)
	if ce := r.lease.check(ctx); ce != nil {
		return 0, false, false, ce
	}
	if e != nil {
		return 0, false, false, e
	}
	return n, status == 0, status != 0, nil
}
func nativeChildStatus(status int32) bool { return status == 0 || status == -25212 || status == -25205 }

// array owns every Copy output before inspecting status or cancellation.
// Cache lookup precedes the support gate and never refetches a shortened hit.
func (r *nativeChildReader) array(ctx context.Context, origin uintptr, p nativeLeaseProducer, key string, limit int) (nativeChildren, error) {
	return r.readArray(ctx, origin, p, key, limit, false)
}

// fullArray follows the geometry helper: a cached range requires acquisition.
// A nonranged cached nil or conversion failure does not retry the live source.
func (r *nativeChildReader) fullArray(ctx context.Context, origin uintptr, p nativeLeaseProducer, key string) (nativeChildren, error) {
	return r.readArray(ctx, origin, p, key, 0, true)
}

func (r *nativeChildReader) readArray(ctx context.Context, origin uintptr, p nativeLeaseProducer, key string, limit int, full bool) (out nativeChildren, err error) {
	d, hit, err := r.cached(ctx, p, key)
	if err != nil {
		return out, err
	}
	if full && hit && d.rangePresent {
		hit = false
	}
	var raw uintptr
	if hit {
		raw = d.raw
		out.reported, out.reportedPresent = d.count, d.countPresent
	} else {
		ok, e := r.supported(ctx, p, key)
		if e != nil || !ok {
			out.absent = !ok
			return out, e
		}
		ref, e := r.lease.receiver(ctx, origin)
		if e != nil {
			return out, e
		}
		var status int32
		if limit > 0 {
			n, present, failure, e := r.count(ctx, origin, p, key)
			if e != nil {
				return out, e
			}
			out.reported, out.reportedPresent, out.sourceFailure = n, present, failure
			if !present {
				out.absent = true
				return out, nil
			}
			if r.f.subset == nil {
				return out, ErrContextTreeUnavailable
			}
			if e = r.call(ctx, ref); e != nil {
				return out, e
			}
			raw, status, err = r.f.subset(ctx, ref, key, 0, limit)
		} else {
			if r.f.copy == nil {
				return out, ErrContextTreeUnavailable
			}
			if e = r.call(ctx, ref); e != nil {
				return out, e
			}
			raw, status, err = r.f.copy(ctx, ref, key)
		}
		if raw != 0 {
			defer r.lease.f.release(raw)
		}
		if ce := r.lease.check(ctx); ce != nil {
			return nativeChildren{}, ce
		}
		if err != nil {
			return nativeChildren{}, err
		}
		if !nativeChildStatus(status) {
			out.sourceFailure, out.absent = true, true
			return out, nil
		}
		out.sourceFailure = out.sourceFailure || status != 0
	}
	if raw == 0 {
		out.absent = true
		return out, nil
	}
	if r.f.array == nil {
		return nativeChildren{}, ErrContextTreeUnavailable
	}
	if r.f.arrayCount == nil {
		return nativeChildren{}, ErrContextTreeUnavailable
	}
	n, e := r.f.arrayCount(ctx, raw)
	if e != nil {
		return nativeChildren{}, e
	}
	if n < 0 || n > r.lease.limits.maxOrigins {
		return nativeChildren{}, ErrCaptureResourceLimit
	}
	if e = r.lease.spend(ctx, n+1); e != nil {
		return nativeChildren{}, e
	}
	refs, decoded, e := r.f.array(ctx, raw, r.lease.limits.maxOrigins)
	if e != nil {
		return nativeChildren{}, e
	}
	if decoded != n || len(refs) != n {
		return nativeChildren{}, ErrContextTreeUnavailable
	}
	out.rawCount = n
	for _, ref := range refs {
		token, e := r.lease.origin(ctx, ref)
		if e != nil {
			return nativeChildren{}, e
		}
		out.origins = append(out.origins, token)
	}
	if out.reportedPresent && int64(n) < out.reported {
		out.ranged, out.end = true, n
	}
	return out, r.lease.check(ctx)
}

func nativeChildLongest(mask []bool) (start, end int, found bool) {
	for i := 0; i < len(mask); {
		if !mask[i] {
			i++
			continue
		}
		j := i + 1
		for j < len(mask) && mask[j] {
			j++
		}
		if !found || j-i >= end-start {
			start, end, found = i, j, true
		}
		i = j
	}
	return
}
func nativeChildExpand(start, end, count, budget int) (int, int) {
	left := true
	for end-start < budget && (start > 0 || end < count) {
		if left && start > 0 || end == count {
			start--
		} else {
			end++
		}
		left = !left
	}
	return start, end
}
func nativeChildIntersects(a, b nativeChildRect) (bool, error) {
	f, e := loadNativeChildGeometryFunctions()
	if e != nil {
		return false, e
	}
	convert := func(r nativeChildRect) cf.CGRect {
		return cf.CGRect{Origin: cf.CGPoint{X: r.x, Y: r.y}, Size: cf.CGSize{Width: r.width, Height: r.height}}
	}
	return f.intersects(convert(a), convert(b)), nil
}
func nativeChildInset(r nativeChildRect) (nativeChildRect, error) {
	f, e := loadNativeChildGeometryFunctions()
	if e != nil {
		return nativeChildRect{}, e
	}
	v := f.inset(cf.CGRect{Origin: cf.CGPoint{X: r.x, Y: r.y}, Size: cf.CGSize{Width: r.width, Height: r.height}}, 1, 1)
	return nativeChildRect{v.Origin.X, v.Origin.Y, v.Size.Width, v.Size.Height}, nil
}
func nativeChildSlice(out nativeChildren, start, end int) nativeChildren {
	out.origins = append([]uintptr(nil), out.origins[start:end]...)
	out.start, out.end, out.ranged = start, end, true
	return out
}

// children consults the original provider again during reconstruction. It
// implements context2's budget100 policy; no previously transformed children
// are inputs and the budget is not a hard cap on an existing selected run.
func (r *nativeChildReader) children(ctx context.Context, origin uintptr) (out nativeChildren, err error) {
	if r == nil || r.lease == nil {
		return out, ErrContextTreeUnavailable
	}
	defer func() {
		if e := r.lease.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			out = nativeChildren{}
		}
	}()
	p, err := r.producer(ctx, origin)
	if err != nil {
		return out, err
	}
	n, present, failure, err := r.count(ctx, origin, p, "AXChildren")
	if err != nil {
		return out, err
	}
	out.reported, out.reportedPresent, out.sourceFailure = n, present, failure
	if !present || n <= 0 {
		out.absent = true
		return out, nil
	}
	if n <= 100 {
		result, e := r.array(ctx, origin, p, "AXChildren", 0)
		if !result.reportedPresent {
			result.reported, result.reportedPresent = n, true
		}
		return result, e
	}
	for _, key := range []string{"AXVisibleRows", "AXVisibleChildren"} {
		vn, vp, vf, e := r.count(ctx, origin, p, key)
		if e != nil {
			return out, e
		}
		out.sourceFailure = out.sourceFailure || vf
		if vp && vn > 0 {
			visible, e := r.array(ctx, origin, p, key, 500)
			if e != nil {
				return out, e
			}
			visible.sourceFailure = visible.sourceFailure || out.sourceFailure
			return r.visible(ctx, origin, p, key, visible)
		}
	}
	if n >= 500 {
		out.absent = true
		return out, nil
	}
	return r.geometry(ctx, origin, p, out)
}
func (r *nativeChildReader) visible(ctx context.Context, origin uintptr, p nativeLeaseProducer, key string, visible nativeChildren) (nativeChildren, error) {
	fullKey := "AXChildren"
	if key == "AXVisibleRows" {
		fullKey = "AXRows"
	}
	_, hit, e := r.cached(ctx, p, fullKey)
	if e != nil {
		return nativeChildren{}, e
	}
	if e := r.lease.spend(ctx, len(visible.origins)+1); e != nil {
		return nativeChildren{}, e
	}
	set := make(map[uintptr]bool, len(visible.origins))
	for _, token := range visible.origins {
		set[token] = true
	}
	var full nativeChildren
	admitted := false
	if hit {
		full, e = r.array(ctx, origin, p, fullKey, 0)
		if e != nil {
			return nativeChildren{}, e
		}
		visible.sourceFailure = visible.sourceFailure || full.sourceFailure
		if !full.absent {
			if e := r.lease.spend(ctx, len(full.origins)+len(set)+1); e != nil {
				return nativeChildren{}, e
			}
			candidate := make(map[uintptr]bool, len(full.origins))
			for _, token := range full.origins {
				candidate[token] = true
			}
			admitted = true
			for token := range set {
				if !candidate[token] {
					admitted = false
					break
				}
			}
		}
	}
	if !admitted {
		n, present, failure, e := r.count(ctx, origin, p, fullKey)
		if e != nil {
			return nativeChildren{}, e
		}
		visible.sourceFailure = visible.sourceFailure || failure
		if !present || n <= 0 || n >= 500 || n <= int64(len(visible.origins)) {
			return visible, nil
		}
		full, e = r.fullArray(ctx, origin, p, fullKey)
		if e != nil {
			return nativeChildren{}, e
		}
		visible.sourceFailure = visible.sourceFailure || full.sourceFailure
		if full.absent {
			return visible, nil
		}
	}
	if e := r.lease.spend(ctx, len(full.origins)+1); e != nil {
		return nativeChildren{}, e
	}
	mask := make([]bool, len(full.origins))
	for i, token := range full.origins {
		if e := r.lease.spend(ctx, 1); e != nil {
			return nativeChildren{}, e
		}
		mask[i] = set[token]
	}
	start, end, found := nativeChildLongest(mask)
	if !found || end-start < len(visible.origins) {
		return visible, nil
	}
	full.sourceFailure = visible.sourceFailure
	return nativeChildSlice(full, start, end), nil
}
func (r *nativeChildReader) geometry(ctx context.Context, origin uintptr, p nativeLeaseProducer, prior nativeChildren) (result nativeChildren, err error) {
	before := r.sourceFailures
	defer func() {
		if err == nil {
			result.sourceFailure = result.sourceFailure || r.sourceFailures > before
		}
	}()
	out, e := r.fullArray(ctx, origin, p, "AXChildren")
	if e != nil {
		return nativeChildren{}, e
	}
	out.sourceFailure = out.sourceFailure || prior.sourceFailure
	if !out.reportedPresent {
		out.reported, out.reportedPresent = prior.reported, prior.reportedPresent
	}
	if out.absent {
		return out, nil
	}
	parent, _, e := r.rectangle(ctx, origin, p)
	if e != nil {
		return nativeChildren{}, e
	}
	parent, e = nativeChildInset(parent)
	if e != nil {
		return nativeChildren{}, e
	}
	if e := r.lease.spend(ctx, len(out.origins)+1); e != nil {
		return nativeChildren{}, e
	}
	mask := make([]bool, len(out.origins))
	for i, token := range out.origins {
		cp, e := r.producer(ctx, token)
		if e != nil {
			return nativeChildren{}, e
		}
		frame, _, e := r.rectangle(ctx, token, cp)
		if e != nil {
			return nativeChildren{}, e
		}
		mask[i], e = nativeChildIntersects(frame, parent)
		if e != nil {
			return nativeChildren{}, e
		}
	}
	start, end, found := nativeChildLongest(mask)
	if !found {
		out.origins = nil
		out.absent = true
		return out, nil
	}
	start, end = nativeChildExpand(start, end, len(out.origins), 100)
	return nativeChildSlice(out, start, end), nil
}
func (r *nativeChildReader) rectangle(ctx context.Context, origin uintptr, p nativeLeaseProducer) (nativeChildRect, bool, error) {
	for _, spec := range []struct {
		key  string
		kind int
	}{{"AXFrame", 3}, {"AXPosition", 1}} {
		v, present, e := r.component(ctx, origin, p, spec.key, spec.kind)
		if e != nil {
			return nativeChildRect{}, false, e
		}
		if spec.kind == 3 && present {
			return v, true, nil
		}
		if spec.kind == 1 {
			if !present {
				return nativeChildRect{}, false, nil
			}
			size, present, e := r.component(ctx, origin, p, "AXSize", 2)
			if e != nil || !present {
				return nativeChildRect{}, false, e
			}
			v.width, v.height = size.width, size.height
			return v, true, nil
		}
	}
	return nativeChildRect{}, false, nil
}
func (r *nativeChildReader) component(ctx context.Context, origin uintptr, p nativeLeaseProducer, key string, kind int) (nativeChildRect, bool, error) {
	if r.f.rect == nil {
		return nativeChildRect{}, false, ErrContextTreeUnavailable
	}
	d, hit, e := r.cached(ctx, p, key)
	if e != nil {
		return nativeChildRect{}, false, e
	}
	if hit && d.raw != 0 {
		v, present, e := r.f.rect(ctx, d.raw, kind)
		if e != nil || present {
			return v, present, e
		}
	}
	ok, e := r.supported(ctx, p, key)
	if e != nil || !ok {
		return nativeChildRect{}, false, e
	}
	ref, e := r.lease.receiver(ctx, origin)
	if e != nil {
		return nativeChildRect{}, false, e
	}
	if r.f.copy == nil {
		return nativeChildRect{}, false, ErrContextTreeUnavailable
	}
	if e = r.call(ctx, ref); e != nil {
		return nativeChildRect{}, false, e
	}
	raw, status, e := r.f.copy(ctx, ref, key)
	if raw != 0 {
		defer r.lease.f.release(raw)
	}
	if ce := r.lease.check(ctx); ce != nil {
		return nativeChildRect{}, false, ce
	}
	if e != nil {
		return nativeChildRect{}, false, e
	}
	if status != 0 {
		r.sourceFailures++
	}
	if !nativeChildStatus(status) || raw == 0 {
		return nativeChildRect{}, false, nil
	}
	return r.f.rect(ctx, raw, kind)
}
