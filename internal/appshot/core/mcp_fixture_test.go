package core

import (
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/appshotmcp/wire"
)

func ToolResult(result Result) (*mcp.CallToolResult, error) {
	return wire.ToolResult(EncodeAttachment(result))
}

func ToolError(err error) *mcp.CallToolResult {
	return wire.ToolError(ErrorCode(err))
}

func ModelInputs(tool *mcp.CallToolResult) ([]ModelInput, error) {
	return wire.ModelInputs(tool, DecodeModelInputs)
}
