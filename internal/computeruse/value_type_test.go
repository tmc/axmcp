package computeruse

import (
	"encoding/json"
	"fmt"
	"testing"
)

func ExampleValueType() {
	legacy := ValueType{}
	absent := ValueType{Known: true}
	present := ValueType{Known: true, Present: true, Name: "string"}
	fmt.Println(legacy.Known, absent.Known, absent.Present, present.Name)
	// Output: false true false string
}

func TestValueTypeJSON(t *testing.T) {
	type node struct {
		Type ValueType `json:"value_type,omitzero"`
	}
	for _, tt := range []struct {
		name  string
		value ValueType
		want  string
	}{
		{"legacy", ValueType{}, `{}`},
		{"absent", ValueType{Known: true}, `{"value_type":{"known":true,"present":false}}`},
		{"present empty", ValueType{Known: true, Present: true}, `{"value_type":{"known":true,"present":true}}`},
		{"string", ValueType{Name: "string", Known: true, Present: true}, `{"value_type":{"name":"string","known":true,"present":true}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(node{tt.value})
			if err != nil || string(data) != tt.want {
				t.Fatalf("JSON=%s err=%v", data, err)
			}
			var decoded node
			if err := json.Unmarshal(data, &decoded); err != nil || decoded.Type != tt.value {
				t.Fatalf("decoded=%+v err=%v", decoded, err)
			}
		})
	}
}
