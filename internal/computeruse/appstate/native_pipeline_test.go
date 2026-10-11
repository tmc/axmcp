package appstate

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func pipelineFunctions() nativePipelineFunctions {
	rebuild := func(_ context.Context, d []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
		return append(d, n), nil
	}
	f := nativePipelineFunctions{stage0: stage0Functions(nil), stage1: nativeStage1Functions{rebuild: rebuild}}
	f.stage0.providerTitle = func(context.Context, uintptr) (nativeOptionalString, error) { return nativeOptionalString{}, nil }
	f.stage0.rebuild = rebuild
	return f
}
func pipelineObserved(n nativeItem, present bool) nativeItem {
	n.row.scalarObservation.boolean = contextOptionalBool{present: present, status: scalarObserved}
	return n
}

func TestNativePipelineStageOrder(t *testing.T) {
	// Stage0 moves C's title into T, preserving only T. Stage1 then aggregates
	// the changed current T and reconstructs that exact observation.
	c := pipelineObserved(stage0Node(1, stage0Text("moved"), nativeOptionalString{}, nativeOptionalString{}), false)
	target := pipelineObserved(stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}), true)
	p := stage0Parent(c, target)
	p.selectable = true
	f := pipelineFunctions()
	f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
		if id == 1 {
			return []uintptr{2}, nil
		}
		return nil, nil
	}
	var calls []uintptr
	f.stage1.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, mode byte, b *nativeStage0Budget) ([]nativeItem, error) {
		if n.origin != 2 || n.row.Title != "moved" || mode != 2 || b.depth != 1 {
			t.Fatalf("stale reconstruction %+v depth=%d", n, b.depth)
		}
		calls = append(calls, n.origin)
		return append(d, n), nil
	}
	out, keep, err := nativeTransform(t.Context(), p, 2, f, stage0Budget())
	if err != nil || !keep || out.row.Title != "parent\nmoved" || !reflect.DeepEqual(stage0Origins(out.children), []uintptr{2}) || !reflect.DeepEqual(calls, []uintptr{2}) {
		t.Fatalf("out=%+v keep=%v err=%v calls=%v", out, keep, err, calls)
	}
	if p.children[1].row.Title != "" || len(p.children) != 2 {
		t.Fatal("raw tree mutated")
	}
}

func TestNativePipelineCurrentReconstruction(t *testing.T) {
	c := stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text(""))
	old := stage0Node(2, stage0Text("old"), nativeOptionalString{}, nativeOptionalString{})
	p := stage0Parent(c, old)
	f := pipelineFunctions()
	f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
		if id == 1 {
			return []uintptr{2}, nil
		}
		return nil, nil
	}
	var trace []string
	f.stage0.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, _ byte, b *nativeStage0Budget) ([]nativeItem, error) {
		if b.depth != 2 || n.origin != 2 {
			t.Fatal("wrong stage0 depth/target")
		}
		trace = append(trace, "stage0")
		fresh := pipelineObserved(stage0Node(20, stage0Text("fresh"), nativeOptionalString{}, nativeOptionalString{}), true)
		return append(d, fresh), nil
	}
	// C is eligible after grouping. It must see the NEW subtree, not old T.
	p.children[0].selectable = true
	f.stage1.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, _ byte, b *nativeStage0Budget) ([]nativeItem, error) {
		if n.origin != 20 || n.row.Title != "fresh" || b.depth != 2 {
			t.Fatalf("stale stage1 target=%+v depth=%d", n, b.depth)
		}
		trace = append(trace, "stage1")
		return append(d, n), nil
	}
	out, keep, err := nativeTransform(t.Context(), p, 2, f, stage0Budget())
	if err != nil || !keep || len(out.children) != 1 || out.children[0].row.Title != "fresh" || !reflect.DeepEqual(stage0Origins(out.children[0].children), []uintptr{20}) || !reflect.DeepEqual(trace, []string{"stage0", "stage1"}) {
		t.Fatalf("out=%+v keep=%v err=%v trace=%v", out, keep, err, trace)
	}
}

