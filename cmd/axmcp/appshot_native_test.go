package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
	"github.com/tmc/axmcp/internal/ui"
)

func TestAppshotNativeAXDenial(t *testing.T) {
	if os.Getenv("AXMCP_APPSHOT_DENIED_TEST") != "1" {
		t.Skip("fresh denied test bundle not requested")
	}
	bundleID := os.Getenv("AXMCP_APPSHOT_DENIED_BUNDLE")
	if bundleID == "" || ui.IsTrusted() {
		t.Fatal("fresh test host identity or AX denial unavailable")
	}
	selector := strconv.Itoa(os.Getpid())
	apps, err := appstate.ListApps(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, app := range apps {
		if app.PID == os.Getpid() && app.BundleID == bundleID {
			found = true
		}
	}
	if !found {
		t.Fatal("signed host is not the expected running app")
	}
	server := mcp.NewServer(&mcp.Implementation{Name: "denied-appshot-host", Version: "1"}, nil)
	registerAXAppshot(server)
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(t.Context(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "denied-appshot-client", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	for _, policy := range []string{"omit", "auto", "required"} {
		t.Run("MCP/"+policy, func(t *testing.T) {
			out, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "ax_appshot", Arguments: map[string]any{"app": selector, "window_id": 1, "image": policy}})
			if err != nil || out == nil || !out.IsError || len(out.Content) != 1 {
				t.Fatalf("AX denial response=%+v err=%v", out, err)
			}
			text, ok := out.Content[0].(*mcp.TextContent)
			if !ok || text.Text != "permission_denied: appshot capture failed" {
				t.Fatal("AX denial returned captured content or unexpected error")
			}
			data, err := json.Marshal(out.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			var metadata map[string]json.RawMessage
			if err := json.Unmarshal(data, &metadata); err != nil || len(metadata) != 1 || metadata["error"] == nil {
				t.Fatalf("denial returned capture metadata: %s", data)
			}
			var detail struct{ Code, Message string }
			if err := json.Unmarshal(metadata["error"], &detail); err != nil || detail.Code != "permission_denied" || detail.Message != text.Text {
				t.Fatalf("denial returned conflicting error metadata: %s", data)
			}
		})
		for _, export := range []bool{false, true} {
			name := "CLI stdout/"
			if export {
				name = "CLI export/"
			}
			t.Run(name+policy, func(t *testing.T) {
				home, err := os.UserHomeDir()
				if err != nil {
					t.Fatal(err)
				}
				parent, err := os.MkdirTemp(filepath.Join(home, "tmp"), "appshot-native-denial-")
				if err != nil {
					t.Fatal(err)
				}
				defer os.RemoveAll(parent)
				args := []string{"--app", selector, "--window-id", "1", "--image", policy}
				if export {
					args = append(args, "--output", filepath.Join(parent, "capture"))
				}
				var stdout, stderr bytes.Buffer
				err = runAppshotCLI(t.Context(), args, &stdout, &stderr)
				if appshot.ErrorCode(err) != "permission_denied" || stdout.Len() != 0 {
					t.Fatalf("CLI denial code=%q stdout bytes=%d", appshot.ErrorCode(err), stdout.Len())
				}
				entries, err := os.ReadDir(parent)
				if err != nil || len(entries) != 0 {
					t.Fatalf("CLI denial left files: entries=%v err=%v", entries, err)
				}
			})
		}
	}
}
