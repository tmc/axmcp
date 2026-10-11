package appshot

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolResult packages context and pixels as separate MCP content blocks.
// The structured metadata and the JSON fallback contain no image bytes.
// Contexts larger than 1 MiB are rejected.
func ToolResult(result Result) (*mcp.CallToolResult, error) {
	if result.Version != 1 || result.Context == "" || result.AppshotID == "" {
		return nil, NewError("tree_unavailable", errors.New("invalid attachment metadata"))
	}
	if err := validateContext(result); err != nil {
		if ErrorCode(err) == "" {
			err = NewError("tree_unavailable", err)
		}
		return nil, err
	}
	if result.Image == nil {
		if len(result.PNG) != 0 {
			return nil, NewError("image_unavailable", errors.New("pixels without image metadata"))
		}
	} else {
		if result.Image.MIMEType != "image/png" || result.Image.Metadata.TargetWindow != result.Window.WindowID {
			return nil, NewError("image_unavailable", errors.New("context image mismatch"))
		}
		if err := ValidatePNG(result.PNG, &result.Image.Metadata); err != nil {
			return nil, err
		}
		if err := validateWindowImage(result.Window, &result.Image.Metadata); err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	// Decode a wire copy so clients cannot mutate the capture through metadata.
	var metadata any
	if err := decodeMetadata(data, &metadata); err != nil {
		return nil, err
	}
	content := []mcp.Content{
		&mcp.TextContent{Text: string(data)},
		&mcp.TextContent{Text: result.Context},
	}
	if result.Image != nil {
		content = append(content, &mcp.ImageContent{Data: bytes.Clone(result.PNG), MIMEType: "image/png"})
	}
	return &mcp.CallToolResult{StructuredContent: metadata, Content: content}, nil
}

func validateContextSize(text string) error {
	if len(text) > maxTextBytes {
		return NewError("resource_limit", errors.New("appshot context exceeds 1 MiB"))
	}
	return nil
}

func validateContext(result Result) error {
	if err := validateContextSize(result.Context); err != nil {
		return err
	}
	d := xml.NewDecoder(strings.NewReader(result.Context))
	token, err := d.Token()
	if err != nil {
		return errors.New("invalid appshot context")
	}
	start, ok := token.(xml.StartElement)
	if !ok || start.Name.Space != "" || start.Name.Local != "appshot" {
		return errors.New("invalid appshot wrapper")
	}
	attrs := map[string]string{}
	for _, a := range start.Attr {
		if _, exists := attrs[a.Name.Local]; exists || a.Name.Space != "" {
			return errors.New("invalid appshot attribute")
		}
		attrs[a.Name.Local] = a.Value
	}
	// encoding/xml preserves literal tabs and newlines in attributes.
	attrValue := normalized
	expect := map[string]string{"app": attrValue(result.App.Name), "bundle-identifier": attrValue(result.App.BundleID)}
	if title := contextTitle(result.Window.Title); title != "" {
		expect["window-title"] = attrValue(title)
	}
	if result.Image != nil {
		if result.Image.Name != "appshot-"+result.AppshotID+".png" {
			return errors.New("invalid appshot image name")
		}
		expect["image"] = result.Image.Name
	}
	if len(attrs) != len(expect) {
		return errors.New("appshot attribute mismatch")
	}
	for key, value := range expect {
		if got, ok := attrs[key]; !ok || got != value {
			return errors.New("appshot identity mismatch")
		}
	}
	for {
		token, err = d.Token()
		if err != nil {
			return errors.New("invalid appshot body")
		}
		switch token.(type) {
		case xml.CharData:
		case xml.EndElement:
			if _, err := d.Token(); err != io.EOF {
				return errors.New("trailing appshot content")
			}
			return nil
		default:
			return errors.New("appshot body must be text")
		}
	}
}

// ToolError returns an MCP tool error with a stable code and no captured content.
func ToolError(err error) *mcp.CallToolResult {
	code := ErrorCode(err)
	if code == "" {
		code = "tree_unavailable"
	}
	// Detailed native errors can include app/window content or filesystem paths.
	// Keep them out of tool results; the code identifies the failed operation.
	message := code + ": appshot capture failed"
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: message}}, StructuredContent: map[string]any{"error": map[string]string{"code": code, "message": message}}}
}

// ModelInput is a text or image input for a model client. ImageURL is a data URL
// formed only at this boundary, after validating the separate MCP image.
type ModelInput struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// ModelInputs converts an MCP attachment into text and an optional original-size
// image. It accepts the JSON text fallback when structured content is absent.
// Contexts larger than 1 MiB are rejected.
func ModelInputs(tool *mcp.CallToolResult) ([]ModelInput, error) {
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
	contextText, ok := tool.Content[1].(*mcp.TextContent)
	if !ok || contextText == nil {
		return nil, errors.New("appshot context must be text")
	}
	if err := validateContextSize(contextText.Text); err != nil {
		return nil, err
	}
	data := []byte(metadata.Text)
	var fallback any
	if err := decodeMetadata(data, &fallback); err != nil {
		return nil, fmt.Errorf("decode appshot metadata: %w", err)
	}
	if tool.StructuredContent != nil {
		structuredData, err := json.Marshal(tool.StructuredContent)
		if err != nil {
			return nil, err
		}
		var structured any
		if err := decodeMetadata(structuredData, &structured); err != nil {
			return nil, err
		}
		if !reflect.DeepEqual(structured, fallback) {
			return nil, errors.New("conflicting appshot metadata")
		}
	}
	var result Result
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("decode appshot metadata: %w", err)
	}
	if result.Version != 1 || result.AppshotID == "" || result.Context == "" {
		return nil, errors.New("invalid appshot metadata")
	}
	if err := validateContext(result); err != nil {
		return nil, err
	}
	if contextText.Text != result.Context {
		return nil, errors.New("conflicting appshot context")
	}
	var image *mcp.ImageContent
	if len(tool.Content) == 3 {
		var ok bool
		image, ok = tool.Content[2].(*mcp.ImageContent)
		if !ok || image == nil {
			return nil, errors.New("appshot image must be an image block")
		}
	}
	inputs := []ModelInput{{Type: "input_text", Text: result.Context}}
	if result.Image == nil {
		if image != nil {
			return nil, errors.New("image without appshot metadata")
		}
		return inputs, nil
	}
	if image == nil || image.MIMEType != "image/png" || result.Image.MIMEType != image.MIMEType || result.Image.Metadata.TargetWindow != result.Window.WindowID {
		return nil, errors.New("appshot image missing or mismatched")
	}
	if err := ValidatePNG(image.Data, &result.Image.Metadata); err != nil {
		return nil, err
	}
	if err := validateWindowImage(result.Window, &result.Image.Metadata); err != nil {
		return nil, err
	}
	inputs = append(inputs, ModelInput{Type: "input_image", ImageURL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(image.Data), Detail: "original"})
	return inputs, nil
}
