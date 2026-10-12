package appstate

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
)

func nativeTextLease(t *testing.T) *nativeLease {
	t.Helper()
	b := &nativeStage0Budget{limits: nativeStage0Limits{10000, 128, 1 << 20, 100000000, 1000000, 1000000, 1000000}}
	l, err := newNativeLease(context.Background(), b, nativeLeaseLimits{100, 100, 100, 1000, 1000, 1 << 20, 1000, 1000}, nativeLeaseFunctions{
		hash: func(p uintptr) uintptr { return p }, equal: func(a, b uintptr) bool { return a == b }, retain: func(uintptr) {}, release: func(uintptr) {},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.close)
	return l
}

func TestNativeTextFacts(t *testing.T) {
	for _, tt := range []struct {
		name, text         string
		count              int64
		lf, underscore, ns bool
	}{
		{"empty", "", 0, false, false, false},
		{"accent", "e\u0301", 1, false, false, false},
		{"hangul", "\u1100\u1161\u11a8", 1, false, false, false},
		{"emoji", "👩🏽‍💻", 1, false, false, false},
		{"flags", "🇺🇸🇨🇦🇯", 3, false, false, false},
		{"indic", "\u0915\u094d\u0915", 1, false, false, false},
		{"bengali", "\u0995\u09cd\u0995", 1, false, false, false},
		{"gujarati", "\u0a95\u0acd\u0a95", 1, false, false, false},
		{"oriya", "\u0b15\u0b4d\u0b15", 1, false, false, false},
		{"telugu", "\u0c15\u0c4d\u0c15", 1, false, false, false},
		{"malayalam", "\u0d15\u0d4d\u0d15", 1, false, false, false},
		{"new unicode17 mark", "a\u1acf", 1, false, false, false},
		{"crlf", "a\r\nb", 3, false, false, false},
		{"lf", "a\nb", 3, true, false, false},
		{"nul", "a\x00b", 3, false, false, false},
		{"underscore", "_x", 2, false, true, false},
		{"underscore accent", "_\u0301x", 2, false, false, false},
		{"ns", "NSx", 3, false, false, true},
		{"ns accent", "NS\u0301x", 3, false, false, false},
		{"prepend", "\u0600a", 1, false, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := nativeTextLease(t).textFacts(context.Background(), tt.text)
			if err != nil {
				t.Fatal(err)
			}
			if got.characters != tt.count || got.containsLF != tt.lf || got.prefixUnderscore != tt.underscore || got.prefixNS != tt.ns {
				t.Fatalf("facts = %+v", got)
			}
		})
	}
}

func TestNativeTextCanonical(t *testing.T) {
	for _, tt := range []struct {
		name, a, b string
		equal      bool
	}{
		{"accent", "é", "e\u0301", true},
		{"hangul", "각", "\u1100\u1161\u11a8", true},
		{"ordering", "a\u0315\u0300", "a\u0300\u0315", true},
		{"equal class stable", "a\u0300\u0301", "a\u0301\u0300", false},
		{"stable ties across merge", "a\u0300\u0301\u0327", "a\u0327\u0300\u0301", true},
		{"reversed ties across merge", "a\u0300\u0301\u0327", "a\u0327\u0301\u0300", false},
		{"long ordering", "a" + strings.Repeat("\u0315\u0300", 40), "a" + strings.Repeat("\u0300", 40) + strings.Repeat("\u0315", 40), true},
		{"real cgj", "a\u0315\u034f\u0300", "a\u0300\u034f\u0315", false},
		{"unicode17 ordering", "a\u0315\u0300\u05ae\u1acf", "a\u05ae\u0300\u1acf\u0315", true},
		{"compatibility", "ﬁ", "fi", false},
		{"nul", "a\x00b", "a", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := nativeTextLease(t)
			a, err := l.textFacts(context.Background(), tt.a)
			if err != nil {
				t.Fatal(err)
			}
			b, err := l.textFacts(context.Background(), tt.b)
			if err != nil {
				t.Fatal(err)
			}
			got, err := l.textEqual(context.Background(), a, b)
			if err != nil || got != tt.equal {
				t.Fatalf("equal = %v, %v; want %v", got, err, tt.equal)
			}
		})
	}
}

