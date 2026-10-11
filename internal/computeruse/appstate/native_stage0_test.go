package appstate

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/tmc/axmcp/internal/computeruse"
)

func stage0Text(text string) nativeOptionalString {
	return nativeOptionalString{text: text, present: true}
}
func stage0Node(id uintptr, title, description, value nativeOptionalString, children ...nativeItem) nativeItem {
	return nativeItem{origin: id, occurrence: uint64(id), rawPosition: int(id), hasRawPosition: true, title: title, description: description, value: value, row: ContextNode{ElementNode: computeruse.ElementNode{Index: int(id), ParentIndex: -1, Role: "AXGroup", Title: title.text, Description: description.text, Value: value.text, Identifier: "raw"}}, children: children}
}
func stage0Parent(children ...nativeItem) nativeItem {
	return stage0Node(99, stage0Text("parent"), nativeOptionalString{}, nativeOptionalString{}, children...)
}
func stage0Budget() *nativeStage0Budget {
	return &nativeStage0Budget{limits: nativeStage0Limits{maxNodes: 1000, maxDepth: 128, maxTextBytes: 1 << 20, maxWork: 1 << 24, maxTargetEntries: 1 << 20, maxTemporaryNodes: 1 << 20, maxConstructionAttempts: 1 << 20}}
}
func stage0Functions(targets map[uintptr][]uintptr) nativeStage0Functions {
	return nativeStage0Functions{equal: func(_ context.Context, a, b uintptr) (bool, error) { return a == b, nil }, targets: func(_ context.Context, id uintptr) ([]uintptr, error) { return targets[id], nil }}
}
func stage0Origins(items []nativeItem) []uintptr {
	var ids []uintptr
	for _, item := range items {
		ids = append(ids, item.origin)
	}
	return ids
}

