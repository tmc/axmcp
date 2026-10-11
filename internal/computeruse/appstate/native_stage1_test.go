package appstate

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func stage1Node(id uintptr, title string, kids ...nativeItem) nativeItem {
	n := stage0Node(id, stage0Text(title), nativeOptionalString{}, nativeOptionalString{}, kids...)
	n.row.scalarObservation.boolean.status = scalarObserved
	return n
}
func stage1Parent(kids ...nativeItem) nativeItem {
	n := stage1Node(99, "parent", kids...)
	n.selectable = true
	return n
}
func stage1Append(_ context.Context, destination []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
	n.children = nil
	return append(destination, n), nil
}
func TestNativeStage1Eligibility(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*nativeItem)
		want   bool
	}{
		{"eligible", func(*nativeItem) {}, true},
		{"not selectable", func(n *nativeItem) { n.selectable = false }, false},
		{"focused", func(n *nativeItem) { n.focused = true }, false},
		{"table", func(n *nativeItem) { n.row.Role = "AXTable" }, false},
		{"table row", func(n *nativeItem) { n.row.Subrole = "AXTableRow" }, false},
		{"descendant selectable", func(n *nativeItem) { n.children[0].children[0].selectable = true }, false},
		{"descendant settable", func(n *nativeItem) { n.children[0].children[0].valueSettable = true }, false},
		{"own settable", func(n *nativeItem) { n.valueSettable = true }, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := stage1Parent(stage1Node(1, "child", stage1Node(2, "nested")))
			tt.change(&input)
			calls := 0
			f := nativeStage1Functions{rebuild: func(ctx context.Context, d []nativeItem, n nativeItem, c byte, b *nativeStage0Budget) ([]nativeItem, error) {
				calls++
				return stage1Append(ctx, d, n, c, b)
			}}
			out, modified, err := nativeStage1(t.Context(), input, 2, f, stage0Budget())
			if err != nil || modified != tt.want {
				t.Fatalf("modified=%v err=%v", modified, err)
			}
			if !tt.want && (!reflect.DeepEqual(out, input) || calls != 0) {
				t.Fatal("veto changed input or rebuilt")
			}
			if tt.want && (len(out.children) != 0 || !out.title.present) {
				t.Fatal("zero selection not retained/cleared")
			}
		})
	}
}
func TestNativeStage1Observations(t *testing.T) {
	for _, tt := range []struct {
		name         string
		observation  contextOptionalBool
		wantSelected bool
		wantErr      bool
	}{
		{"false", contextOptionalBool{status: scalarObserved, present: true}, true, false},
		{"true", contextOptionalBool{status: scalarObserved, present: true, value: true}, true, false},
		{"observed nil", contextOptionalBool{status: scalarObserved}, false, false},
		{"withheld", contextOptionalBool{status: scalarWithheld}, false, true},
		{"unavailable", contextOptionalBool{status: scalarUnavailable}, false, true},
		{"invalid", contextOptionalBool{status: scalarInvalid}, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			input := stage1Parent(stage1Node(1, "child"))
			input.children[0].row.scalarObservation.boolean = tt.observation
			calls := 0
			f := nativeStage1Functions{rebuild: func(ctx context.Context, d []nativeItem, n nativeItem, c byte, b *nativeStage0Budget) ([]nativeItem, error) {
				calls++
				return stage1Append(ctx, d, n, c, b)
			}}
			out, modified, err := nativeStage1(t.Context(), input, 2, f, stage0Budget())
			if tt.wantErr {
				if !errors.Is(err, ErrContextTreeUnavailable) || modified || !reflect.DeepEqual(out, nativeItem{}) || calls != 0 {
					t.Fatalf("out=%+v modified=%v err=%v calls=%d", out, modified, err, calls)
				}
			} else if err != nil || !modified || (calls == 1) != tt.wantSelected {
				t.Fatalf("modified=%v err=%v calls=%d", modified, err, calls)
			}
			input.selectable = false
			out, modified, err = nativeStage1(t.Context(), input, 2, nativeStage1Functions{}, stage0Budget())
			if err != nil || modified || !reflect.DeepEqual(out, input) {
				t.Fatal("unused incomplete observation inspected")
			}
		})
	}
}
func TestNativeStage1AggregationAndReconstruction(t *testing.T) {
	grand := stage1Node(2, "grand\nline")
	grand.row.scalarObservation.boolean.present = true
	grand.focusable = true
	child := stage1Node(1, " ", grand)
	child.row.scalarObservation.boolean.present = true
	other := stage1Node(3, "")
	other.value = stage0Text("v")
	other.row.Value = "v"
	other.description = stage0Text("d")
	other.row.Description = "d"
	input := stage1Parent(child, other)
	input.value = stage0Text("")
	input.description = stage0Text("own")
	input.row.Description = "own"
	saved, _ := nativeCloneItem(t.Context(), input, 0, stage0Budget())
	var calls []uintptr
	var retained []nativeItem
	f := nativeStage1Functions{rebuild: func(_ context.Context, d []nativeItem, n nativeItem, c byte, b *nativeStage0Budget) ([]nativeItem, error) {
		if c != 2 || b.depth != 1 || len(d) != len(calls) {
			t.Fatalf("context/depth/destination %d %d %d", c, b.depth, len(d))
		}
		calls = append(calls, n.origin)
		n.children = []nativeItem{stage1Node(10+n.origin, "fresh")}
		retained = append(d, n)
		return retained, nil
	}}
	b := stage0Budget()
	out, modified, err := nativeStage1(t.Context(), input, 2, f, b)
	if err != nil || !modified {
		t.Fatalf("modified=%v err=%v", modified, err)
	}
	if !reflect.DeepEqual(calls, []uintptr{1, 2}) || out.title.text != "parent\n \ngrand\nline" || out.description.text != "own\nd" || out.value.text != "v" || !out.focusable {
		t.Fatalf("calls=%v out=%+v", calls, out)
	}
	if !out.title.present || !out.description.present || !out.value.present || len(out.children) != 2 || out.children[0].children[0].origin != 11 {
		t.Fatal("lost presence/hierarchy")
	}
	retained[0].row.Title = "mutated"
	retained[0].children[0].row.Title = "mutated"
	if out.children[0].row.Title == "mutated" || out.children[0].children[0].row.Title == "mutated" || !reflect.DeepEqual(input, saved) {
		t.Fatal("mutable callback/input alias")
	}
	if b.depth != 0 || b.constructionAttempts != 2 {
		t.Fatal("shared depth/attempt ledger")
	}
}
func TestNativeStage1EmptyAndFocusOverwrite(t *testing.T) {
	input := stage1Parent()
	input.title = stage0Text("")
	input.row.Title = ""
	input.focusable = true
	input.row.scalarObservation.boolean = contextOptionalBool{status: scalarObserved, present: true, value: true}
	out, modified, err := nativeStage1(t.Context(), input, 2, nativeStage1Functions{rebuild: stage1Append}, stage0Budget())
	if err != nil || !modified || out.focusable || len(out.children) != 0 || out.title != (nativeOptionalString{present: true}) || out.description != (nativeOptionalString{present: true}) || out.value != (nativeOptionalString{present: true}) {
		t.Fatalf("out=%+v modified=%v err=%v", out, modified, err)
	}
}
func TestNativeStage1FailureDiscard(t *testing.T) {
	for _, name := range []string{"callback", "cancel callback", "depth", "work", "text", "attempts", "temporary", "nodes", "cycle", "cancel input", "missing callback"} {
		t.Run(name, func(t *testing.T) {
			input := stage1Parent(stage1Node(1, "child"))
			input.children[0].row.scalarObservation.boolean.present = true
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			b := stage0Budget()
			want := ErrCaptureResourceLimit
			f := nativeStage1Functions{rebuild: stage1Append}
			switch name {
			case "callback":
				want = errors.New("rebuild")
				f.rebuild = func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
					return nil, want
				}
			case "cancel callback":
				want = context.Canceled
				f.rebuild = func(context.Context, []nativeItem, nativeItem, byte, *nativeStage0Budget) ([]nativeItem, error) {
					cancel()
					return nil, ErrCaptureResourceLimit
				}
			case "depth":
				b.limits.maxDepth = 1
				f.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
					n.children = []nativeItem{stage1Node(5, "deep")}
					return append(d, n), nil
				}
			case "work":
				b.work = b.limits.maxWork
			case "text":
				b.limits.maxTextBytes = 10
			case "attempts":
				b.constructionAttempts = b.limits.maxConstructionAttempts
			case "temporary":
				b.temporaryNodes = b.limits.maxTemporaryNodes
			case "nodes":
				b.limits.maxNodes = 1
			case "cycle":
				f.rebuild = func(_ context.Context, d []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
					kids := make([]nativeItem, 1)
					n.children = kids
					kids[0] = n
					return append(d, n), nil
				}
			case "cancel input":
				want = context.Canceled
				cancel()
			case "missing callback":
				want = ErrContextTreeUnavailable
				f.rebuild = nil
			}
			out, modified, err := nativeStage1(ctx, input, 2, f, b)
			if !errors.Is(err, want) || modified || !reflect.DeepEqual(out, nativeItem{}) {
				t.Fatalf("out=%+v modified=%v err=%v want=%v", out, modified, err, want)
			}
		})
	}
}

