package appstate

import (
	"context"
	"slices"

	"github.com/tmc/axmcp/internal/appshotlex"
)

// These snapshots are private, fully specified CURRENT working data. Origins
// are borrowed opaque identities under a caller-owned lease, never action IDs.
// This helper performs no acquisition and is not connected to capture/format.
type nativeOptionalString struct {
	text    string
	present bool
}

type nativeItem struct {
	lexical                              *appshotlex.NativeState
	row                                  ContextNode
	title, description, value            nativeOptionalString
	focused, selected, disclosing        bool
	focusable, selectable, valueSettable bool
	actions                              []string
	origin                               uintptr
	occurrence                           uint64
	rawPosition                          int
	hasRawPosition                       bool
	children                             []nativeItem
}

type nativeStage0Functions struct {
	equal         func(context.Context, uintptr, uintptr) (bool, error)
	targets       func(context.Context, uintptr) ([]uintptr, error)
	providerTitle func(context.Context, uintptr) (nativeOptionalString, error)
	rebuild       func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error)
}

type nativeStage0Limits struct {
	maxNodes, maxDepth, maxTextBytes             int
	maxWork, maxTargetEntries, maxTemporaryNodes int
	maxConstructionAttempts                      int
}

// Counters are shared and cumulative, including discarded/repeated work.
// depth is the caller's absolute parent depth; formatter indentation is separate.
// There is no production default limit or renewed deadline here.
type nativeStage0Budget struct {
	limits                                                    nativeStage0Limits
	work, targetEntries, temporaryNodes, constructionAttempts int
	depth                                                     int
}

func (b *nativeStage0Budget) reserve(ctx context.Context, counter *int, count, limit int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if count < 0 || *counter < 0 || count > limit || *counter > limit-count {
		return ErrCaptureResourceLimit
	}
	*counter += count
	return nil
}

func (b *nativeStage0Budget) spend(ctx context.Context, count int) error {
	return b.reserve(ctx, &b.work, count, b.limits.maxWork)
}

func (b *nativeStage0Budget) valid() bool {
	l := b.limits
	return l.maxNodes > 0 && l.maxNodes <= 10000 && l.maxDepth > 0 && l.maxDepth <= 128 && l.maxTextBytes > 0 && l.maxTextBytes <= 1<<20 && l.maxWork > 0 && l.maxTargetEntries > 0 && l.maxTemporaryNodes > 0 && l.maxConstructionAttempts > 0 && b.depth >= 0 && b.depth <= l.maxDepth && b.work >= 0 && b.work <= l.maxWork && b.targetEntries >= 0 && b.targetEntries <= l.maxTargetEntries && b.temporaryNodes >= 0 && b.temporaryNodes <= l.maxTemporaryNodes && b.constructionAttempts >= 0 && b.constructionAttempts <= l.maxConstructionAttempts
}

