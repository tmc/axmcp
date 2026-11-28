package core

import (
	"strings"
	"testing"
)

func TestMetadataObjectScopes(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		want        bool
	}{
		{"value equals key", `{"name":"name","next":"name"}`, true},
		{"sibling objects", `{"items":[{"name":"a"},{"name":"b"}],"name":"c"}`, true},
		{"nested same name", `{"name":{"name":null},"items":["items",{},[]]}`, true},
		{"array duplicate", `{"items":[{"name":1,"name":2}]}`, false},
		{"escaped duplicate", `{"n\u0061me":null,"name":null}`, false},
		{"trailing object", `{} {}`, false},
		{"truncated array", `{"items":[`, false},
		{"excess depth", strings.Repeat("[", 10001) + "0" + strings.Repeat("]", 10001), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got any
			err := decodeMetadata([]byte(tc.input), &got)
			if (err == nil) != tc.want {
				t.Fatalf("decode error=%v, want valid=%t", err, tc.want)
			}
		})
	}
}
