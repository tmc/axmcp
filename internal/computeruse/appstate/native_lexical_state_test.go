package appstate

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/tmc/axmcp/internal/appshotlex"
)

func lexicalFixture(n nativeItem) nativeItem {
	s := appshotlex.NativeState{
		Context: 2, Kind: 10, Group: n.row.Role == "AXGroup", StaticText: n.row.Role == "AXStaticText",
		Title:       appshotlex.Text{Value: n.title.text, Present: n.title.present},
		Description: appshotlex.Text{Value: n.description.text, Present: n.description.present},
		Value:       appshotlex.Text{Value: n.value.text, Present: n.value.present},
		Selected:    n.selected, Selectable: n.selectable, Disclosing: n.disclosing, ValueSettable: n.valueSettable,
	}
	n.lexical = &s
	for i := range n.children {
		n.children[i] = lexicalFixture(n.children[i])
	}
	return n
}

func TestNativeLexicalStateCopy(t *testing.T) {
	n := lexicalFixture(stage0Node(1, stage0Text("full\x00title"), stage0Text(""), nativeOptionalString{}))
	n.row.Enabled = false
	n.row.URL = "https://www.example.com/path"
	n.row.titleObservation = contextOptionalPayload{text: "original\x00title", present: true, status: scalarObserved}
	n.lexical.Enabled = true // Constructor state is distinct from raw metadata.
	n.lexical.Disclosable, n.lexical.SentByCurrentUser = true, true
	n.lexical.Help = appshotlex.Text{Value: "help\x00full", Present: true}
	n.lexical.ValueDescription = appshotlex.Text{Value: "details", Present: true}
	n.lexical.Identifier = appshotlex.Text{Value: "native-id", Present: true}
	n.lexical.ValueType = appshotlex.Text{Value: "string", Present: true}
	n.row.Placeholder = "placeholder\x00full"
	n.lexical.Placeholder = appshotlex.Text{Value: n.row.Placeholder, Present: true}
	n.lexical.RoleDescription = appshotlex.Text{Value: "", Present: true}
	n.lexical.Rows = appshotlex.Range{Lower: -2, Upper: -2, Present: true}
	n.lexical.Columns = appshotlex.Range{Lower: 7, Upper: 7, Present: true}
	n.lexical.URLDetail = appshotlex.Text{Value: "example.com/path", Present: true}
	n.lexical.SecondaryActions = []string{"", "duplicate", "duplicate"}
	b := stage0Budget()
	if err := nativeInspectItem(t.Context(), n, 0, b); err != nil || b.temporaryNodes != 0 {
		t.Fatalf("inspection allocated or rejected: temporary=%d err=%v", b.temporaryNodes, err)
	}
	out, err := nativeCloneItem(t.Context(), n, 0, stage0Budget())
	if err != nil || !reflect.DeepEqual(out, n) || out.lexical == n.lexical {
		t.Fatalf("copy = %+v err=%v", out.lexical, err)
	}
	out.lexical.Title.Value = "changed"
	out.lexical.SecondaryActions[0] = "changed"
	if n.lexical.Title.Value != "full\x00title" || n.lexical.SecondaryActions[0] != "" || n.row.titleObservation.text != "original\x00title" {
		t.Fatal("copy aliases original state, actions, or observations")
	}
	for _, actions := range [][]string{nil, {}} {
		n.lexical.SecondaryActions = actions
		out, err = nativeCloneItem(t.Context(), n, 0, stage0Budget())
		if err != nil || (out.lexical.SecondaryActions == nil) != (actions == nil) {
			t.Fatal("action slice presence changed")
		}
	}
	generic := stage0Parent()
	b = stage0Budget()
	if out, err := nativeCloneItem(t.Context(), generic, 0, b); err != nil || out.lexical != nil {
		t.Fatal("generic fixture gained lexical qualification")
	}
}