func TestNativeStage0Scalar(t *testing.T) {
	for _, tt := range []struct {
		name                      string
		title, description, value nativeOptionalString
		provider                  *nativeOptionalString
		cached                    nativeOptionalString
		scalar                    bool
		skip                      bool
	}{
		{name: "title", title: stage0Text("title"), provider: &nativeOptionalString{}, scalar: true},
		{name: "description", description: stage0Text("description"), provider: &nativeOptionalString{}, scalar: true},
		{name: "empty title", title: stage0Text(""), provider: &nativeOptionalString{}, scalar: true},
		{name: "empty description", description: stage0Text(""), provider: &nativeOptionalString{}, scalar: true},
		{name: "whitespace", title: stage0Text(" "), provider: &nativeOptionalString{}, scalar: true},
		{name: "value empty present", title: stage0Text("title"), value: stage0Text(""), provider: &nativeOptionalString{}},
		{name: "both present", title: stage0Text("title"), description: stage0Text("description"), provider: &nativeOptionalString{}},
		{name: "both empty present", title: stage0Text(""), description: stage0Text(""), provider: &nativeOptionalString{}},
		{name: "neither present", provider: &nativeOptionalString{}},
		{name: "provider title present", title: stage0Text("title"), provider: &nativeOptionalString{text: "provider", present: true}, skip: true},
		{name: "provider empty present", title: stage0Text("title"), provider: &nativeOptionalString{present: true}, skip: true},
		{name: "provider absent ignores cached", title: stage0Text("title"), provider: &nativeOptionalString{}, cached: stage0Text("cached"), scalar: true},
		{name: "generic cached absent", title: stage0Text("title"), scalar: true},
		{name: "generic cached empty present", title: stage0Text("title"), cached: stage0Text(""), skip: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			kid := stage0Node(3, stage0Text("kid"), nativeOptionalString{}, nativeOptionalString{})
			c := stage0Node(1, tt.title, tt.description, tt.value, stage0Node(4, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
			target := stage0Node(2, tt.cached, nativeOptionalString{}, nativeOptionalString{}, kid)
			input := stage0Parent(c, target)
			f := stage0Functions(map[uintptr][]uintptr{1: {2}})
			calls := 0
			if tt.provider != nil {
				f.providerTitle = func(context.Context, uintptr) (nativeOptionalString, error) { calls++; return *tt.provider, nil }
			}
			out, modified, err := nativeStage0(t.Context(), input, 2, f, stage0Budget())
			if err != nil || modified == tt.skip {
				t.Fatalf("modified=%v err=%v", modified, err)
			}
			if tt.skip {
				if !reflect.DeepEqual(out, input) {
					t.Fatal("blocked transfer changed tree")
				}
				return
			}
			if tt.scalar {
				chosen := tt.title
				if tt.description.present {
					chosen = tt.description
				}
				if len(out.children) != 1 || out.children[0].origin != 2 || out.children[0].title != chosen || out.children[0].row.Title != chosen.text || !reflect.DeepEqual(out.children[0].children, []nativeItem{kid}) {
					t.Fatalf("scalar output=%+v", out)
				}
			} else {
				if calls != 0 || len(out.children) != 1 || out.children[0].origin != 1 || !reflect.DeepEqual(stage0Origins(out.children[0].children), []uintptr{4, 2}) {
					t.Fatalf("general output=%+v calls=%d", out, calls)
				}
			}
			if input.children[1].title != tt.cached || len(input.children) != 2 {
				t.Fatal("mutated input")
			}
		})
	}
}

func TestNativeStage0GeneralOrder(t *testing.T) {
	c := stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text(""))
	p := stage0Parent(c, stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}, stage0Node(200, stage0Text("old"), nativeOptionalString{}, nativeOptionalString{})), stage0Node(3, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}), stage0Node(4, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
	f := stage0Functions(map[uintptr][]uintptr{1: {3, 2}})
	budget := stage0Budget()
	budget.depth = 3
	var calls []uintptr
	f.rebuild = func(_ context.Context, destination []nativeItem, target nativeItem, mode byte, got *nativeStage0Budget) ([]nativeItem, error) {
		if mode != 2 || got != budget || got.depth != 5 || len(destination) != len(calls) {
			t.Fatal("wrong rebuild context/destination")
		}
		calls = append(calls, target.origin)
		fresh := stage0Node(target.origin*10, stage0Text("rebuilt"), nativeOptionalString{}, nativeOptionalString{}, stage0Node(target.origin*100, stage0Text("new"), nativeOptionalString{}, nativeOptionalString{}))
		fresh.hasRawPosition = false
		return append(destination, fresh), nil
	}
	out, modified, err := nativeStage0(t.Context(), p, 2, f, budget)
	if err != nil || !modified || budget.depth != 3 || budget.constructionAttempts != 2 || !reflect.DeepEqual(calls, []uintptr{3, 2}) || !reflect.DeepEqual(stage0Origins(out.children), []uintptr{1, 4}) || !reflect.DeepEqual(stage0Origins(out.children[0].children), []uintptr{30, 20}) {
		t.Fatalf("out=%+v modified=%v err=%v calls=%v budget=%+v", out, modified, err, calls, budget)
	}
	if out.children[0].children[1].children[0].origin != 200 || out.children[0].children[1].children[0].row.Title != "new" {
		t.Fatal("transplanted old descendants")
	}
}

func TestNativeStage0ProceduralDuplicates(t *testing.T) {
	for _, tt := range []struct {
		name     string
		children []nativeItem
		targets  []uintptr
		want     []uintptr
		resource bool
	}{
		{"shifted removal", []nativeItem{stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}), stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), stage0Node(3, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})}, []uintptr{2, 2}, []uintptr{3}, false},
		{"duplicate bounds", []nativeItem{stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})}, []uintptr{2, 2}, nil, true},
		{"scalar self", []nativeItem{stage0Node(1, stage0Text("self"), nativeOptionalString{}, nativeOptionalString{})}, []uintptr{1}, nil, false},
		{"general self", []nativeItem{stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text(""))}, []uintptr{1}, nil, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := stage0Functions(map[uintptr][]uintptr{1: tt.targets})
			f.providerTitle = func(context.Context, uintptr) (nativeOptionalString, error) { return nativeOptionalString{}, nil }
			out, modified, err := nativeStage0(t.Context(), stage0Parent(tt.children...), 2, f, stage0Budget())
			if tt.resource {
				if !errors.Is(err, ErrCaptureResourceLimit) || modified || !reflect.DeepEqual(out, nativeItem{}) {
					t.Fatalf("out=%+v modified=%v err=%v", out, modified, err)
				}
				return
			}
			if err != nil || !modified || !reflect.DeepEqual(stage0Origins(out.children), tt.want) {
				t.Fatalf("out=%+v modified=%v err=%v", out, modified, err)
			}
		})
	}
}

