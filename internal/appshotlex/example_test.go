package appshotlex_test

import (
	"fmt"
	"github.com/tmc/axmcp/internal/appshotlex"
)

func Example() {
	n := appshotlex.NativeNode{State: appshotlex.NativeState{Context: 2, Kind: 8, Enabled: true, RoleDescription: appshotlex.Text{Present: true}}}
	row, err := appshotlex.Row(n)
	fmt.Println(row, err)
	// Output: row <nil>
}
func ExampleCandidates() {
	p, err := appshotlex.Candidates(appshotlex.NativeState{Context: 2, Title: appshotlex.Text{Value: "Hello", Present: true}}, false)
	fmt.Println(p[0].Text, err)
	// Output: Hello <nil>
}
func ExampleValidateState() {
	fmt.Println(appshotlex.ValidateState(appshotlex.NativeState{Context: 2}))
	// Output: <nil>
}
func ExampleValidate() {
	fmt.Println(appshotlex.Validate(appshotlex.NativeNode{State: appshotlex.NativeState{Context: 2}}))
	// Output: <nil>
}
func ExampleRow() {
	row, err := appshotlex.Row(appshotlex.NativeNode{State: appshotlex.NativeState{Context: 2, Kind: 8, RoleDescription: appshotlex.Text{Present: true}}})
	fmt.Println(row, err)
	// Output: row <nil>
}

func ExampleErrInvalid() {
	err := appshotlex.ValidateState(appshotlex.NativeState{Context: 3})
	fmt.Println(err == appshotlex.ErrInvalid)
	// Output: true
}