func TestNativePipelineStage1BeforePredicate(t *testing.T) {
	for _, descendantFocusable := range []bool{false, true} {
		child := pipelineObserved(stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}), true)
		child.focusable = descendantFocusable
		p := stage0Node(99, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}, child)
		p.selectable = true
		p.focusable = true
		p.selected = false
		f := pipelineFunctions()
		f.stage1.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
			// Return no children: only Stage1's overwritten parent focusability protects.
			return d, nil
		}
		out, keep, err := nativeTransform(t.Context(), p, 2, f, stage0Budget())
		if err != nil || keep || !reflect.DeepEqual(out, nativeItem{}) {
			t.Fatalf("focusable=%v out=%+v keep=%v err=%v", descendantFocusable, out, keep, err)
		}
		p.title = stage0Text("parent")
		p.row.Title = "parent"
		out, keep, err = nativeTransform(t.Context(), p, 2, f, stage0Budget())
		if err != nil || !keep || out.focusable != descendantFocusable {
			t.Fatalf("overwrite out=%+v keep=%v err=%v", out, keep, err)
		}

	}
}

func TestNativePipelineParentTiming(t *testing.T) {
	image := pipelineObserved(stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}), false)
	image.row.Role = "AXImage"
	child := stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}, image)
	child.selectable = true
	p := stage0Node(99, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}, child)
	f := pipelineFunctions()
	var queries []uintptr
	f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) { queries = append(queries, id); return nil, nil }
	out, keep, err := nativeTransform(t.Context(), p, 2, f, stage0Budget())
	if err != nil || !keep || len(out.children) != 0 || !reflect.DeepEqual(queries, []uintptr{1, 2}) {
		t.Fatalf("out=%+v keep=%v err=%v queries=%v", out, keep, err, queries)
	}
	predicate, err := nativeStage2Keep(t.Context(), out, 2, stage0Budget())
	if err != nil || predicate {
		t.Fatal("fixture must distinguish forbidden parent recheck")
	}
	// An image descendant does not protect the parent, and ordinary child
	// traversal must not run after parent rejection.
	image.children = []nativeItem{stage0Node(3, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})}
	p.children = []nativeItem{image}
	queries = nil
	out, keep, err = nativeTransform(t.Context(), p, 2, f, stage0Budget())
	if err != nil || keep || !reflect.DeepEqual(out, nativeItem{}) || !reflect.DeepEqual(queries, []uintptr{2}) {
		t.Fatalf("promotion out=%+v keep=%v err=%v queries=%v", out, keep, err, queries)
	}
}

func TestNativePipelineDefaultProfile(t *testing.T) {
	for _, which := range []string{"context", "equal", "targets", "provider", "stage0 rebuild", "stage1 rebuild", "supplied action", "rebuilt action"} {
		t.Run(which, func(t *testing.T) {
			f := pipelineFunctions()
			p := stage0Parent()
			mode := byte(2)
			switch which {
			case "context":
				mode = 0
			case "equal":
				f.stage0.equal = nil
			case "targets":
				f.stage0.targets = nil
			case "provider":
				f.stage0.providerTitle = nil
			case "stage0 rebuild":
				f.stage0.rebuild = nil
			case "stage1 rebuild":
				f.stage1.rebuild = nil
			case "supplied action":
				p.children = []nativeItem{stage0Node(1, stage0Text("child"), nativeOptionalString{}, nativeOptionalString{})}
				p.children[0].actions = []string{"showMenu"}
			case "rebuilt action":
				p.children = []nativeItem{stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), stage0Node(2, stage0Text("target"), nativeOptionalString{}, nativeOptionalString{})}
				f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
					if id == 1 {
						return []uintptr{2}, nil
					}
					return nil, nil
				}
				f.stage0.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
					n.actions = []string{""}
					return append(d, n), nil
				}
			}
			out, keep, err := nativeTransform(t.Context(), p, mode, f, stage0Budget())
			if !errors.Is(err, ErrContextTreeUnavailable) || keep || !reflect.DeepEqual(out, nativeItem{}) {
				t.Fatalf("out=%+v keep=%v err=%v", out, keep, err)
			}
			if which != "supplied action" && which != "rebuilt action" {
				forest, err := nativeTransformForest(t.Context(), nil, mode, f, stage0Budget())
				if !errors.Is(err, ErrContextTreeUnavailable) || forest != nil {
					t.Fatalf("empty forest bypass err=%v out=%v", err, forest)
				}
			}
		})
	}
}

