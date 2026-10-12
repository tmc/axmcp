package appstate

import (
	"context"
	"slices"
	"strings"

	"github.com/tmc/axmcp/internal/appshotlex"
)

// ContextPresentationText preserves absent and present-empty text.
type ContextPresentationText struct {
	Text    string
	Present bool
}

// ContextPresentationIndex is copied provenance, not an action target.
type ContextPresentationIndex struct {
	Value   int
	Present bool
}

// ContextPresentationRow is one occurrence in an admitted render forest.
// Depth belongs to that forest; RawPosition belongs to acquisition.
type ContextPresentationRow struct {
	Node                         *appshotlex.NativeNode
	Depth                        int
	RawPosition, RenderElementID ContextPresentationIndex
	DetailText                   ContextPresentationText
}

// ContextPresentation is the handle-free result of completed native rendering.
// Body and Focus are independent depth-first occurrence lists. Empty Body is
// valid after transformation of a nonempty raw capture.
type ContextPresentation struct {
	Body, Focus                       []ContextPresentationRow
	SelectedText                      ContextPresentationText
	RawNodeCount, OmittedSecureValues int
}

// CopyContextPresentation validates and copies a completed presentation before
// the caller closes its capture lease. Limits bound both forests cumulatively;
// callers must also charge acquisition and temporary work to their own ledger.
func CopyContextPresentation(ctx context.Context, p ContextPresentation, maxNodes, maxTextBytes int) (ContextPresentation, error) {
	if ctx == nil {
		return ContextPresentation{}, ErrContextTreeUnavailable
	}
	if err := ctx.Err(); err != nil {
		return ContextPresentation{}, err
	}
	if maxNodes < 1 || maxTextBytes < 1 || p.RawNodeCount < 1 || p.OmittedSecureValues < 0 || p.OmittedSecureValues > p.RawNodeCount || len(p.Body) > maxNodes || len(p.Focus) > maxNodes-len(p.Body) {
		return ContextPresentation{}, ErrCaptureResourceLimit
	}
	if !p.SelectedText.Present && p.SelectedText.Text != "" {
		return ContextPresentation{}, ErrContextTreeUnavailable
	}
	remaining := maxTextBytes
	for _, rows := range [][]ContextPresentationRow{p.Body, p.Focus} {
		previous := -1
		for _, row := range rows {
			if err := ctx.Err(); err != nil {
				return ContextPresentation{}, err
			}
			if row.Depth < 0 || row.Depth >= maxNodes || row.Depth > previous+1 || !validPresentationIndex(row.RawPosition) || !validPresentationIndex(row.RenderElementID) || !row.DetailText.Present && row.DetailText.Text != "" {
				return ContextPresentation{}, ErrContextTreeUnavailable
			}
			previous = row.Depth
			size, _, err := presentationNodeBounds(row.Node, remaining)
			if err != nil {
				return ContextPresentation{}, err
			}
			if len(row.DetailText.Text) > remaining-size {
				return ContextPresentation{}, ErrCaptureResourceLimit
			}
			remaining -= size + len(row.DetailText.Text)
		}
	}
	if len(p.SelectedText.Text) > remaining {
		return ContextPresentation{}, ErrCaptureResourceLimit
	}
	for _, rows := range [][]ContextPresentationRow{p.Body, p.Focus} {
		for _, row := range rows {
			if err := ctx.Err(); err != nil {
				return ContextPresentation{}, err
			}
			if err := ValidatePresentationNode(row.Node, maxTextBytes); err != nil {
				return ContextPresentation{}, err
			}
		}
	}
	cloneRows := func(rows []ContextPresentationRow) ([]ContextPresentationRow, error) {
		out := make([]ContextPresentationRow, len(rows))
		for i, row := range rows {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			n := *row.Node
			clonePresentationNode(&n)
			row.Node = &n
			row.DetailText.Text = strings.Clone(row.DetailText.Text)
			out[i] = row
		}
		return out, nil
	}
	var err error
	p.Body, err = cloneRows(p.Body)
	if err != nil {
		return ContextPresentation{}, err
	}
	p.Focus, err = cloneRows(p.Focus)
	if err != nil {
		return ContextPresentation{}, err
	}
	p.SelectedText.Text = strings.Clone(p.SelectedText.Text)
	if err := ctx.Err(); err != nil {
		return ContextPresentation{}, err
	}
	return p, nil
}

