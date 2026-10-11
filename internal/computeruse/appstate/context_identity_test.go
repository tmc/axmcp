package appstate

import (
	"context"
	"errors"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/tmc/apple/corefoundation"
	"github.com/tmc/axmcp/internal/purego/cfhandle"
)

func contextIdentityObjects(t *testing.T, names ...string) (*cfhandle.Library, []uintptr) {
	t.Helper()
	lib, err := cfhandle.Open()
	if err != nil {
		t.Fatal(err)
	}
	var refs []uintptr
	for _, name := range names {
		ref := corefoundation.CFStringCreateMutable(0, 0)
		if ref == 0 {
			t.Fatal("create identity fixture")
		}
		corefoundation.CFStringAppendCString(ref, name, corefoundation.CFStringEncoding(corefoundation.KCFStringEncodingUTF8))
		refs = append(refs, uintptr(ref))
		t.Cleanup(func() { lib.Release(uintptr(ref)) })
	}
	return lib, refs
}

func contextIdentityRetainCount(t *testing.T) func(uintptr) corefoundation.CFIndex {
	t.Helper()
	handle, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := purego.Dlclose(handle); err != nil {
			t.Error(err)
		}
	})
	symbol, err := purego.Dlsym(handle, "CFGetRetainCount")
	if err != nil {
		t.Fatal(err)
	}
	var count func(uintptr) corefoundation.CFIndex
	purego.RegisterFunc(&count, symbol)
	return count
}

func TestContextIdentities(t *testing.T) {
	lib, refs := contextIdentityObjects(t, "shared identity", "shared identity", "same label distinct identity")
	if refs[0] == refs[1] || !lib.Equal(refs[0], refs[1]) {
		t.Fatal("fixture requires equal identities at distinct addresses")
	}
	ctx := context.Background()
	for _, collision := range []bool{false, true} {
		t.Run(map[bool]string{false: "native hash", true: "collision"}[collision], func(t *testing.T) {
			set, err := newContextIdentities(3)
			if err != nil {
				t.Fatal(err)
			}
			defer set.close()
			if collision {
				set.hash = func(uintptr) uintptr { return 1 }
			}
			for _, tt := range []struct {
				ref  uintptr
				seen bool
			}{{refs[0], false}, {refs[1], true}, {refs[2], false}, {refs[0], true}} {
				hash, seen, err := set.lookup(ctx, tt.ref)
				if err != nil || seen != tt.seen {
					t.Fatalf("lookup seen=%v error=%v want %v", seen, err, tt.seen)
				}
				if !seen {
					if err := set.admit(ctx, tt.ref, hash); err != nil {
						t.Fatal(err)
					}
				}
			}
			if len(set.owned) != 2 {
				t.Fatalf("owned=%d want 2", len(set.owned))
			}
		})
	}
	// A separate traversal must admit the same identity again.
	set, err := newContextIdentities(1)
	if err != nil {
		t.Fatal(err)
	}
	defer set.close()
	if _, seen, err := set.lookup(ctx, refs[0]); err != nil || seen {
		t.Fatalf("fresh set seen=%v error=%v", seen, err)
	}
}

