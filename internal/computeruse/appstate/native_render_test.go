package appstate

import (
	"context"
	"errors"
	"testing"

	"github.com/tmc/axmcp/internal/appshotlex"
)

func renderTestLease(t *testing.T) *nativeLease {
	t.Helper()
	b := &nativeStage0Budget{limits: nativeStage0Limits{maxNodes: 100, maxDepth: 128, maxTextBytes: 1 << 20, maxWork: 1 << 24, maxTargetEntries: 100, maxTemporaryNodes: 10000, maxConstructionAttempts: 1000}}
	l, err := newNativeLease(context.Background(), b, nativeLeaseLimits{maxOrigins: 100, maxOwnedRefs: 100, maxTransactions: 100, maxProducerEntries: 100, maxKeyEntries: 100, maxTextBytes: 1 << 20, maxAXCalls: 100, maxOccurrences: 100}, nativeLeaseFunctions{hash: func(v uintptr) uintptr { return v }, equal: func(a, b uintptr) bool { return a == b }, retain: func(uintptr) {}, release: func(uintptr) {}})
	if err != nil {
		t.Fatal(err)
	}
	return l
}
func renderTestItem(v string) nativeRenderItem {
	n := &appshotlex.NativeNode{State: appshotlex.NativeState{Context: 2, Kind: 4}}
	if v != "" {
		n.State.Title = appshotlex.Text{Value: v, Present: true}
		n.Payload = []appshotlex.PayloadFact{{Kind: appshotlex.Title, Text: v, FirstEqual: 0, SortClass: true}}
	}
	return nativeRenderItem{node: n}
}
func TestNativeRenderPromotion(t *testing.T) {
	a, b, c, d := renderTestItem("A"), renderTestItem(""), renderTestItem("C"), renderTestItem("D")
	c.rawPosition = ContextPresentationIndex{Value: 7, Present: true}
	b.children = []nativeRenderItem{c}
	a.children = []nativeRenderItem{b, d}
	l := renderTestLease(t)
	rows, err := nativeRenderForest(context.Background(), []nativeRenderItem{a}, l)
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	for i, want := range []string{"A", "D", "C"} {
		got, _ := appshotlex.Row(*rows[i].Node)
		depth := 0
		if i == 1 {
			depth = 1
		}
		if got != want || rows[i].Depth != depth {
			t.Fatal(i, got, rows[i].Depth)
		}
	}
	if rows[2].RawPosition.Value != 7 || !rows[2].RawPosition.Present {
		t.Fatal(rows[2])
	}
	p, err := nativeCopyPresentation(context.Background(), l, ContextPresentation{RawNodeCount: 8, Body: rows}, 100, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	before := p.Body[0].Node.Payload[0].Text
	a.node.Payload[0].Text = "changed"
	if p.Body[0].Node.Payload[0].Text != before {
		t.Fatal("payload aliases")
	}
	l.close()
	if _, err := appshotlex.Row(*p.Body[0].Node); err != nil {
		t.Fatal(err)
	}
}
func TestNativeRenderDetail(t *testing.T) {
	n := renderTestItem("x")
	n.subset = nativeRenderSubset{present: true, rangesPresent: true, count: 10}
	rows, err := nativeRenderForest(context.Background(), []nativeRenderItem{n}, renderTestLease(t))
	if err != nil || rows[0].DetailText.Text != "(showing  of 10 items)" {
		t.Fatal(rows, err)
	}
	n.subset.ranges = []nativeRenderRange{{-1, -1}, {2, 2}}
	rows, err = nativeRenderForest(context.Background(), []nativeRenderItem{n}, renderTestLease(t))
	if err != nil || rows[0].DetailText.Text != "(showing -1--1, 2-2 of 10 items)" {
		t.Fatal(rows, err)
	}
	n.node = renderTestItem("").node
	rows, err = nativeRenderForest(context.Background(), []nativeRenderItem{n}, renderTestLease(t))
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}
func TestNativeRenderLimits(t *testing.T) {
	l := renderTestLease(t)
	n := renderTestItem("x")
	_, cost, err := presentationNodeBounds(n.node, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	cost = cost*2 + 128
	l.limits.maxTextBytes = cost
	if _, err = nativeRenderForest(context.Background(), []nativeRenderItem{n}, l); err != nil {
		t.Fatal(err)
	}
	if rows, err := nativeRenderForest(context.Background(), []nativeRenderItem{n}, l); !errors.Is(err, ErrCaptureResourceLimit) || rows != nil {
		t.Fatal(rows, err)
	}
	l = renderTestLease(t)
	l.budget.limits.maxTemporaryNodes = 2
	if rows, err := nativeRenderForest(context.Background(), []nativeRenderItem{n}, l); !errors.Is(err, ErrCaptureResourceLimit) || rows != nil {
		t.Fatal(rows, err)
	}
	if rows, err := nativeRenderForest(context.Background(), []nativeRenderItem{{}}, renderTestLease(t)); !errors.Is(err, ErrContextTreeUnavailable) || rows != nil {
		t.Fatal(rows, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := nativeRenderForest(ctx, nil, renderTestLease(t)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestNativeCopyPresentationFunding(t *testing.T) {
	n := renderTestItem("x")
	p := ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{Node: n.node}}}
	l := renderTestLease(t)
	l.budget.limits.maxTemporaryNodes = 1
	if got, err := nativeCopyPresentation(context.Background(), l, p, 100, 1<<20); !errors.Is(err, ErrCaptureResourceLimit) || len(got.Body) != 0 {
		t.Fatal(got, err)
	}
	l = renderTestLease(t)
	_, temp, err := presentationNodeBounds(n.node, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	l.limits.maxTextBytes = temp
	if got, err := nativeCopyPresentation(context.Background(), l, p, 100, 1<<20); !errors.Is(err, ErrCaptureResourceLimit) || len(got.Body) != 0 {
		t.Fatal(got, err)
	}
}

func TestNativeRenderEntryPreflight(t *testing.T) {
	n := renderTestItem("x")
	n.node.State.SecondaryActions = make([]string, 1000)
	l := renderTestLease(t)
	l.budget.limits.maxTemporaryNodes = 10
	if got, err := nativeRenderForest(context.Background(), []nativeRenderItem{n}, l); !errors.Is(err, ErrCaptureResourceLimit) || got != nil {
		t.Fatal(got, err)
	}
	if l.text != 0 {
		t.Fatal("text charged before entry admission")
	}
	l = renderTestLease(t)
	l.budget.limits.maxWork = 5
	if _, err := nativeCopyPresentation(context.Background(), l, ContextPresentation{RawNodeCount: 1, Body: []ContextPresentationRow{{Node: n.node}}}, 100, 1<<20); !errors.Is(err, ErrCaptureResourceLimit) {
		t.Fatal(err)
	}
	if l.text != 0 {
		t.Fatal("inspection ran before work admission")
	}
}

func TestNativeRenderSignedRangeFunding(t *testing.T) {
	n := renderTestItem("x")
	n.subset = nativeRenderSubset{present: true, rangesPresent: true, count: -9223372036854775808, ranges: make([]nativeRenderRange, 100)}
	for i := range n.subset.ranges {
		n.subset.ranges[i] = nativeRenderRange{-9223372036854775808, 9223372036854775807}
	}
	_, base, err := presentationNodeBounds(n.node, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	cost := base*2 + 100*256 + 128
	l := renderTestLease(t)
	l.limits.maxTextBytes = cost
	rows, err := nativeRenderForest(context.Background(), []nativeRenderItem{n}, l)
	if err != nil || len(rows) != 1 || l.text != cost {
		t.Fatal(rows, err, l.text)
	}
	l = renderTestLease(t)
	l.limits.maxTextBytes = cost - 1
	if rows, err := nativeRenderForest(context.Background(), []nativeRenderItem{n}, l); !errors.Is(err, ErrCaptureResourceLimit) || rows != nil {
		t.Fatal(rows, err)
	}
}
