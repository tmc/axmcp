package appshot

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

// This test treats already converted date payloads as data. It does not call
// the acquisition/date helper or prescribe any ambient localized date string.
func TestCaptureDatePayloadData(t *testing.T) {
	date := computeruse.ValueType{Known: true, Present: true, Name: "date"}
	for _, tt := range []struct {
		name, value string
		kind        computeruse.ValueType
		floating    bool
		row         string
	}{
		{"localized data", "localized scalar Ω", date, false, "text field (settable, date) Choice, Value: localized scalar Ω"},
		{"independent type", "localized scalar Ω", date, true, "text field (settable, date) Choice, Value: localized scalar Ω"},
		{"empty converted date", "", date, false, "text field (settable, date) Choice"},
		{"unavailable conversion", "", date, true, "text field (settable, date) Choice"},
		{"observed absent", "", computeruse.ValueType{Known: true}, false, "text field Choice"},
		{"legacy empty", "", computeruse.ValueType{}, false, "text field (settable) Choice"},
		{"literal escaping", "<>&\n\x00Ω", date, false, "text field (settable, date) Choice, Value: &lt;&gt;&amp;\n�Ω"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := datePayloadFixture(tt.value, tt.kind, tt.floating)
			result := captureDatePayloadFixture(t, raw, Options{Image: "omit"})
			want := datePayloadContext(tt.row)
			if result.Context != want || result.Tree.Truncated {
				t.Fatalf("context=%q tree=%+v want=%q", result.Context, result.Tree, want)
			}
			checkDatePayloadInputs(t, result, want)
		})
	}
}

func TestCaptureDatePayloadBudget(t *testing.T) {
	for _, tt := range []struct {
		name, value string
		truncated   bool
	}{
		{"fits", strings.Repeat("x", 700), false},
		{"raw exceeds", strings.Repeat("x", 1025), true},
		{"escaped exceeds", strings.Repeat("&", 200), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := datePayloadFixture(tt.value, computeruse.ValueType{Known: true, Present: true, Name: "date"}, false)
			result := captureDatePayloadFixture(t, raw, Options{Image: "omit", MaxTextBytes: 1024})
			row := "text field (settable, date) Choice, Value: " + tt.value
			if tt.truncated {
				row = "[accessibility tree truncated]"
			}
			want := datePayloadContext(row)
			if len(result.Context) > 1024 || result.Context != want || result.Tree.Truncated != tt.truncated {
				t.Fatalf("context=%q tree=%+v want=%q", result.Context, result.Tree, want)
			}
			if tt.truncated && result.Tree.Limit != "max_text_bytes" {
				t.Fatalf("limit=%q", result.Tree.Limit)
			}
			checkDatePayloadInputs(t, result, want)
		})
	}
}

func datePayloadFixture(value string, kind computeruse.ValueType, floating bool) appstate.ContextCapture {
	return appstate.ContextCapture{Window: computeruse.WindowInfo{WindowID: 7, Title: "Date form"}, Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Index: 4, ParentIndex: -1, Role: "AXTextField", Title: "Choice", Value: value, Settable: true}, ValueType: kind, FloatValue: floating}}}
}

func captureDatePayloadFixture(t *testing.T, raw appstate.ContextCapture, options Options) Result {
	t.Helper()
	before, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	birth := ProcessStart{Seconds: 1}
	f := captureFunctions{processStart: func(int) (ProcessStart, error) { return birth, nil }, trusted: func() bool { return true }, capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
		return raw, nil
	}}
	result, err := captureWith(t.Context(), computeruse.AppInfo{PID: 1, Name: "Editor", BundleID: "dev.example.editor"}, 7, nil, birth, options, nil, f)
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) || result.Window != raw.Window {
		t.Fatal("mutated captured payload or metadata")
	}
	return result
}

func datePayloadContext(row string) string {
	return `<appshot app="Editor" bundle-identifier="dev.example.editor" window-title="Date form">` + "\nWindow: \"Date form\", App: Editor.\n" + row + "\n</appshot>"
}

func checkDatePayloadInputs(t *testing.T, result Result, want string) {
	t.Helper()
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
}
