package appshot

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// ArgumentFields decodes one tool argument object, rejecting duplicate names and
// null values before field-presence checks. Names use decoded JSON spelling.
func ArgumentFields(data []byte) (map[string]json.RawMessage, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	if token != json.Delim('{') {
		return nil, errors.New("arguments must be an object")
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		token, err := d.Token()
		if err != nil {
			return nil, err
		}
		name, ok := token.(string)
		if !ok {
			return nil, errors.New("invalid argument name")
		}
		if _, present := fields[name]; present {
			return nil, errors.New("duplicate argument")
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, err
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, errors.New("null argument")
		}
		fields[name] = value
	}
	if _, err := d.Token(); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("invalid arguments")
	}
	return fields, nil
}
