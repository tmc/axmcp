package appstate

import "context"

// Records belong to actual initial raw emission, never reconstructed receivers.
// Positions are zero-based; occurrence identifies one initial item, not an origin.
type nativeInitialRow struct {
	occurrence uint64
	position   int
	row        ContextNode
}

type nativeInitialPosition struct {
	depth, position int
}

// nativeInitialMetadata copies the initial forest and its independent raw rows.
// Only records grant provenance. Missing records clear any supplied stamp;
// reconstruction must use new, unstamped occurrences rather than calling this
// function again. The caller qualifies the actual raw-emission association.
func nativeInitialMetadata(ctx context.Context, initial []nativeItem, records []nativeInitialRow, b *nativeStage0Budget) (working []nativeItem, raw []ContextNode, err error) {
	if ctx == nil {
		return nil, nil, ErrContextTreeUnavailable
	}
	defer func() {
		if e := ctx.Err(); e != nil {
			err = e
		}
		if err != nil {
			working, raw = nil, nil
		}
	}()
	if err = ctx.Err(); err != nil {
		return
	}
	if b == nil || !b.valid() || len(initial) > b.limits.maxNodes || len(records) > b.limits.maxNodes {
		return nil, nil, ErrCaptureResourceLimit
	}
	// Admit the complete forest, including bounded WebFocus chains, before
	// allocating either an index or a copy. Cycles exhaust the depth bound.
	size := nativeTreeSize{}
	for _, n := range initial {
		if _, err = nativeCopyItem(ctx, n, b.depth, b, &size, false); err != nil {
			return
		}
	}
	rawSize := nativeTreeSize{}
	for _, r := range records {
		if _, err = nativeCopyRow(ctx, r.row, b.depth, b, &rawSize, false); err != nil {
			return
		}
	}
	if err = b.reserve(ctx, &b.temporaryNodes, size.nodes, b.limits.maxTemporaryNodes); err != nil {
		return
	}
	if err = b.spend(ctx, size.nodes); err != nil {
		return
	}
	positions := make(map[uint64]nativeInitialPosition, size.nodes)
	var index func([]nativeItem, int) error
	index = func(nodes []nativeItem, depth int) error {
		for _, n := range nodes {
			if err := b.spend(ctx, 1); err != nil {
				return err
			}
			if n.occurrence == 0 {
				return ErrContextTreeUnavailable
			}
			if _, ok := positions[n.occurrence]; ok {
				return ErrContextTreeUnavailable
			}
			positions[n.occurrence] = nativeInitialPosition{depth: depth, position: -1}
			if err := index(n.children, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err = index(initial, b.depth); err != nil {
		return
	}
	for i, r := range records {
		if err = b.spend(ctx, 1); err != nil {
			return
		}
		if r.position < 0 || r.position >= len(records) || i > 0 && r.position <= records[i-1].position {
			return nil, nil, ErrContextTreeUnavailable
		}
		p, ok := positions[r.occurrence]
		if !ok || p.position >= 0 {
			return nil, nil, ErrContextTreeUnavailable
		}
		if err = nativeInitialRawDepth(ctx, r.row, p.depth, b); err != nil {
			return
		}
		p.position = r.position
		positions[r.occurrence] = p
	}
	working, err = nativeCloneForest(ctx, initial, b.depth, b)
	if err != nil {
		return
	}
	if err = b.reserve(ctx, &b.temporaryNodes, len(records), b.limits.maxTemporaryNodes); err != nil {
		return
	}
	if records != nil {
		raw = make([]ContextNode, len(records))
	}
	rawSize = nativeTreeSize{}
	for _, r := range records {
		p := positions[r.occurrence]
		raw[r.position], err = nativeCopyRow(ctx, r.row, p.depth, b, &rawSize, true)
		if err != nil {
			return
		}
	}
	var stamp func([]nativeItem) error
	stamp = func(nodes []nativeItem) error {
		for i := range nodes {
			if err := b.spend(ctx, 1); err != nil {
				return err
			}
			n := &nodes[i]
			n.rawPosition, n.hasRawPosition = 0, false
			if p := positions[n.occurrence]; p.position >= 0 {
				n.rawPosition, n.hasRawPosition = p.position, true
			}
			if err := stamp(n.children); err != nil {
				return err
			}
		}
		return nil
	}
	err = stamp(working)
	return
}

// Raw fields were already admitted; only the associated absolute depth remains.
func nativeInitialRawDepth(ctx context.Context, row ContextNode, depth int, b *nativeStage0Budget) error {
	for n := &row; n != nil; n = n.WebFocus {
		if err := b.spend(ctx, 1); err != nil {
			return err
		}
		if depth > b.limits.maxDepth {
			return ErrCaptureResourceLimit
		}
		depth++
	}
	return nil
}
