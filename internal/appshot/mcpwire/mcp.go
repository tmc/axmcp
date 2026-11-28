// Package mcpwire maps appshot attachments to MCP content blocks.
package mcpwire

import (
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolResult packages validated metadata, context, and pixels as MCP content.
func ToolResult(metadata any, data, context string, png []byte, err error) (*mcp.CallToolResult, error) {
	if err != nil {
		return nil, err
	}
	content := []mcp.Content{
		&mcp.TextContent{Text: data},
		&mcp.TextContent{Text: context},
	}
	if len(png) != 0 {
		content = append(content, &mcp.ImageContent{Data: png, MIMEType: "image/png"})
	}
	return &mcp.CallToolResult{StructuredContent: metadata, Content: content}, nil
}

// ToolError returns an MCP tool error with a stable code and no captured content.
func ToolError(code string) *mcp.CallToolResult {
	if code == "" {
		code = "tree_unavailable"
	}
	// Detailed native errors can include app/window content or filesystem paths.
	// Keep them out of tool results; the code identifies the failed operation.
	message := code + ": appshot capture failed"
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: message}}, StructuredContent: map[string]any{"error": map[string]string{"code": code, "message": message}}}
}

// ModelInputs reads the transport-specific blocks and calls the appshot decoder.
func ModelInputs[T any](tool *mcp.CallToolResult, decode func(string, string, any, string, []byte, bool, bool) ([]T, error)) ([]T, error) {
	if tool == nil || tool.IsError {
		return nil, errors.New("appshot tool did not succeed")
	}
	if len(tool.Content) != 2 && len(tool.Content) != 3 {
		return nil, errors.New("invalid appshot content blocks")
	}
	metadata, ok := tool.Content[0].(*mcp.TextContent)
	if !ok || metadata == nil {
		return nil, errors.New("appshot metadata must be text")
	}
	text, ok := tool.Content[1].(*mcp.TextContent)
	if !ok || text == nil {
		return nil, errors.New("appshot context must be text")
	}
	var mimeType string
	var png []byte
	hasImage := len(tool.Content) == 3
	validImage := false
	if hasImage {
		image, ok := tool.Content[2].(*mcp.ImageContent)
		if ok && image != nil {
			mimeType, png = image.MIMEType, image.Data
			validImage = true
		}
	}
	return decode(metadata.Text, text.Text, tool.StructuredContent, mimeType, png, hasImage, validImage)
}