func TestNativeStage0SnapshotAndIdentity(t *testing.T) {
	// First transfer changes current C2's title. Its later source scalar must
	// remain the ORIGINAL snapshot title, not the title just written by C1.
	p := stage0Parent(stage0Node(1, stage0Text("one"), nativeOptionalString{}, nativeOptionalString{}), stage0Node(2, stage0Text("two"), nativeOptionalString{}, nativeOptionalString{}), stage0Node(3, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
	f := stage0Functions(map[uintptr][]uintptr{1: {2}, 2: {3}})
	f.providerTitle = func(context.Context, uintptr) (nativeOptionalString, error) { return nativeOptionalString{}, nil }
	out, modified, err := nativeStage0(t.Context(), p, 2, f, stage0Budget())
	if err != nil || !modified || len(out.children) != 1 || out.children[0].origin != 3 || out.children[0].row.Title != "two" {
		t.Fatalf("snapshot out=%+v err=%v", out, err)
	}
	// Equality collisions deliberately choose first current match, not unique IDs.
	p = stage0Parent(stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}), stage0Node(12, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
	f = stage0Functions(map[uintptr][]uintptr{1: {12}})
	f.equal = func(_ context.Context, a, b uintptr) (bool, error) { return a%10 == b%10, nil }
	out, modified, err = nativeStage0(t.Context(), p, 2, f, stage0Budget())
	if err != nil || !modified || !reflect.DeepEqual(stage0Origins(out.children), []uintptr{1, 12}) || out.children[0].children[0].origin != 2 {
		t.Fatalf("collision out=%+v err=%v", out, err)
	}
}

func TestNativeStage0SkippedCandidates(t *testing.T) {
	for _, tt := range []struct {
		name     string
		targets  map[uintptr][]uintptr
		scalar   bool
		want     []uintptr
		modified bool
		queries  []uintptr
	}{
		{"no targets", nil, false, []uintptr{1, 2, 3}, false, []uintptr{1, 2, 3}},
		{"unmatched all", map[uintptr][]uintptr{1: {2, 88}}, false, []uintptr{1, 2, 3}, false, []uintptr{1, 2, 3}},
		{"special missing", map[uintptr][]uintptr{1: {88}}, true, []uintptr{1, 2, 3}, false, []uintptr{1, 2, 3}},
		{"removed candidate", map[uintptr][]uintptr{1: {2}}, false, []uintptr{1, 3}, true, []uintptr{1, 3}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text(""))
			if tt.scalar {
				c = stage0Node(1, stage0Text("C"), nativeOptionalString{}, nativeOptionalString{})
			}
			p := stage0Parent(c, stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}), stage0Node(3, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
			f := stage0Functions(tt.targets)
			var queries []uintptr
			rebuilds := 0
			f.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
				queries = append(queries, id)
				return tt.targets[id], nil
			}
			f.rebuild = func(_ context.Context, d []nativeItem, target nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
				rebuilds++
				return append(d, target), nil
			}
			out, modified, err := nativeStage0(t.Context(), p, 2, f, stage0Budget())
			if err != nil || modified != tt.modified || !reflect.DeepEqual(stage0Origins(out.children), tt.want) || !reflect.DeepEqual(queries, tt.queries) || !tt.modified && rebuilds != 0 {
				t.Fatalf("out=%+v modified=%v err=%v queries=%v rebuilds=%d", out, modified, err, queries, rebuilds)
			}
		})
	}
}

