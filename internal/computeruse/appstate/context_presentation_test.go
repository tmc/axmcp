package appstate

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func ExampleCopyContextPresentation() {
	p, err := CopyContextPresentation(context.Background(), ContextPresentation{RawNodeCount: 1}, 10, 1024)
	fmt.Println(p.RawNodeCount, len(p.Body), err)
	// Output: 1 0 <nil>
}

func TestCopyContextPresentation(t *testing.T) {
	p := ContextPresentation{RawNodeCount: 7, Body: []ContextPresentationRow{{Node: ContextPresentationNode{Role: "AXButton"}}, {Node: ContextPresentationNode{Role: "AXButton"}}}, Focus: []ContextPresentationRow{{Node: ContextPresentationNode{Role: "AXTextField"}}}}
	copy, err := CopyContextPresentation(context.Background(), p, 3, 100)
	if err != nil || copy.RawNodeCount != 7 || len(copy.Body) != 2 || len(copy.Focus) != 1 {
		t.Fatalf("copy = %+v, %v", copy, err)
	}
	p.Body[0].Node.Role = "changed"
	p.Focus[0].Depth = 9
	if copy.Body[0].Node.Role != "AXButton" || copy.Focus[0].Depth != 0 {
		t.Fatal("copied presentation aliases input")
	}
}

func TestContextPresentationAdmission(t *testing.T) {
	for _, test := range []struct {
		name string
		p    ContextPresentation
		want error
	}{
		{"empty rendered body", ContextPresentation{RawNodeCount: 1}, nil},
		{"empty raw capture", ContextPresentation{}, ErrCaptureResourceLimit},
		{"absent selected payload", ContextPresentation{RawNodeCount: 1, SelectedText: ContextPresentationText{Text: "hidden"}}, ErrContextTreeUnavailable},
		{"root depth", ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{Depth: 1}}}, ErrContextTreeUnavailable},
		{"depth jump", ContextPresentation{RawNodeCount: 2, Body: []ContextPresentationRow{{}, {Depth: 2}}}, ErrContextTreeUnavailable},
		{"absent raw position", ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{RawPosition: ContextPresentationIndex{Value: 2}}}}, ErrContextTreeUnavailable},
		{"negative render id", ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{RenderElementID: ContextPresentationIndex{Present: true, Value: -1}}}}, ErrContextTreeUnavailable},
		{"shared text budget", ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{Node: ContextPresentationNode{Title: "123"}}}, Focus: []ContextPresentationRow{{Node: ContextPresentationNode{Title: "456"}}}}, ErrCaptureResourceLimit},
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
