package core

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
)

// EncodeAttachment validates the capture and returns an independently owned wire copy.
func EncodeAttachment(result Result) (metadata any, fallback, context string, png []byte, err error) {
	if err := validateAttachment(result); err != nil {
		return nil, "", "", nil, err
	}
	data, err := json.Marshal(result)
	if err != nil {
		return nil, "", "", nil, err
	}
	// Decode a wire copy so clients cannot mutate the capture through metadata.
	if err := decodeMetadata(data, &metadata); err != nil {
		return nil, "", "", nil, err
	}
	return metadata, string(data), result.Context, bytes.Clone(result.PNG), nil
}

// validateAttachment checks capture identity and pixels.
func validateAttachment(result Result) error {
	if result.Version != 1 || result.Context == "" || result.AppshotID == "" {
		return NewError("tree_unavailable", errors.New("invalid attachment metadata"))
	}
	if err := validateContext(result); err != nil {
		if ErrorCode(err) == "" {
			err = NewError("tree_unavailable", err)
		}
		return err
	}
	return validateAttachmentImage(result)
}

func validateAttachmentImage(result Result) error {
	if result.Image == nil {
		if len(result.PNG) != 0 {
			return NewError("image_unavailable", errors.New("pixels without image metadata"))
		}
	} else {
		if result.Image.MIMEType != "image/png" || result.Image.Metadata.TargetWindow != result.Window.WindowID {
			return NewError("image_unavailable", errors.New("context image mismatch"))
		}
		if err := ValidatePNG(result.PNG, &result.Image.Metadata); err != nil {
			return err
		}
		if err := validateWindowImage(result.Window, &result.Image.Metadata); err != nil {
			return err
		}
	}
	return nil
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

// ModelInput is a text or image input for a model client. ImageURL is a data URL
// formed after validating the separate PNG attachment.
type ModelInput struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// BuildModelInputs validates a capture and builds text and any original-size image input.
func BuildModelInputs(result Result) ([]ModelInput, error) {
	if err := validateAttachment(result); err != nil {
		return nil, err
	}
	return modelInputs(result), nil
}

// DecodeModelInputs checks the metadata and context blocks before building model input.
func DecodeModelInputs(metadata, text string, structuredContent any, mimeType string, png []byte, hasImage, validImage bool) ([]ModelInput, error) {
	if err := validateContextSize(text); err != nil {
		return nil, err
	}
	data := []byte(metadata)
	var fallback any
	if err := decodeMetadata(data, &fallback); err != nil {
		return nil, fmt.Errorf("decode appshot metadata: %w", err)
	}
	if structuredContent != nil {
		structuredData, err := json.Marshal(structuredContent)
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
	if text != result.Context {
		return nil, errors.New("conflicting appshot context")
	}
	if hasImage && !validImage {
		return nil, errors.New("appshot image must be an image block")
	}
	if result.Image == nil && hasImage {
		return nil, errors.New("image without appshot metadata")
	}
	if result.Image != nil && (!hasImage || mimeType != "image/png" || result.Image.MIMEType != mimeType || result.Image.Metadata.TargetWindow != result.Window.WindowID) {
		return nil, errors.New("appshot image missing or mismatched")
	}
	result.PNG = png
	if err := validateAttachmentImage(result); err != nil {
		return nil, err
	}
	return modelInputs(result), nil
}

func modelInputs(result Result) []ModelInput {
	inputs := []ModelInput{{Type: "input_text", Text: result.Context}}
	if result.Image != nil {
		inputs = append(inputs, ModelInput{
			Type: "input_image", ImageURL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(result.PNG), Detail: "original",
		})
	}
	return inputs
}