func TestNativeTextCanonicalSpelling(t *testing.T) {
	for _, tt := range []struct{ name, input, want string }{
		{"equal class preserves order", "a\u0300\u0301", "a\u0300\u0301"},
		{"different classes reorder", "a\u0315\u0300", "a\u0300\u0315"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := nativeTextLease(t).textFacts(context.Background(), tt.input)
			if err != nil || got.canonical != tt.want {
				t.Fatalf("canonical = %q, %v; want %q", got.canonical, err, tt.want)
			}
		})
	}
}

func TestNativeTextRange(t *testing.T) {
	for _, tt := range []struct {
		name, text       string
		location, length int64
		want             string
		present          bool
	}{
		{"empty", "", 0, 0, "", true},
		{"end", "ab", 2, 0, "", true},
		{"first surrogate", "😀", 0, 1, "", true},
		{"second surrogate", "😀", 1, 1, "😀", true},
		{"whole surrogate", "😀", 0, 2, "😀", true},
		{"combining", "e\u0301", 1, 1, "\u0301", true},
		{"nul", "a\x00b", 1, 1, "\x00", true},
		{"past end", "ab", 3, 0, "", false},
		{"cross end", "ab", 1, 2, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, present, err := nativeTextLease(t).textRange(context.Background(), tt.text, tt.location, tt.length)
			if err != nil || got != tt.want || present != tt.present {
				t.Fatalf("range = %q, %v, %v", got, present, err)
			}
		})
	}
	for _, r := range [][2]int64{{-1, 0}, {0, -1}, {math.MaxInt64, 1}} {
		got, present, err := nativeTextLease(t).textRange(context.Background(), "a", r[0], r[1])
		if err == nil || got != "" || present {
			t.Fatalf("invalid range %v = %q, %v, %v", r, got, present, err)
		}
	}
}

func TestNativeTextRejectsInvalidUTF8(t *testing.T) {
	l := nativeTextLease(t)
	if got, err := l.textFacts(context.Background(), "\xff"); err == nil || got != (nativeTextFacts{}) {
		t.Fatalf("facts = %+v, %v", got, err)
	}
	if got, present, err := l.textRange(context.Background(), "\xff", 0, 1); err == nil || got != "" || present {
		t.Fatalf("range = %q, %v, %v", got, present, err)
	}
}

func TestNativeTextSharedLimits(t *testing.T) {
	t.Run("length gate before decode", func(t *testing.T) {
		l := nativeTextLease(t)
		l.limits.maxTextBytes = 1
		got, err := l.textFacts(context.Background(), "\xff\xff")
		if !errors.Is(err, ErrCaptureResourceLimit) || got != (nativeTextFacts{}) || l.text != 0 || l.budget.work != 0 {
			t.Fatalf("length admission = %+v, %v, text=%d work=%d", got, err, l.text, l.budget.work)
		}
	})
	for _, resource := range []string{"text", "work"} {
		t.Run(resource, func(t *testing.T) {
			l := nativeTextLease(t)
			if resource == "text" {
				l.text = l.limits.maxTextBytes
			} else {
				l.budget.work = l.budget.limits.maxWork
			}
			got, err := l.textFacts(context.Background(), "é")
			if !errors.Is(err, ErrCaptureResourceLimit) || got != (nativeTextFacts{}) {
				t.Fatalf("facts = %+v, %v", got, err)
			}
		})
	}
	l := nativeTextLease(t)
	if _, err := l.textFacts(context.Background(), "e\u0301"); err != nil {
		t.Fatal(err)
	}
	usedText, usedWork := l.text, l.budget.work
	if _, err := l.textFacts(context.Background(), "e\u0301"); err != nil {
		t.Fatal(err)
	}
	if usedText <= 0 || usedWork <= 0 || l.text <= usedText || l.budget.work <= usedWork {
		t.Fatal("text operations reset or bypassed shared counters")
	}
}

// The context cancels when a caller observes Err, allowing deterministic
// cancellation inside long operations without timing or concurrent mutation.
type nativeTextCancelContext struct {
	context.Context
	cancel        context.CancelFunc
	checks, after int
}

