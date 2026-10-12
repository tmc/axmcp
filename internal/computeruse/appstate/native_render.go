package appstate

import (
	"context"
	"strconv"
	"strings"

	"github.com/tmc/axmcp/internal/appshotlex"
)

type nativeRenderRange struct{ lower, upper int64 }
type nativeRenderSubset struct {
	present, rangesPresent bool
	count                  int64
	ranges                 []nativeRenderRange
}

// Inputs are immutable caller-owned prepared scalars until final copying.
type nativeRenderItem struct {
	node                         *appshotlex.NativeNode
	rawPosition, renderElementID ContextPresentationIndex
	subset                       nativeRenderSubset
	children                     []nativeRenderItem
}
type nativeMappedItem struct {
	row      ContextPresentationRow
	children []*nativeMappedItem
}

func nativeRenderForest(ctx context.Context, roots []nativeRenderItem, l *nativeLease) (out []ContextPresentationRow, err error) {
	if err = l.check(ctx); err != nil {
		return nil, err
	}
	defer func() {
		if e := l.check(ctx); e != nil {
			err = e
		}
		if err != nil {
			out = nil
		}
	}()
	count := 0
	var inspect func([]nativeRenderItem, int) error
	inspect = func(nodes []nativeRenderItem, depth int) error {
		if len(nodes) == 0 {
			return nil
		}
		if depth > l.budget.limits.maxDepth {
			return ErrCaptureResourceLimit
		}
		for _, n := range nodes {
			if err := l.spend(ctx, 1); err != nil {
				return err
			}
			count++
			if count > l.budget.limits.maxNodes {
				return ErrCaptureResourceLimit
			}
			if !validPresentationIndex(n.rawPosition) || !validPresentationIndex(n.renderElementID) || !n.subset.present && (n.subset.rangesPresent || n.subset.count != 0 || len(n.subset.ranges) > 0) || !n.subset.rangesPresent && len(n.subset.ranges) > 0 {
				return ErrContextTreeUnavailable
			}
			if len(n.subset.ranges) > l.budget.limits.maxTargetEntries {
				return ErrCaptureResourceLimit
			}
			if n.node == nil {
				return ErrContextTreeUnavailable
			}
			entriesBefore := len(n.node.State.SecondaryActions) + len(n.node.Payload) + 1
			if entriesBefore < 0 || entriesBefore > l.budget.limits.maxTemporaryNodes-l.budget.temporaryNodes {
				return ErrCaptureResourceLimit
			}
			if err := l.spend(ctx, entriesBefore); err != nil {
				return err
			}
			if err := l.budget.reserve(ctx, &l.budget.temporaryNodes, entriesBefore, l.budget.limits.maxTemporaryNodes); err != nil {
				return err
			}
			_, cost, err := presentationNodeBounds(n.node, l.limits.maxTextBytes-l.text)
			if err != nil {
				return err
			}
			// Actual Candidates/Row arrays (up to11 each), modifier/parts arrays,
			// subset span array and one prepared-node container; two Row envelopes.
			entries := len(n.node.State.SecondaryActions) + len(n.node.Payload) + len(n.subset.ranges) + 96
			if entries < 0 {
				return ErrCaptureResourceLimit
			}
			if err = l.budget.reserve(ctx, &l.budget.temporaryNodes, entries, l.budget.limits.maxTemporaryNodes); err != nil {
				return err
			}
			// Two Row invocations (validation/admission), their comparisons and joins,
			// plus detail range assembly and adjacency storage are funded in advance.
			if len(n.subset.ranges) > (int(^uint(0)>>1)-128)/256 {
				return ErrCaptureResourceLimit
			}
			// Per pair: two signed decimal strings (40), pair concat (41),
			// spans join (43), final detail concat (43); 256 covers167 bytes
			// plus spare separators. 128 covers count and framing.
			extra := len(n.subset.ranges)*256 + 128
			if extra < 0 || cost > int(^uint(0)>>1)/2-extra {
				return ErrCaptureResourceLimit
			}
			cost = cost*2 + extra
			if err = l.reserve(ctx, &l.text, cost, l.limits.maxTextBytes); err != nil {
				return err
			}
			if err = l.spend(ctx, cost); err != nil {
				return err
			}
			if err = inspect(n.children, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err = inspect(roots, 0); err != nil {
		return nil, err
	}
	if err = l.budget.reserve(ctx, &l.budget.temporaryNodes, count*3, l.budget.limits.maxTemporaryNodes); err != nil {
		return nil, err
	}
	var mappedRoots []*nativeMappedItem
	var mapNodes func([]nativeRenderItem, *nativeMappedItem) error
	mapNodes = func(nodes []nativeRenderItem, parent *nativeMappedItem) error {
		for _, n := range nodes {
			if err := l.spend(ctx, 1); err != nil {
				return err
			}
			text, err := appshotlex.Row(*n.node)
			if err != nil {
				return ErrContextTreeUnavailable
			}
			var mapped *nativeMappedItem
			if text != "" {
				row := ContextPresentationRow{Node: n.node, RawPosition: n.rawPosition, RenderElementID: n.renderElementID}
				if n.subset.present && n.subset.rangesPresent {
					spans := make([]string, len(n.subset.ranges))
					for i, r := range n.subset.ranges {
						spans[i] = strconv.FormatInt(r.lower, 10) + "-" + strconv.FormatInt(r.upper, 10)
					}
					row.DetailText = ContextPresentationText{Present: true, Text: "(showing " + strings.Join(spans, ", ") + " of " + strconv.FormatInt(n.subset.count, 10) + " items)"}
				}
				mapped = &nativeMappedItem{row: row}
				if parent == nil {
					mappedRoots = append(mappedRoots, mapped)
				} else {
					parent.children = append(parent.children, mapped)
				}
			}
			if err = mapNodes(n.children, mapped); err != nil {
				return err
			}
		}
		return nil
	}
	if err = mapNodes(roots, nil); err != nil {
		return nil, err
	}
	var flatten func([]*nativeMappedItem, int) error
	flatten = func(nodes []*nativeMappedItem, depth int) error {
		for _, n := range nodes {
			if err := l.spend(ctx, 1); err != nil {
				return err
			}
			row := n.row
			row.Depth = depth
			out = append(out, row)
			if err := flatten(n.children, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	err = flatten(mappedRoots, 0)
	return
}

// The public copier is independently bounded; this wrapper funds its actual
// validation/assembly/clone work using the same live capture ledger.
func nativeCopyPresentation(ctx context.Context, l *nativeLease, p ContextPresentation, maxNodes, maxTextBytes int) (ContextPresentation, error) {
	if err := l.check(ctx); err != nil {
		return ContextPresentation{}, err
	}
	if len(p.Body) > maxNodes || len(p.Focus) > maxNodes-len(p.Body) {
		return ContextPresentation{}, ErrCaptureResourceLimit
	}
	cost := len(p.SelectedText.Text)
	for _, rows := range [][]ContextPresentationRow{p.Body, p.Focus} {
		for _, r := range rows {
			if r.Node == nil {
				return ContextPresentation{}, ErrContextTreeUnavailable
			}
			entriesBefore := len(r.Node.State.SecondaryActions) + len(r.Node.Payload) + 1
			if entriesBefore < 0 || entriesBefore > l.budget.limits.maxTemporaryNodes-l.budget.temporaryNodes {
				return ContextPresentation{}, ErrCaptureResourceLimit
			}
			if err := l.spend(ctx, entriesBefore); err != nil {
				return ContextPresentation{}, err
			}
			if err := l.budget.reserve(ctx, &l.budget.temporaryNodes, entriesBefore, l.budget.limits.maxTemporaryNodes); err != nil {
				return ContextPresentation{}, err
			}
			size, temp, err := presentationNodeBounds(r.Node, l.limits.maxTextBytes-l.text)
			if err != nil {
				return ContextPresentation{}, err
			}
			entries := len(r.Node.State.SecondaryActions) + len(r.Node.Payload) + 96
			if entries < 0 {
				return ContextPresentation{}, ErrCaptureResourceLimit
			}
			if err = l.budget.reserve(ctx, &l.budget.temporaryNodes, entries, l.budget.limits.maxTemporaryNodes); err != nil {
				return ContextPresentation{}, err
			}
			maxInt := int(^uint(0) >> 1)
			if temp > maxInt-size-len(r.DetailText.Text) || cost > maxInt-temp-size-len(r.DetailText.Text) {
				return ContextPresentation{}, ErrCaptureResourceLimit
			}
			cost += temp + size + len(r.DetailText.Text)
		}
	}
	if err := l.reserve(ctx, &l.text, cost, l.limits.maxTextBytes); err != nil {
		return ContextPresentation{}, err
	}
	if err := l.spend(ctx, cost); err != nil {
		return ContextPresentation{}, err
	}
	if err := l.budget.reserve(ctx, &l.budget.temporaryNodes, len(p.Body)+len(p.Focus), l.budget.limits.maxTemporaryNodes); err != nil {
		return ContextPresentation{}, err
	}
	out, err := CopyContextPresentation(ctx, p, maxNodes, maxTextBytes)
	if e := l.check(ctx); e != nil {
		err = e
	}
	if err != nil {
		return ContextPresentation{}, err
	}
	return out, nil
}