func TestNativePipelineForestOwnershipAndLedger(t *testing.T) {
	p := stage0Parent(stage0Node(1, stage0Text("child"), nativeOptionalString{}, nativeOptionalString{}))
	p.children[0].actions = nil
	p.children[0].row.SecondaryActions = []string{"secondary"}
	p.children[0].row.WebFocus = &ContextNode{SelectedText: "focus"}
	p.children[0].row.Focused = true
	p.children[0].row.SelectedText = "selected"
	p.children[0].occurrence = 10
	other := p
	other.children = append([]nativeItem(nil), p.children...)
	other.children[0].occurrence = 11
	f := pipelineFunctions()
	b := stage0Budget()
	out, err := nativeTransformForest(t.Context(), []nativeItem{p, other}, 2, f, b)
	if err != nil || len(out) != 2 || len(out[0].children) != 1 || out[0].children[0].occurrence != 10 || out[1].children[0].occurrence != 11 {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	out[0].children[0].row.SecondaryActions[0] = "changed"
	out[0].children[0].row.WebFocus.SelectedText = "changed"
	if p.children[0].row.SecondaryActions[0] != "secondary" || p.children[0].row.WebFocus.SelectedText != "focus" || out[1].children[0].row.WebFocus.SelectedText != "focus" {
		t.Fatal("forest ownership leak")
	}
	if out[0].children[0].row.Index != 1 || out[0].children[0].row.ParentIndex != -1 || !out[0].children[0].row.Focused || out[0].children[0].row.SelectedText != "selected" {
		t.Fatal("raw provenance changed")
	}
	// Same budget already spent its entire work allowance; a later sibling
	// cannot reset counters and publish a partial forest.
	b.limits.maxWork = b.work
	failed, err := nativeTransformForest(t.Context(), []nativeItem{p, other}, 2, f, b)
	if !errors.Is(err, ErrCaptureResourceLimit) || failed != nil {
		t.Fatalf("ledger out=%v err=%v", failed, err)
	}
}

func TestNativePipelineCallbackErrorsAndCancellation(t *testing.T) {
	for _, phase := range []string{"targets", "provider", "stage0", "stage1", "child"} {
		for _, cancelled := range []bool{false, true} {
			t.Run(phase+map[bool]string{false: "/error", true: "/cancel"}[cancelled], func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				marker := errors.New("callback")
				fail := func() error {
					if cancelled {
						cancel()
					}
					return marker
				}
				f := pipelineFunctions()
				p := stage0Parent()
				switch phase {
				case "targets":
					p.children = []nativeItem{stage0Node(1, stage0Text("c"), nativeOptionalString{}, nativeOptionalString{})}
					f.stage0.targets = func(context.Context, uintptr) ([]uintptr, error) { return nil, fail() }
				case "provider", "stage0":
					c := stage0Node(1, stage0Text("c"), nativeOptionalString{}, nativeOptionalString{})
					if phase == "stage0" {
						c.value = stage0Text("")
					}
					p.children = []nativeItem{c, stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})}
					f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
						if id == 1 {
							return []uintptr{2}, nil
						}
						return nil, nil
					}
					if phase == "provider" {
						f.stage0.providerTitle = func(context.Context, uintptr) (nativeOptionalString, error) { return nativeOptionalString{}, fail() }
					} else {
						f.stage0.rebuild = func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
							return nil, fail()
						}
					}
				case "stage1":
					p.selectable = true
					p.children = []nativeItem{pipelineObserved(stage0Node(1, stage0Text("c"), nativeOptionalString{}, nativeOptionalString{}), true)}
					f.stage1.rebuild = func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
						return nil, fail()
					}
				case "child":
					p.children = []nativeItem{stage0Node(1, stage0Text("c"), nativeOptionalString{}, nativeOptionalString{}, stage0Node(2, stage0Text("grand"), nativeOptionalString{}, nativeOptionalString{}))}
					f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
						if id == 2 {
							return nil, fail()
						}
						return nil, nil
					}
				}
				b := stage0Budget()
				out, keep, err := nativeTransform(ctx, p, 2, f, b)
				want := marker
				if cancelled {
					want = context.Canceled
				}
				if !errors.Is(err, want) || keep || !reflect.DeepEqual(out, nativeItem{}) || b.depth != 0 {
					t.Fatalf("out=%+v keep=%v err=%v depth=%d", out, keep, err, b.depth)
				}
			})
		}
	}
}

