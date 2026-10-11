package appstate

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/tmc/axmcp/internal/computeruse"
)

func TestNativeStage2Keep(t *testing.T) {
	empty := nativeItem{}
	for _, tt := range []struct {
		name    string
		n       nativeItem
		context byte
		want    bool
	}{
		{"empty context2", empty, 2, false}, {"empty context0", empty, 0, false},
		{"nonzero context", nativeItem{focusable: true}, 255, false},
		{"leaf focusable suppressed", nativeItem{focusable: true}, 2, false},
		{"leaf selectable suppressed", nativeItem{selectable: true}, 2, false},
		{"leaf action suppressed", nativeItem{actions: []string{"press"}}, 2, false},
		{"context0 focusable", nativeItem{focusable: true}, 0, true},
		{"context0 selectable", nativeItem{selectable: true}, 0, true},
		{"context0 action", nativeItem{actions: []string{"press"}}, 0, true},
		{"focused only", nativeItem{focused: true}, 2, false},
		{"selected only", nativeItem{selected: true}, 2, false},
		{"disclosing only", nativeItem{disclosing: true}, 2, false},
		{"focused focusable", nativeItem{focused: true, focusable: true}, 2, true},
		{"selected selectable", nativeItem{selected: true, selectable: true}, 2, true},
		{"disclosing action", nativeItem{disclosing: true, actions: []string{"press"}}, 2, true},
		{"identity focus unrelated", nativeItem{row: ContextNode{Focused: true}, focusable: true}, 2, false},
		{"working value settable unrelated", nativeItem{valueSettable: true}, 0, false},
		{"value settable unrelated", nativeItem{row: ContextNode{ElementNode: computeruse.ElementNode{Settable: true}}}, 0, false},
		{"root image", nativeItem{row: ContextNode{ElementNode: computeruse.ElementNode{Role: "AXImage"}}}, 2, true},
		{"descendant image", nativeItem{children: []nativeItem{{row: ContextNode{ElementNode: computeruse.ElementNode{Role: "AXImage"}}}}}, 2, false},
		{"children do not guarantee keep", nativeItem{children: []nativeItem{empty}}, 2, false},
		{"ignored actions", nativeItem{actions: []string{"scrollToVisible", "showMenu"}}, 0, false},
		{"ignored duplicate", nativeItem{actions: []string{"showMenu", "showMenu"}}, 0, false},
		{"additional action", nativeItem{actions: []string{"scrollToVisible", "press", "showMenu"}}, 0, true},
		{"empty name outside ignored set", nativeItem{actions: []string{""}}, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := stage2TestKeep(t, tt.n, tt.context); got != tt.want {
				t.Fatalf("keep=%v want=%v", got, tt.want)
			}
		})
	}
}

func TestNativeStage2DescriptiveFields(t *testing.T) {
	for _, field := range []string{"title", "description", "value", "placeholder", "help", "url", "details"} {
		for _, value := range []string{"x", " ", "\n"} {
			var row ContextNode
			switch field {
			case "title":
				row.Title = value
			case "description":
				row.Description = value
			case "value":
				row.Value = value
			case "placeholder":
				row.Placeholder = value
			case "help":
				row.Help = value
			case "url":
				row.URL = value
			case "details":
				row.ValueDescription = value
			}
			want := field != "help" && field != "url" && field != "details"
			t.Run(field+"/"+value, func(t *testing.T) {
				leaf := nativeItem{row: row}
				if got := stage2TestKeep(t, leaf, 2); got != want {
					t.Fatalf("leaf keep=%v want=%v", got, want)
				}
				deep := nativeItem{children: []nativeItem{{children: []nativeItem{leaf}}}}
				if got := stage2TestKeep(t, deep, 2); got != want {
					t.Fatalf("deep keep=%v want=%v", got, want)
				}
				if !want {
					leaf.focusable = true
					leaf.actions = []string{"press"}
					if stage2TestKeep(t, leaf, 2) {
						t.Fatal("extra fields rescued specialized leaf")
					}
				}
			})
		}
	}
}

