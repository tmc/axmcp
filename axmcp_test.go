package axmcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"github.com/tmc/axmcp"
)

func TestResolveTools(t *testing.T) {
	tests := []struct {
		name    string
		opts    []axmcp.ToolOption
		want    []axmcp.Tool
		wantErr bool
	}{
		{
			name: "default all",
			want: axmcp.AllTools(),
		},
		{
			name: "single group",
			opts: []axmcp.ToolOption{axmcp.WithGroups(axmcp.GroupCapture)},
			want: []axmcp.Tool{axmcp.ToolScreenshot, axmcp.ToolAppshot, axmcp.ToolActionScreenshot},
		},
		{
			name: "groups and tools deduplicated with exclude",
			opts: []axmcp.ToolOption{
				axmcp.WithGroups(axmcp.GroupMenu),
				axmcp.WithTools(axmcp.ToolMenuRead, axmcp.ToolApps),
				axmcp.WithExcludeTools(axmcp.ToolMenu),
			},
			want: []axmcp.Tool{axmcp.ToolMenuRead, axmcp.ToolApps},
		},
		{
			name:    "unknown tool",
			opts:    []axmcp.ToolOption{axmcp.WithTools("ax_nope")},
			wantErr: true,
		},
		{
			name:    "unknown group",
			opts:    []axmcp.ToolOption{axmcp.WithGroups("nope")},
			wantErr: true,
		},
		{
			name:    "unknown exclude",
			opts:    []axmcp.ToolOption{axmcp.WithExcludeTools("ax_nope")},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := axmcp.ResolveTools(tt.opts...)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ResolveTools() err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && !slices.Equal(got, tt.want) {
				t.Fatalf("ResolveTools() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRegisterToolsSubsetOverMCP(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "embed-test", Version: "0.0.1"}, nil)
	err := axmcp.RegisterTools(server,
		axmcp.WithTools(axmcp.ToolApps, axmcp.ToolTree, axmcp.ToolFind),
	)
	if err != nil {
		t.Fatalf("RegisterTools: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	defer clientSession.Close()

	res, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	want := []string{"ax_apps", "ax_find", "ax_tree"}
	if !slices.Equal(names, want) {
		t.Fatalf("registered MCP tools = %v, want %v", names, want)
	}
}

func TestRegisterAllToolsOverMCP(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "all-test", Version: "0.0.1"}, nil)
	if err := axmcp.RegisterTools(server); err != nil {
		t.Fatalf("RegisterTools: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	defer clientSession.Close()

	res, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(res.Tools) != len(axmcp.AllTools()) {
		t.Fatalf("registered %d MCP tools, want %d", len(res.Tools), len(axmcp.AllTools()))
	}
}

func TestRegisterToolsNilServer(t *testing.T) {
	if err := axmcp.RegisterTools(nil); err == nil {
		t.Fatal("RegisterTools(nil) = nil, want error")
	}
}

func TestEmbedCLICommands(t *testing.T) {
	host := &cobra.Command{Use: "mycli"}
	sub, err := axmcp.NewCommand(
		axmcp.WithUse("ax"),
		axmcp.WithCommands(axmcp.CommandApps, axmcp.CommandTree, axmcp.CommandAppshot),
	)
	if err != nil {
		t.Fatalf("NewCommand: %v", err)
	}
	host.AddCommand(sub)

	if sub.Name() != "ax" {
		t.Fatalf("sub.Name() = %q, want %q", sub.Name(), "ax")
	}
	var names []string
	for _, c := range sub.Commands() {
		names = append(names, c.Name())
	}
	want := []string{"apps", "appshot", "tree"}
	if !slices.Equal(names, want) {
		t.Fatalf("subcommands = %v, want %v", names, want)
	}
}

func TestResolveCommandsErrors(t *testing.T) {
	if _, err := axmcp.ResolveCommands(axmcp.WithCommands("bogus")); err == nil {
		t.Fatal("ResolveCommands(bogus) = nil, want error")
	}
	if _, err := axmcp.ResolveCommands(axmcp.WithExcludeCommands("bogus")); err == nil {
		t.Fatal("ResolveCommands(exclude bogus) = nil, want error")
	}
}

func TestEmbedCLICommandSetOut(t *testing.T) {
	host := &cobra.Command{Use: "mycli"}
	sub, err := axmcp.NewCommand(
		axmcp.WithUse("ax"),
		axmcp.WithCommands(axmcp.CommandPermissions),
	)
	if err != nil {
		t.Fatalf("NewCommand: %v", err)
	}
	host.AddCommand(sub)

	var out, errOut bytes.Buffer
	host.SetOut(&out)
	host.SetErr(&errOut)
	host.SetArgs([]string{"ax", "permissions", "status"})

	if err := host.Execute(); err != nil {
		t.Fatalf("Execute() err = %v (stderr=%q)", err, errOut.String())
	}
	if out.Len() == 0 {
		t.Fatal("captured stdout is empty, want JSON output")
	}
	var payload map[string]any
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("captured output is not valid JSON: %v\noutput: %q", err, out.String())
	}
}

func TestEmbedCLICommandPreservesHostPersistentPreRun(t *testing.T) {
	var hostPreRunCalled bool
	host := &cobra.Command{
		Use: "mycli",
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			hostPreRunCalled = true
		},
	}
	sub, err := axmcp.NewCommand(
		axmcp.WithUse("ax"),
		axmcp.WithCommands(axmcp.CommandPermissions),
	)
	if err != nil {
		t.Fatalf("NewCommand: %v", err)
	}
	if sub.PersistentPreRun != nil || sub.PersistentPreRunE != nil {
		t.Fatal("NewCommand set PersistentPreRun/PersistentPreRunE, which shadows host hooks")
	}
	host.AddCommand(sub)

	var out, errOut bytes.Buffer
	host.SetOut(&out)
	host.SetErr(&errOut)
	host.SetArgs([]string{"ax", "permissions", "status", "--visibility=false"})

	if err := host.Execute(); err != nil {
		t.Fatalf("Execute() err = %v (stderr=%q)", err, errOut.String())
	}
	if !hostPreRunCalled {
		t.Fatal("host PersistentPreRun was not called")
	}
}

func TestRegisterToolsAlwaysLoadMeta(t *testing.T) {
	server := mcp.NewServer(&mcp.Implementation{Name: "always-load-test", Version: "0.0.1"}, nil)
	if err := axmcp.RegisterTools(server); err != nil {
		t.Fatalf("RegisterTools: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	defer serverSession.Close()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	defer clientSession.Close()

	res, err := clientSession.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}

	var got, gotReadOnly []string
	for _, tool := range res.Tools {
		if tool.Meta != nil && tool.Meta["anthropic/alwaysLoad"] == true {
			got = append(got, tool.Name)
		}
		if tool.Annotations != nil && tool.Annotations.ReadOnlyHint {
			gotReadOnly = append(gotReadOnly, tool.Name)
		}
	}
	slices.Sort(got)
	want := []string{"ax_apps", "ax_appshot", "ax_click", "ax_find", "ax_snapshot", "ax_type"}
	if !slices.Equal(got, want) {
		t.Fatalf("anthropic/alwaysLoad tools = %v, want %v", got, want)
	}
	slices.Sort(gotReadOnly)
	wantReadOnly := []string{
		"ax_apps", "ax_appshot", "ax_find", "ax_focus", "ax_list_windows",
		"ax_menu_read", "ax_ocr", "ax_ocr_diff", "ax_screenshot", "ax_snapshot", "ax_tree",
	}
	if !slices.Equal(gotReadOnly, wantReadOnly) {
		t.Fatalf("ReadOnlyHint tools = %v, want %v", gotReadOnly, wantReadOnly)
	}
}
