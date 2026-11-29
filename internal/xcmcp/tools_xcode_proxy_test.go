package xcmcp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestShouldAttemptXcodeBridge(t *testing.T) {
	tests := []struct {
		name            string
		mcpXcodePID     string
		hasRunningXcode bool
		want            bool
	}{
		{
			name:        "explicit xcode pid",
			mcpXcodePID: "1234",
			want:        true,
		},
		{
			name:            "running xcode",
			hasRunningXcode: true,
			want:            true,
		},
		{
			name: "no xcode available",
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldAttemptXcodeBridge(tt.mcpXcodePID, tt.hasRunningXcode)
			if got != tt.want {
				t.Fatalf("shouldAttemptXcodeBridge(%q, %t) = %t, want %t", tt.mcpXcodePID, tt.hasRunningXcode, got, tt.want)
			}
		})
	}
}

func TestBuildErrorPollerStartsOnlyWithSubscriber(t *testing.T) {
	poller := newBuildErrorPoller("xcmcp://xcode/build-errors")
	poller.interval = time.Hour
	poller.fetch = func(context.Context, *xcodeProxy) (string, error) {
		return "", errors.New("unexpected fetch")
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0.0.0"}, nil)
	poller.bind(server, &xcodeProxy{})
	if poller.isRunning() {
		t.Fatal("poller started without subscribers")
	}

	req := &mcp.SubscribeRequest{Params: &mcp.SubscribeParams{URI: poller.uri}}
	if err := poller.subscribe(context.Background(), req); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if !poller.isRunning() {
		t.Fatal("poller did not start after subscription")
	}

	unreq := &mcp.UnsubscribeRequest{Params: &mcp.UnsubscribeParams{URI: poller.uri}}
	if err := poller.unsubscribe(context.Background(), unreq); err != nil {
		t.Fatalf("unsubscribe: %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for poller.isRunning() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if poller.isRunning() {
		t.Fatal("poller did not stop after last unsubscribe")
	}
}

func TestBuildErrorPollerRejectsOtherResources(t *testing.T) {
	poller := newBuildErrorPoller("xcmcp://xcode/build-errors")

	err := poller.subscribe(context.Background(), &mcp.SubscribeRequest{
		Params: &mcp.SubscribeParams{URI: "xcmcp://project"},
	})
	if err == nil {
		t.Fatal("subscribe to unrelated resource succeeded")
	}

	err = poller.unsubscribe(context.Background(), &mcp.UnsubscribeRequest{
		Params: &mcp.UnsubscribeParams{URI: "xcmcp://project"},
	})
	if err == nil {
		t.Fatal("unsubscribe from unrelated resource succeeded")
	}
}

func TestBuildErrorPollerStopsWhenSessionCloses(t *testing.T) {
	poller := newBuildErrorPoller("xcmcp://xcode/build-errors")
	poller.interval = time.Hour
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0.0.0"}, nil)
	poller.bind(server, &xcodeProxy{})

	req := &mcp.SubscribeRequest{Params: &mcp.SubscribeParams{URI: poller.uri}}
	if err := poller.subscribe(context.Background(), req); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if !poller.isRunning() {
		t.Fatal("poller did not start after subscription")
	}

	poller.sessionClosed(req.Session)

	deadline := time.Now().Add(time.Second)
	for poller.isRunning() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if poller.isRunning() {
		t.Fatal("poller did not stop after session close")
	}
}

type stubBuildErrorsBridge struct {
	windows     *mcp.CallToolResult
	windowsErr  error
	gotTabID    string
	buildLogRes *mcp.CallToolResult
}

func (s *stubBuildErrorsBridge) callTool(_ context.Context, name string, args map[string]any) (*mcp.CallToolResult, error) {
	switch name {
	case "XcodeListWindows":
		return s.windows, s.windowsErr
	case "GetBuildLog":
		if v, ok := args["tabIdentifier"].(string); ok {
			s.gotTabID = v
		}
		return s.buildLogRes, nil
	default:
		return nil, errors.New("unexpected tool: " + name)
	}
}

func TestFetchBuildErrorsInfersTabIdentifier(t *testing.T) {
	t.Run("uses inferred tab identifier", func(t *testing.T) {
		bridge := &stubBuildErrorsBridge{
			windows: &mcp.CallToolResult{
				StructuredContent: map[string]any{
					"windows": []any{
						map[string]any{"tabIdentifier": "windowtab3"},
					},
				},
			},
			buildLogRes: &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: `{"errors":[]}`}},
			},
		}
		got, err := fetchBuildErrorsFromBridge(context.Background(), bridge)
		if err != nil {
			t.Fatalf("fetchBuildErrorsFromBridge: %v", err)
		}
		if bridge.gotTabID != "windowtab3" {
			t.Fatalf("GetBuildLog tabIdentifier = %q, want windowtab3", bridge.gotTabID)
		}
		if got != `{"errors":[]}` {
			t.Fatalf("result = %q, want {\"errors\":[]}", got)
		}
	})

	t.Run("falls back to windowtab1 when windows empty", func(t *testing.T) {
		bridge := &stubBuildErrorsBridge{
			windows: &mcp.CallToolResult{
				StructuredContent: map[string]any{"windows": []any{}},
			},
			buildLogRes: &mcp.CallToolResult{
				Content: []mcp.Content{&mcp.TextContent{Text: `{"errors":["boom"]}`}},
			},
		}
		if _, err := fetchBuildErrorsFromBridge(context.Background(), bridge); err != nil {
			t.Fatalf("fetchBuildErrorsFromBridge: %v", err)
		}
		if bridge.gotTabID != "windowtab1" {
			t.Fatalf("GetBuildLog tabIdentifier = %q, want windowtab1 fallback", bridge.gotTabID)
		}
	})
}

