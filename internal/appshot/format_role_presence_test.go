package appshot

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/computeruse"
)

func TestRoleDescriptionPresence(t *testing.T) {
	for _, tt := range []struct {
		name, role, description, value, want string
		present, settable, float             bool
	}{
		{"button empty", "AXButton", "", "", "Action", true, false, false},
		{"checkbox empty", "AXCheckBox", "", "", "Action", true, false, false},
		{"button unavailable", "AXButton", "", "", "AXButton Action", false, false, false},
		{"checkbox unavailable", "AXCheckBox", "", "", "checkbox Action", false, false, false},
		{"localized", "AXButton", "bouton", "", "bouton Action", true, false, false},
		{"legacy nonempty", "AXButton", "custom", "", "custom Action", false, false, false},
		{"settable string", "AXButton", "", "value", "(settable) Action, Value: value", true, true, false},
		{"settable float", "AXCheckBox", "", "1", "(settable, float) Action, Value: 1", true, true, true},
		{"other role", "AXStaticText", "", "", "text Action", true, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := Node{ElementNode: computeruse.ElementNode{Role: tt.role, Title: "Action", Value: tt.value, Settable: tt.settable, ParentIndex: -1}, RoleDescription: tt.description, RoleDescriptionPresent: tt.present, FloatValue: tt.float}
			data, err := json.Marshal(n)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), `"role_description_present":true`) != tt.present {
				t.Fatalf("presence JSON=%s", data)
			}
			var decoded Node
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatal(err)
			}
			if decoded.RoleDescriptionPresent != tt.present {
				t.Fatal("presence lost in JSON")
			}
			now := time.Now()
			r, err := Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, []Node{decoded}, nil, nil, Options{Image: "omit"}, now, now)
			if err != nil {
				t.Fatal(err)
			}
			want := "<appshot app=\"\" bundle-identifier=\"\">\nWindow: \"\", App: .\n" + tt.want + "\n</appshot>"
			if r.Context != want {
				t.Fatalf("context=%q want=%q", r.Context, want)
			}
			tool, err := ToolResult(r)
			if err != nil {
				t.Fatal(err)
			}
			for _, fallback := range []bool{false, true} {
				if fallback {
					tool.StructuredContent = nil
				}
				inputs, err := ModelInputs(tool)
				if err != nil || len(inputs) != 1 || inputs[0].Text != want {
					t.Fatalf("fallback=%v inputs=%+v error=%v", fallback, inputs, err)
				}
			}
		})
	}
}

func TestPresentEmptyRoleWithoutPayload(t *testing.T) {
	for _, tt := range []struct {
		value, want     string
		settable, float bool
	}{
		{"", "", false, false},
		{"", "(settable)", true, false},
		{"1", "(settable, float) 1", true, true},
	} {
		n := Node{ElementNode: computeruse.ElementNode{Role: "AXButton", Value: tt.value, Settable: tt.settable}, RoleDescriptionPresent: true, FloatValue: tt.float}
		if got := nativeRow(n); got != tt.want {
			t.Fatalf("row=%q want=%q", got, tt.want)
		}
	}
}