func TestNativeStage0OwnershipAndTargetCopy(t *testing.T) {
	makeInput := func() nativeItem {
		kid := stage0Node(4, stage0Text("kid"), nativeOptionalString{}, nativeOptionalString{})
		kid.actions = []string{"press"}
		kid.row.SecondaryActions = []string{"secondary"}
		kid.row.WebFocus = &ContextNode{SelectedText: "focus"}
		return stage0Parent(stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text(""), kid))
	}
	p := makeInput()
	f := stage0Functions(map[uintptr][]uintptr{1: {1}})
	var retained []nativeItem
	f.rebuild = func(_ context.Context, d []nativeItem, target nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
		d[0].row.Identifier = "destination changed"
		if target.children[0].row.Identifier != "raw" {
			t.Fatal("target not copied before destination mutation")
		}
		d[0].actions[0] = "changed"
		d[0].row.SecondaryActions[0] = "changed"
		d[0].row.WebFocus.SelectedText = "changed"
		if target.children[0].actions[0] != "press" || target.children[0].row.SecondaryActions[0] != "secondary" || target.children[0].row.WebFocus.SelectedText != "focus" {
			t.Fatal("target/destination alias")
		}
		retained = append(d, target)
		return retained, nil
	}
	out, modified, err := nativeStage0(t.Context(), p, 2, f, stage0Budget())
	if err != nil || !modified || len(out.children) != 0 || !reflect.DeepEqual(p, makeInput()) {
		t.Fatalf("self out=%+v err=%v input=%+v", out, err, p)
	}
	// Preserve a nonself rebuilt result, then mutate retained callback buffers.
	p = stage0Parent(stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), makeInput().children[0].children[0])
	f = stage0Functions(map[uintptr][]uintptr{1: {4}})
	f.rebuild = func(_ context.Context, d []nativeItem, target nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
		retained = append(d, target)
		return retained, nil
	}
	out, _, err = nativeStage0(t.Context(), p, 2, f, stage0Budget())
	if err != nil {
		t.Fatal(err)
	}
	retained[0].row.Identifier = "late"
	retained[0].actions[0] = "late"
	retained[0].row.SecondaryActions[0] = "late"
	retained[0].row.WebFocus.SelectedText = "late"
	got := out.children[0].children[0]
	if got.row.Identifier != "raw" || got.actions[0] != "press" || got.row.SecondaryActions[0] != "secondary" || got.row.WebFocus.SelectedText != "focus" {
		t.Fatal("callback output aliases retained buffer")
	}
}

func TestNativeStage0ErrorAndCancellation(t *testing.T) {
	marker := errors.New("callback failure")
	for _, phase := range []string{"equal", "targets", "provider", "rebuild"} {
		for _, cancelled := range []bool{false, true} {
			t.Run(phase+map[bool]string{false: " error", true: " cancel"}[cancelled], func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				budget := stage0Budget()
				budget.depth = 3
				c := stage0Node(1, stage0Text("scalar"), nativeOptionalString{}, nativeOptionalString{})
				if phase == "rebuild" {
					c = stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text(""))
				}
				f := stage0Functions(map[uintptr][]uintptr{1: {2}})
				fail := func() error {
					if cancelled {
						cancel()
					}
					return marker
				}
				f.providerTitle = func(context.Context, uintptr) (nativeOptionalString, error) { return nativeOptionalString{}, nil }
				switch phase {
				case "equal":
					f.equal = func(context.Context, uintptr, uintptr) (bool, error) { return false, fail() }
				case "targets":
					f.targets = func(context.Context, uintptr) ([]uintptr, error) { return nil, fail() }
				case "provider":
					f.providerTitle = func(context.Context, uintptr) (nativeOptionalString, error) { return nativeOptionalString{}, fail() }
				case "rebuild":
					f.rebuild = func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
						return nil, fail()
					}
				}
				out, modified, err := nativeStage0(ctx, stage0Parent(c, stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})), 2, f, budget)
				want := marker
				if cancelled {
					want = context.Canceled
				}
				if !errors.Is(err, want) || modified || !reflect.DeepEqual(out, nativeItem{}) || budget.depth != 3 {
					t.Fatalf("out=%+v modified=%v err=%v depth=%d", out, modified, err, budget.depth)
				}
			})
		}
	}
}

