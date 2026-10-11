package appstate

import "context"

type nativePipelineFunctions struct {
	stage0 nativeStage0Functions
	stage1 nativeStage1Functions
}

// nativeTransform accepts only the supplied default context2 profile. Its
// callbacks must implement reconstruction, not cached transplantation. No live
// acquisition, lease or action authority is created by this pure visitor.
func nativeTransform(ctx context.Context, parent nativeItem, contextType byte, f nativePipelineFunctions, b *nativeStage0Budget) (out nativeItem, keep bool, err error) {
	if ctx == nil {
		return nativeItem{}, false, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			err = e
		}
		if err != nil {
			out, keep = nativeItem{}, false
		}
	}()
	if err = nativePipelineValid(ctx, contextType, f, b); err != nil {
		return
	}
	if err = nativeInspectItem(ctx, parent, b.depth, b); err != nil {
		return
	}
	if err = nativeDefaultActions(ctx, []nativeItem{parent}, b); err != nil {
		return
	}
	// Every supplied reconstruction is checked independently. Generic stage2
	// tests permit actions; the qualified default profile does not.
	wrap := func(rebuild func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error)) func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
		return func(ctx context.Context, destination []nativeItem, target nativeItem, mode byte, b *nativeStage0Budget) ([]nativeItem, error) {
			nodes, err := rebuild(ctx, destination, target, mode, b)
			if e := ctx.Err(); e != nil {
				return nil, e
			}
			if err != nil {
				return nil, err
			}
			size := nativeTreeSize{}
			for _, node := range nodes {
				if _, err := nativeCopyItem(ctx, node, b.depth, b, &size, false); err != nil {
					return nil, err
				}
			}
			if err := nativeDefaultActions(ctx, nodes, b); err != nil {
				return nil, err
			}
			return nodes, ctx.Err()
		}
	}
	f.stage0.rebuild = wrap(f.stage0.rebuild)
	f.stage1.rebuild = wrap(f.stage1.rebuild)
	return nativeTransformItem(ctx, parent, contextType, f, b)
}

func nativeDefaultActions(ctx context.Context, nodes []nativeItem, b *nativeStage0Budget) error {
	for _, n := range nodes {
		if err := b.spend(ctx, 1); err != nil {
			return err
		}
		if len(n.actions) != 0 {
			return ErrContextTreeUnavailable
		}
		if err := nativeDefaultActions(ctx, n.children, b); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func nativeTransformItem(ctx context.Context, parent nativeItem, contextType byte, f nativePipelineFunctions, b *nativeStage0Budget) (out nativeItem, keep bool, err error) {
	depth := b.depth
	defer func() {
		b.depth = depth
		if e := ctx.Err(); e != nil {
			err = e
		}
		if err != nil {
			out, keep = nativeItem{}, false
		}
	}()
	if err = b.spend(ctx, 1); err != nil {
		return
	}
	out, _, err = nativeStage0(ctx, parent, contextType, f.stage0, b)
	if err != nil {
		return
	}
	out, _, err = nativeStage1(ctx, out, contextType, f.stage1, b)
	if err != nil {
		return
	}
	keep, err = nativeStage2Keep(ctx, out, contextType, b)
	if err != nil {
		return
	}
	if !keep {
		return nativeItem{}, false, nil
	}
	// Parent is retained now. Child changes never trigger an upward recheck.
	children := out.children
	out.children = nil
	for _, child := range children {
		b.depth = depth + 1
		var transformed nativeItem
		var childKeep bool
		transformed, childKeep, err = nativeTransformItem(ctx, child, contextType, f, b)
		b.depth = depth
		if err != nil {
			return
		}
		if childKeep {
			if err = b.spend(ctx, 1); err != nil {
				return
			}
			if err = b.reserve(ctx, &b.temporaryNodes, 1, b.limits.maxTemporaryNodes); err != nil {
				return
			}
			out.children = append(out.children, transformed)
		}
	}
	if err = nativeInspectItem(ctx, out, depth, b); err != nil {
		return
	}
	return out, true, ctx.Err()
}

func nativeTransformForest(ctx context.Context, nodes []nativeItem, contextType byte, f nativePipelineFunctions, b *nativeStage0Budget) (out []nativeItem, err error) {
	if ctx == nil {
		return nil, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			err = e
		}
		if err != nil {
			out = nil
		}
	}()
	if err = nativePipelineValid(ctx, contextType, f, b); err != nil {
		return
	}
	// Forest admission shares a single snapshot size and cumulative ledger.
	nodes, err = nativeCloneForest(ctx, nodes, b.depth, b)
	if err != nil {
		return
	}
	if err = nativeDefaultActions(ctx, nodes, b); err != nil {
		return
	}
	for _, node := range nodes {
		transformed, keep, e := nativeTransform(ctx, node, contextType, f, b)
		if e != nil {
			return nil, e
		}
		if keep {
			if err = b.reserve(ctx, &b.temporaryNodes, 1, b.limits.maxTemporaryNodes); err != nil {
				return
			}
			out = append(out, transformed)
		}
	}
	size := nativeTreeSize{}
	for _, node := range out {
		if _, err = nativeCopyItem(ctx, node, b.depth, b, &size, false); err != nil {
			return
		}
	}
	return out, ctx.Err()
}

func nativePipelineValid(ctx context.Context, contextType byte, f nativePipelineFunctions, b *nativeStage0Budget) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if b == nil || !b.valid() {
		return ErrCaptureResourceLimit
	}
	if contextType != 2 || f.stage0.equal == nil || f.stage0.targets == nil || f.stage0.providerTitle == nil || f.stage0.rebuild == nil || f.stage1.rebuild == nil {
		return ErrContextTreeUnavailable
	}
	return nil
}
