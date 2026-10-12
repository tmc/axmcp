package appstate

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func initialTestNode(id uint64, children ...nativeItem) nativeItem {
	n := stage0Node(1, stage0Text("working\x00full"), nativeOptionalString{}, nativeOptionalString{}, children...)
	n.occurrence = id
	n.row.SecondaryActions = []string{"metadata"}
	return n
}

func TestNativeInitialMetadataCopies(t *testing.T) {
	a, missing := initialTestNode(1), initialTestNode(2)
	// Both have the same receiver origin. Only the recorded occurrence maps.
	missing.rawPosition, missing.hasRawPosition = 999, true
	focus := stage0Parent().row
	focus.SecondaryActions = []string{"nested"}
	r := a.row
	r.Title = "raw"
	r.titleObservation = contextOptionalPayload{status: scalarObserved, present: true, text: "raw\x00retained"}
	r.Index, r.ParentIndex = 42, -1
	r.WebFocus = &focus
	records := []nativeInitialRow{{occurrence: 1, row: r}}
	working, raw, err := nativeInitialMetadata(t.Context(), []nativeItem{a, missing}, records, stage0Budget())
	if err != nil || len(working) != 2 || len(raw) != 1 || !working[0].hasRawPosition || working[0].rawPosition != 0 || working[1].hasRawPosition || working[1].rawPosition != 0 {
		t.Fatalf("working=%+v raw=%+v err=%v", working, raw, err)
	}
	if working[0].row.Title != "working\x00full" || !reflect.DeepEqual(raw[0], r) {
		t.Fatal("working and original metadata were conflated")
	}
	raw[0].WebFocus.SecondaryActions[0] = "changed output"
	raw[0].SecondaryActions[0] = "changed output"
	working[0].row.SecondaryActions[0] = "changed working"
	if focus.SecondaryActions[0] != "nested" || r.SecondaryActions[0] != "metadata" || a.row.SecondaryActions[0] != "metadata" || working[1].row.SecondaryActions[0] != "metadata" {
		t.Fatal("copy aliases raw, working, input, or sibling")
	}
	if !missing.hasRawPosition || missing.rawPosition != 999 {
		t.Fatal("input stamp changed")
	}
}

func TestNativeInitialMetadataAdmission(t *testing.T) {
	a, b := initialTestNode(1), initialTestNode(2)
	for _, tt := range []struct {
		name    string
		initial []nativeItem
		records []nativeInitialRow
	}{
		{"zero occurrence", []nativeItem{initialTestNode(0)}, nil},
		{"duplicate initial", []nativeItem{a, a}, nil},
		{"nested duplicate", []nativeItem{initialTestNode(1, a)}, nil},
		{"orphan", []nativeItem{a}, []nativeInitialRow{{occurrence: 2}}},
		{"zero record occurrence", []nativeItem{a}, []nativeInitialRow{{}}},
		{"negative", []nativeItem{a}, []nativeInitialRow{{occurrence: 1, position: -1}}},
		{"upper bound", []nativeItem{a}, []nativeInitialRow{{occurrence: 1, position: 1}}},
		{"duplicate record", []nativeItem{a, b}, []nativeInitialRow{{occurrence: 1}, {occurrence: 1, position: 1}}},
		{"duplicate position", []nativeItem{a, b}, []nativeInitialRow{{occurrence: 1}, {occurrence: 2}}},
		{"reversed", []nativeItem{a, b}, []nativeInitialRow{{occurrence: 1, position: 1}, {occurrence: 2, position: 0}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("malformed metadata caused panic: %v", p)
				}
			}()
			working, raw, err := nativeInitialMetadata(t.Context(), tt.initial, tt.records, stage0Budget())
			if !errors.Is(err, ErrContextTreeUnavailable) || working != nil || raw != nil {
				t.Fatalf("working=%+v raw=%+v err=%v", working, raw, err)
			}
		})
	}
	working, raw, err := nativeInitialMetadata(t.Context(), nil, nil, stage0Budget())
	if err != nil || working != nil || raw != nil {
		t.Fatalf("empty primitive = %+v %+v %v", working, raw, err)
	}
}

