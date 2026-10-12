package appstate

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/tmc/axmcp/internal/appshotlex"
)

func TestNativeTextPrepareSourceOrder(t *testing.T) {
	text := func(s string) appshotlex.Text { return appshotlex.Text{Value: s, Present: true} }
	s := appshotlex.NativeState{Context: 2, Kind: 4, Title: text("é"), Description: text("e\u0301"), Rows: appshotlex.Range{Lower: 1, Upper: 3, Present: true}, Columns: appshotlex.Range{Lower: 0, Upper: 2, Present: true}, URLDetail: text("url"), Help: text("help"), Value: text("value"), ValueDescription: text("details"), Placeholder: text("hint"), Identifier: text("id"), SecondaryActions: []string{"", "go", "go"}}
	n, err := nativeTextLease(t).prepareLexicalText(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"é", "e\u0301", "1-3", "0-2", "url", "help", "value", "details", "hint", "id", ", go, go"}
	if len(n.Payload) != len(want) {
		t.Fatalf("payload = %+v", n.Payload)
	}
	for i, p := range n.Payload {
		first := i
		if i == 1 {
			first = 0
		}
		if p.Kind != appshotlex.PayloadKind(i) || p.Text != want[i] || p.FirstEqual != first || !p.SortClass {
			t.Fatalf("payload[%d] = %+v", i, p)
		}
	}
	row, err := appshotlex.Row(n)
	if err != nil || strings.Contains(row, "e\u0301") || !strings.Contains(row, "é") {
		t.Fatalf("row = %q, %v", row, err)
	}
}

func TestNativeTextPrepareThreshold(t *testing.T) {
	for _, count := range []int{64, 65, 100, 101, 102} {
		for _, suffix := range []string{"", "\n", "\r\n"} {
			s := appshotlex.NativeState{Context: 2, Kind: 4, Title: appshotlex.Text{Value: strings.Repeat("e\u0301", count) + suffix, Present: true}}
			n, err := nativeTextLease(t).prepareLexicalText(context.Background(), s)
			if err != nil {
				t.Fatal(err)
			}
			characters := count
			if suffix != "" {
				characters++
			}
			want := characters < 101 || suffix == "\n"
			if len(n.Payload) != 1 || n.Payload[0].SortClass != want {
				t.Fatalf("count %d suffix %q: %+v", count, suffix, n.Payload)
			}
		}
	}
}

func TestNativeTextPreparePrefixesAndType(t *testing.T) {
	for _, tt := range []struct {
		identifier string
		excluded   bool
	}{{"_x", true}, {"NSx", true}, {"_\u0301x", false}, {"NS\u0301x", false}, {"nsx", false}} {
		for _, typ := range []string{"string", "String", "", "strin\u0301g"} {
			s := appshotlex.NativeState{Context: 2, Kind: 4, Identifier: appshotlex.Text{Value: tt.identifier, Present: true}, ValueType: appshotlex.Text{Value: typ, Present: true}}
			n, err := nativeTextLease(t).prepareLexicalText(context.Background(), s)
			if err != nil {
				t.Fatal(err)
			}
			if n.IdentifierExcluded != tt.excluded || n.ValueTypeIsString != (typ == "string") {
				t.Fatalf("%q/%q: %+v", tt.identifier, typ, n)
			}
		}
	}
}

func TestNativeTextPrepareActionsClone(t *testing.T) {
	for _, actions := range [][]string{nil, {}, {""}, {"", "go", "go"}} {
		s := appshotlex.NativeState{Context: 2, Kind: 4, SecondaryActions: actions}
		n, err := nativeTextLease(t).prepareLexicalText(context.Background(), s)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(n.State.SecondaryActions, actions) {
			t.Fatalf("actions = %#v; want %#v", n.State.SecondaryActions, actions)
		}
		if len(actions) > 0 {
			actions[0] = "changed"
			if n.State.SecondaryActions[0] == "changed" {
				t.Fatal("prepared actions alias caller state")
			}
		}
	}
	n, err := nativeTextLease(t).prepareLexicalText(context.Background(), appshotlex.NativeState{Context: 2, Kind: 4, SecondaryActions: []string{""}})
	if err != nil {
		t.Fatal(err)
	}
	row, err := appshotlex.Row(n)
	if err != nil || row != "Secondary Actions: " {
		t.Fatalf("empty aggregate row = %q, %v", row, err)
	}
}