func TestNativeLexicalStateAdmission(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(*nativeItem)
	}{
		{"context", func(n *nativeItem) { n.lexical.Context = 3 }},
		{"kind", func(n *nativeItem) { n.lexical.Kind = 11 }},
		{"group and static", func(n *nativeItem) { n.lexical.StaticText = true }},
		{"absent text", func(n *nativeItem) { n.lexical.Help.Value = "hidden" }},
		{"absent range", func(n *nativeItem) { n.lexical.Rows.Lower = 1 }},
		{"title presence", func(n *nativeItem) { n.lexical.Title.Present = false; n.lexical.Title.Value = "" }},
		{"description presence", func(n *nativeItem) { n.lexical.Description.Present = true }},
		{"value presence", func(n *nativeItem) { n.lexical.Value.Present = true }},
		{"title text", func(n *nativeItem) { n.lexical.Title.Value = "different" }},
		{"description text", func(n *nativeItem) {
			n.lexical.Description = appshotlex.Text{Value: "different", Present: true}
			n.description.present = true
		}},
		{"value text", func(n *nativeItem) {
			n.lexical.Value = appshotlex.Text{Value: "different", Present: true}
			n.value.present = true
		}},
		{"placeholder", func(n *nativeItem) { n.lexical.Placeholder = appshotlex.Text{Value: "different", Present: true} }},
		{"selected", func(n *nativeItem) { n.lexical.Selected = true }},
		{"selectable", func(n *nativeItem) { n.lexical.Selectable = true }},
		{"disclosing", func(n *nativeItem) { n.lexical.Disclosing = true }},
		{"settable", func(n *nativeItem) { n.lexical.ValueSettable = true }},
		{"role kind", func(n *nativeItem) { n.lexical.Kind = 9; n.lexical.Group = false }},
		{"group", func(n *nativeItem) { n.lexical.Group = false }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := lexicalFixture(stage0Node(1, stage0Text("same"), nativeOptionalString{}, nativeOptionalString{}))
			tt.change(&n)
			b := stage0Budget()
			out, err := nativeCloneItem(t.Context(), n, 0, b)
			if !errors.Is(err, ErrContextTreeUnavailable) || !reflect.DeepEqual(out, nativeItem{}) || b.temporaryNodes != 0 {
				t.Fatalf("malformed sidecar copied: temporary=%d err=%v", b.temporaryNodes, err)
			}
		})
	}
}

func TestNativeLexicalRoleKinds(t *testing.T) {
	roles := []string{"AXButton", "AXCheckBox", "AXMenu", "AXMenuBar", "AXMenuBarItem", "AXMenuButton", "AXMenuItem", "AXRadioGroup", "AXRow", "AXGenericElement", "AXUnknown", "AXGroup", "AXStaticText", ""}
	for i, role := range roles {
		n := stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})
		n.row.Role = role
		n = lexicalFixture(n)
		if i < 10 {
			n.lexical.Kind = uint8(i)
		}
		if _, err := nativeCloneItem(t.Context(), n, 0, stage0Budget()); err != nil {
			t.Fatalf("role %q rejected: %v", role, err)
		}
	}
}

func TestNativeLexicalComparisonWork(t *testing.T) {
	a := strings.Repeat("x", 4096)
	for _, other := range []string{a, a[:len(a)-1] + "y", a[:len(a)-1]} {
		for _, short := range []bool{false, true} {
			b := stage0Budget()
			b.limits.maxWork = len(a) + len(other)
			if short {
				b.limits.maxWork--
			}
			equal, err := nativeLexicalTextEqual(t.Context(), a, other, b)
			if short {
				if !errors.Is(err, ErrCaptureResourceLimit) || equal || b.work != len(a) || b.temporaryNodes != 0 {
					t.Fatalf("comparison bypassed both-operand predebit: work=%d err=%v", b.work, err)
				}
			} else if err != nil || equal != (a == other) || b.work != len(a)+len(other) {
				t.Fatalf("comparison work=%d equal=%v err=%v", b.work, equal, err)
			}
		}
	}
	b := stage0Budget()
	b.limits.maxTextBytes = len(a) - 1
	if _, err := nativeLexicalTextEqual(t.Context(), "small", a, b); !errors.Is(err, ErrCaptureResourceLimit) || b.work != 0 {
		t.Fatal("scanned before both length admissions")
	}
}

func TestNativeLexicalCopyComparisonBoundary(t *testing.T) {
	text := strings.Repeat("x", 4096)
	for _, other := range []string{text, text[:len(text)-1] + "y"} {
		n := stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})
		n.row.Role, n.row.Help = "AXButton", text
		n = lexicalFixture(n)
		n.lexical.Kind = 0
		n.lexical.Help = appshotlex.Text{Value: other, Present: true}
		b := stage0Budget()
		// Flags cost1; funded Button/group/staticText classification costs51.
		b.limits.maxWork = 52 + 2*len(text) - 1
		out, err := nativeCopyLexicalState(t.Context(), n, b, &nativeTreeSize{}, true)
		if !errors.Is(err, ErrCaptureResourceLimit) || out != nil || b.temporaryNodes != 0 || b.work != 52+len(text) {
			t.Fatalf("long corresponding comparison copied before full debit: work=%d temporary=%d err=%v", b.work, b.temporaryNodes, err)
		}
	}
}

