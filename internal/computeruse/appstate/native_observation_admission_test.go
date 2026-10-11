package appstate

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestNativeObservationRepresentation(t *testing.T) {
	for _, slot := range []string{"title", "description", "value"} {
		for _, tt := range []struct {
			name  string
			p     contextOptionalPayload
			valid bool
		}{
			{"withheld", contextOptionalPayload{}, true},
			{"unavailable", contextOptionalPayload{status: scalarUnavailable}, true},
			{"invalid", contextOptionalPayload{status: scalarInvalid}, true},
			{"absent", contextOptionalPayload{status: scalarObserved}, true},
			{"empty", contextOptionalPayload{status: scalarObserved, present: true}, true},
			{"text", contextOptionalPayload{status: scalarObserved, present: true, text: "raw\x00suffix"}, true},
			{"unknown", contextOptionalPayload{status: scalarInvalid + 1}, false},
			{"withheld presence", contextOptionalPayload{present: true}, false},
			{"unavailable text", contextOptionalPayload{status: scalarUnavailable, text: "x"}, false},
			{"invalid presence", contextOptionalPayload{status: scalarInvalid, present: true}, false},
			{"absent text", contextOptionalPayload{status: scalarObserved, text: "x"}, false},
		} {
			t.Run(slot+"/"+tt.name, func(t *testing.T) {
				n := stage0Parent()
				switch slot {
				case "title":
					n.row.titleObservation = tt.p
				case "description":
					n.row.descriptionObservation = tt.p
				case "value":
					n.row.scalarObservation.payload = tt.p
				}
				before := n
				out, err := nativeCloneItem(t.Context(), n, 0, stage0Budget())
				inspected := nativeInspectItem(t.Context(), n, 0, stage0Budget())
				if tt.valid {
					if err != nil || inspected != nil || !reflect.DeepEqual(out, n) {
						t.Fatalf("clone=%+v err=%v inspect=%v", out, err, inspected)
					}
				} else if !errors.Is(err, ErrContextTreeUnavailable) || !errors.Is(inspected, ErrContextTreeUnavailable) || !reflect.DeepEqual(out, nativeItem{}) {
					t.Fatalf("err=%v inspect=%v out=%+v", err, inspected, out)
				}
				if !reflect.DeepEqual(n, before) {
					t.Fatal("input changed")
				}
			})
		}
	}
}

func TestNativeObservationBytes(t *testing.T) {
	for _, slot := range []string{"title", "description"} {
		for _, text := range []string{"", "parent", "a\x00尾", strings.Repeat("x", 1<<20)} {
			t.Run(slot+"/"+string(rune(len(text)+65)), func(t *testing.T) {
				n := stage0Parent()
				p := contextOptionalPayload{status: scalarObserved, present: true, text: text}
				working := n.row.Title
				if slot == "title" {
					n.row.titleObservation = p
				} else {
					n.row.descriptionObservation = p
					working = n.row.Description
				}
				size := new(nativeTreeSize)
				b := stage0Budget()
				if _, err := nativeCopyRow(t.Context(), stage0Parent().row, 0, b, size, false); err != nil {
					t.Fatal(err)
				}
				want := size.text
				if text != working {
					want += len(text)
				}
				for _, delta := range []int{0, -1} {
					b := stage0Budget()
					b.limits.maxTextBytes = want + delta
					if b.limits.maxTextBytes > 1<<20 {
						b.limits.maxTextBytes = 1 << 20
					}
					size := new(nativeTreeSize)
					_, err := nativeCopyRow(t.Context(), n.row, 0, b, size, true)
					success := want <= b.limits.maxTextBytes
					if success && (err != nil || size.text != want) || !success && !errors.Is(err, ErrCaptureResourceLimit) {
						t.Fatalf("wantbytes=%d limit=%d size=%d err=%v", want, b.limits.maxTextBytes, size.text, err)
					}
				}
			})
		}
	}
}

