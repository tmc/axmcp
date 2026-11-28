package appshotmcp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/tmc/axmcp/internal/appshotmcp"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestModelInputsDuplicateMetadataKeys(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(string) string
	}{
		{"same value", func(s string) string { return strings.Replace(s, `"version":1`, `"version":1,"version":1`, 1) }},
		{"conflicting identity", func(s string) string { return `{"appshot_id":"conflicting-private-identity",` + s[1:] }},
		{"escaped name", func(s string) string { return `{"appshot_\u0069d":"conflicting-private-identity",` + s[1:] }},
		{"nested app", func(s string) string {
			return strings.Replace(s, `"app":{`, `"app":{"bundle_id":"conflicting-private-bundle",`, 1)
		}},
		{"nested image", func(s string) string {
			return strings.Replace(s, `"image":{`, `"image":{"name":"conflicting-private-image",`, 1)
		}},
		{"array object", func(s string) string { return strings.Replace(s, `"displays":[{`, `"displays":[{"id":999,`, 1) }},
		{"nested screenshot", func(s string) string {
			return strings.Replace(s, `"metadata":{`, `"metadata":{"target_window":999,`, 1)
		}},
	} {
		for _, mode := range []string{"paired", "fallback", "structured raw"} {
			t.Run(fmt.Sprintf("%s/%s", tc.name, mode), func(t *testing.T) {
				tool, err := appshotmcp.ToolResult(wireFixture(t))
				if err != nil {
					t.Fatal(err)
				}
				original := tool.Content[0].(*mcp.TextContent).Text
				changed := tc.change(original)
				if changed == original {
					t.Fatal("probe did not alter metadata")
				}
				tool.Content[0] = &mcp.TextContent{Text: changed}
				switch mode {
				case "fallback":
					tool.StructuredContent = nil
				case "structured raw":
					tool.Content[0] = &mcp.TextContent{Text: original}
					tool.StructuredContent = json.RawMessage(changed)
				}
				inputs, err := appshotmcp.ModelInputs(tool)
				if err == nil || len(inputs) != 0 {
					t.Fatalf("duplicate metadata accepted: inputs=%d error=%v", len(inputs), err)
				}
			})
		}
	}
}