func (c *nativeTextCancelContext) Err() error {
	c.checks++
	if c.after > 0 && c.checks >= c.after {
		c.cancel()
	}
	return c.Context.Err()
}

func TestNativeTextCancellation(t *testing.T) {
	input := "a" + strings.Repeat("\u0315\u0300\u1f82", 1000)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	count := &nativeTextCancelContext{Context: ctx, cancel: cancel}
	if _, err := nativeTextLease(t).textFacts(count, input); err != nil {
		t.Fatal(err)
	}
	if count.checks < 20 {
		t.Fatalf("only %d cancellation checks", count.checks)
	}
	for _, after := range []int{5, count.checks / 4, count.checks / 2, count.checks - 2} {
		ctx, cancel := context.WithCancel(context.Background())
		c := &nativeTextCancelContext{Context: ctx, cancel: cancel, after: after}
		got, err := nativeTextLease(t).textFacts(c, input)
		cancel()
		if !errors.Is(err, context.Canceled) || got != (nativeTextFacts{}) {
			t.Fatalf("cancel at %d: %+v, %v", after, got, err)
		}
	}
}

func TestNativeTextExactBudgetBoundary(t *testing.T) {
	input := "a\u0315\u0300각"
	l := nativeTextLease(t)
	if _, err := l.textFacts(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	text, work := l.text, l.budget.work
	for _, resource := range []string{"text", "work"} {
		for _, shortage := range []int{0, 1} {
			l := nativeTextLease(t)
			if resource == "text" {
				l.text = l.limits.maxTextBytes - text + shortage
			} else {
				l.budget.work = l.budget.limits.maxWork - work + shortage
			}
			got, err := l.textFacts(context.Background(), input)
			if shortage == 0 && err != nil {
				t.Fatalf("exact %s boundary: %v", resource, err)
			}
			if shortage == 1 && (!errors.Is(err, ErrCaptureResourceLimit) || got != (nativeTextFacts{})) {
				t.Fatalf("one short %s: %+v, %v", resource, got, err)
			}
		}
	}
}

func TestNativeTextTemporaryEntries(t *testing.T) {
	// Canonical decomposition of é creates two records in each array.
	for _, limit := range []int{1, 3} {
		l := nativeTextLease(t)
		l.budget.limits.maxTemporaryNodes = limit
		got, err := l.textFacts(context.Background(), "é")
		if !errors.Is(err, ErrCaptureResourceLimit) || got != (nativeTextFacts{}) {
			t.Fatalf("temporary limit %d: %+v, %v", limit, got, err)
		}
	}
	l := nativeTextLease(t)
	l.budget.limits.maxTemporaryNodes = 4
	if _, err := l.textFacts(context.Background(), "é"); err != nil {
		t.Fatal(err)
	}
	if l.budget.temporaryNodes != 4 {
		t.Fatalf("temporary entries = %d; want 4", l.budget.temporaryNodes)
	}
	got, err := l.textFacts(context.Background(), "a")
	if !errors.Is(err, ErrCaptureResourceLimit) || got != (nativeTextFacts{}) || l.budget.temporaryNodes != 4 {
		t.Fatalf("cumulative temporary cap: %+v, %v, entries=%d", got, err, l.budget.temporaryNodes)
	}
}

func TestNativeTextRangeAndEqualityCancellation(t *testing.T) {
	input := strings.Repeat("e\u0301", 10000)
	for _, operation := range []string{"range", "equal"} {
		for _, after := range []int{5, 20} {
			ctx, cancel := context.WithCancel(context.Background())
			c := &nativeTextCancelContext{Context: ctx, cancel: cancel, after: after}
			l := nativeTextLease(t)
			if operation == "range" {
				got, present, err := l.textRange(c, input, 0, 10000)
				if !errors.Is(err, context.Canceled) || got != "" || present {
					t.Fatalf("range cancellation: %q, %v, %v", got, present, err)
				}
			} else {
				got, err := l.textEqual(c, nativeTextFacts{canonical: input}, nativeTextFacts{canonical: input})
				if !errors.Is(err, context.Canceled) || got {
					t.Fatalf("equal cancellation: %v, %v", got, err)
				}
			}
			cancel()
		}
	}
}
