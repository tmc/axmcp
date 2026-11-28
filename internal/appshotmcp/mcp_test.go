package appshotmcp_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/appshot/testfixture"
	"github.com/tmc/axmcp/internal/appshotmcp"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/computeruse"
)

func wireFixture(t *testing.T) appshot.Result {
	t.Helper()
	png, metadata := testfixture.PNG(t)
	r, err := appshot.Build(computeruse.AppInfo{Name: "Example<&", BundleID: "com.example"}, computeruse.WindowInfo{WindowID: 7, Title: "Document", Width: 1, Height: 1, ScreenshotWidth: 2, ScreenshotHeight: 2}, appshot.ProcessStart{Seconds: 1}, []appshot.Node{{ElementNode: computeruse.ElementNode{ParentIndex: -1, Role: "AXWindow", Title: "Document"}}}, png, metadata, appshot.Options{}, time.Now(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestModelInputs(t *testing.T) {
	r := wireFixture(t)
	tool, err := appshotmcp.ToolResult(r)
	if err != nil {
		t.Fatal(err)
	}
	// Traverse an actual JSON wire encoding, including MCP content decoding.
	data, err := json.Marshal(tool)
	if err != nil {
		t.Fatal(err)
	}
	var wire mcp.CallToolResult
	if err := json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	for _, fallback := range []bool{false, true} {
		if fallback {
			wire.StructuredContent = nil
		}
		inputs, err := appshotmcp.ModelInputs(&wire)
		if err != nil || len(inputs) != 2 || inputs[0].Text != r.Context || inputs[1].Type != "input_image" || inputs[1].Detail != "original" {
			t.Fatalf("inputs=%+v err=%v", inputs, err)
		}
		pixels, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(inputs[1].ImageURL, "data:image/png;base64,"))
		if err != nil || !bytes.Equal(pixels, r.PNG) {
			t.Fatal("image bytes changed in transit")
		}
	}
	// Wire copies must not alias the original capture.
	tool.Content[2].(*mcp.ImageContent).Data[0] = 0
	if r.PNG[0] == 0 {
		t.Fatal("wire image aliases capture")
	}
}

func TestWireRejectsMismatchedPairs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*appshot.Result)
	}{
		{"window", func(r *appshot.Result) { r.Window.WindowID++ }},
		{"image name", func(r *appshot.Result) { r.Image.Name = "unrelated.png" }},
		{"body image spoof", func(r *appshot.Result) {
			r.Context = `<appshot app="Example&lt;&amp;" bundle-identifier="com.example" window-title="Document">` + ` image="` + r.Image.Name + `"</appshot>`
		}},
		{"missing image metadata", func(r *appshot.Result) { r.Image = nil; r.PNG = nil }},
		{"extra body markup", func(r *appshot.Result) { r.Context = strings.Replace(r.Context, "</appshot>", "<other/></appshot>", 1) }},
		{"changed pixels", func(r *appshot.Result) { r.PNG[0] = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := wireFixture(t)
			tc.change(&r)
			if _, err := appshotmcp.ToolResult(r); err == nil {
				t.Fatal("invalid capture reached tool client")
			}
		})
	}
	r := wireFixture(t)
	tool, err := appshotmcp.ToolResult(r)
	if err != nil {
		t.Fatal(err)
	}
	tool.Content = append(tool.Content, tool.Content[2])
	if _, err := appshotmcp.ModelInputs(tool); err == nil {
		t.Fatal("multiple image blocks accepted")
	}
}

func TestToolErrorOmitsCapturedContent(t *testing.T) {
	for _, err := range []error{appshot.NewError("permission_denied", errors.New("private title and pixels")), context.Canceled, context.DeadlineExceeded} {
		tool := appshotmcp.ToolError(err)
		data, _ := json.Marshal(tool)
		if !tool.IsError || len(tool.Content) != 1 || bytes.Contains(data, []byte("private")) || !bytes.Contains(data, []byte(appshot.ErrorCode(err))) {
			t.Fatalf("error output=%s", data)
		}
	}
}

func TestModelInputsRejectsConflictingContent(t *testing.T) {
	for _, mode := range []string{"metadata", "context", "duplicate metadata", "extra context", "missing context", "reordered blocks"} {
		for _, fallback := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fallback=%t", mode, fallback), func(t *testing.T) {
				shot := wireFixture(t)
				tool, err := appshotmcp.ToolResult(shot)
				if err != nil {
					t.Fatal(err)
				}
				switch mode {
				case "metadata":
					changed := shot
					changed.AppshotID = "other"
					data, err := json.Marshal(changed)
					if err != nil {
						t.Fatal(err)
					}
					tool.Content[0] = &mcp.TextContent{Text: string(data)}
				case "context":
					tool.Content[1] = &mcp.TextContent{Text: "conflicting-private-context"}
				case "duplicate metadata":
					tool.Content = append(tool.Content, tool.Content[0])
				case "extra context":
					tool.Content = append(tool.Content, &mcp.TextContent{Text: "extra-private-context"})
				case "missing context":
					tool.Content = append(tool.Content[:1], tool.Content[2:]...)
				case "reordered blocks":
					tool.Content[0], tool.Content[1] = tool.Content[1], tool.Content[0]
				}
				if fallback {
					tool.StructuredContent = nil
				}
				inputs, err := appshotmcp.ModelInputs(tool)
				if err == nil || len(inputs) != 0 {
					t.Fatalf("conflicting content accepted: mode=%s inputs=%+v error=%v", mode, inputs, err)
				}
			})
		}
	}
}

func TestModelInputsMetadataAgreement(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(fmt.Sprintf("conflict=%t", conflict), func(t *testing.T) {
			tool, err := appshotmcp.ToolResult(wireFixture(t))
			if err != nil {
				t.Fatal(err)
			}
			var metadata map[string]any
			if err := json.Unmarshal([]byte(tool.Content[0].(*mcp.TextContent).Text), &metadata); err != nil {
				t.Fatal(err)
			}
			if conflict {
				metadata["captured_at"] = "2000-01-01T00:00:00Z"
			}
			data, err := json.MarshalIndent(metadata, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			tool.Content[0] = &mcp.TextContent{Text: string(data)}
			inputs, err := appshotmcp.ModelInputs(tool)
			if conflict {
				if err == nil || len(inputs) != 0 {
					t.Fatal("accepted conflicting capture time")
				}
			} else if err != nil || len(inputs) != 2 {
				t.Fatalf("equivalent JSON rejected: %v", err)
			}
		})
	}
}

func TestModelInputsRejectsNilBlocks(t *testing.T) {
	now := time.Now()
	shot, err := appshot.Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, appshot.ProcessStart{}, []appshot.Node{{}}, nil, nil, appshot.Options{Image: "omit"}, now, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, index := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(index), func(t *testing.T) {
			tool, err := appshotmcp.ToolResult(shot)
			if err != nil {
				t.Fatal(err)
			}
			if index == 2 {
				tool.Content = append(tool.Content, (*mcp.ImageContent)(nil))
			} else {
				tool.Content[index] = (*mcp.TextContent)(nil)
			}
			if inputs, err := appshotmcp.ModelInputs(tool); err == nil || len(inputs) != 0 {
				t.Fatal("nil block accepted")
			}
		})
	}
}
