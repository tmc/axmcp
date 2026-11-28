package core

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/appshot/mcpwire"
)

func ToolResult(result Result) (*mcp.CallToolResult, error) {
	return mcpwire.ToolResult(EncodeAttachment(result))
}

func ToolError(err error) *mcp.CallToolResult {
	return mcpwire.ToolError(ErrorCode(err))
}

func ModelInputs(tool *mcp.CallToolResult) ([]ModelInput, error) {
	return mcpwire.ModelInputs(tool, DecodeModelInputs)
}