func TestNativeLexicalCompletePreinspection(t *testing.T) {
	bad := lexicalFixture(stage0Parent(lexicalFixture(stage0Node(1, stage0Text("child"), nativeOptionalString{}, nativeOptionalString{}))))
	bad.children[0].lexical.Kind = 11
	for _, forest := range []bool{false, true} {
		b := stage0Budget()
		var err error
		if forest {
			_, err = nativeCloneForest(t.Context(), []nativeItem{lexicalFixture(stage0Parent()), bad}, 0, b)
		} else {
			_, err = nativeCloneItem(t.Context(), bad, 0, b)
		}
		if !errors.Is(err, ErrContextTreeUnavailable) || b.temporaryNodes != 0 {
			t.Fatalf("incomplete preinspection forest=%v temporary=%d err=%v", forest, b.temporaryNodes, err)
		}
	}
}

func TestNativeLexicalStateResources(t *testing.T) {
	n := lexicalFixture(stage0Node(1, stage0Text("same"), nativeOptionalString{}, nativeOptionalString{}))
	n.lexical.URLDetail = appshotlex.Text{Value: strings.Repeat("u", 40), Present: true}
	other := lexicalFixture(stage0Node(2, stage0Text("same"), nativeOptionalString{}, nativeOptionalString{}))
	other.lexical.URLDetail = n.lexical.URLDetail
	// Each row retains AXGroup(7)+same(4)+raw(3), and its distinct detail(40).
	for _, limit := range []int{108, 107} {
		b := stage0Budget()
		b.limits.maxTextBytes = limit
		out, err := nativeCloneForest(t.Context(), []nativeItem{n, other}, 0, b)
		if limit == 108 {
			if err != nil || len(out) != 2 {
				t.Fatalf("matching scalar counted twice: %v", err)
			}
		} else if !errors.Is(err, ErrCaptureResourceLimit) || out != nil || b.temporaryNodes != 0 {
			t.Fatalf("complete forest byte cap renewed/allocated early: temporary=%d err=%v", b.temporaryNodes, err)
		}
	}
	n.lexical.SecondaryActions = []string{"", "repeat", "repeat"}
	full := stage0Budget()
	if _, err := nativeCloneItem(t.Context(), n, 0, full); err != nil {
		t.Fatal(err)
	}
	if full.temporaryNodes != 5 {
		t.Fatalf("copy did not fund node, sidecar, and three action entries: %d", full.temporaryNodes)
	}
	for _, kind := range []string{"work", "temporary", "actions"} {
		b := stage0Budget()
		switch kind {
		case "work":
			b.limits.maxWork = full.work - 1
		case "temporary":
			b.limits.maxTemporaryNodes = full.temporaryNodes - 1
		case "actions":
			b.limits.maxNodes = 2
		}
		out, err := nativeCloneItem(t.Context(), n, 0, b)
		if !errors.Is(err, ErrCaptureResourceLimit) || !reflect.DeepEqual(out, nativeItem{}) {
			t.Fatalf("%s limit: %v", kind, err)
		}
	}
	// A second clone consumes the same ledger, not a renewed allowance.
	b := stage0Budget()
	b.limits.maxTemporaryNodes = full.temporaryNodes
	if _, err := nativeCloneItem(t.Context(), n, 0, b); err != nil {
		t.Fatal(err)
	}
	if _, err := nativeCloneItem(t.Context(), n, 0, b); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatal("copy budget renewed")
	}
}

func TestNativeLexicalStateStage0(t *testing.T) {
	for _, text := range []string{"", "full\x00label"} {
		label := stage0Node(1, stage0Text(text), nativeOptionalString{}, nativeOptionalString{})
		target := stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})
		target.row.titleObservation = contextOptionalPayload{status: scalarObserved}
		input := lexicalFixture(stage0Parent(label, target))
		f := stage0Functions(map[uintptr][]uintptr{1: {2}})
		f.providerTitle = func(context.Context, uintptr) (nativeOptionalString, error) { return nativeOptionalString{}, nil }
		working, raw, err := nativeInitialMetadata(t.Context(), []nativeItem{input}, []nativeInitialRow{{occurrence: 2, row: target.row}}, stage0Budget())
		if err != nil {
			t.Fatal(err)
		}
		out, changed, err := nativeStage0(t.Context(), working[0], 2, f, stage0Budget())
		if err != nil || !changed || len(out.children) != 1 {
			t.Fatalf("transfer changed=%v err=%v", changed, err)
		}
		got := out.children[0]
		if got.lexical.Title != (appshotlex.Text{Value: text, Present: true}) || got.title != stage0Text(text) || got.row.Title != text || got.row.titleObservation != target.row.titleObservation || raw[0].Title != "" || input.children[1].lexical.Title.Present {
			t.Fatal("transfer sidecar/mirrors/original metadata diverged")
		}
	}
}