func TestNativeStage0Limits(t *testing.T) {
	for _, limit := range []string{"nodes", "depth", "text", "work", "targets", "temporary", "construction"} {
		t.Run(limit, func(t *testing.T) {
			budget := stage0Budget()
			switch limit {
			case "nodes":
				budget.limits.maxNodes = 1
			case "depth":
				budget.limits.maxDepth = 1
			case "text":
				budget.limits.maxTextBytes = 1
			case "work":
				budget.limits.maxWork = 1
			case "targets":
				budget.limits.maxTargetEntries = 1
			case "temporary":
				budget.limits.maxTemporaryNodes = 1
			case "construction":
				budget.limits.maxConstructionAttempts = 1
			}
			p := stage0Parent(stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}), stage0Node(3, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
			f := stage0Functions(map[uintptr][]uintptr{1: {2, 3}})
			calls := 0
			f.rebuild = func(_ context.Context, d []nativeItem, target nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
				calls++
				return append(d, target), nil
			}
			out, modified, err := nativeStage0(t.Context(), p, 2, f, budget)
			if !errors.Is(err, ErrCaptureResourceLimit) || modified || !reflect.DeepEqual(out, nativeItem{}) {
				t.Fatalf("out=%+v modified=%v err=%v", out, modified, err)
			}
			if limit == "construction" && calls != 1 || limit != "construction" && calls != 0 {
				t.Fatalf("invoked callback before admission: %d", calls)
			}
		})
	}
	for _, kind := range []string{"cycle", "deep", "nodes", "row cycle", "inconsistent"} {
		t.Run("callback "+kind, func(t *testing.T) {
			p := stage0Parent(stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
			budget := stage0Budget()
			f := stage0Functions(map[uintptr][]uintptr{1: {2}})
			f.rebuild = func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
				n := stage0Node(8, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})
				switch kind {
				case "cycle":
					cycle := []nativeItem{n}
					cycle[0].children = cycle
					return cycle, nil
				case "deep":
					for range 128 {
						n.children = []nativeItem{n}
					}
				case "nodes":
					return make([]nativeItem, 1001), nil
				case "row cycle":
					focus := &ContextNode{}
					focus.WebFocus = focus
					n.row.WebFocus = focus
				case "inconsistent":
					n.row.Title = "mismatch"
				}
				return []nativeItem{n}, nil
			}
			out, modified, err := nativeStage0(t.Context(), p, 2, f, budget)
			want := ErrCaptureResourceLimit
			if kind == "inconsistent" {
				want = ErrContextTreeUnavailable
			}
			if !errors.Is(err, want) || modified || !reflect.DeepEqual(out, nativeItem{}) {
				t.Fatalf("out=%+v modified=%v err=%v", out, modified, err)
			}
		})
	}
}

func TestNativeStage0AdmissionBoundaries(t *testing.T) {
	budget := stage0Budget()
	n := stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})
	for range 128 {
		n = stage0Parent(n)
	}
	if _, err := nativeCloneItem(t.Context(), n, 0, budget); err != nil {
		t.Fatal(err)
	}
	budget = stage0Budget()
	budget.limits.maxNodes = 10000
	n = stage0Parent()
	n.children = make([]nativeItem, 9999)
	if _, err := nativeCloneItem(t.Context(), n, 0, budget); err != nil {
		t.Fatal(err)
	}
	// The absolute destination depth is admitted before callbacks, not a fresh0.
	budget = stage0Budget()
	budget.depth = 127
	called := false
	f := stage0Functions(map[uintptr][]uintptr{1: {2}})
	f.rebuild = func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
		called = true
		return nil, nil
	}
	out, modified, err := nativeStage0(t.Context(), stage0Parent(stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})), 2, f, budget)
	if !errors.Is(err, ErrCaptureResourceLimit) || called || modified || !reflect.DeepEqual(out, nativeItem{}) || budget.depth != 127 {
		t.Fatalf("out=%+v err=%v called=%v depth=%d", out, err, called, budget.depth)
	}
}

