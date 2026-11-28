package appshotmcp_test

import (
	"fmt"

	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/appshotmcp"
	"github.com/tmc/axmcp/internal/computeruse"
)

func ExampleToolResult() {
	r := appshot.Result{Version: 1, AppshotID: "example", App: computeruse.AppInfo{Name: "Example", BundleID: "com.example"}, Context: "<appshot app=\"Example\" bundle-identifier=\"com.example\">\n[0] AXWindow\n</appshot>"}
	tool, err := appshotmcp.ToolResult(r)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(len(tool.Content))
	// Output: 2
}

func ExampleModelInputs() {
	r := appshot.Result{Version: 1, AppshotID: "example", App: computeruse.AppInfo{Name: "Example", BundleID: "com.example"}, Context: "<appshot app=\"Example\" bundle-identifier=\"com.example\">\n[0] AXWindow\n</appshot>"}
	tool, err := appshotmcp.ToolResult(r)
	if err != nil {
		fmt.Println(err)
		return
	}
	inputs, err := appshotmcp.ModelInputs(tool)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(inputs[0].Type)
	// Output: input_text
}

func ExampleToolError() {
	tool := appshotmcp.ToolError(appshot.NewError("permission_denied", fmt.Errorf("accessibility revoked")))
	fmt.Println(tool.IsError)
	// Output: true
}