// nativeStage0 returns only modified(tag0) or unchanged(tag3). Errors discard
// all output. Bounds rejection is an implementation protection, not a claim
// about native pathological-input behavior. Required callbacks are explicit;
// nil provider/rebuild callbacks select separately qualified generic branches.
func nativeStage0(ctx context.Context, parent nativeItem, contextType byte, f nativeStage0Functions, b *nativeStage0Budget) (out nativeItem, modified bool, err error) {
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
	if f.equal == nil || f.targets == nil {
		return nativeItem{}, false, ErrContextTreeUnavailable
	}
	out, err = nativeCloneItem(ctx, parent, b.depth, b)
	if err != nil {
		return
	}
	snapshot, err := nativeCloneForest(ctx, parent.children, b.depth+1, b)
	if err != nil {
		return nativeItem{}, false, err
	}
	for _, candidate := range snapshot {
		ci, e := nativeStage0Index(ctx, out.children, candidate.origin, f, b)
		if e != nil {
			return nativeItem{}, false, e
		}
		if ci < 0 {
			continue
		}
		if e = b.spend(ctx, 1); e != nil {
			return nativeItem{}, false, e
		}
		targets, e := f.targets(ctx, candidate.origin)
		if ce := ctx.Err(); ce != nil {
			return nativeItem{}, false, ce
		}
		if e != nil {
			return nativeItem{}, false, e
		}
		if e = b.reserve(ctx, &b.targetEntries, len(targets), b.limits.maxTargetEntries); e != nil {
			return nativeItem{}, false, e
		}
		if e = b.spend(ctx, len(targets)); e != nil {
			return nativeItem{}, false, e
		}
		targets = slices.Clone(targets)
		if len(targets) == 0 {
			continue
		}
		if len(targets) == 1 && !candidate.value.present && candidate.title.present != candidate.description.present {
			scalar := candidate.title
			if candidate.description.present {
				scalar = candidate.description
			}
			if f.providerTitle != nil {
				if e = b.spend(ctx, 1); e != nil {
					return nativeItem{}, false, e
				}
				title, e := f.providerTitle(ctx, targets[0])
				if ce := ctx.Err(); ce != nil {
					return nativeItem{}, false, ce
				}
				if e != nil {
					return nativeItem{}, false, e
				}
				if !nativeOptionalValid(title) || len(title.text) > b.limits.maxTextBytes {
					return nativeItem{}, false, ErrCaptureResourceLimit
				}
				if title.present {
					continue
				}
			}
			ti, e := nativeStage0Index(ctx, out.children, targets[0], f, b)
			if e != nil {
				return nativeItem{}, false, e
			}
			if ti < 0 || f.providerTitle == nil && out.children[ti].title.present {
				continue
			}
			if e = b.spend(ctx, 1); e != nil {
				return nativeItem{}, false, e
			}
			nativeSetTitle(&out.children[ti], scalar)
			out.children = slices.Delete(out.children, ci, ci+1)
			modified = true
			if e = nativeInspectItem(ctx, out, b.depth, b); e != nil {
				return nativeItem{}, false, e
			}
			continue
		}
		indices := make([]int, 0, len(targets))
		for _, target := range targets {
			ti, e := nativeStage0Index(ctx, out.children, target, f, b)
			if e != nil {
				return nativeItem{}, false, e
			}
			if ti >= 0 {
				indices = append(indices, ti)
			}
		}
		if len(indices) != len(targets) {
			continue
		}
		for _, ti := range indices {
			if b.depth > b.limits.maxDepth-2 {
				return nativeItem{}, false, ErrCaptureResourceLimit
			}
			// Copy T before preparing destination/calling rebuild: self/repeated
			// targets must observe exactly the current preinvocation target snapshot.
			target, e := nativeCloneItem(ctx, out.children[ti], b.depth+1, b)
			if e != nil {
				return nativeItem{}, false, e
			}
			destination, e := nativeCloneForest(ctx, out.children[ci].children, b.depth+2, b)
			if e != nil {
				return nativeItem{}, false, e
			}
			var rebuilt []nativeItem
			if f.rebuild != nil {
				rebuilt, e = nativeRebuild(ctx, destination, target, contextType, b.depth+2, f.rebuild, b)
				if ce := ctx.Err(); ce != nil {
					return nativeItem{}, false, ce
				}
				if e != nil {
					return nativeItem{}, false, e
				}
			} else {
				rebuilt = append(destination, target)
			}
			rebuilt, e = nativeCloneForest(ctx, rebuilt, b.depth+2, b)
			if e != nil {
				return nativeItem{}, false, e
			}
			out.children[ci].children = rebuilt
			if e = nativeInspectItem(ctx, out, b.depth, b); e != nil {
				return nativeItem{}, false, e
			}
		}
		if e = b.spend(ctx, len(indices)); e != nil {
			return nativeItem{}, false, e
		}
		slices.SortFunc(indices, func(a, c int) int {
			if a > c {
				return -1
			}
			if a < c {
				return 1
			}
			return 0
		})
		if e = ctx.Err(); e != nil {
			return nativeItem{}, false, e
		}
		for _, ti := range indices {
			if e = b.spend(ctx, 1); e != nil {
				return nativeItem{}, false, e
			}
			if ti < 0 || ti >= len(out.children) {
				return nativeItem{}, false, ErrCaptureResourceLimit
			}
			out.children = slices.Delete(out.children, ti, ti+1)
		}
		modified = true
	}
	return out, modified, ctx.Err()
}