func TestNativePipelineReconstructionBounds(t *testing.T) {
	for _, kind := range []string{"cycle", "depth", "nodes", "stage1 action"} {
		t.Run(kind, func(t *testing.T) {
			p := stage0Parent()
			p.selectable = true
			p.children = []nativeItem{pipelineObserved(stage0Node(1, stage0Text("selected"), nativeOptionalString{}, nativeOptionalString{}), true)}
			f := pipelineFunctions()
			f.stage1.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
				switch kind {
				case "cycle":
					n.children = make([]nativeItem, 1)
					n.children[0] = n
				case "depth":
					for range 128 {
						n = stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}, n)
					}
				case "nodes":
					n.children = make([]nativeItem, 1000)
				case "stage1 action":
					n.actions = []string{"showMenu"}
				}
				return append(d, n), nil
			}
			out, keep, err := nativeTransform(t.Context(), p, 2, f, stage0Budget())
			want := ErrCaptureResourceLimit
			if kind == "stage1 action" {
				want = ErrContextTreeUnavailable
			}
			if !errors.Is(err, want) || keep || !reflect.DeepEqual(out, nativeItem{}) {
				t.Fatalf("out=%+v keep=%v err=%v", out, keep, err)
			}
		})
	}
	leaf := stage0Node(1, stage0Text("leaf"), nativeOptionalString{}, nativeOptionalString{})
	for range 128 {
		leaf = stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}, leaf)
	}
	out, keep, err := nativeTransform(t.Context(), leaf, 2, pipelineFunctions(), stage0Budget())
	if err != nil || !keep {
		t.Fatalf("depth128 out=%+v keep=%v err=%v", out, keep, err)
	}
	for range 128 {
		if len(out.children) != 1 {
			t.Fatal("lost boundary path")
		}
		out = out.children[0]
	}
	if out.row.Title != "leaf" {
		t.Fatal("lost boundary leaf")
	}
}

func TestNativePipelineEmptyForestValidation(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		if cancelled {
			cancel()
		}
		defer cancel()
		for _, b := range []*nativeStage0Budget{nil, {}} {
			out, err := nativeTransformForest(ctx, nil, 2, pipelineFunctions(), b)
			want := ErrCaptureResourceLimit
			if cancelled {
				want = context.Canceled
			}
			if !errors.Is(err, want) || out != nil {
				t.Fatalf("cancel=%v out=%v err=%v", cancelled, out, err)
			}
		}
	}
	b := stage0Budget()
	out, err := nativeTransformForest(t.Context(), nil, 2, pipelineFunctions(), b)
	if err != nil || out != nil || b.work == 0 {
		t.Fatalf("out=%v err=%v budget=%+v", out, err, b)
	}
}