func TestNativeStage2DeepState(t *testing.T) {
	for _, tt := range []struct {
		name string
		n    nativeItem
		want bool
	}{
		{"focusable", nativeItem{focusable: true}, true},
		{"selectable", nativeItem{selectable: true}, true},
		{"action", nativeItem{actions: []string{"press"}}, true},
		{"ignored", nativeItem{actions: []string{"showMenu", "scrollToVisible"}}, false},
		{"focused", nativeItem{focused: true}, false},
		{"selected", nativeItem{selected: true}, false},
		{"disclosing", nativeItem{disclosing: true}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := nativeItem{children: []nativeItem{{children: []nativeItem{tt.n}}}}
			if got := stage2TestKeep(t, n, 2); got != tt.want {
				t.Fatalf("keep=%v want=%v", got, tt.want)
			}
		})
	}
}

func TestNativeStage2Immutable(t *testing.T) {
	raw := ContextNode{ElementNode: computeruse.ElementNode{Index: 9, ParentIndex: 3, Role: "AXGroup", Title: "parent"}, Focused: true, SelectedText: "selected", ValueDescription: "details", ValueType: computeruse.ValueType{Known: true, Present: true, Name: "string"}}
	before, _ := json.Marshal(raw)
	n := nativeItem{row: raw, children: []nativeItem{{row: ContextNode{ElementNode: computeruse.ElementNode{Title: "child"}}, actions: []string{"press"}}}}
	copyOf := nativeItem{row: raw, children: []nativeItem{{row: n.children[0].row, actions: []string{"press"}}}}
	for range 3 {
		if !stage2TestKeep(t, n, 2) {
			t.Fatal("descriptive snapshot omitted")
		}
	}
	after, _ := json.Marshal(raw)
	if string(before) != string(after) || !reflect.DeepEqual(n, copyOf) {
		t.Fatal("predicate mutated raw or current snapshot")
	}
}

// This test-only visitor isolates parent-first case2 timing. The callback is an
// arbitrary child edit, not a claim about unresolved native stage0/1 behavior.
func TestNativeStage2VisitorTiming(t *testing.T) {
	var visit func(nativeItem) []nativeItem
	visit = func(n nativeItem) []nativeItem {
		if !stage2TestKeep(t, n, 2) {
			return nil
		}
		children := []nativeItem{}
		for _, child := range n.children {
			child.row.Title = ""
			children = append(children, visit(child)...)
		}
		n.children = children
		return []nativeItem{n}
	}
	parent := nativeItem{children: []nativeItem{{row: ContextNode{ElementNode: computeruse.ElementNode{Title: "child"}}}}}
	result := visit(parent)
	if len(result) != 1 || len(result[0].children) != 0 {
		t.Fatalf("parent-first result=%+v", result)
	}
	if stage2TestKeep(t, result[0], 2) {
		t.Fatal("fixture no longer distinguishes forbidden parent recheck")
	}
	omitted := nativeItem{children: []nativeItem{{row: ContextNode{ElementNode: computeruse.ElementNode{Role: "AXImage"}}}}}
	if result := visit(omitted); len(result) != 0 {
		t.Fatal("omitted subtree promoted a child")
	}
}

func TestNativeStage2BoundedSnapshots(t *testing.T) {
	leaf := nativeItem{row: ContextNode{ElementNode: computeruse.ElementNode{Title: "deep"}}}
	for range 128 {
		leaf = nativeItem{children: []nativeItem{leaf}}
	}
	if !stage2TestKeep(t, leaf, 2) {
		t.Fatal("lost deepest descriptive field")
	}
	wide := nativeItem{children: make([]nativeItem, 9999)}
	wide.children[9998].selectable = true
	for i := range 8 {
		t.Run(string(rune('a'+i)), func(t *testing.T) {
			t.Parallel()
			if !stage2TestKeep(t, wide, 2) {
				t.Fatal("lost last descendant")
			}
		})
	}
}