func TestNativeInitialMetadataResources(t *testing.T) {
	a := initialTestNode(1)
	oversized := a
	oversized.row.Help = strings.Repeat("x", 100)
	b := stage0Budget()
	b.limits.maxTextBytes = 50
	if w, r, err := nativeInitialMetadata(t.Context(), []nativeItem{oversized}, nil, b); !errors.Is(err, ErrCaptureResourceLimit) || w != nil || r != nil || b.temporaryNodes != 0 {
		t.Fatalf("allocated before input admission: temporary=%d err=%v", b.temporaryNodes, err)
	}
	for _, location := range []string{"working", "raw"} {
		focus := ContextNode{}
		focus.WebFocus = &focus
		n := a
		record := nativeInitialRow{occurrence: 1, row: a.row}
		if location == "working" {
			n.row.WebFocus = &focus
		} else {
			record.row.WebFocus = &focus
		}
		b := stage0Budget()
		w, r, err := nativeInitialMetadata(t.Context(), []nativeItem{n}, []nativeInitialRow{record}, b)
		if !errors.Is(err, ErrCaptureResourceLimit) || w != nil || r != nil || b.temporaryNodes != 0 {
			t.Fatalf("%s cycle allocated or escaped: temporary=%d err=%v", location, b.temporaryNodes, err)
		}
	}
	nodes := []nativeItem{a, initialTestNode(2)}
	records := []nativeInitialRow{{occurrence: 1, row: a.row}, {occurrence: 2, position: 1, row: a.row}}
	full := stage0Budget()
	if _, _, err := nativeInitialMetadata(t.Context(), nodes, records, full); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"work", "temporary"} {
		b := stage0Budget()
		if kind == "work" {
			b.limits.maxWork = full.work - 1
		} else {
			b.limits.maxTemporaryNodes = full.temporaryNodes - 1
		}
		if w, r, err := nativeInitialMetadata(t.Context(), nodes, records, b); !errors.Is(err, ErrCaptureResourceLimit) || w != nil || r != nil {
			t.Fatalf("%s limit: working=%+v raw=%+v err=%v", kind, w, r, err)
		}
	}
	// Separate raw rows share a complete raw-snapshot text bound.
	records[0].row.Help = strings.Repeat("x", 40)
	records[1].row.Help = strings.Repeat("x", 40)
	b = stage0Budget()
	b.limits.maxTextBytes = 75
	if w, r, err := nativeInitialMetadata(t.Context(), nodes, records, b); !errors.Is(err, ErrCaptureResourceLimit) || w != nil || r != nil || b.temporaryNodes != 0 {
		t.Fatalf("raw rows renewed admission or copied early: temporary=%d err=%v", b.temporaryNodes, err)
	}
}

type initialCancelContext struct {
	context.Context
	budget *nativeStage0Budget
	at     int
}

func (c initialCancelContext) Err() error {
	if c.budget.work >= c.at {
		return context.Canceled
	}
	return c.Context.Err()
}

func TestNativeInitialMetadataCancellation(t *testing.T) {
	n := []nativeItem{initialTestNode(1)}
	records := []nativeInitialRow{{occurrence: 1, row: n[0].row}}
	full := stage0Budget()
	if _, _, err := nativeInitialMetadata(t.Context(), n, records, full); err != nil {
		t.Fatal(err)
	}
	for _, at := range []int{0, full.work / 2, full.work} {
		b := stage0Budget()
		ctx := initialCancelContext{Context: t.Context(), budget: b, at: at}
		w, r, err := nativeInitialMetadata(ctx, n, records, b)
		if !errors.Is(err, context.Canceled) || w != nil || r != nil {
			t.Fatalf("cancel at %d: working=%+v raw=%+v err=%v", at, w, r, err)
		}
	}
	if w, r, err := nativeInitialMetadata(nil, n, records, full); !errors.Is(err, ErrContextTreeUnavailable) || w != nil || r != nil {
		t.Fatalf("nil context: %+v %+v %v", w, r, err)
	}
	if w, r, err := nativeInitialMetadata(t.Context(), n, records, nil); !errors.Is(err, ErrCaptureResourceLimit) || w != nil || r != nil {
		t.Fatalf("nil budget: %+v %+v %v", w, r, err)
	}
}

