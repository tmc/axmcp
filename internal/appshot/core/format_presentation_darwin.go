package core

import (
	"errors"
	"strings"
	"time"

	"github.com/tmc/axmcp/internal/appshotlex"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

// presentationLine uses the qualified selected-type-2 options: no element ID,
// detail text enabled. Render admission and depth are supplied by the adapter.
func presentationLine(row appstate.ContextPresentationRow) string {
	text, _ := appshotlex.Row(*row.Node) // validated before any formatting
	if row.DetailText.Present {
		text += " " + row.DetailText.Text
	}
	return strings.Repeat("\t", row.Depth) + text
}

func presentationSuffix(p appstate.ContextPresentation) string {
	if p.SelectedText.Present {
		return "\nSelected text: ```\n" + p.SelectedText.Text + "\n```\n\n" + selectionNote
	}
	if len(p.Focus) == 1 {
		return "\nThe focused UI element is " + presentationLine(p.Focus[0])
	}
	if len(p.Focus) > 1 {
		lines := make([]string, len(p.Focus)-1)
		for i, row := range p.Focus[1:] {
			lines[i] = presentationLine(row)
		}
		return "\nSelected:\n" + strings.Join(lines, "\n") + "\n\n" + selectionNote
	}
	return ""
}

func formatPresentation(app computeruse.AppInfo, window computeruse.WindowInfo, image *ImageInfo, p appstate.ContextPresentation, o Options, preambleTitle string) (string, TreeInfo, error) {
	if o.MaxNodes < 1 || o.MaxTextBytes < 1 || p.RawNodeCount < 1 || p.OmittedSecureValues < 0 || p.OmittedSecureValues > p.RawNodeCount {
		return "", TreeInfo{}, NewError("tree_unavailable", errors.New("invalid presentation"))
	}
	if len(p.Body) > 10000 || len(p.Focus) > 10000-len(p.Body) {
		return "", TreeInfo{}, NewError("resource_limit", errors.New("presentation exceeds occurrence limit"))
	}
	for _, text := range []string{app.Name, app.BundleID, window.Title, preambleTitle, p.SelectedText.Text} {
		if len(text) > o.MaxTextBytes {
			return "", TreeInfo{}, NewError("resource_limit", errors.New("presentation text exceeds budget"))
		}
	}
	// Admission limits belong to capture. Output limits are a separate policy;
	// retain complete focus data even when fewer body rows fit.
	remainingInput := o.MaxTextBytes - len(p.SelectedText.Text)
	for _, rows := range [][]appstate.ContextPresentationRow{p.Body, p.Focus} {
		for _, row := range rows {
			size, err := appstate.PresentationNodeTextBytes(row.Node, remainingInput)
			if err != nil {
				code := "tree_unavailable"
				if errors.Is(err, appstate.ErrCaptureResourceLimit) {
					code = "resource_limit"
				}
				return "", TreeInfo{}, NewError(code, err)
			}
			if len(row.DetailText.Text) > remainingInput-size {
				return "", TreeInfo{}, NewError("resource_limit", errors.New("presentation input exceeds text budget"))
			}
			remainingInput -= size + len(row.DetailText.Text)
		}
	}
	for _, rows := range [][]appstate.ContextPresentationRow{p.Body, p.Focus} {
		previous := -1
		for _, row := range rows {
			if err := appstate.ValidatePresentationNode(row.Node, o.MaxTextBytes); err != nil {
				code := "tree_unavailable"
				if errors.Is(err, appstate.ErrCaptureResourceLimit) {
					code = "resource_limit"
				}
				return "", TreeInfo{}, NewError(code, err)
			}
			if len(row.DetailText.Text) > o.MaxTextBytes {
				return "", TreeInfo{}, NewError("resource_limit", errors.New("presentation detail exceeds text budget"))
			}
			if row.Depth < 0 || row.Depth > previous+1 || row.Depth >= 10000 || !row.DetailText.Present && row.DetailText.Text != "" || !row.RawPosition.Present && row.RawPosition.Value != 0 || row.RawPosition.Present && row.RawPosition.Value < 0 || !row.RenderElementID.Present && row.RenderElementID.Value != 0 || row.RenderElementID.Present && row.RenderElementID.Value < 0 {
				return "", TreeInfo{}, NewError("tree_unavailable", errors.New("invalid presentation row"))
			}
			previous = row.Depth
		}
	}
	if !p.SelectedText.Present && p.SelectedText.Text != "" {
		return "", TreeInfo{}, NewError("tree_unavailable", errors.New("invalid selected text"))
	}
	if !p.SelectedText.Present {
		remaining := o.MaxTextBytes
		for _, row := range p.Focus {
			line := body(presentationLine(row))
			if len(line) > remaining {
				return "", TreeInfo{}, NewError("resource_limit", errors.New("focus presentation exceeds text budget"))
			}
			remaining -= len(line)
		}
	}
	header := contextHeader(app, window, image)
	preamble := body(nativePreamble(app.Name, preambleTitle))
	suffix := body(presentationSuffix(p))
	const closing = "\n</appshot>"
	const marker = "\n[accessibility tree truncated]"
	if len(header)+len(preamble)+len(suffix)+len(marker)+len(closing) > o.MaxTextBytes {
		return "", TreeInfo{}, NewError("resource_limit", errors.New("presentation framing and footer exceed text budget"))
	}
	var b strings.Builder
	b.WriteString(header)
	b.WriteString(preamble)
	info := TreeInfo{NodeCount: p.RawNodeCount, OmittedSecureValues: p.OmittedSecureValues}
	for i, row := range p.Body {
		if i >= o.MaxNodes {
			info.Truncated, info.Limit = true, "max_nodes"
			break
		}
		line := "\n" + body(presentationLine(row))
		if b.Len()+len(line)+len(suffix)+len(marker)+len(closing) > o.MaxTextBytes {
			info.Truncated, info.Limit = true, "max_text_bytes"
			break
		}
		b.WriteString(line)
	}
	b.WriteString(suffix)
	if info.Truncated {
		b.WriteString(marker)
	}
	b.WriteString(closing)
	return b.String(), info, nil
}

func buildPresentation(app computeruse.AppInfo, window computeruse.WindowInfo, birth ProcessStart, presentation *appstate.ContextPresentation, data []byte, metadata *computeruse.ScreenshotInfo, options Options, started, finished time.Time, preambleTitle string) (Result, error) {
	if presentation == nil {
		return Result{}, NewError("tree_unavailable", errors.New("missing native presentation"))
	}
	o, err := options.Normalize()
	if err != nil {
		return Result{}, err
	}
	return buildCapture(app, window, birth, data, metadata, o, started, finished, func(image *ImageInfo, o Options) (string, TreeInfo, error) {
		return formatPresentation(app, window, image, *presentation, o, preambleTitle)
	})
}
