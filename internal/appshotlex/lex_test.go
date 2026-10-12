package appshotlex

import "testing"

func prepared(s NativeState) NativeNode {
	p, _ := Candidates(s, false)
	for i := range p {
		p[i].SortClass = true
	}
	return NativeNode{State: s, Payload: p}
}
func text(s string) Text { return Text{s, true} }
func TestHeader(t *testing.T) {
	present := []string{"label", "label", "label", "label", "", "label", "", "", "row", "label", "label"}
	absent := []string{"", "", "", "menu bar", "", "", "", "", "", "", ""}
	for k := uint8(0); k <= 10; k++ {
		for _, has := range []bool{false, true} {
			s := NativeState{Context: 2, Kind: k, Enabled: true}
			want := absent[k]
			if has {
				s.RoleDescription = text("label")
				want = present[k]
			}
			got, err := Row(prepared(s))
			if err != nil || got != want {
				t.Fatalf("kind %d present %v: %q %v want %q", k, has, got, err, want)
			}
		}
	}
	for _, tc := range []struct {
		s    NativeState
		want string
	}{{NativeState{Kind: 9, Context: 2, RoleDescription: text("")}, "element"}, {NativeState{Kind: 10, Context: 2, Group: true, RoleDescription: text("group")}, "container"}, {NativeState{Kind: 10, Context: 1, Enabled: true}, "unknown"}, {NativeState{Kind: 4, Context: 1, Enabled: true}, ""}} {
		got, err := Row(prepared(tc.s))
		if err != nil || got != tc.want {
			t.Fatalf("%+v => %q %v", tc.s, got, err)
		}
	}
}
func TestModifiers(t *testing.T) {
	s := NativeState{Context: 0, Kind: 4, Selectable: true, Disclosable: true, ValueSettable: true, ValueType: text("number"), SentByCurrentUser: true}
	got, err := Row(prepared(s))
	if err != nil || got != "(selectable, disabled, collapsed, settable, number, sent by me)" {
		t.Fatal(got, err)
	}
	s.Selected = true
	s.Disclosing = true
	s.Enabled = true
	n := prepared(s)
	n.ValueTypeIsString = true
	got, err = Row(n)
	if err != nil || got != "(selected, expanded, settable, sent by me)" {
		t.Fatal(got, err)
	}
	s.ValueType = text("")
	s.Context = 2
	n = prepared(s)
	got, err = Row(n)
	if err != nil || got != "(selected, expanded, settable, , sent by me)" {
		t.Fatal(got, err)
	}
	for _, flag := range []string{"group", "static", "context2"} {
		s := NativeState{Context: 1, Kind: 10}
		if flag == "group" {
			s.Group = true
		}
		if flag == "static" {
			s.StaticText = true
		}
		if flag == "context2" {
			s.Context = 2
		}
		got, err := Row(prepared(s))
		if err != nil || got != "unknown" && got != "" {
			t.Fatal(flag, got, err)
		}
	}
}
func TestPayload(t *testing.T) {
	s := NativeState{Context: 2, Kind: 4, Title: text("title"), Description: text("desc"), Rows: Range{1, 3, true}, Columns: Range{0, 2, true}, URLDetail: text("url"), Help: text("help"), Value: text("value"), ValueDescription: text("details"), Placeholder: text("hint"), Identifier: text("id"), SecondaryActions: []string{"", "go", "go"}}
	n := prepared(s)
	got, err := Row(n)
	want := "title, Description: desc, Rows: 1-3, Columns: 0-2, URL: url, Help: help, Value: value, Details: details, Placeholder: hint, ID: id, Secondary Actions: , go, go"
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	n.Payload[1].FirstEqual = 0
	n.Payload[2].SortClass = false
	n.Payload[3].SortClass = false
	got, err = Row(n)
	want = "Rows: 1-3, Columns: 0-2, title, URL: url, Help: help, Value: value, Details: details, Placeholder: hint, ID: id, Secondary Actions: , go, go"
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	for _, tc := range []struct {
		s    NativeState
		want string
	}{{NativeState{Context: 2, Kind: 4, Identifier: text("x")}, "x"}, {NativeState{Context: 2, Kind: 4, SecondaryActions: []string{""}}, "Secondary Actions: "}, {NativeState{Context: 2, Kind: 4, Rows: Range{2, 2, true}}, ""}, {NativeState{Context: 2, Kind: 4, Columns: Range{-1, 3, true}}, ""}} {
		got, err := Row(prepared(tc.s))
		if err != nil || got != tc.want {
			t.Fatal(got, err)
		}
	}
	n = prepared(NativeState{Context: 2, Kind: 4, Identifier: text("_x")})
	n.IdentifierExcluded = true
	n.Payload = nil
	if got, err := Row(n); err != nil || got != "" {
		t.Fatal(got, err)
	}
}
func TestInvalid(t *testing.T) {
	base := prepared(NativeState{Context: 2, Kind: 4, Title: text("a"), Description: text("b")})
	cases := []func(*NativeNode){func(n *NativeNode) { n.State.Context = 3 }, func(n *NativeNode) { n.State.Kind = 11 }, func(n *NativeNode) { n.State.Group = true }, func(n *NativeNode) { n.State.Help.Value = "bad" }, func(n *NativeNode) { n.State.Rows.Lower = 1 }, func(n *NativeNode) { n.ValueTypeIsString = true }, func(n *NativeNode) { n.Payload = n.Payload[:1] }, func(n *NativeNode) { n.Payload[0].Kind = URL }, func(n *NativeNode) { n.Payload[0].Text = "wrong" }, func(n *NativeNode) { n.Payload[0].FirstEqual = -1 }, func(n *NativeNode) { n.Payload[0].FirstEqual = 1 }}
	for i, f := range cases {
		n := base
		n.Payload = append([]PayloadFact(nil), base.Payload...)
		f(&n)
		if _, err := Row(n); err == nil {
			t.Fatal(i)
		}
	}
}

func TestPreparedFactsAreAuthority(t *testing.T) {
	// Byte-distinct canonical equivalents and CRLF facts come from Swift;
	// the pure renderer neither recomputes nor approximates them.
	s := NativeState{Context: 2, Kind: 4, Title: text("é"), Description: text("e\u0301"), Help: text("a\r\nb"), Value: text("z")}
	n := prepared(s)
	n.Payload[1].FirstEqual = 0
	n.Payload[2].SortClass = false
	n.Payload[3].SortClass = false
	got, err := Row(n)
	if err != nil || got != "Help: a\r\nb, Value: z, é" {
		t.Fatal(got, err)
	}
}
func TestHeaderEmptyDescription(t *testing.T) {
	want := []string{"", "", "", "", "", "", "", "", "row", "element", ""}
	for k := uint8(0); k <= 10; k++ {
		got, err := Row(prepared(NativeState{Context: 2, Kind: k, RoleDescription: text("")}))
		if err != nil || got != want[k] {
			t.Fatal(k, got, err)
		}
	}
}
func TestOptionalTypeAndRanges(t *testing.T) {
	s := NativeState{Context: 2, Kind: 4, ValueSettable: true, Rows: Range{0, 9223372036854775807, true}}
	got, err := Row(prepared(s))
	if err != nil || got != "0-9223372036854775807" {
		t.Fatal(got, err)
	}
	s.Rows = Range{}
	s.ValueType = text("string")
	n := prepared(s)
	n.ValueTypeIsString = true
	got, err = Row(n)
	if err != nil || got != "(settable)" {
		t.Fatal(got, err)
	}
}
