package appshot

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/computeruse"
)

func TestValueTypeRows(t *testing.T) {
	for _, tt := range []struct {
		name                       string
		kind                       computeruse.ValueType
		value                      string
		float, settable, emptyRole bool
		want                       string
	}{
		{"legacy string", computeruse.ValueType{}, "", false, true, false, "AXButton (settable) Action"},
		{"legacy float", computeruse.ValueType{}, "1", true, true, false, "AXButton (settable, float) Action, Value: 1"},
		{"legacy empty float", computeruse.ValueType{}, "", true, true, false, "AXButton (settable) Action"},
		{"known absent", computeruse.ValueType{Known: true}, "1", true, true, false, "AXButton Action, Value: 1"},
		{"string", computeruse.ValueType{Known: true, Present: true, Name: "string"}, "", true, true, false, "AXButton (settable) Action"},
		{"float without text", computeruse.ValueType{Known: true, Present: true, Name: "float"}, "", false, true, false, "AXButton (settable, float) Action"},
		{"integer", computeruse.ValueType{Known: true, Present: true, Name: "integer"}, "1", true, true, false, "AXButton (settable, integer) Action, Value: 1"},
		{"boolean", computeruse.ValueType{Known: true, Present: true, Name: "boolean"}, "", false, true, false, "AXButton (settable, boolean) Action"},
		{"date", computeruse.ValueType{Known: true, Present: true, Name: "date"}, "", false, true, false, "AXButton (settable, date) Action"},
		{"unknown", computeruse.ValueType{Known: true, Present: true, Name: "unknown"}, "", false, true, false, "AXButton (settable, unknown) Action"},
		{"present empty", computeruse.ValueType{Known: true, Present: true}, "", false, true, false, "AXButton (settable, ) Action"},
		{"not settable", computeruse.ValueType{Known: true, Present: true, Name: "integer"}, "", false, false, false, "AXButton Action"},
		{"empty role integer", computeruse.ValueType{Known: true, Present: true, Name: "integer"}, "", false, true, true, "(settable, integer) Action"},
		{"empty role absent", computeruse.ValueType{Known: true}, "", true, true, true, "Action"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := Node{ElementNode: computeruse.ElementNode{Role: "AXButton", Title: "Action", Value: tt.value, Settable: tt.settable, ParentIndex: -1}, ValueType: tt.kind, FloatValue: tt.float, RoleDescriptionPresent: tt.emptyRole}
			if got := nativeRow(n); got != tt.want {
				t.Fatalf("row=%q want=%q", got, tt.want)
			}
			data, err := json.Marshal(n)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), `"value_type"`) != (tt.kind != (computeruse.ValueType{})) {
				t.Fatalf("JSON=%s", data)
			}
			var copied Node
			if err := json.Unmarshal(data, &copied); err != nil {
				t.Fatal(err)
			}
			if copied.ValueType != tt.kind {
				t.Fatalf("copied type=%+v want=%+v", copied.ValueType, tt.kind)
			}
			now := time.Now()
			result, err := Build(computeruse.AppInfo{Name: "Editor"}, computeruse.WindowInfo{}, ProcessStart{}, []Node{copied}, nil, nil, Options{Image: "omit"}, now, now)
			if err != nil {
				t.Fatal(err)
			}
			want := `<appshot app="Editor" bundle-identifier="">` + "\nWindow: \"\", App: Editor.\n" + tt.want + "\n</appshot>"
			if result.Context != want {
				t.Fatalf("context=%q want=%q", result.Context, want)
			}
			tool, err := ToolResult(result)
			if err != nil {
				t.Fatal(err)
			}
			for _, fallback := range []bool{false, true} {
				if fallback {
					tool.StructuredContent = nil
				}
				inputs, err := ModelInputs(tool)
				if err != nil || len(inputs) != 1 || inputs[0].Text != want {
					t.Fatalf("fallback=%v inputs=%+v err=%v", fallback, inputs, err)
				}
			}
		})
	}
}

func TestBuildValueTypeAdmission(t *testing.T) {
	for _, tt := range []struct {
		name string
		kind computeruse.ValueType
		code string
	}{
		{"unqualified present", computeruse.ValueType{Present: true}, "invalid_argument"},
		{"unqualified name", computeruse.ValueType{Name: "integer"}, "invalid_argument"},
		{"absent name", computeruse.ValueType{Known: true, Name: "integer"}, "invalid_argument"},
		{"excessive", computeruse.ValueType{Known: true, Present: true, Name: strings.Repeat("x", 1025)}, "resource_limit"},
		{"invalid excessive", computeruse.ValueType{Name: strings.Repeat("x", 1025)}, "resource_limit"},
	} {
		for _, focus := range []bool{false, true} {
			t.Run(tt.name+map[bool]string{false: " node", true: " focus"}[focus], func(t *testing.T) {
				n := Node{ElementNode: computeruse.ElementNode{Role: "AXStaticText", ParentIndex: -1}, ValueType: tt.kind}
				if focus {
					focusNode := n
					n = Node{ElementNode: computeruse.ElementNode{Role: "AXWebArea", ParentIndex: -1}, WebFocus: &focusNode}
				}
				now := time.Now()
				result, err := Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, []Node{n}, nil, nil, Options{Image: "omit", MaxTextBytes: 1024}, now, now)
				if ErrorCode(err) != tt.code || !reflect.DeepEqual(result, Result{}) {
					t.Fatalf("result=%+v err=%v want=%s", result, err, tt.code)
				}
			})
		}
	}
}

func TestValueTypeEscapingAndBudget(t *testing.T) {
	n := Node{ElementNode: computeruse.ElementNode{Role: "AXButton", Title: "Action", Settable: true, ParentIndex: -1}, ValueType: computeruse.ValueType{Known: true, Present: true, Name: "<>&\n\x00"}}
	now := time.Now()
	result, err := Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, []Node{n}, nil, nil, Options{Image: "omit", MaxTextBytes: 1024}, now, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Context, "AXButton (settable, &lt;&gt;&amp;\n�) Action\n") {
		t.Fatalf("context=%q", result.Context)
	}
	n.ValueType.Name = strings.Repeat("&", 200)
	result, err = Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, []Node{n}, nil, nil, Options{Image: "omit", MaxTextBytes: 1024}, now, now)
	if err != nil || !result.Tree.Truncated || result.Tree.Limit != "max_text_bytes" || len(result.Context) > 1024 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestValueTypeSecureGuards(t *testing.T) {
	for _, tt := range []struct {
		role        string
		kind        computeruse.ValueType
		value, want string
		float       bool
	}{
		{"AXSecureTextField", computeruse.ValueType{Known: true}, "private plaintext", "secure text field", true},
		{"AXSecureTextField", computeruse.ValueType{Known: true, Present: true, Name: "string"}, "\uf79a\uf79a", "secure text field (settable) \uf79a\uf79a", true},
		{"AXSecureTextField", computeruse.ValueType{}, "private plaintext", "secure text field (settable)", true},
		{"AXSecureButton", computeruse.ValueType{Known: true, Present: true, Name: "integer"}, "private plaintext", "AXSecureButton [secure value omitted]", false},
	} {
		n := Node{ElementNode: computeruse.ElementNode{Role: tt.role, Value: tt.value, Settable: true}, ValueType: tt.kind, FloatValue: tt.float}
		if got := nativeRow(n); got != tt.want {
			t.Fatalf("row=%q want=%q", got, tt.want)
		}
	}
}
