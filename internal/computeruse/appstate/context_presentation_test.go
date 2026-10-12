package appstate

import (
	"context"
	"errors"
	"fmt"
	"github.com/tmc/axmcp/internal/appshotlex"
	"testing"
)

func ExampleCopyContextPresentation() {
	p, err := CopyContextPresentation(context.Background(), ContextPresentation{RawNodeCount: 1}, 10, 1024)
	fmt.Println(p.RawNodeCount, len(p.Body), err)
	// Output: 1 0 <nil>
}

func TestCopyContextPresentation(t *testing.T) {
	p := ContextPresentation{RawNodeCount: 7, Body: []ContextPresentationRow{{Node: presentationFixture("button")}, {Node: presentationFixture("button")}}, Focus: []ContextPresentationRow{{Node: presentationFixture("field")}}}
	copy, err := CopyContextPresentation(context.Background(), p, 3, 100)
	if err != nil || copy.RawNodeCount != 7 || len(copy.Body) != 2 || len(copy.Focus) != 1 {
		t.Fatalf("copy = %+v, %v", copy, err)
	}
	p.Body[0].Node.State.RoleDescription.Value = "changed"
	p.Focus[0].Depth = 9
	if copy.Body[0].Node.State.RoleDescription.Value != "button" || copy.Focus[0].Depth != 0 {
		t.Fatal("copied presentation aliases input")
	}
}

func TestContextPresentationAdmission(t *testing.T) {
	for _, test := range []struct {
		name string
		p    ContextPresentation
		want error
	}{
		{"missing prepared state", ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{}}}, ErrContextTreeUnavailable},
		{"empty rendered body", ContextPresentation{RawNodeCount: 1}, nil},
		{"empty raw capture", ContextPresentation{}, ErrCaptureResourceLimit},
		{"absent selected payload", ContextPresentation{RawNodeCount: 1, SelectedText: ContextPresentationText{Text: "hidden"}}, ErrContextTreeUnavailable},
		{"root depth", ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{Depth: 1}}}, ErrContextTreeUnavailable},
		{"depth jump", ContextPresentation{RawNodeCount: 2, Body: []ContextPresentationRow{{}, {Depth: 2}}}, ErrContextTreeUnavailable},
		{"absent raw position", ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{RawPosition: ContextPresentationIndex{Value: 2}}}}, ErrContextTreeUnavailable},
		{"negative render id", ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{RenderElementID: ContextPresentationIndex{Present: true, Value: -1}}}}, ErrContextTreeUnavailable},
		{"shared text budget", ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{Node: presentationFixture("123")}}, Focus: []ContextPresentationRow{{Node: presentationFixture("456")}}}, ErrCaptureResourceLimit},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := CopyContextPresentation(context.Background(), test.p, 10, 5)
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if err != nil && (got.RawNodeCount != 0 || len(got.Body) != 0 || len(got.Focus) != 0) {
				t.Fatal("partial candidate escaped")
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CopyContextPresentation(ctx, ContextPresentation{RawNodeCount: 1}, 1, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error = %v", err)
	}
	if _, err := CopyContextPresentation(context.Background(), ContextPresentation{RawNodeCount: 1, Body: make([]ContextPresentationRow, 1), Focus: make([]ContextPresentationRow, 1)}, 1, 100); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatalf("shared node limit = %v", err)
	}
}

func presentationFixture(v string) *appshotlex.NativeNode {
	return &appshotlex.NativeNode{State: appshotlex.NativeState{Context: 2, Kind: 10, RoleDescription: appshotlex.Text{Value: v, Present: true}}}
}

func TestPresentationPreparedDeepCopy(t *testing.T) {
	n := presentationFixture("label")
	n.State.SecondaryActions = []string{"action"}
	n.Payload = []appshotlex.PayloadFact{{Kind: appshotlex.SecondaryActions, Text: "action", FirstEqual: 0, SortClass: true}}
	p := ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{Node: n}}}
	copied, err := CopyContextPresentation(context.Background(), p, 10, 1024)
	if err != nil {
		t.Fatal(err)
	}
	n.State.SecondaryActions[0] = "changed"
	n.Payload[0].Text = "changed"
	if copied.Body[0].Node.State.SecondaryActions[0] != "action" || copied.Body[0].Node.Payload[0].Text != "action" {
		t.Fatal("aliased state")
	}
}
func ExamplePresentationNodeTextBytes() {
	size, err := PresentationNodeTextBytes(presentationFixture("row"), 100)
	fmt.Println(size, err)
	// Output: 3 <nil>
}
func ExampleValidatePresentationNode() {
	fmt.Println(ValidatePresentationNode(presentationFixture("row"), 100))
	// Output: <nil>
}

func TestPresentationEmptySliceShape(t *testing.T) {
	n := presentationFixture("row")
	n.State.SecondaryActions = []string{}
	n.Payload = []appshotlex.PayloadFact{}
	p, err := CopyContextPresentation(context.Background(), ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{Node: n}}}, 10, 100)
	if err != nil {
		t.Fatal(err)
	}
	if p.Body[0].Node.State.SecondaryActions == nil || p.Body[0].Node.Payload == nil {
		t.Fatal("empty slices collapsed")
	}
}

func TestPresentationExactRetainedBudget(t *testing.T) {
	first := presentationFixture("x")
	second := &appshotlex.NativeNode{State: appshotlex.NativeState{Context: 2, Kind: 8, RoleDescription: appshotlex.Text{Present: true}}}
	third := &appshotlex.NativeNode{State: appshotlex.NativeState{Context: 2, Kind: 4, SecondaryActions: []string{""}}, Payload: []appshotlex.PayloadFact{{Kind: appshotlex.SecondaryActions, FirstEqual: 0, SortClass: true}}}
	p := ContextPresentation{RawNodeCount: 3, Body: []ContextPresentationRow{{Node: first}, {Node: second}, {Node: third}}}
	got, err := CopyContextPresentation(context.Background(), p, 10, 1)
	if err != nil || len(got.Body) != 3 {
		t.Fatal(got, err)
	}
	if text, err := appshotlex.Row(*got.Body[1].Node); err != nil || text != "row" {
		t.Fatal(text, err)
	}
	if _, _, err := presentationNodeBounds(second, -1); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatal(err)
	}
	if _, _, err := presentationNodeBounds(first, 0); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatal(err)
	}
}