func TestContextIdentityAdmission(t *testing.T) {
	lib, refs := contextIdentityObjects(t, "first", "equal label distinct identity", "third")
	retainCount := contextIdentityRetainCount(t)
	counts := make([]corefoundation.CFIndex, len(refs))
	for i, ref := range refs {
		counts[i] = retainCount(ref)
	}
	set, err := newContextIdentities(2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(set.close)
	set.hash = func(uintptr) uintptr { return 1 }
	ctx := context.Background()
	// A visibility rejection does not admit or retain its identity.
	for i := 0; i < 2; i++ {
		if _, seen, err := set.lookup(ctx, refs[0]); err != nil || seen {
			t.Fatalf("filtered lookup seen=%v error=%v", seen, err)
		}
	}
	for _, ref := range refs[:2] {
		hash, _, err := set.lookup(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if err := set.admit(ctx, ref, hash); err != nil {
			t.Fatal(err)
		}
	}
	if err := set.admit(ctx, refs[2], 1); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatalf("limit error=%v", err)
	}
	if len(set.buckets) != 1 || len(set.owned) != 2 {
		t.Fatalf("bucket/ref bounds=%d/%d", len(set.buckets), len(set.owned))
	}
	for i, ref := range refs {
		want := counts[i]
		if i < 2 {
			want++
		}
		if got := retainCount(ref); got != want {
			t.Fatalf("before cleanup ref %d count=%d want %d", i, got, want)
		}
	}
	set.close()
	for i, ref := range refs {
		if got := retainCount(ref); got != counts[i] {
			t.Fatalf("after cleanup ref %d count=%d want %d", i, got, counts[i])
		}
	}
	lib.Retain(0) // Zero ownership operations remain harmless.
}

func TestContextIdentityCancellation(t *testing.T) {
	_, refs := contextIdentityObjects(t, "first", "second", "third")
	retainCount := contextIdentityRetainCount(t)
	for _, phase := range []string{"before hash", "hash", "comparison", "last comparison", "matching comparison", "retain"} {
		t.Run(phase, func(t *testing.T) {
			set, err := newContextIdentities(3)
			if err != nil {
				t.Fatal(err)
			}
			defer set.close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			hashCalls, equalCalls := 0, 0
			set.hash = func(uintptr) uintptr {
				hashCalls++
				if phase == "hash" {
					cancel()
				}
				return 1
			}
			comparison := phase == "comparison" || phase == "last comparison" || phase == "matching comparison"
			if comparison {
				count := 2
				if phase == "last comparison" {
					count = 1
				}
				for _, ref := range refs[:count] {
					if err := set.admit(ctx, ref, 1); err != nil {
						t.Fatal(err)
					}
				}
				set.equal = func(uintptr, uintptr) bool { equalCalls++; cancel(); return phase == "matching comparison" }
			}
			if phase == "before hash" {
				cancel()
			}
			if phase == "retain" {
				before := retainCount(refs[0])
				retain := set.retain
				set.retain = func(ref uintptr) { retain(ref); cancel() }
				if err := set.admit(ctx, refs[0], 1); !errors.Is(err, context.Canceled) {
					t.Fatalf("admit error=%v", err)
				}
				set.close()
				if got := retainCount(refs[0]); got != before {
					t.Fatalf("cancelled admission retained count=%d want %d", got, before)
				}
				return
			}
			if _, seen, err := set.lookup(ctx, refs[2]); seen || !errors.Is(err, context.Canceled) {
				t.Fatalf("lookup seen=%v error=%v", seen, err)
			}
			wantHash, wantEqual := 1, 0
			if phase == "before hash" {
				wantHash = 0
			}
			if comparison {
				wantEqual = 1
			}
			if hashCalls != wantHash || equalCalls != wantEqual {
				t.Fatalf("hash/equal calls=%d/%d want %d/%d", hashCalls, equalCalls, wantHash, wantEqual)
			}
		})
	}
}

func TestContextIdentitySetup(t *testing.T) {
	// Capture's sentinel addition must not wrap into a usable identity bound.
	maxNodes := int(^uint(0) >> 1)
	if set, err := newContextIdentities(maxNodes + 1); set != nil || !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatalf("overflowed sentinel bound=%v error=%v", set, err)
	}
	original := contextIdentityLibrary
	defer func() { contextIdentityLibrary = original }()
	for _, tt := range []struct {
		name string
		err  error
	}{{"failure", errors.New("setup failed")}, {"nil library", nil}} {
		t.Run(tt.name, func(t *testing.T) {
			contextIdentityLibrary = func() (*cfhandle.Library, error) { return nil, tt.err }
			if set, err := newContextIdentities(1); set != nil || !errors.Is(err, ErrContextTreeUnavailable) {
				t.Fatalf("setup=%v error=%v", set, err)
			}
		})
	}
	contextIdentityLibrary = original
	set, err := newContextIdentities(1)
	if err != nil {
		t.Fatal(err)
	}
	defer set.close()
	if _, _, err := set.lookup(context.Background(), 0); !errors.Is(err, ErrContextTreeUnavailable) {
		t.Fatalf("zero reference error=%v", err)
	}
	if err := set.admit(context.Background(), 0, 0); !errors.Is(err, ErrContextTreeUnavailable) {
		t.Fatalf("zero admission error=%v", err)
	}
}
