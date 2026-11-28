package appshot_test

import (
	"fmt"
	"os"

	"github.com/tmc/axmcp/appshot"
)

func Example() {
	opts, err := (appshot.Options{Image: appshot.ImageOmit}).Normalize()
	if err != nil {
		return
	}
	fmt.Println(opts.Image, opts.TimeoutMS)
	// Output: omit 30000
}

func ExampleWriteContext() {
	result := appshot.Result{
		Context: `<appshot app="TextEdit" bundle-identifier="com.apple.TextEdit">TextEdit</appshot>`,
	}
	if err := appshot.WriteContext(os.Stdout, result); err != nil {
		return
	}
	// Output: <appshot app="TextEdit" bundle-identifier="com.apple.TextEdit">TextEdit</appshot>
}

func ExampleModelInputs() {
	result := appshot.Result{
		Version:   1,
		AppshotID: "example",
		App:       appshot.AppInfo{Name: "TextEdit", BundleID: "com.apple.TextEdit"},
		Context:   `<appshot app="TextEdit" bundle-identifier="com.apple.TextEdit">TextEdit</appshot>`,
	}
	inputs, err := appshot.ModelInputs(result)
	if err != nil {
		return
	}
	fmt.Println(inputs[0].Type)
	// Output: input_text
}
