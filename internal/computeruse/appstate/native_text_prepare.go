package appstate

import (
	"context"
	"strings"

	"github.com/tmc/axmcp/internal/appshotlex"
)

// prepareLexicalText snapshots current constructor state after transforms. The
// producer has already qualified sender and secondary action descriptions.
func (l *nativeLease) prepareLexicalText(ctx context.Context, s appshotlex.NativeState) (out appshotlex.NativeNode, err error) {
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			out = appshotlex.NativeNode{}
		}
	}()
	if err = l.spend(ctx, 32); err != nil {
		return
	}
	if err = appshotlex.ValidateState(s); err != nil {
		return
	}
	if err = l.reserve(ctx, &l.budget.temporaryNodes, len(s.SecondaryActions), l.budget.limits.maxTemporaryNodes); err != nil {
		return
	}
	// Storage is charged before make, including string headers in the action
	// array. Division avoids overflow even for malformed supplied slices.
	if len(s.SecondaryActions) > (l.limits.maxTextBytes-l.text)/16 {
		return out, ErrCaptureResourceLimit
	}
	if err = l.reserve(ctx, &l.text, 16*len(s.SecondaryActions), l.limits.maxTextBytes); err != nil {
		return
	}
	if err = l.spend(ctx, len(s.SecondaryActions)); err != nil {
		return
	}
	copyText := func(v string) (string, error) {
		if len(v) > l.limits.maxTextBytes-l.text {
			return "", ErrCaptureResourceLimit
		}
		if e := l.textInput(ctx, v); e != nil {
			return "", e
		}
		if e := l.reserve(ctx, &l.text, len(v), l.limits.maxTextBytes); e != nil {
			return "", e
		}
		if e := l.spend(ctx, len(v)); e != nil {
			return "", e
		}
		var b strings.Builder
		b.Grow(len(v))
		for start := 0; start < len(v); {
			if e := l.check(ctx); e != nil {
				return "", e
			}
			end := start + min(256, len(v)-start)
			b.WriteString(v[start:end])
			start = end
		}
		return b.String(), nil
	}
	for _, t := range [...]*appshotlex.Text{&s.RoleDescription, &s.Title, &s.Description, &s.Help, &s.Value, &s.ValueDescription, &s.Placeholder, &s.Identifier, &s.ValueType, &s.URLDetail} {
		t.Value, err = copyText(t.Value)
		if err != nil {
			return
		}
	}
	actions := s.SecondaryActions
	if actions != nil {
		s.SecondaryActions = make([]string, len(actions))
	}
	joinBytes := 0
	for i, action := range actions {
		if err = l.spend(ctx, 1); err != nil {
			return
		}
		s.SecondaryActions[i], err = copyText(action)
		if err != nil {
			return
		}
		extra := len(action)
		if i > 0 {
			if extra > l.limits.maxTextBytes-2 {
				return out, ErrCaptureResourceLimit
			}
			extra += 2
		}
		if extra > l.limits.maxTextBytes-joinBytes {
			return out, ErrCaptureResourceLimit
		}
		joinBytes += extra
	}
	identifier, e := l.textFacts(ctx, s.Identifier.Value)
	if e != nil {
		return out, e
	}
	out.IdentifierExcluded = identifier.prefixUnderscore || identifier.prefixNS
	if s.ValueType.Present {
		valueType, e := l.textFacts(ctx, s.ValueType.Value)
		if e != nil {
			return out, e
		}
		literal, e := l.textFacts(ctx, "string")
		if e != nil {
			return out, e
		}
		out.ValueTypeIsString, err = l.textEqual(ctx, valueType, literal)
		if err != nil {
			return
		}
	}
	// Candidates and Validate each allocate up to eleven 64-byte records,
	// format two ranges (two decimal temporaries plus joined text), and join
	// actions. Fund their independent work and allocation before either call.
	fundCandidates := func() error {
		if e := l.reserve(ctx, &l.budget.temporaryNodes, 11, l.budget.limits.maxTemporaryNodes); e != nil {
			return e
		}
		if e := l.reserve(ctx, &l.text, 11*64, l.limits.maxTextBytes); e != nil {
			return e
		}
		if e := l.spend(ctx, 32+len(actions)); e != nil {
			return e
		}
		for _, r := range [...]appshotlex.Range{s.Rows, s.Columns} {
			if r.Present && r.Lower >= 0 && r.Lower < r.Upper {
				if e := l.reserve(ctx, &l.text, 82, l.limits.maxTextBytes); e != nil {
					return e
				}
				if e := l.spend(ctx, 82); e != nil {
					return e
				}
			}
		}
		if e := l.reserve(ctx, &l.text, joinBytes, l.limits.maxTextBytes); e != nil {
			return e
		}
		return l.spend(ctx, joinBytes)
	}
	if err = fundCandidates(); err != nil {
		return
	}
	out.State = s
	out.Payload, err = appshotlex.Candidates(s, out.IdentifierExcluded)
	if err != nil {
		return
	}
	// Fixed stack storage bounds the source's eleven candidate comparisons.
	var facts [11]nativeTextFacts
	for i := range out.Payload {
		facts[i], err = l.textFacts(ctx, out.Payload[i].Text)
		if err != nil {
			return
		}
		out.Payload[i].SortClass = facts[i].characters < 101 || facts[i].containsLF
		for j := 0; j < i; j++ {
			var equal bool
			equal, err = l.textEqual(ctx, facts[j], facts[i])
			if err != nil {
				return
			}
			if equal {
				out.Payload[i].FirstEqual = j
				break
			}
		}
	}
	if err = fundCandidates(); err != nil {
		return
	}
	// Validate's text comparisons also scan both candidate spellings.
	for _, p := range out.Payload {
		if err = l.spend(ctx, len(p.Text)); err != nil {
			return
		}
		if err = l.spend(ctx, len(p.Text)); err != nil {
			return
		}
	}
	err = appshotlex.Validate(out)
	return
}