func TestNativeStage1RebuildSkipAndDuplicateOrigins(t *testing.T) {
	a := stage1Node(1, "first")
	a.row.scalarObservation.boolean.present = true
	c := stage1Node(1, "second")
	c.row.scalarObservation.boolean = contextOptionalBool{status: scalarObserved, present: true, value: true}
	input := stage1Parent(a, c)
	calls := 0
	f := nativeStage1Functions{rebuild: func(_ context.Context, d []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
		calls++
		if calls == 1 {
			return d, nil
		}
		return append(d, n, n), nil
	}}
	out, modified, err := nativeStage1(t.Context(), input, 2, f, stage0Budget())
	if err != nil || !modified || calls != 2 || len(out.children) != 2 || out.children[0].origin != 1 || out.children[1].origin != 1 || out.children[0].title.text != "second" {
		t.Fatalf("out=%+v calls=%d err=%v", out, calls, err)
	}
}

func TestNativeStage1CallbackArgumentOwnership(t *testing.T) {
	child := stage1Node(1, "child")
	child.row.scalarObservation.boolean.present = true
	child.actions = []string{"act"}
	child.row.SecondaryActions = []string{"secondary"}
	input := stage1Parent(child)
	saved, _ := nativeCloneItem(t.Context(), input, 0, stage0Budget())
	f := nativeStage1Functions{rebuild: func(_ context.Context, d []nativeItem, n nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
		n.actions[0] = "changed"
		n.row.SecondaryActions[0] = "changed"
		return d, nil
	}}
	out, modified, err := nativeStage1(t.Context(), input, 2, f, stage0Budget())
	if err != nil || !modified || len(out.children) != 0 || !reflect.DeepEqual(input, saved) {
		t.Fatal("callback argument aliased input")
	}
}