func TestNativeStage0ScalarSidecar(t *testing.T) {
	for _, status := range []scalarObservationStatus{scalarWithheld, scalarObserved, scalarUnavailable, scalarInvalid} {
		n := nativeItem{}
		n.row.scalarObservation.payload.status = status
		n.row.scalarObservation.boolean.status = status
		out, err := nativeCloneItem(t.Context(), n, 0, stage0Budget())
		if err != nil || out.row.scalarObservation != n.row.scalarObservation {
			t.Fatalf("status=%v out=%+v err=%v", status, out, err)
		}
	}
	n := nativeItem{value: stage0Text("text"), row: ContextNode{ElementNode: computeruse.ElementNode{Value: "text"}}}
	n.row.scalarObservation = contextScalarObservation{payload: contextOptionalPayload{text: "text", present: true, status: scalarObserved}, boolean: contextOptionalBool{present: true, status: scalarObserved}}
	b := stage0Budget()
	b.limits.maxTextBytes = 4
	out, err := nativeCloneItem(t.Context(), n, 0, b)
	if err != nil || out.row.scalarObservation != n.row.scalarObservation {
		t.Fatalf("sharedtext out=%+v err=%v", out, err)
	}
	n.row.scalarObservation.payload.text = "different"
	if _, err := nativeCloneItem(t.Context(), n, 0, b); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatalf("unadmitted distinct payload err=%v", err)
	}
	for _, o := range []contextScalarObservation{
		{payload: contextOptionalPayload{status: scalarObservationStatus(255)}},
		{payload: contextOptionalPayload{status: scalarUnavailable, present: true}},
		{payload: contextOptionalPayload{status: scalarObserved, text: "absent"}},
		{boolean: contextOptionalBool{status: scalarWithheld, value: true}},
		{boolean: contextOptionalBool{status: scalarObserved, value: true}},
	} {
		n = nativeItem{}
		n.row.scalarObservation = o
		if _, err := nativeCloneItem(t.Context(), n, 0, stage0Budget()); !errors.Is(err, ErrContextTreeUnavailable) {
			t.Fatalf("invalidsidecar=%+v err=%v", o, err)
		}
	}
}

type stage0CountingContext struct {
	context.Context
	calls, cancelAt int
	done            chan struct{}
	cancelled       bool
}

func (c *stage0CountingContext) Done() <-chan struct{} { return c.done }
func (c *stage0CountingContext) Err() error {
	c.calls++
	if c.cancelAt > 0 && c.calls >= c.cancelAt && !c.cancelled {
		c.cancelled = true
		close(c.done)
	}
	if c.cancelled {
		return context.Canceled
	}
	return nil
}

