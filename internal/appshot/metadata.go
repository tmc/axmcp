package appshot

import (
	"bytes"
	"encoding/json"
	"errors"
)

// decodeMetadata rejects duplicate decoded names in each object scope.
// Unmarshal first enforces JSON syntax and its nesting limit before traversal.
func decodeMetadata(data []byte, value *any) error {
	if err := json.Unmarshal(data, value); err != nil {
		return err
	}
	return uniqueMetadataValue(json.NewDecoder(bytes.NewReader(data)))
}

func uniqueMetadataValue(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		names := make(map[string]bool)
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			name, ok := key.(string)
			if !ok {
				return errors.New("invalid appshot metadata member")
			}
			if names[name] {
				return errors.New("duplicate appshot metadata member")
			}
			names[name] = true
			if err := uniqueMetadataValue(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
	case json.Delim('['):
		for d.More() {
			if err := uniqueMetadataValue(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
	}
	return err
}