func TestNativePipelineFinalSnapshotBounds(t *testing.T) {
	// Each child rebuild fits alone; the completed parent does not. Final
	// admission is a resource check, never a second pruning decision.
	for _, forest := range []bool{false, true} {
		a := stage0Node(1, stage0Text("a"), nativeOptionalString{}, nativeOptionalString{})
		a.selectable = true
		a.children = []nativeItem{pipelineObserved(stage0Node(10, stage0Text("x"), nativeOptionalString{}, nativeOptionalString{}), true)}
		c := a
		c.origin = 2
		c.children = append([]nativeItem(nil), a.children...)
		f := pipelineFunctions()
		f.stage1.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
			for i := range 4 {
				copy := n
				copy.occurrence = uint64(i)
				d = append(d, copy)
			}
			return d, nil
		}
		b := stage0Budget()
		b.limits.maxNodes = 10
		if forest {
			b.limits.maxNodes = 9
		}
		var err error
		if forest {
			out, e := nativeTransformForest(t.Context(), []nativeItem{a, c}, 2, f, b)
			err = e
			if out != nil {
				t.Fatal("oversized forest published")
			}
		} else {
			out, keep, e := nativeTransform(t.Context(), stage0Parent(a, c), 2, f, b)
			err = e
			if keep || !reflect.DeepEqual(out, nativeItem{}) {
				t.Fatal("oversized completed parent published")
			}
		}
		// root1 + two(child1+fourrebuilds)=11; forest has10, so use9 for it.
		if forest && err == nil {
			t.Fatal("fixture should exceed forest snapshot cap")
		}
		if !errors.Is(err, ErrCaptureResourceLimit) {
			t.Fatalf("forest=%v err=%v", forest, err)
		}
	}
}

func TestNativePipelineRepeatedOccurrences(t *testing.T) {
	target := pipelineObserved(stage0Node(1, stage0Text("target"), nativeOptionalString{}, nativeOptionalString{}), true)
	target.row.SecondaryActions = []string{"secondary"}
	target.row.WebFocus = &ContextNode{SelectedText: "focus"}
	p := stage0Parent(target)
	p.selectable = true
	f := pipelineFunctions()
	var supplied []nativeItem
	f.stage1.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
		for i := range 3 {
			n.occurrence = uint64(i + 20)
			d = append(d, n)
		}
		supplied = d
		return d, nil
	}
	out, keep, err := nativeTransform(t.Context(), p, 2, f, stage0Budget())
	if err != nil || !keep || len(out.children) != 3 {
		t.Fatalf("out=%+v keep=%v err=%v", out, keep, err)
	}
	for i, n := range out.children {
		if n.origin != 1 || n.occurrence != uint64(i+20) || n.row.scalarObservation.boolean != target.row.scalarObservation.boolean {
			t.Fatal("deduplicated/reordered reconstruction occurrence")
		}
	}
	supplied[0].row.Title = "changed"
	supplied[0].row.SecondaryActions[0] = "changed"
	supplied[0].row.WebFocus.SelectedText = "changed"
	if out.children[0].row.Title != "target" || out.children[0].row.SecondaryActions[0] != "secondary" || out.children[0].row.WebFocus.SelectedText != "focus" {
		t.Fatal("callback output alias")
	}
	out.children[0].row.SecondaryActions[0] = "result"
	out.children[0].row.WebFocus.SelectedText = "result"
	if out.children[1].row.SecondaryActions[0] != "secondary" || out.children[1].row.WebFocus.SelectedText != "focus" || target.row.WebFocus.SelectedText != "focus" {
		t.Fatal("occurrence/raw alias")
	}
}

func TestNativePipelineForestProfileBeforeCallbacks(t *testing.T) {
	first := stage0Parent(stage0Node(1, stage0Text("first"), nativeOptionalString{}, nativeOptionalString{}))
	last := stage0Parent()
	last.actions = []string{"showMenu"}
	f := pipelineFunctions()
	f.stage0.targets = func(context.Context, uintptr) ([]uintptr, error) {
		t.Fatal("callback invoked for unqualified supplied forest")
		return nil, nil
	}
	out, err := nativeTransformForest(t.Context(), []nativeItem{first, last}, 2, f, stage0Budget())
	if !errors.Is(err, ErrContextTreeUnavailable) || out != nil {
		t.Fatalf("out=%v err=%v", out, err)
	}
}

