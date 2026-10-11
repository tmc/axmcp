package appshot

import (
	"context"
	"strings"
	"testing"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

func TestContextNodeValueType(t *testing.T) {
	for _, kind := range []computeruse.ValueType{{}, {Known: true}, {Known: true, Present: true}, {Known: true, Present: true, Name: "integer"}} {
		raw := appstate.ContextNode{ValueType: kind}
		copied := contextNode(raw)
		raw.ValueType.Name = "changed"
		if copied.ValueType != kind {
			t.Fatalf("type=%+v want=%+v", copied.ValueType, kind)
		}
	}
}

func TestCaptureValueTypeWebFocus(t *testing.T) {
	birth := ProcessStart{Seconds: 1}
	kind := computeruse.ValueType{Known: true, Present: true, Name: "integer"}
	f := captureFunctions{processStart: func(int) (ProcessStart, error) { return birth, nil }, trusted: func() bool { return true }, capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
		return appstate.ContextCapture{Nodes: []appstate.ContextNode{{ElementNode: computeruse.ElementNode{Role: "AXWebArea", Value: "document", ParentIndex: -1}, WebDocument: true, WebFocus: &appstate.ContextNode{ElementNode: computeruse.ElementNode{Role: "AXTextField", Title: "Field", Settable: true}, Focused: true, ValueType: kind}}}}, nil
	}}
	result, err := captureWith(t.Context(), computeruse.AppInfo{PID: 1, Name: "Editor"}, 1, nil, birth, Options{Image: "omit"}, nil, f)
	if err != nil {
		t.Fatal(err)
	}
	want := `<appshot app="Editor" bundle-identifier="">` + "\nWindow: \"\", App: Editor.\nAXWebArea document\n\nThe focused UI element is text field (settable, integer) Field\n</appshot>"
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
	if strings.Contains(result.Context, "float") {
		t.Fatal("invented legacy float type")
	}
}