func TestNativeTextPrepareFirstSpellingSort(t *testing.T) {
	s := appshotlex.NativeState{Context: 2, Kind: 4, Title: appshotlex.Text{Value: "é", Present: true}, Description: appshotlex.Text{Value: "e\u0301", Present: true}, Help: appshotlex.Text{Value: strings.Repeat("x", 101), Present: true}, Value: appshotlex.Text{Value: strings.Repeat("y", 101), Present: true}}
	n, err := nativeTextLease(t).prepareLexicalText(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	row, err := appshotlex.Row(n)
	want := "Help: " + strings.Repeat("x", 101) + ", Value: " + strings.Repeat("y", 101) + ", é"
	if err != nil || row != want {
		t.Fatalf("row = %q, %v; want %q", row, err, want)
	}
}

func TestNativeTextPrepareAllOrNothing(t *testing.T) {
	for _, tt := range []struct {
		name  string
		state appshotlex.NativeState
		setup func(*nativeLease)
		want  error
	}{
		{"bad context", appshotlex.NativeState{Context: 3}, nil, appshotlex.ErrInvalid},
		{"invalid utf8", appshotlex.NativeState{Title: appshotlex.Text{Value: "\xff", Present: true}}, nil, nil},
		{"text exhausted", appshotlex.NativeState{Title: appshotlex.Text{Value: "a", Present: true}}, func(l *nativeLease) { l.text = l.limits.maxTextBytes }, ErrCaptureResourceLimit},
		{"work exhausted", appshotlex.NativeState{Title: appshotlex.Text{Value: "a", Present: true}}, func(l *nativeLease) { l.budget.work = l.budget.limits.maxWork }, ErrCaptureResourceLimit},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := nativeTextLease(t)
			if tt.setup != nil {
				tt.setup(l)
			}
			n, err := l.prepareLexicalText(context.Background(), tt.state)
			if err == nil || tt.want != nil && !errors.Is(err, tt.want) || !reflect.DeepEqual(n, appshotlex.NativeNode{}) {
				t.Fatalf("node = %+v, %v", n, err)
			}
		})
	}
	l := nativeTextLease(t)
	s := appshotlex.NativeState{Title: appshotlex.Text{Value: "a", Present: true}}
	if _, err := l.prepareLexicalText(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	used := l.text
	l.limits.maxTextBytes = used
	n, err := l.prepareLexicalText(context.Background(), s)
	if !errors.Is(err, ErrCaptureResourceLimit) || !reflect.DeepEqual(n, appshotlex.NativeNode{}) || l.text < used {
		t.Fatalf("cumulative prepare = %+v, %v", n, err)
	}
}

func TestNativeTextPrepareCancellation(t *testing.T) {
	s := appshotlex.NativeState{Context: 2, Title: appshotlex.Text{Value: strings.Repeat("a\u0315\u0300", 1000), Present: true}, SecondaryActions: []string{"go", "go"}}
	for _, after := range []int{5, 100, 1000} {
		ctx, cancel := context.WithCancel(context.Background())
		c := &nativeTextCancelContext{Context: ctx, cancel: cancel, after: after}
		n, err := nativeTextLease(t).prepareLexicalText(c, s)
		cancel()
		if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(n, appshotlex.NativeNode{}) {
			t.Fatalf("cancel at %d: %+v, %v", after, n, err)
		}
	}
}

func TestNativeTextPrepareTemporaryEntries(t *testing.T) {
	for _, tt := range []struct {
		name    string
		limit   int
		actions []string
	}{
		{"action headers", 1, []string{"", ""}},
		{"candidates", 10, nil},
		{"validation", 21, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := nativeTextLease(t)
			l.budget.limits.maxTemporaryNodes = tt.limit
			n, err := l.prepareLexicalText(context.Background(), appshotlex.NativeState{Context: 2, SecondaryActions: tt.actions})
			if !errors.Is(err, ErrCaptureResourceLimit) || !reflect.DeepEqual(n, appshotlex.NativeNode{}) {
				t.Fatalf("temporary limit: %+v, %v", n, err)
			}
			if tt.name == "action headers" && l.text != 0 {
				t.Fatalf("action entry rejection charged text storage: %d", l.text)
			}
		})
	}
	l := nativeTextLease(t)
	l.budget.limits.maxTemporaryNodes = 22
	s := appshotlex.NativeState{Context: 2}
	if _, err := l.prepareLexicalText(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if l.budget.temporaryNodes != 22 {
		t.Fatalf("temporary entries = %d; want 22", l.budget.temporaryNodes)
	}
	n, err := l.prepareLexicalText(context.Background(), s)
	if !errors.Is(err, ErrCaptureResourceLimit) || !reflect.DeepEqual(n, appshotlex.NativeNode{}) || l.budget.temporaryNodes != 22 {
		t.Fatalf("repeated preparation: %+v, %v, entries=%d", n, err, l.budget.temporaryNodes)
	}
}