func TestNativeLexicalStateStage1(t *testing.T) {
	child := stage1Node(1, "child")
	child.description, child.row.Description = stage0Text("description"), "description"
	child.value, child.row.Value = stage0Text("value\x00full"), "value\x00full"
	child.row.scalarObservation.boolean.present = true
	parent := stage1Parent(child)
	parent.row.titleObservation = contextOptionalPayload{status: scalarObserved, present: true, text: "original"}
	input := lexicalFixture(parent)
	calls := 0
	f := nativeStage1Functions{rebuild: func(_ context.Context, destination []nativeItem, old nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
		calls++
		fresh := stage1Node(1000, "fresh") // Controlled constructor, not actual acquisition.
		fresh.origin = old.origin
		fresh.hasRawPosition = false
		fresh.rawPosition = 0
		return append(destination, lexicalFixture(fresh)), nil
	}}
	out, changed, err := nativeStage1(t.Context(), input, 2, f, stage0Budget())
	if err != nil || !changed || calls != 1 {
		t.Fatalf("aggregation changed=%v calls=%d err=%v", changed, calls, err)
	}
	if out.lexical.Title != (appshotlex.Text{Value: "parent\nchild", Present: true}) || out.lexical.Description != (appshotlex.Text{Value: "description", Present: true}) || out.lexical.Value != (appshotlex.Text{Value: "value\x00full", Present: true}) || out.row.titleObservation != input.row.titleObservation || input.lexical.Title.Value != "parent" || out.children[0].hasRawPosition || out.children[0].lexical.Title.Value != "fresh" {
		t.Fatal("aggregation sidecar/mirrors/observations/reconstruction diverged")
	}
}

func TestNativeLexicalStateCancellation(t *testing.T) {
	n := lexicalFixture(stage0Parent())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, err := nativeCloneItem(ctx, n, 0, stage0Budget()); !errors.Is(err, context.Canceled) || !reflect.DeepEqual(out, nativeItem{}) {
		t.Fatal("canceled clone published")
	}
	if out, err := nativeCopyLexicalState(nil, n, stage0Budget(), &nativeTreeSize{}, true); !errors.Is(err, ErrContextTreeUnavailable) || out != nil {
		t.Fatal("nil context accepted")
	}
	full := stage0Budget()
	if _, err := nativeCloneItem(t.Context(), n, 0, full); err != nil {
		t.Fatal(err)
	}
	b := stage0Budget()
	ctx = initialCancelContext{Context: t.Context(), budget: b, at: full.work}
	if out, err := nativeCloneItem(ctx, n, 0, b); !errors.Is(err, context.Canceled) || !reflect.DeepEqual(out, nativeItem{}) {
		t.Fatal("late cancellation published")
	}
}

// Generic callback snapshots also fund mirrors before row byte admission.
func TestNativeLexicalMirrorBoundary(t *testing.T) {
	for _, field := range []string{"title", "description", "value"} {
		n := stage0Node(1, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{})
		left, right := strings.Repeat("x", 4096), strings.Repeat("x", 4096)
		switch field {
		case "title":
			n.row.Title, n.title = left, stage0Text(right)
		case "description":
			n.row.Description, n.description = left, stage0Text(right)
		case "value":
			n.row.Value, n.value = left, stage0Text(right)
		}
		for _, bound := range []string{"length", "work"} {
			b := stage0Budget()
			if bound == "length" {
				b.limits.maxTextBytes = 4095
			} else {
				b.limits.maxWork = 8192
			}
			out, err := nativeCloneItem(t.Context(), n, 0, b)
			wantWork := 1
			if bound == "work" {
				wantWork += 4096
			}
			if !errors.Is(err, ErrCaptureResourceLimit) || !reflect.DeepEqual(out, nativeItem{}) || b.temporaryNodes != 0 || b.work != wantWork {
				t.Fatalf("%s %s mirror scanned/copied before admission: work=%d temporary=%d err=%v", field, bound, b.work, b.temporaryNodes, err)
			}
		}
	}
}