func TestNativeStage0FinalCancellationAndSharedBudget(t *testing.T) {
	p := stage0Parent(stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
	f := stage0Functions(map[uintptr][]uintptr{1: {2}})
	calibration := &stage0CountingContext{Context: t.Context(), done: make(chan struct{})}
	if _, _, err := nativeStage0(calibration, p, 2, f, stage0Budget()); err != nil {
		t.Fatal(err)
	}
	late := &stage0CountingContext{Context: t.Context(), cancelAt: calibration.calls, done: make(chan struct{})}
	out, modified, err := nativeStage0(late, p, 2, f, stage0Budget())
	if !errors.Is(err, context.Canceled) || modified || !reflect.DeepEqual(out, nativeItem{}) {
		t.Fatalf("late out=%+v modified=%v err=%v calls=%d", out, modified, err, late.calls)
	}
	budget := stage0Budget()
	budget.limits.maxConstructionAttempts = 1
	calls := 0
	f.rebuild = func(_ context.Context, d []nativeItem, target nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
		calls++
		return append(d, target), nil
	}
	if _, _, err := nativeStage0(t.Context(), p, 2, f, budget); err != nil {
		t.Fatal(err)
	}
	spent := budget.work
	out, modified, err = nativeStage0(t.Context(), p, 2, f, budget)
	if !errors.Is(err, ErrCaptureResourceLimit) || modified || !reflect.DeepEqual(out, nativeItem{}) || calls != 1 || budget.work <= spent || budget.constructionAttempts != 1 {
		t.Fatalf("shared out=%+v modified=%v err=%v calls=%d budget=%+v", out, modified, err, calls, budget)
	}
}

func TestNativeStage0RequiredInputs(t *testing.T) {
	p := stage0Parent()
	for _, which := range []string{"equal", "targets", "budget", "limits"} {
		f := stage0Functions(nil)
		b := stage0Budget()
		want := ErrContextTreeUnavailable
		switch which {
		case "equal":
			f.equal = nil
		case "targets":
			f.targets = nil
		case "budget":
			b = nil
			want = ErrCaptureResourceLimit
		case "limits":
			b.limits.maxWork = 0
			want = ErrCaptureResourceLimit
		}
		out, modified, err := nativeStage0(t.Context(), p, 2, f, b)
		if !errors.Is(err, want) || modified || !reflect.DeepEqual(out, nativeItem{}) {
			t.Fatalf("which=%s out=%+v err=%v", which, out, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	out, modified, err := nativeStage0(ctx, p, 2, nativeStage0Functions{}, nil)
	if !errors.Is(err, context.Canceled) || modified || !reflect.DeepEqual(out, nativeItem{}) {
		t.Fatalf("pre-cancel out=%+v err=%v", out, err)
	}
}

func TestNativeStage0RepeatedTargetArguments(t *testing.T) {
	target := stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})
	target.actions = []string{"press"}
	target.row.SecondaryActions = []string{"secondary"}
	target.row.WebFocus = &ContextNode{SelectedText: "focus"}
	p := stage0Parent(target, stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, stage0Text("")), stage0Node(3, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}))
	f := stage0Functions(map[uintptr][]uintptr{1: {2, 2}})
	calls := 0
	f.rebuild = func(_ context.Context, d []nativeItem, arg nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
		calls++
		if arg.actions[0] != "press" || arg.row.SecondaryActions[0] != "secondary" || arg.row.WebFocus.SelectedText != "focus" {
			t.Fatal("current target changed by prior callback argument mutation")
		}
		arg.actions[0] = "changed"
		arg.row.SecondaryActions[0] = "changed"
		arg.row.WebFocus.SelectedText = "changed"
		return append(d, arg), nil
	}
	out, modified, err := nativeStage0(t.Context(), p, 2, f, stage0Budget())
	if err != nil || !modified || calls != 2 || !reflect.DeepEqual(stage0Origins(out.children), []uintptr{3}) || p.children[0].actions[0] != "press" {
		t.Fatalf("out=%+v modified=%v err=%v calls=%d", out, modified, err, calls)
	}
}

func TestNativeStage0RebuildDepth(t *testing.T) {
	for _, depth := range []int{1, 2, 128, -1, 129} {
		b := stage0Budget()
		b.depth = 7
		calls := 0
		marker := errors.New("rebuild")
		callback := func(_ context.Context, _ []nativeItem, _ nativeItem, _ byte, seen *nativeStage0Budget) ([]nativeItem, error) {
			calls++
			if seen != b || b.depth != depth || b.constructionAttempts != 1 || b.work != 1 {
				t.Fatalf("depth=%d budget=%+v", depth, b)
			}
			return nil, marker
		}
		_, err := nativeRebuild(t.Context(), nil, nativeItem{}, 2, depth, callback, b)
		want := marker
		wantCalls := 1
		if depth < 0 || depth > 128 {
			want = ErrCaptureResourceLimit
			wantCalls = 0
		}
		if !errors.Is(err, want) || calls != wantCalls || b.depth != 7 {
			t.Fatalf("depth=%d err=%v calls=%d restored=%d", depth, err, calls, b.depth)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	b := stage0Budget()
	b.depth = 7
	_, err := nativeRebuild(ctx, nil, nativeItem{}, 2, 1, func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
		t.Fatal("cancelled rebuild called")
		return nil, nil
	}, b)
	if !errors.Is(err, context.Canceled) || b.depth != 7 || b.constructionAttempts != 0 {
		t.Fatalf("err=%v budget=%+v", err, b)
	}
}