// The recursive builder sees destination depth before constructing anything.
func nativeRebuild(ctx context.Context, destination []nativeItem, target nativeItem, contextType byte, destinationDepth int, rebuild func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error), b *nativeStage0Budget) ([]nativeItem, error) {
	if destinationDepth < 0 || destinationDepth > b.limits.maxDepth {
		return nil, ErrCaptureResourceLimit
	}
	if err := b.reserve(ctx, &b.constructionAttempts, 1, b.limits.maxConstructionAttempts); err != nil {
		return nil, err
	}
	if err := b.spend(ctx, 1); err != nil {
		return nil, err
	}
	depth := b.depth
	b.depth = destinationDepth
	defer func() { b.depth = depth }()
	return rebuild(ctx, destination, target, contextType, b)
}

func nativeOptionalValid(s nativeOptionalString) bool { return s.present || s.text == "" }

func nativeStage0Index(ctx context.Context, items []nativeItem, origin uintptr, f nativeStage0Functions, b *nativeStage0Budget) (int, error) {
	for i, item := range items {
		if err := b.spend(ctx, 1); err != nil {
			return -1, err
		}
		equal, err := f.equal(ctx, item.origin, origin)
		if e := ctx.Err(); e != nil {
			return -1, e
		}
		if err != nil {
			return -1, err
		}
		if equal {
			return i, nil
		}
	}
	return -1, nil
}

type nativeTreeSize struct{ nodes, text int }

func nativeCloneItem(ctx context.Context, n nativeItem, depth int, b *nativeStage0Budget) (nativeItem, error) {
	size := nativeTreeSize{}
	if _, err := nativeCopyItem(ctx, n, depth, b, &size, false); err != nil {
		return nativeItem{}, err
	}
	size = nativeTreeSize{}
	return nativeCopyItem(ctx, n, depth, b, &size, true)
}

func nativeCloneForest(ctx context.Context, nodes []nativeItem, depth int, b *nativeStage0Budget) ([]nativeItem, error) {
	if len(nodes) > b.limits.maxNodes {
		return nil, ErrCaptureResourceLimit
	}
	if err := b.spend(ctx, 1); err != nil {
		return nil, err
	}
	if len(nodes) > b.limits.maxTemporaryNodes-b.temporaryNodes {
		return nil, ErrCaptureResourceLimit
	}
	size := nativeTreeSize{}
	for _, n := range nodes {
		if _, err := nativeCopyItem(ctx, n, depth, b, &size, false); err != nil {
			return nil, err
		}
	}
	size = nativeTreeSize{}
	var copied []nativeItem
	if nodes != nil {
		copied = make([]nativeItem, len(nodes))
	}
	for i, n := range nodes {
		var err error
		copied[i], err = nativeCopyItem(ctx, n, depth, b, &size, true)
		if err != nil {
			return nil, err
		}
	}
	return copied, ctx.Err()
}

func nativeInspectItem(ctx context.Context, n nativeItem, depth int, b *nativeStage0Budget) error {
	size := nativeTreeSize{}
	_, err := nativeCopyItem(ctx, n, depth, b, &size, false)
	return err
}

func nativeCopyItem(ctx context.Context, n nativeItem, depth int, b *nativeStage0Budget, size *nativeTreeSize, copyData bool) (nativeItem, error) {
	if err := b.spend(ctx, 1); err != nil {
		return nativeItem{}, err
	}
	if depth > b.limits.maxDepth || size.nodes >= b.limits.maxNodes {
		return nativeItem{}, ErrCaptureResourceLimit
	}
	size.nodes++
	if !nativeOptionalValid(n.title) || !nativeOptionalValid(n.description) || !nativeOptionalValid(n.value) {
		return nativeItem{}, ErrContextTreeUnavailable
	}
	for _, pair := range [][2]string{{n.row.Title, n.title.text}, {n.row.Description, n.description.text}, {n.row.Value, n.value.text}} {
		equal, err := nativeLexicalTextEqual(ctx, pair[0], pair[1], b)
		if err != nil {
			return nativeItem{}, err
		}
		if !equal {
			return nativeItem{}, ErrContextTreeUnavailable
		}
	}
	if copyData {
		if err := b.reserve(ctx, &b.temporaryNodes, 1, b.limits.maxTemporaryNodes); err != nil {
			return nativeItem{}, err
		}
	}
	row, err := nativeCopyRow(ctx, n.row, depth, b, size, copyData)
	if err != nil {
		return nativeItem{}, err
	}
	n.row = row
	n.lexical, err = nativeCopyLexicalState(ctx, n, b, size, copyData)
	if err != nil {
		return nativeItem{}, err
	}
	// Optional text equals its admitted row scalar and is counted once.
	if err := nativeCountStrings(ctx, n.actions, b, size); err != nil {
		return nativeItem{}, err
	}
	if copyData {
		n.actions = slices.Clone(n.actions)
	}
	if len(n.children) > b.limits.maxNodes-size.nodes {
		return nativeItem{}, ErrCaptureResourceLimit
	}
	children := n.children
	if copyData && n.children != nil {
		if len(n.children) > b.limits.maxTemporaryNodes-b.temporaryNodes {
			return nativeItem{}, ErrCaptureResourceLimit
		}
		children = make([]nativeItem, len(n.children))
	}
	for i, child := range n.children {
		copied, err := nativeCopyItem(ctx, child, depth+1, b, size, copyData)
		if err != nil {
			return nativeItem{}, err
		}
		if copyData {
			children[i] = copied
		}
	}
	n.children = children
	return n, ctx.Err()
}

