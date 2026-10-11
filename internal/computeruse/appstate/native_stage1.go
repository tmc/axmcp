package appstate

import (
	"context"
	"strings"
)

type nativeStage1Functions struct {
	rebuild func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error)
}

// nativeStage1 operates on a complete supplied current tree, without acquisition.
// Eligible incomplete Bool observations fail closed; fallback belongs to caller.
func nativeStage1(ctx context.Context, parent nativeItem, contextType byte, f nativeStage1Functions, b *nativeStage0Budget) (out nativeItem, modified bool, err error) {
	if ctx == nil {
		return nativeItem{}, false, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			err = e
		}
		if err != nil {
			out = nativeItem{}
			modified = false
		}
	}()
	if b == nil || !b.valid() {
		return nativeItem{}, false, ErrCaptureResourceLimit
	}
	out, err = nativeCloneItem(ctx, parent, b.depth, b)
	if err != nil {
		return
	}
	if !out.selectable || out.focused || out.row.Role == "AXTable" || out.row.Subrole == "AXTableRow" {
		return out, false, ctx.Err()
	}
	veto := false
	err = nativeStage1Visit(ctx, out.children, b, func(n nativeItem) error {
		veto = veto || n.selectable || n.valueSettable
		return nil
	})
	if err != nil {
		return
	}
	if veto {
		return out, false, ctx.Err()
	}
	if f.rebuild == nil {
		return nativeItem{}, false, ErrContextTreeUnavailable
	}
	// Validate every required observation before invoking any rebuild callback.
	err = nativeStage1Visit(ctx, out.children, b, func(n nativeItem) error {
		if n.row.scalarObservation.boolean.status != scalarObserved {
			return ErrContextTreeUnavailable
		}
		return nil
	})
	if err != nil {
		return
	}
	focusable := false
	fields := [3][]string{}
	textSize := 0
	add := func(n nativeItem) error {
		for i, s := range [3]string{n.description.text, n.value.text, n.title.text} {
			if s == "" {
				continue
			}
			count := len(s)
			if len(fields[i]) != 0 {
				count++
			}
			if e := b.reserve(ctx, &textSize, count, b.limits.maxTextBytes); e != nil {
				return e
			}
			if e := b.spend(ctx, 1); e != nil {
				return e
			}
			fields[i] = append(fields[i], s)
		}
		return nil
	}
	if err = add(out); err != nil {
		return
	}
	var selected []nativeItem
	err = nativeStage1Visit(ctx, out.children, b, func(n nativeItem) error {
		focusable = focusable || n.focusable
		if e := add(n); e != nil {
			return e
		}
		if n.row.scalarObservation.boolean.present {
			if e := b.reserve(ctx, &b.temporaryNodes, 1, b.limits.maxTemporaryNodes); e != nil {
				return e
			}
			if e := b.spend(ctx, 1); e != nil {
				return e
			}
			selected = append(selected, n)
		}
		return nil
	})
	if err != nil {
		return
	}
	out.focusable = focusable
	out.description = nativeOptionalString{strings.Join(fields[0], "\n"), true}
	out.value = nativeOptionalString{strings.Join(fields[1], "\n"), true}
	out.title = nativeOptionalString{strings.Join(fields[2], "\n"), true}
	out.row.Description, out.row.Value, out.row.Title = out.description.text, out.value.text, out.title.text
	out.children = nil
	if err = nativeInspectItem(ctx, out, b.depth, b); err != nil {
		return
	}
	for _, n := range selected {
		target, e := nativeCloneItem(ctx, n, b.depth+1, b)
		if e != nil {
			return nativeItem{}, false, e
		}
		destination, e := nativeCloneForest(ctx, out.children, b.depth+1, b)
		if e != nil {
			return nativeItem{}, false, e
		}
		rebuilt, e := nativeRebuild(ctx, destination, target, contextType, b.depth+1, f.rebuild, b)
		if ce := ctx.Err(); ce != nil {
			return nativeItem{}, false, ce
		}
		if e != nil {
			return nativeItem{}, false, e
		}
		out.children, e = nativeCloneForest(ctx, rebuilt, b.depth+1, b)
		if e != nil {
			return nativeItem{}, false, e
		}
		if e = nativeInspectItem(ctx, out, b.depth, b); e != nil {
			return nativeItem{}, false, e
		}
	}
	return out, true, ctx.Err()
}

func nativeStage1Visit(ctx context.Context, nodes []nativeItem, b *nativeStage0Budget, visit func(nativeItem) error) error {
	for _, n := range nodes {
		if err := b.spend(ctx, 1); err != nil {
			return err
		}
		if err := visit(n); err != nil {
			return err
		}
		if err := nativeStage1Visit(ctx, n.children, b, visit); err != nil {
			return err
		}
	}
	return ctx.Err()
}