func TestNativeStage1AbsoluteDestinationDepth(t *testing.T) {
	n := stage1Node(1, "selected")
	n.row.scalarObservation.boolean.present = true
	b := stage0Budget()
	b.depth = 3
	f := nativeStage1Functions{rebuild: func(ctx context.Context, d []nativeItem, n nativeItem, c byte, ledger *nativeStage0Budget) ([]nativeItem, error) {
		if ledger != b || ledger.depth != 4 {
			t.Fatal("reset ledger or wrong absolute destination depth")
		}
		return stage1Append(ctx, d, n, c, ledger)
	}}
	_, modified, err := nativeStage1(t.Context(), stage1Parent(n), 2, f, b)
	if err != nil || !modified || b.depth != 3 {
		t.Fatalf("modified=%v err=%v depth=%d", modified, err, b.depth)
	}
}

func TestNativeStage1UnrelatedMetadataOwned(t *testing.T) {
	input := stage1Parent()
	input.actions = []string{"press"}
	input.row.SecondaryActions = []string{"menu"}
	input.selected = true
	input.disclosing = true
	input.occurrence = 123
	input.row.Identifier = "marker"
	out, modified, err := nativeStage1(t.Context(), input, 2, nativeStage1Functions{rebuild: stage1Append}, stage0Budget())
	if err != nil || !modified || out.origin != input.origin || out.occurrence != 123 || out.rawPosition != input.rawPosition || !out.selected || !out.disclosing || out.row.Identifier != "marker" {
		t.Fatalf("metadata changed: %+v err=%v", out, err)
	}
	input.actions[0] = "changed"
	input.row.SecondaryActions[0] = "changed"
	if out.actions[0] != "press" || out.row.SecondaryActions[0] != "menu" {
		t.Fatal("metadata buffers aliased")
	}
}
