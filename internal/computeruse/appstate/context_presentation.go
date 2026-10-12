package appstate

import (
	"context"
	"strings"

	"github.com/tmc/axmcp/internal/computeruse"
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

// ContextPresentationNode contains only scalar inputs to lexical rendering.
type ContextPresentationNode struct {
	Role, Subrole, RoleDescription                                      string
	RoleDescriptionPresent                                              bool
	Title, Description, Help, Value, ValueDescription, Placeholder, URL string
	SecureValue, FloatValue, Settable, WebDocument                      bool
	ValueType                                                           computeruse.ValueType
}

// ContextPresentationRow is one occurrence in an admitted render forest.
// Depth belongs to that forest; RawPosition belongs to acquisition.
type ContextPresentationRow struct {
	Node                         ContextPresentationNode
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
	copyText := func(s string) (string, error) {
		if len(s) > remaining {
			return "", ErrCaptureResourceLimit
		}
		remaining -= len(s)
		return strings.Clone(s), nil
	}
	var err error
	p.SelectedText.Text, err = copyText(p.SelectedText.Text)
	if err != nil {
		return ContextPresentation{}, err
	}
	copyRows := func(rows []ContextPresentationRow) ([]ContextPresentationRow, error) {
		out := make([]ContextPresentationRow, len(rows))
		previous := -1
		for i, row := range rows {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if row.Depth < 0 || row.Depth >= maxNodes || row.Depth > previous+1 || (!row.RawPosition.Present && row.RawPosition.Value != 0) || (row.RawPosition.Present && row.RawPosition.Value < 0) || (!row.RenderElementID.Present && row.RenderElementID.Value != 0) || (row.RenderElementID.Present && row.RenderElementID.Value < 0) || (!row.DetailText.Present && row.DetailText.Text != "") {
				return nil, ErrContextTreeUnavailable
			}
			previous = row.Depth
			n := &row.Node
			if !n.ValueType.Known && (n.ValueType.Present || n.ValueType.Name != "") || n.ValueType.Known && !n.ValueType.Present && n.ValueType.Name != "" {
				return nil, ErrContextTreeUnavailable
			}
			for _, field := range []*string{&n.Role, &n.Subrole, &n.RoleDescription, &n.Title, &n.Description, &n.Help, &n.Value, &n.ValueDescription, &n.Placeholder, &n.URL, &n.ValueType.Name, &row.DetailText.Text} {
				*field, err = copyText(*field)
				if err != nil {
					return nil, err
				}
			}
			out[i] = row
		}
		return out, nil
	}
	p.Body, err = copyRows(p.Body)
	if err == nil {
		p.Focus, err = copyRows(p.Focus)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return ContextPresentation{}, err
	}
	return p, nil
}
