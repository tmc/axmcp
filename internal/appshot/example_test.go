package appshot_test

import (
	"fmt"
	"github.com/tmc/axmcp/internal/appshot"
)

func Example() {
	options, err := (appshot.Options{Image: "omit"}).Normalize()
	if err != nil {
		panic(err)
	}
	fmt.Println(options.Image, options.MaxNodes)
	// Output: omit 2000
}

func ExampleOptions_Normalize() {
	o, _ := (appshot.Options{}).Normalize()
	fmt.Println(o.Image, o.TimeoutMS)
	// Output: auto 30000
}

func ExampleErrorCode() {
	fmt.Println(appshot.ErrorCode(appshot.NewError("tree_unavailable", fmt.Errorf("empty tree"))))
	// Output: tree_unavailable
}

func ExampleNewError() {
	fmt.Println(appshot.NewError("window_not_found", fmt.Errorf("window closed")))
	// Output: window_not_found: window closed
}
