package appstate

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

type nativeTextFacts struct {
	characters                             int64
	containsLF, prefixUnderscore, prefixNS bool
	canonical                              string
}
type nativeTextScalar struct {
	scalar rune
	ccc    uint8
}

func (l *nativeLease) textInput(ctx context.Context, s string) error {
	if err := l.check(ctx); err != nil {
		return err
	}
	if len(s) > l.limits.maxTextBytes-l.text {
		return ErrCaptureResourceLimit
	}
	for i := 0; i < len(s); {
		if err := l.spend(ctx, 4); err != nil {
			return err
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			return fmt.Errorf("native text: invalid utf-8")
		}
		i += n
	}
	return nil
}
func (l *nativeLease) textProperty(ctx context.Context, t []graphemeInterval, r rune) (uint8, error) {
	lo, hi := 0, len(t)
	for lo < hi {
		if err := l.spend(ctx, 1); err != nil {
			return 0, err
		}
		m := lo + (hi-lo)/2
		if t[m].hi < r {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if err := l.spend(ctx, 1); err != nil {
		return 0, err
	}
	if lo < len(t) && t[lo].lo <= r {
		return t[lo].value, nil
	}
	return 0, nil
}
func (l *nativeLease) textEntry(ctx context.Context, r rune) (canonicalEntry, error) {
	lo, hi := 0, len(canonicalEntries)
	for lo < hi {
		if err := l.spend(ctx, 1); err != nil {
			return canonicalEntry{}, err
		}
		m := lo + (hi-lo)/2
		if canonicalEntries[m].scalar < r {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if err := l.spend(ctx, 1); err != nil {
		return canonicalEntry{}, err
	}
	if lo < len(canonicalEntries) && canonicalEntries[lo].scalar == r {
		return canonicalEntries[lo], nil
	}
	return canonicalEntry{}, nil
}

// textDecompose visits canonical mappings without adding or removing CGJ.
func (l *nativeLease) textDecompose(ctx context.Context, r rune, depth int, emit func(rune, uint8) error) error {
	if err := l.spend(ctx, 1); err != nil {
		return err
	}
	if depth > nativeTextMaxDepth {
		return fmt.Errorf("native text: decomposition depth")
	}
	if r >= 0xac00 && r <= 0xd7a3 {
		s := r - 0xac00
		for _, v := range [3]rune{0x1100 + s/588, 0x1161 + s%588/28, 0x11a7 + s%28} {
			if v == 0x11a7 {
				continue
			}
			if err := l.spend(ctx, 1); err != nil {
				return err
			}
			if err := emit(v, 0); err != nil {
				return err
			}
		}
		return nil
	}
	e, err := l.textEntry(ctx, r)
	if err != nil {
		return err
	}
	if e.length == 0 {
		if err := l.spend(ctx, 1); err != nil {
			return err
		}
		return emit(r, e.ccc)
	}
	for i := 0; i < int(e.length); i++ {
		if err := l.spend(ctx, 1); err != nil {
			return err
		}
		if err := l.textDecompose(ctx, canonicalPool[int(e.offset)+i], depth+1, emit); err != nil {
			return err
		}
	}
	return nil
}

type nativeGraphemeState struct {
	first                           bool
	prev                            uint8
	ri                              int
	consonant, linker, epRun, zwjEP bool
}

func (l *nativeLease) textBoundary(ctx context.Context, st *nativeGraphemeState, r rune) (bool, error) {
	g, err := l.textProperty(ctx, graphemeIntervals[:], r)
	if err != nil {
		return false, err
	}
	p, err := l.textProperty(ctx, pictographicIntervals[:], r)
	if err != nil {
		return false, err
	}
	c, err := l.textProperty(ctx, consonantIntervals[:], r)
	if err != nil {
		return false, err
	}
	in := uint8(0)
	switch r {
	case 0x94d, 0x9cd, 0xacd, 0xb4d, 0xc4d, 0xd4d:
		in = 3
	default:
		if c == 1 {
			in = 1
		} else if (g == 4 || g == 5) && r != 0x200c {
			in = 2
		}
	}
	br := !st.first
	if !st.first {
		switch {
		case st.prev == 1 && g == 2:
			br = false
		case st.prev == 1 || st.prev == 2 || st.prev == 3:
		case g == 1 || g == 2 || g == 3:
		case st.prev == 9 && (g == 9 || g == 10 || g == 12 || g == 13):
			br = false
		case (st.prev == 12 || st.prev == 10) && (g == 10 || g == 11):
			br = false
		case (st.prev == 13 || st.prev == 11) && g == 11:
			br = false
		case g == 4 || g == 5 || g == 8 || st.prev == 7:
			br = false
		case st.consonant && st.linker && in == 1:
			br = false
		case st.zwjEP && p != 0:
			br = false
		case st.prev == 6 && g == 6 && st.ri%2 == 1:
			br = false
		}
	}
	if g == 6 {
		st.ri++
	} else {
		st.ri = 0
	}
	if in == 1 {
		st.consonant = true
		st.linker = false
	} else if in == 2 || in == 3 {
		if in == 3 && st.consonant {
			st.linker = true
		}
	} else {
		st.consonant = false
		st.linker = false
	}
	nextZWJ := g == 5 && st.epRun
	if p != 0 {
		st.epRun = true
	} else if g != 4 {
		st.epRun = false
	}
	st.zwjEP = nextZWJ
	st.prev = g

	st.first = false
	return br, nil
}

func (l *nativeLease) textFacts(ctx context.Context, s string) (nativeTextFacts, error) {
	var out nativeTextFacts
	if err := l.textInput(ctx, s); err != nil {
		return out, err
	}
	state := nativeGraphemeState{first: true}
	start := 0
	finish := func(end int) {
		if end-start == 1 && s[start] == '\n' {
			out.containsLF = true
		}
		if end == 1 && s[0] == '_' {
			out.prefixUnderscore = true
		}
		if end == 2 && s[0] == 'N' && s[1] == 'S' {
			out.prefixNS = true
		}
	}
	for i := 0; i < len(s); {
		if err := l.spend(ctx, 4); err != nil {
			return nativeTextFacts{}, err
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		br, err := l.textBoundary(ctx, &state, r)
		if err != nil {
			return nativeTextFacts{}, err
		}
		if i == 0 {
			out.characters++
		} else if br {
			finish(i)
			start = i
			out.characters++
		}
		i += n
	}
	if len(s) > 0 {
		finish(len(s))
	}
	count, bytes := 0, 0
	emitCount := func(r rune, _ uint8) error {
		n := utf8.RuneLen(r)
		if count >= l.limits.maxTextBytes/8 || bytes > l.limits.maxTextBytes-n {
			return ErrCaptureResourceLimit
		}
		count++
		bytes += n
		return nil
	}
	for i := 0; i < len(s); {
		if err := l.spend(ctx, 4); err != nil {
			return nativeTextFacts{}, err
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if err := l.textDecompose(ctx, r, 0, emitCount); err != nil {
			return nativeTextFacts{}, err
		}
	}
	// Independent record, merge scratch and canonical builder storage.
	for _, n := range []int{count * 8, count * 8, bytes} {
		if err := l.reserve(ctx, &l.text, n, l.limits.maxTextBytes); err != nil {
			return nativeTextFacts{}, err
		}
	}
	if err := l.spend(ctx, count*2+bytes); err != nil {
		return nativeTextFacts{}, err
	}
	if err := l.reserve(ctx, &l.budget.temporaryNodes, count, l.budget.limits.maxTemporaryNodes); err != nil {
		return nativeTextFacts{}, err
	}
	a := make([]nativeTextScalar, count)
	if err := l.reserve(ctx, &l.budget.temporaryNodes, count, l.budget.limits.maxTemporaryNodes); err != nil {
		return nativeTextFacts{}, err
	}
	scratch := make([]nativeTextScalar, count)
	j := 0
	for i := 0; i < len(s); {
		if err := l.spend(ctx, 4); err != nil {
			return nativeTextFacts{}, err
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		err := l.textDecompose(ctx, r, 0, func(r rune, c uint8) error { a[j] = nativeTextScalar{r, c}; j++; return nil })
		if err != nil {
			return nativeTextFacts{}, err
		}
	}
	// Reorder each combining run stably; starters never move.
	for lo := 0; lo < len(a); {
		hi := lo + 1
		for hi < len(a) {
			if err := l.spend(ctx, 1); err != nil {
				return nativeTextFacts{}, err
			}
			if a[hi].ccc == 0 {
				break
			}
			hi++
		}
		begin := lo
		if err := l.spend(ctx, 1); err != nil {
			return nativeTextFacts{}, err
		}
		if a[lo].ccc == 0 {
			begin++
		}
		if err := l.textMerge(ctx, a, scratch, begin, hi); err != nil {
			return nativeTextFacts{}, err
		}
		lo = hi
	}
	var builder strings.Builder
	builder.Grow(bytes)
	for i := 0; i < len(a); i++ {
		if err := l.spend(ctx, 5); err != nil {
			return nativeTextFacts{}, err
		}
		builder.WriteRune(a[i].scalar)
	}
	out.canonical = builder.String()
	if err := l.check(ctx); err != nil {
		return nativeTextFacts{}, err
	}
	return out, nil
}
func (l *nativeLease) textMerge(ctx context.Context, a, b []nativeTextScalar, lo, hi int) error {
	for width := 1; width < hi-lo; width *= 2 {
		for start := lo; start < hi; start += 2 * width {
			mid := start + width
			if mid > hi {
				mid = hi
			}
			end := mid + width
			if end > hi {
				end = hi
			}
			i, j := start, mid
			for k := start; k < end; k++ {
				if err := l.spend(ctx, 3); err != nil {
					return err
				}
				if i < mid && (j >= end || a[i].ccc <= a[j].ccc) {
					b[k] = a[i]
					i++
				} else {
					b[k] = a[j]
					j++
				}
			}
		}
		for k := lo; k < hi; k++ {
			if err := l.spend(ctx, 2); err != nil {
				return err
			}
			a[k] = b[k]
		}
	}
	return nil
}
func (l *nativeLease) textEqual(ctx context.Context, a, b nativeTextFacts) (bool, error) {
	if err := l.spend(ctx, 1); err != nil {
		return false, err
	}
	if len(a.canonical) != len(b.canonical) {
		return false, nil
	}
	for i := 0; i < len(a.canonical); {
		n := len(a.canonical) - i
		if n > 128 {
			n = 128
		}
		if err := l.spend(ctx, 2*n); err != nil {
			return false, err
		}
		if a.canonical[i:i+n] != b.canonical[i:i+n] {
			return false, nil
		}
		i += n
	}
	if err := l.check(ctx); err != nil {
		return false, err
	}
	return true, nil
}
func (l *nativeLease) textRange(ctx context.Context, s string, location, length int64) (string, bool, error) {
	if err := l.textInput(ctx, s); err != nil {
		return "", false, err
	}
	if location < 0 || length < 0 || location > int64(^uint64(0)>>1)-length {
		return "", false, fmt.Errorf("native text: invalid range")
	}
	end := location + length
	offset := int64(0)
	beginByte, endByte := -1, -1
	for i := 0; i < len(s); {
		if err := l.spend(ctx, 4); err != nil {
			return "", false, err
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		units := int64(1)
		if r > 0xffff {
			units = 2
		}
		if location >= offset && location < offset+units {
			beginByte = i
		}
		if end >= offset && end < offset+units {
			endByte = i
		}
		offset += units
		i += n
	}
	if location == offset {
		beginByte = len(s)
	}
	if end == offset {
		endByte = len(s)
	}
	if beginByte < 0 || endByte < 0 {
		return "", false, nil
	}
	n := endByte - beginByte
	if err := l.reserve(ctx, &l.text, n, l.limits.maxTextBytes); err != nil {
		return "", false, err
	}
	if err := l.spend(ctx, n); err != nil {
		return "", false, err
	}
	var builder strings.Builder
	builder.Grow(n)
	for i := 0; i < n; {
		k := n - i
		if k > 128 {
			k = 128
		}
		if err := l.spend(ctx, 2*k); err != nil {
			return "", false, err
		}
		builder.WriteString(s[beginByte+i : beginByte+i+k])
		i += k
	}
	out := builder.String()
	if err := l.check(ctx); err != nil {
		return "", false, err
	}
	return out, true, nil
}