func TestHeadlessMCPServerDetection(t *testing.T) {
	if !parseHeadlessMCPServerRunning([]byte(`{"openWorkspaces":[],"running":true}`)) {
		t.Fatal("expected running=true to parse as true")
	}
	if parseHeadlessMCPServerRunning([]byte(`{"openWorkspaces":[],"running":false}`)) {
		t.Fatal("expected running=false to parse as false")
	}
	if parseHeadlessMCPServerRunning([]byte(`not json`)) {
		t.Fatal("expected invalid JSON to parse as false")
	}

	prevGUI := hasRunningXcodeProcess
	prevHeadless := hasRunningHeadlessMCPServer
	t.Cleanup(func() {
		hasRunningXcodeProcess = prevGUI
		hasRunningHeadlessMCPServer = prevHeadless
	})

	t.Setenv("MCP_XCODE_PID", "")
	hasRunningXcodeProcess = func() bool { return false }
	hasRunningHeadlessMCPServer = func() bool { return true }

	if !xcodeBridgeAvailable() {
		t.Fatal("xcodeBridgeAvailable() = false when headless mcp-server is running, want true")
	}
	if needsXcodeAutoAllowDialog() {
		t.Fatal("needsXcodeAutoAllowDialog() = true when headless mcp-server is running without MCP_XCODE_PID, want false")
	}
}

func TestAlwaysLoadMetadataPreserved(t *testing.T) {
	s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0.0.0"}, nil)
	registerDiscoverProjects(s)
	registerBuild(s)
	registerTest(s)

	proxy := newLazyXcodeProxy()
	registerCachedXcodeTools(s, proxy, "", []*mcp.Tool{
		{
			Meta:        mcp.Meta{"anthropic/alwaysLoad": true},
			Name:        "BuildProject",
			Description: "Build project",
			InputSchema: map[string]any{"type": "object"},
		},
	})

	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	ss, err := s.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	gotMeta := map[string]any{}
	for _, tool := range res.Tools {
		if tool.Meta != nil {
			gotMeta[tool.Name] = tool.Meta["anthropic/alwaysLoad"]
		}
	}
	for _, name := range []string{"discover_projects", "build", "test", "BuildProject"} {
		if gotMeta[name] != true {
			t.Errorf("tool %q _meta[anthropic/alwaysLoad] = %v, want true", name, gotMeta[name])
		}
	}
}