func TestNativePipelineLedgerAcrossSiblingsAndStages(t *testing.T) {
	f := pipelineFunctions()
	first := stage0Parent(stage0Node(1, stage0Text("one"), nativeOptionalString{}, nativeOptionalString{}), stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
	second := stage0Parent(stage0Node(3, stage0Text("two"), nativeOptionalString{}, nativeOptionalString{}), stage0Node(4, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
	var targets, providers []uintptr
	f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
		targets = append(targets, id)
		if id == 1 {
			return []uintptr{2}, nil
		}
		if id == 3 {
			return []uintptr{4}, nil
		}
		return nil, nil
	}
	f.stage0.providerTitle = func(_ context.Context, id uintptr) (nativeOptionalString, error) {
		providers = append(providers, id)
		return nativeOptionalString{}, nil
	}
	b := stage0Budget()
	b.limits.maxTargetEntries = 1
	out, err := nativeTransformForest(t.Context(), []nativeItem{first, second}, 2, f, b)
	if !errors.Is(err, ErrCaptureResourceLimit) || out != nil || !reflect.DeepEqual(providers, []uintptr{2}) || targets[len(targets)-1] != 3 || b.targetEntries != 1 {
		t.Fatalf("out=%v err=%v targets=%v providers=%v budget=%+v", out, err, targets, providers, b)
	}
	p := stage0Parent(stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), stage0Node(2, stage0Text("old"), nativeOptionalString{}, nativeOptionalString{}))
	p.children[0].selectable = true
	f = pipelineFunctions()
	f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
		if id == 1 {
			return []uintptr{2}, nil
		}
		return nil, nil
	}
	calls := 0
	f.stage0.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, _ byte, b *nativeStage0Budget) ([]nativeItem, error) {
		calls++
		if b.depth != 19 {
			t.Fatalf("absolute depth=%d", b.depth)
		}
		fresh := pipelineObserved(stage0Node(20, stage0Text("fresh"), nativeOptionalString{}, nativeOptionalString{}), true)
		return append(d, fresh), nil
	}
	f.stage1.rebuild = func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
		t.Fatal("stage1 construction renewed ledger")
		return nil, nil
	}
	b = stage0Budget()
	b.depth = 17
	b.limits.maxConstructionAttempts = 1
	item, keep, err := nativeTransform(t.Context(), p, 2, f, b)
	if !errors.Is(err, ErrCaptureResourceLimit) || keep || !reflect.DeepEqual(item, nativeItem{}) || calls != 1 || b.depth != 17 || b.constructionAttempts != 1 {
		t.Fatalf("out=%+v keep=%v err=%v calls=%d budget=%+v", item, keep, err, calls, b)
	}
}

func TestNativePipelineCallbackSnapshotBeforeChildTraversal(t *testing.T) {
	p := stage0Parent(pipelineObserved(stage0Node(1, stage0Text("target"), nativeOptionalString{}, nativeOptionalString{}), true))
	p.selectable = true
	f := pipelineFunctions()
	var supplied []nativeItem
	mutated := false
	f.stage1.rebuild = func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
		supplied = []nativeItem{stage0Node(10, stage0Text("first"), nativeOptionalString{}, nativeOptionalString{}, stage0Node(11, stage0Text("grand"), nativeOptionalString{}, nativeOptionalString{})), stage0Node(20, stage0Text("second"), nativeOptionalString{}, nativeOptionalString{})}
		return supplied, nil
	}
	f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
		if id == 11 {
			supplied[1].row.Title = "changed"
			supplied[1].title = stage0Text("changed")
			mutated = true
		}
		return nil, nil
	}
	out, keep, err := nativeTransform(t.Context(), p, 2, f, stage0Budget())
	if err != nil || !keep || !mutated || len(out.children) != 2 || out.children[1].row.Title != "second" || supplied[1].row.Title != "changed" {
		t.Fatalf("out=%+v keep=%v err=%v mutated=%v supplied=%+v", out, keep, err, mutated, supplied)
	}
}
