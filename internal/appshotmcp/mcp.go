package appshotmcp

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/appshot/core"
	"github.com/tmc/axmcp/internal/appshotmcp/wire"
)

// ModelInput is a text or image input for a model client.
type ModelInput = core.ModelInput

// ToolResult packages context and pixels as separate MCP content blocks.
// The structured metadata and the JSON fallback contain no image bytes.
func ToolResult(result core.Result) (*mcp.CallToolResult, error) {
	return wire.ToolResult(core.EncodeAttachment(result))
}

// ToolError returns an MCP tool error with a stable code and no captured content.
func ToolError(err error) *mcp.CallToolResult {
	return wire.ToolError(core.ErrorCode(err))
}

// ModelInputs converts an MCP attachment into text and an optional original-size
// image. It accepts the JSON text fallback when structured content is absent.
func ModelInputs(tool *mcp.CallToolResult) ([]ModelInput, error) {
	return wire.ModelInputs(tool, core.DecodeModelInputs)
}
