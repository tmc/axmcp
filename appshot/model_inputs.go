package appshot

import "github.com/tmc/axmcp/internal/appshot/core"

// ModelInput contains either text or an image data URL for a model client.
type ModelInput struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// ModelInputs validates a capture and returns its context as an input_text item
// followed, when available, by an input_image item containing the PNG.
func ModelInputs(result Result) ([]ModelInput, error) {
	inputs, err := core.BuildModelInputs(coreResult(result))
	if err != nil {
		return nil, translateError(err)
	}
	out := make([]ModelInput, len(inputs))
	for i, input := range inputs {
		out[i] = ModelInput(input)
	}
	return out, nil
}