func validPresentationIndex(i ContextPresentationIndex) bool {
	return i.Value >= 0 && (i.Present || i.Value == 0)
}

// PresentationNodeTextBytes bounds retained lexical text without rendering.
func PresentationNodeTextBytes(n *appshotlex.NativeNode, limit int) (int, error) {
	size, _, err := presentationNodeBounds(n, limit)
	return size, err
}

// ValidatePresentationNode bounds input before invoking the shared lexer.
// It validates copied state, not the authenticity of supplied Unicode facts.
func ValidatePresentationNode(n *appshotlex.NativeNode, maxTextBytes int) error {
	if _, _, err := presentationNodeBounds(n, maxTextBytes); err != nil {
		return err
	}
	text, err := appshotlex.Row(*n)
	if err != nil || text == "" {
		return ErrContextTreeUnavailable
	}
	return nil
}

// Bounds are length-only: no joins, comparisons or Unicode scans before admission.
// The transient envelope funds repeated Candidates/Validate/Row materializations.
func presentationNodeBounds(n *appshotlex.NativeNode, limit int) (size, transient int, err error) {
	if n == nil {
		return 0, 0, ErrContextTreeUnavailable
	}
	if limit < 0 || len(n.Payload) > 11 || len(n.State.SecondaryActions) > 10000 {
		return 0, 0, ErrCaptureResourceLimit
	}
	add := func(v int) bool {
		if v < 0 || v > limit-size {
			return false
		}
		size += v
		return true
	}
	s := &n.State
	for _, t := range []*appshotlex.Text{&s.RoleDescription, &s.Title, &s.Description, &s.Help, &s.Value, &s.ValueDescription, &s.Placeholder, &s.Identifier, &s.ValueType, &s.URLDetail} {
		if !add(len(t.Value)) {
			return 0, 0, ErrCaptureResourceLimit
		}
	}
	aggregate := 0
	for i, v := range s.SecondaryActions {
		if !add(len(v)) {
			return 0, 0, ErrCaptureResourceLimit
		}
		if len(v) > limit-aggregate {
			return 0, 0, ErrCaptureResourceLimit
		}
		aggregate += len(v)
		if i > 0 {
			if aggregate > limit-2 {
				return 0, 0, ErrCaptureResourceLimit
			}
			aggregate += 2
		}
	}
	for _, p := range n.Payload {
		if !add(len(p.Text)) {
			return 0, 0, ErrCaptureResourceLimit
		}
	}
	// Row calls Validate, which builds up to11 Candidates and an action join.
	// Row then builds modifiers, labelled payload strings, payload join and outer
	// join. Each input spelling occurs in at most these five temporary strings;
	// 32 copies also cover comparison scans and clone/validation repetition.
	// 2048 covers11 labels, seven modifiers, two signed ranges and slice metadata.
	// Actual slice entries are separately funded by lease temporaryNodes.
	maxInt := int(^uint(0) >> 1)
	if size > (maxInt-2048)/32 || aggregate > (maxInt-2048)/32 {
		return 0, 0, ErrCaptureResourceLimit
	}
	transient = 2048 + 32*size + 32*aggregate
	if transient < 0 || transient > maxInt/4 {
		return 0, 0, ErrCaptureResourceLimit
	}
	return size, transient, nil
}

func clonePresentationNode(n *appshotlex.NativeNode) {
	s := &n.State
	for _, t := range []*appshotlex.Text{&s.RoleDescription, &s.Title, &s.Description, &s.Help, &s.Value, &s.ValueDescription, &s.Placeholder, &s.Identifier, &s.ValueType, &s.URLDetail} {
		t.Value = strings.Clone(t.Value)
	}
	s.SecondaryActions = slices.Clone(s.SecondaryActions)
	for i := range s.SecondaryActions {
		s.SecondaryActions[i] = strings.Clone(s.SecondaryActions[i])
	}
	n.Payload = slices.Clone(n.Payload)
	for i := range n.Payload {
		n.Payload[i].Text = strings.Clone(n.Payload[i].Text)
	}
}
