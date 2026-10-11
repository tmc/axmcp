package appstate

import (
	"context"
	"errors"

	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

var contextIdentityLibrary = cfhandle.Open

// contextIdentities owns one reference per admitted capture-local identity.
// Hash buckets only accelerate lookup; equality always uses CFEqual.
type contextIdentities struct {
	lib     *cfhandle.Library
	hash    func(uintptr) uintptr
	equal   func(uintptr, uintptr) bool
	retain  func(uintptr)
	release func(uintptr)
	buckets map[uintptr][]uintptr
	owned   []uintptr
	limit   int
}

func newContextIdentities(limit int) (*contextIdentities, error) {
	if limit < 1 {
		return nil, ErrCaptureResourceLimit
	}
	lib, err := contextIdentityLibrary()
	if err != nil || lib == nil {
		return nil, errors.Join(ErrContextTreeUnavailable, err)
	}
	return &contextIdentities{lib: lib, hash: lib.Hash, equal: lib.Equal, retain: lib.Retain, release: lib.Release, buckets: make(map[uintptr][]uintptr), limit: limit}, nil
}

func (s *contextIdentities) lookup(ctx context.Context, ref uintptr) (uintptr, bool, error) {
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	if ref == 0 {
		return 0, false, ErrContextTreeUnavailable
	}
	hash := s.hash(ref)
	if err := ctx.Err(); err != nil {
		return 0, false, err
	}
	for _, previous := range s.buckets[hash] {
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		equal := s.equal(previous, ref)
		if err := ctx.Err(); err != nil {
			return 0, false, err
		}
		if equal {
			return hash, true, nil
		}
	}
	return hash, false, nil
}

// admit follows visibility admission and precedes value or descendant reads.
// The caller must have looked up this identity before any AX reads.
func (s *contextIdentities) admit(ctx context.Context, ref, hash uintptr) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ref == 0 {
		return ErrContextTreeUnavailable
	}
	if len(s.owned) >= s.limit {
		return ErrCaptureResourceLimit
	}
	s.retain(ref)
	s.owned = append(s.owned, ref)
	if err := ctx.Err(); err != nil {
		return err
	}
	s.buckets[hash] = append(s.buckets[hash], ref)
	return nil
}

func (s *contextIdentities) close() {
	for _, ref := range s.owned {
		s.release(ref)
	}
	s.owned = nil
	s.buckets = nil
}