func stage2TestKeep(t *testing.T, n nativeItem, contextType byte) bool {
	t.Helper()
	var coherent func(nativeItem) nativeItem
	coherent = func(n nativeItem) nativeItem {
		n.title = nativeOptionalString{n.row.Title, n.row.Title != ""}
		n.description = nativeOptionalString{n.row.Description, n.row.Description != ""}
		n.value = nativeOptionalString{n.row.Value, n.row.Value != ""}
		n.children = append([]nativeItem(nil), n.children...)
		for i := range n.children {
			n.children[i] = coherent(n.children[i])
		}
		return n
	}
	b := stage0Budget()
	b.limits.maxNodes = 10000
	keep, err := nativeStage2Keep(t.Context(), coherent(n), contextType, b)
	if err != nil {
		t.Fatal(err)
	}
	return keep
}

func TestNativeStage2Errors(t *testing.T) {
	n := stage0Parent(stage0Node(1, stage0Text("child"), nativeOptionalString{}, nativeOptionalString{}))
	b := stage0Budget()
	b.limits.maxWork = 1
	if keep, err := nativeStage2Keep(t.Context(), n, 2, b); keep || err != ErrCaptureResourceLimit {
		t.Fatalf("keep=%v err=%v", keep, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if keep, err := nativeStage2Keep(ctx, n, 2, stage0Budget()); keep || err != context.Canceled {
		t.Fatalf("keep=%v err=%v", keep, err)
	}
	n.children[0].row.Title = "incoherent"
	if keep, err := nativeStage2Keep(t.Context(), n, 2, stage0Budget()); keep || err != ErrContextTreeUnavailable {
		t.Fatalf("keep=%v err=%v", keep, err)
	}
}

type stage2WorkContext struct {
	context.Context
	budget    *nativeStage0Budget
	cancelAt  int
	done      chan struct{}
	cancelled bool
}

func (c *stage2WorkContext) Done() <-chan struct{} { return c.done }
func (c *stage2WorkContext) Err() error {
	if c.budget.work >= c.cancelAt && !c.cancelled {
		c.cancelled = true
		close(c.done)
	}
	if c.cancelled {
		return context.Canceled
	}
	return c.Context.Err()
}
func TestNativeStage2CancellationDuringEvidence(t *testing.T) {
	n := stage0Node(99, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}, stage0Node(1, stage0Text("child"), nativeOptionalString{}, nativeOptionalString{}))
	calibration := stage0Budget()
	if err := nativeInspectItem(t.Context(), n, 0, calibration); err != nil {
		t.Fatal(err)
	}
	b := stage0Budget()
	ctx := &stage2WorkContext{Context: t.Context(), budget: b, cancelAt: calibration.work + 1, done: make(chan struct{})}
	keep, err := nativeStage2Keep(ctx, n, 2, b)
	if !ctx.cancelled || !errors.Is(err, context.Canceled) || keep {
		t.Fatalf("keep=%v err=%v work=%d cancelAt=%d", keep, err, b.work, ctx.cancelAt)
	}
}

func TestNativeStage2OptionalPresence(t *testing.T) {
	n := stage0Node(1, stage0Text(""), stage0Text(""), stage0Text(""))
	n.row.ValueType = computeruse.ValueType{Known: true, Present: true, Name: "string"}
	n.row.scalarObservation = contextScalarObservation{payload: contextOptionalPayload{present: true, status: scalarObserved}, boolean: contextOptionalBool{present: true, status: scalarObserved}}
	keep, err := nativeStage2Keep(t.Context(), n, 2, stage0Budget())
	if err != nil || keep {
		t.Fatalf("present-empty keep=%v err=%v", keep, err)
	}
}
