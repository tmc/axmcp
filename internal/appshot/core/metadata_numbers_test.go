package core

import (
	"encoding/json"
	"testing"
)

func TestDecodeMetadataPreservesNumberTokens(t *testing.T) {
	for _, token := range []string{"9007199254740993", "1e999999999999999999999999999999999999999999999999999999999999"} {
		t.Run(token, func(t *testing.T) {
			var value any
			if err := decodeMetadata([]byte(`{"number":`+token+`}`), &value); err != nil {
				t.Fatal(err)
			}
			object, ok := value.(map[string]any)
			if !ok {
				t.Fatalf("decoded metadata type=%T", value)
			}
			number, ok := object["number"].(json.Number)
			if !ok || string(number) != token {
				t.Fatalf("number token changed: got=%v (%T), want=%s", object["number"], object["number"], token)
			}
		})
	}
}
