package appshot

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestModelInputsExactIntegerAgreement(t *testing.T) {
	for _, tc := range []struct {
		name, structured, fallback string
		want                       bool
	}{
		{"positive disagreement", "9007199254740992", "9007199254740993", false},
		{"negative disagreement", "-9007199254740992", "-9007199254740993", false},
		{"equal large integer", "9007199254740993", "9007199254740993", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := wireFixture(t)
			r.ProcessStart.Seconds = 9007199254740992
			tool, err := ToolResult(r)
			if err != nil {
				t.Fatal(err)
			}
			original := tool.Content[0].(*mcp.TextContent).Text
			const field = `"seconds":9007199254740992`
			if strings.Count(original, field) != 1 {
				t.Fatal("fixture does not contain the expected process start")
			}
			structured := strings.Replace(original, field, `"seconds":`+tc.structured, 1)
			fallback := strings.Replace(original, field, `"seconds":`+tc.fallback, 1)
			tool.StructuredContent = json.RawMessage(structured)
			tool.Content[0].(*mcp.TextContent).Text = fallback
			inputs, err := ModelInputs(tool)
			if tc.want {
				if err != nil || len(inputs) != 2 {
					t.Fatalf("equal integer rejected: inputs=%d error=%v", len(inputs), err)
				}
			} else if err == nil || inputs != nil {
				t.Fatalf("distinct integers accepted: inputs=%d error=%v", len(inputs), err)
			}
		})
	}
}

func TestToolResultPreservesIntegerMetadata(t *testing.T) {
	for _, seconds := range []int64{9007199254740993, 9223372036854775807, -9223372036854775808} {
		t.Run(fmt.Sprint(seconds), func(t *testing.T) {
			r := wireFixture(t)
			r.ProcessStart.Seconds = seconds
			tool, err := ToolResult(r)
			if err != nil {
				t.Fatal(err)
			}
			structured, err := json.Marshal(tool.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			// Inspect the serialized token, without another float64 decoding step.
			field := fmt.Sprint(seconds)
			if metadataSeconds(t, structured) != field {
				t.Fatalf("structured metadata lost integer token %s", field)
			}
			if metadataSeconds(t, []byte(tool.Content[0].(*mcp.TextContent).Text)) != field {
				t.Fatalf("fallback metadata lost integer token %s", field)
			}
			if inputs, err := ModelInputs(tool); err != nil || len(inputs) != 2 {
				t.Fatalf("exact producer pair rejected: inputs=%d error=%v", len(inputs), err)
			}
		})
	}
}

func TestModelInputsNumericTokenSpelling(t *testing.T) {
	for _, tc := range []struct {
		name, structured, fallback string
		want                       bool
	}{
		{"integer and decimal", "2", "2.0", false},
		{"integer and exponent", "2", "2e0", false},
		{"decimal and exponent", "2.0", "2e0", false},
		{"equal integer", "2", "2", true},
		{"equal decimal", "2.0", "2.0", true},
		{"equal exponent", "2e0", "2e0", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tool, err := ToolResult(wireFixture(t))
			if err != nil {
				t.Fatal(err)
			}
			original := tool.Content[0].(*mcp.TextContent).Text
			// Scale is float64 in Result, so every spelling remains valid typed
			// metadata. Rejection must enforce pair agreement, not int decoding.
			const field = `"scale_x":2`
			if strings.Count(original, field) != 1 {
				t.Fatal("fixture does not contain the expected image scale")
			}
			structured := strings.Replace(original, field, `"scale_x":`+tc.structured, 1)
			fallback := strings.Replace(original, field, `"scale_x":`+tc.fallback, 1)
			tool.StructuredContent = json.RawMessage(structured)
			tool.Content[0].(*mcp.TextContent).Text = fallback
			inputs, err := ModelInputs(tool)
			if tc.want {
				if err != nil || len(inputs) != 2 {
					t.Fatalf("equal numeric tokens rejected: inputs=%d error=%v", len(inputs), err)
				}
			} else if err == nil || inputs != nil {
				t.Fatalf("different numeric tokens accepted: inputs=%d error=%v", len(inputs), err)
			}
		})
	}
}

func TestDecodeMetadataPreservesNumberTokens(t *testing.T) {
	for _, token := range []string{"9007199254740993", "1e999999999999999999999999999999999999999999999999999999999999"} {
		t.Run(token, func(t *testing.T) {
			var value any
			if err := decodeMetadata([]byte(`{"number":`+token+`}`), &value); err != nil {
				t.Fatal(err)
			}
			object, ok := value.(map[string]any)
			if !ok {
				t.Fatalf("decoded metadata type=%T", value)
			}
			number, ok := object["number"].(json.Number)
			if !ok || string(number) != token {
				t.Fatalf("number token changed: got=%v (%T), want=%s", object["number"], object["number"], token)
			}
		})
	}
}

func TestModelInputsRejectsRoundedWireMetadata(t *testing.T) {
	r := wireFixture(t)
	r.ProcessStart.Seconds = 9007199254740993
	tool, err := ToolResult(r)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(tool)
	if err != nil {
		t.Fatal(err)
	}
	var wire mcp.CallToolResult
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	// An upstream decoder may turn structured numbers into float64 before
	// ModelInputs sees them. The untouched fallback still exposes the conflict.
	structured, err := json.Marshal(wire.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	if metadataSeconds(t, structured) != "9007199254740992" {
		t.Fatal("wire fixture did not round the structured integer")
	}
	fallback, ok := wire.Content[0].(*mcp.TextContent)
	if !ok || metadataSeconds(t, []byte(fallback.Text)) != "9007199254740993" {
		t.Fatal("wire fixture did not preserve the fallback integer")
	}
	if inputs, err := ModelInputs(&wire); err == nil || inputs != nil {
		t.Fatalf("rounded wire metadata accepted: inputs=%d error=%v", len(inputs), err)
	}
}

// metadataSeconds reads the serialized numeric token without converting it.
func metadataSeconds(t *testing.T, data []byte) string {
	t.Helper()
	var metadata struct {
		ProcessStart struct {
			Seconds json.RawMessage `json:"seconds"`
		} `json:"process_start"`
	}
	if err := json.Unmarshal(data, &metadata); err != nil {
		t.Fatal(err)
	}
	return string(metadata.ProcessStart.Seconds)
}