func TestNativeObservationWebFocusAndCombined(t *testing.T) {
	n := stage0Parent()
	p := contextOptionalPayload{status: scalarObserved, present: true, text: "尾\x00full"}
	n.row.titleObservation = p
	n.row.descriptionObservation = p
	n.row.scalarObservation.payload = p
	focus := stage0Parent().row
	focus.titleObservation = contextOptionalPayload{status: scalarObserved, text: "bad"}
	n.row.WebFocus = &focus
	out, err := nativeCloneItem(t.Context(), n, 0, stage0Budget())
	if !errors.Is(err, ErrContextTreeUnavailable) || !reflect.DeepEqual(out, nativeItem{}) {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	n.row.WebFocus = nil
	size := new(nativeTreeSize)
	if _, err := nativeCopyRow(t.Context(), n.row, 0, stage0Budget(), size, false); err != nil {
		t.Fatal(err)
	}
	base := new(nativeTreeSize)
	if _, err := nativeCopyRow(t.Context(), stage0Parent().row, 0, stage0Budget(), base, false); err != nil {
		t.Fatal(err)
	}
	if size.text != base.text+3*len(p.text) {
		t.Fatalf("bytes=%d base=%d", size.text, base.text)
	}
	b := stage0Budget()
	b.limits.maxTextBytes = size.text - 1
	if _, err := nativeCloneItem(t.Context(), n, 0, b); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatalf("err=%v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	out, err = nativeCloneItem(ctx, n, 0, stage0Budget())
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(out, nativeItem{}) {
		t.Fatalf("out=%+v err=%v", out, err)
	}
}

func TestNativeObservationWorkingMutation(t *testing.T) {
	c := pipelineObserved(stage0Node(1, stage0Text("moved"), nativeOptionalString{}, nativeOptionalString{}), false)
	target := pipelineObserved(stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}), true)
	target.row.titleObservation = contextOptionalPayload{status: scalarObserved, present: true, text: "original\x00title"}
	target.row.descriptionObservation = contextOptionalPayload{status: scalarObserved, present: true, text: "original description"}
	n := stage0Parent(c, target)
	n.selectable = true
	n.row.titleObservation = contextOptionalPayload{status: scalarObserved, present: true, text: "captured parent"}
	f := pipelineFunctions()
	f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
		if id == 1 {
			return []uintptr{2}, nil
		}
		return nil, nil
	}
	out, keep, err := nativeTransform(t.Context(), n, 2, f, stage0Budget())
	if err != nil || !keep || out.row.Title != "parent\nmoved" || len(out.children) != 1 || out.children[0].row.Title != "moved" {
		t.Fatalf("out=%+v keep=%v err=%v", out, keep, err)
	}
	if out.row.titleObservation != n.row.titleObservation || out.children[0].row.titleObservation != target.row.titleObservation || out.children[0].row.descriptionObservation != target.row.descriptionObservation || n.children[1].row.Title != "" {
		t.Fatal("observation/raw metadata changed")
	}
}

func TestNativeObservationWorkAndForest(t *testing.T) {
	n := stage0Parent()
	equal := n.row
	equal.titleObservation = contextOptionalPayload{status: scalarObserved, present: true, text: equal.Title}
	p := contextOptionalPayload{status: scalarObserved, present: true, text: "extra"}
	n.row.titleObservation = p
	base := stage0Budget()
	size := new(nativeTreeSize)
	if _, err := nativeCopyRow(t.Context(), equal, 0, base, size, false); err != nil {
		t.Fatal(err)
	}
	b := stage0Budget()
	b.limits.maxWork = base.work
	if _, err := nativeCopyRow(t.Context(), n.row, 0, b, new(nativeTreeSize), false); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatalf("distinct text escaped work charge: %v", err)
	}
	b = stage0Budget()
	b.limits.maxWork = base.work + 1
	if _, err := nativeCopyRow(t.Context(), n.row, 0, b, new(nativeTreeSize), false); err != nil {
		t.Fatal(err)
	}
	exact := new(nativeTreeSize)
	if _, err := nativeCopyRow(t.Context(), n.row, 0, stage0Budget(), exact, false); err != nil {
		t.Fatal(err)
	}
	b = stage0Budget()
	// Cached optional strings equal the row and count once. Both rows must
	// share the forest text limit, including their retained observations.
	b.limits.maxTextBytes = 2*exact.text - 1
	out, err := nativeCloneForest(t.Context(), []nativeItem{n, n}, 0, b)
	if !errors.Is(err, ErrCaptureResourceLimit) || out != nil {
		t.Fatalf("forest=%+v err=%v", out, err)
	}
}