func TestNativeInitialMetadataTransforms(t *testing.T) {
	label := pipelineObserved(stage0Node(1, stage0Text("moved"), nativeOptionalString{}, nativeOptionalString{}), false)
	target := pipelineObserved(stage0Node(2, nativeOptionalString{}, nativeOptionalString{}, nativeOptionalString{}), true)
	n := stage0Parent(label, target)
	n.selectable = true
	records := []nativeInitialRow{{occurrence: n.occurrence, row: n.row}, {occurrence: label.occurrence, position: 1, row: label.row}, {occurrence: target.occurrence, position: 2, row: target.row}}
	b := stage0Budget()
	initial, raw, err := nativeInitialMetadata(t.Context(), []nativeItem{n}, records, b)
	if err != nil {
		t.Fatal(err)
	}
	f := pipelineFunctions()
	f.stage0.targets = func(_ context.Context, id uintptr) ([]uintptr, error) {
		if id == 1 {
			return []uintptr{2}, nil
		}
		return nil, nil
	}
	// Real construction assigns new occurrences. Simulate only that approved
	// callback boundary here, without claiming acquisition/provider execution.
	f.stage1.rebuild = func(_ context.Context, d []nativeItem, old nativeItem, _ byte, _ *nativeStage0Budget) ([]nativeItem, error) {
		fresh := old
		fresh.occurrence = 1000
		fresh.rawPosition, fresh.hasRawPosition = 0, false
		return append(d, fresh), nil
	}
	out, keep, err := nativeTransform(t.Context(), initial[0], 2, f, b)
	if err != nil || !keep || out.row.Title != "parent\nmoved" || len(out.children) != 1 || out.children[0].hasRawPosition || out.children[0].origin != target.origin || !out.hasRawPosition || out.rawPosition != 0 {
		t.Fatalf("out=%+v keep=%v err=%v", out, keep, err)
	}
	if len(raw) != 3 || raw[1].Title != "moved" || raw[2].Title != "" || raw[0].Title != "parent" {
		t.Fatalf("original metadata changed: %+v", raw)
	}
}

func TestNativeInitialMetadataDepth(t *testing.T) {
	leaf := initialTestNode(129)
	n := leaf
	for i := 128; i >= 1; i-- {
		n = initialTestNode(uint64(i), n)
	}
	record := nativeInitialRow{occurrence: leaf.occurrence, row: leaf.row}
	working, raw, err := nativeInitialMetadata(t.Context(), []nativeItem{n}, []nativeInitialRow{record}, stage0Budget())
	if err != nil || len(raw) != 1 {
		t.Fatalf("complete depth128: working=%+v raw=%+v err=%v", working, raw, err)
	}
	focus := ContextNode{}
	record.row.WebFocus = &focus
	b := stage0Budget()
	if w, r, err := nativeInitialMetadata(t.Context(), []nativeItem{n}, []nativeInitialRow{record}, b); !errors.Is(err, ErrCaptureResourceLimit) || w != nil || r != nil || b.temporaryNodes != 129 {
		t.Fatalf("raw WebFocus lost absolute depth: temporary=%d err=%v", b.temporaryNodes, err)
	}
	b = stage0Budget()
	b.depth = 1
	if w, r, err := nativeInitialMetadata(t.Context(), []nativeItem{n}, nil, b); !errors.Is(err, ErrCaptureResourceLimit) || w != nil || r != nil || b.temporaryNodes != 0 {
		t.Fatalf("initial depth renewed: temporary=%d err=%v", b.temporaryNodes, err)
	}
}
