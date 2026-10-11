package appshot

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// decodeMetadata preserves numeric tokens and rejects duplicate decoded names.
// Decode first enforces JSON syntax and its nesting limit before traversal.
func decodeMetadata(data []byte, value *any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(value); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing appshot metadata")
	}
	d = json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	return uniqueMetadataValue(d)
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
