package appshot

import "testing"

func TestArgumentFields(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		valid       bool
	}{
		{"empty", `{}`, true},
		{"escaped name", `{"max_\u006eodes":10}`, true},
		{"duplicate", `{"image":"omit","image":"omit"}`, false},
		{"escaped duplicate", `{"max_nodes":0,"max_\u006eodes":10}`, false},
		{"null", `{"image":null}`, false},
		{"array", `[]`, false},
		{"null object", `null`, false},
		{"trailing", `{} {}`, false},
		{"unfinished", `{"image":"omit"`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields, err := ArgumentFields([]byte(tc.input))
			if (err == nil) != tc.valid {
				t.Fatalf("fields=%v error=%v valid=%t", fields, err, tc.valid)
			}
			if !tc.valid && fields != nil {
				t.Fatal("invalid arguments returned fields")
			}
			if tc.name == "escaped name" && string(fields["max_nodes"]) != "10" {
				t.Fatal("escaped name not decoded")
			}
		})
	}
}
