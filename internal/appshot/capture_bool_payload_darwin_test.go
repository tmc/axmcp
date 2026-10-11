package appshot

import (
	"context"
	"testing"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

// These fixtures qualify mapping of already converted acquisition results.
// Actual CF-object conversion is tested independently in appstate.
func TestCaptureBoolPayloadMapping(t *testing.T) {
	for _, role := range []struct{ role, subrole, label string }{
		{"AXRadioButton", "", "AXRadioButton"}, {"AXSwitch", "", "AXSwitch"},
		{"AXSlider", "", "slider"}, {"AXCheckBox", "", "checkbox"},
		{"AXCheckBox", "AXSwitch", "checkbox"}, {"AXCheckBox", "AXToggle", "checkbox"},
	} {
		for _, value := range []string{"on", "off"} {
			t.Run(role.role+"/"+role.subrole+"/"+value, func(t *testing.T) {
				raw := appstate.ContextNode{ElementNode: computeruse.ElementNode{Role: role.role, Title: "Choice", Value: value, Settable: true, ParentIndex: -1}, Subrole: role.subrole, ValueType: computeruse.ValueType{Known: true, Present: true, Name: "boolean"}}
				checkBoolPayloadMapping(t, raw, role.label+" (settable, boolean) Choice, Value: "+value)
			})
		}
	}
	for _, value := range []string{"0", "1", "-1"} {
		for _, subrole := range []string{"AXSwitch", "AXToggle"} {
			raw := appstate.ContextNode{ElementNode: computeruse.ElementNode{Role: "AXCheckBox", Title: "Choice", Value: value, Settable: true, ParentIndex: -1}, Subrole: subrole, ValueType: computeruse.ValueType{Known: true, Present: true, Name: "boolean"}}
			checkBoolPayloadMapping(t, raw, "checkbox (settable, boolean) Choice, Value: "+value)
		}
	}
	for _, value := range []string{"true", "false", "on", "off", "0", "1"} {
		raw := appstate.ContextNode{ElementNode: computeruse.ElementNode{Role: "AXTextField", Title: "Choice", Value: value, Settable: true, ParentIndex: -1}, ValueType: computeruse.ValueType{Known: true, Present: true, Name: "string"}}
		checkBoolPayloadMapping(t, raw, "text field (settable) Choice, Value: "+value)
	}
	raw := appstate.ContextNode{ElementNode: computeruse.ElementNode{Role: "AXTextArea", Title: "Choice", Settable: true, ParentIndex: -1}, ValueType: computeruse.ValueType{Known: true, Present: true, Name: "boolean"}}
	checkBoolPayloadMapping(t, raw, "text entry area (settable, boolean) Choice")
}

func checkBoolPayloadMapping(t *testing.T, raw appstate.ContextNode, row string) {
	t.Helper()
	original := raw
	birth := ProcessStart{Seconds: 1}
	f := captureFunctions{processStart: func(int) (ProcessStart, error) { return birth, nil }, trusted: func() bool { return true }, capture: func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error) {
		return appstate.ContextCapture{Nodes: []appstate.ContextNode{raw}}, nil
	}}
	result, err := captureWith(t.Context(), computeruse.AppInfo{PID: 1, Name: "Editor"}, 1, nil, birth, Options{Image: "omit"}, nil, f)
	if err != nil {
		t.Fatal(err)
	}
	want := `<appshot app="Editor" bundle-identifier="">` + "\nWindow: \"\", App: Editor.\n" + row + "\n</appshot>"
	if result.Context != want {
		t.Fatalf("context=%q want=%q", result.Context, want)
	}
	if raw.Value != original.Value || raw.ValueType != original.ValueType || raw.FloatValue != original.FloatValue {
		t.Fatal("mutated acquisition result")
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
}