func nativeCountStrings(ctx context.Context, texts []string, b *nativeStage0Budget, size *nativeTreeSize) error {
	if err := b.spend(ctx, len(texts)); err != nil {
		return err
	}
	for _, text := range texts {
		if err := b.reserve(ctx, &size.text, len(text), b.limits.maxTextBytes); err != nil {
			return err
		}
	}
	return nil
}

func nativeCopyRow(ctx context.Context, n ContextNode, depth int, b *nativeStage0Budget, size *nativeTreeSize, copyData bool) (ContextNode, error) {
	if err := b.spend(ctx, 1); err != nil {
		return ContextNode{}, err
	}
	if depth > b.limits.maxDepth {
		return ContextNode{}, ErrCaptureResourceLimit
	}
	if err := nativeCountStrings(ctx, []string{n.Role, n.Title, n.Value, n.Description, n.Identifier, n.Subrole, n.ValueType.Name, n.SelectedText, n.RoleDescription, n.URL, n.Help, n.Placeholder, n.ValueDescription}, b, size); err != nil {
		return ContextNode{}, err
	}
	if !nativeScalarObservationValid(n.scalarObservation) {
		return ContextNode{}, ErrContextTreeUnavailable
	}
	if n.scalarObservation.payload.text != n.Value {
		if err := nativeCountStrings(ctx, []string{n.scalarObservation.payload.text}, b, size); err != nil {
			return ContextNode{}, err
		}
	}
	for _, observation := range []struct {
		payload contextOptionalPayload
		text    string
	}{
		{n.titleObservation, n.Title},
		{n.descriptionObservation, n.Description},
	} {
		if !nativePayloadObservationValid(observation.payload) {
			return ContextNode{}, ErrContextTreeUnavailable
		}
		if observation.payload.text != observation.text {
			if err := nativeCountStrings(ctx, []string{observation.payload.text}, b, size); err != nil {
				return ContextNode{}, err
			}
		}
	}
	if err := nativeCountStrings(ctx, n.SecondaryActions, b, size); err != nil {
		return ContextNode{}, err
	}
	if copyData {
		n.SecondaryActions = slices.Clone(n.SecondaryActions)
	}
	if n.WebFocus != nil {
		if copyData {
			if err := b.reserve(ctx, &b.temporaryNodes, 1, b.limits.maxTemporaryNodes); err != nil {
				return ContextNode{}, err
			}
		}
		focus, err := nativeCopyRow(ctx, *n.WebFocus, depth+1, b, size, copyData)
		if err != nil {
			return ContextNode{}, err
		}
		if copyData {
			n.WebFocus = &focus
		}
	}
	return n, ctx.Err()
}

// Sidecar status is preserved, not interpreted as the stage0 cache presence.
func nativePayloadObservationValid(p contextOptionalPayload) bool {
	return p.status >= scalarWithheld && p.status <= scalarInvalid &&
		(p.status == scalarObserved || !p.present && p.text == "") &&
		(p.present || p.text == "")
}

func nativeScalarObservationValid(o contextScalarObservation) bool {
	v := o.boolean
	if !nativePayloadObservationValid(o.payload) || v.status < scalarWithheld || v.status > scalarInvalid {
		return false
	}
	if v.status != scalarObserved && (v.present || v.value) || !v.present && v.value {
		return false
	}
	return true
}
