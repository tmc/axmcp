package appshot_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/computeruse"
)

func ExampleBuild() {
	nodes := []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}
	now := time.Unix(0, 0)
	r, err := appshot.Build(computeruse.AppInfo{Name: "Example"}, computeruse.WindowInfo{WindowID: 1}, appshot.ProcessStart{}, nodes, nil, nil, appshot.Options{Image: "omit"}, now, now)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(r.Version, r.Tree.NodeCount)
	// Output: 1 1
}

func ExampleWriteContext() {
	var text strings.Builder
	if err := appshot.WriteContext(&text, appshot.Result{Context: "captured context"}); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(text.String())
	// Output: captured context
}

func ExampleExport() {
	dir, err := exampleWorkspace("appshot-example-")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer os.RemoveAll(dir)
	r := appshot.Result{Version: 1, AppshotID: "example", App: computeruse.AppInfo{Name: "Example", BundleID: "com.example"}, Context: "<appshot app=\"Example\" bundle-identifier=\"com.example\">\n[0] AXWindow\n</appshot>"}
	if err := appshot.Export(context.Background(), filepath.Join(dir, "capture"), r); err != nil {
		fmt.Println(err)
		return
	}
	data, err := os.ReadFile(filepath.Join(dir, "capture", "context.txt"))
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(string(data) == r.Context)
	// Output: true
}

func ExampleValidatePNG() {
	err := appshot.ValidatePNG([]byte("not a PNG"), nil)
	fmt.Println(appshot.ErrorCode(err))
	// Output: image_unavailable
}

func ExampleResult_ScreenRecordingRequired() {
	fmt.Println((appshot.Result{}).ScreenRecordingRequired())
	fmt.Println((appshot.Result{Image: &appshot.ImageInfo{}}).ScreenRecordingRequired())
	// Output:
	// false
	// true
}

func ExampleExportChecked() {
	dir, err := exampleWorkspace("appshot-check-example-")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer os.RemoveAll(dir)
	r := appshot.Result{Version: 1, AppshotID: "example", App: computeruse.AppInfo{Name: "Example", BundleID: "com.example"}, Context: "<appshot app=\"Example\" bundle-identifier=\"com.example\">\n[0] AXWindow\n</appshot>"}
	err = appshot.ExportChecked(context.Background(), filepath.Join(dir, "capture"), r, func(context.Context) error {
		return appshot.NewError("permission_denied", fmt.Errorf("access revoked"))
	})
	fmt.Println(appshot.ErrorCode(err))
	// Output: permission_denied
}

func ExampleToolResult() {
	r := appshot.Result{Version: 1, AppshotID: "example", App: computeruse.AppInfo{Name: "Example", BundleID: "com.example"}, Context: "<appshot app=\"Example\" bundle-identifier=\"com.example\">\n[0] AXWindow\n</appshot>"}
	tool, err := appshot.ToolResult(r)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(len(tool.Content))
	// Output: 2
}

func ExampleModelInputs() {
	r := appshot.Result{Version: 1, AppshotID: "example", App: computeruse.AppInfo{Name: "Example", BundleID: "com.example"}, Context: "<appshot app=\"Example\" bundle-identifier=\"com.example\">\n[0] AXWindow\n</appshot>"}
	tool, err := appshot.ToolResult(r)
	if err != nil {
		fmt.Println(err)
		return
	}
	inputs, err := appshot.ModelInputs(tool)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(inputs[0].Type)
	// Output: input_text
}

func ExampleToolError() {
	tool := appshot.ToolError(appshot.NewError("permission_denied", fmt.Errorf("accessibility revoked")))
	fmt.Println(tool.IsError)
	// Output: true
}

func ExampleArgumentFields() {
	fields, err := appshot.ArgumentFields([]byte(`{"image":"omit"}`))
	fmt.Println(string(fields["image"]), err)
	// Output: "omit" <nil>
}

// exampleWorkspace creates a private directory; the example removes it after use.
func exampleWorkspace(pattern string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	base := filepath.Join(home, "tmp", "axmcp", time.Now().Format("20060102")+"-tests")
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	return os.MkdirTemp(base, pattern)
}
