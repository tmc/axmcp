package appstate

import "context"

// nativeStage2Keep applies case2 to fully specified current working data.
// Flags and transformed actions are independent of capture identity and value
// settable state. This does not qualify acquisition or earlier transformations.
// False omits the whole subtree; it never requests descendant promotion.
func nativeStage2Keep(ctx context.Context, n nativeItem, contextType byte, b *nativeStage0Budget) (keep bool, err error) {
	if ctx == nil {
		return false, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			keep, err = false, e
		}
	}()
	if b == nil || !b.valid() {
		return false, ErrCaptureResourceLimit
	}
	if err = nativeInspectItem(ctx, n, b.depth, b); err != nil {
		return false, err
	}
	if err = b.spend(ctx, 1); err != nil {
		return false, err
	}
	if contextType != 0 && len(n.children) == 0 && !nativeStage2Descriptive(n.row) && n.row.Role != "AXImage" && !n.focused && !n.selected && !n.disclosing {
		return false, nil
	}
	return nativeStage2Evidence(ctx, n, true, b)
}

func nativeStage2Evidence(ctx context.Context, n nativeItem, root bool, b *nativeStage0Budget) (bool, error) {
	if err := b.spend(ctx, 1); err != nil {
		return false, err
	}
	if n.focusable || n.selectable || nativeStage2Descriptive(n.row) || root && n.row.Role == "AXImage" {
		return true, nil
	}
	for _, action := range n.actions {
		if err := b.spend(ctx, 1); err != nil {
			return false, err
		}
		if action != "scrollToVisible" && action != "showMenu" {
			return true, nil
		}
	}
	for _, child := range n.children {
		keep, err := nativeStage2Evidence(ctx, child, false, b)
		if err != nil || keep {
			return keep, err
		}
	}
	return false, ctx.Err()
}

func nativeStage2Descriptive(n ContextNode) bool {
	return n.Description != "" || n.Value != "" || n.Title != "" || n.Placeholder != ""
}
