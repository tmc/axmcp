package xcmcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSkillsTransportListAndGet(t *testing.T) {
	ctx := context.Background()

	// Test skills/list and skills/get over SkillsTransport wrapping InMemoryTransport.
	serverT, clientT := mcp.NewInMemoryTransports()
	wrappedServerT := SkillsTransport(serverT)

	srvConn, err := wrappedServerT.Connect(ctx)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	t.Cleanup(func() { _ = srvConn.Close() })

	cliConn, err := clientT.Connect(ctx)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { _ = cliConn.Close() })

	// Pump server Read in background; SkillsTransport answers skills/* directly.
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			if _, err := srvConn.Read(ctx); err != nil {
				return
			}
		}
	}()

	call := func(id string, method string, params any) *jsonrpc.Response {
		t.Helper()
		var raw json.RawMessage
		if params != nil {
			b, err := json.Marshal(params)
			if err != nil {
				t.Fatalf("marshal params: %v", err)
			}
			raw = b
		}
		reqID, err := jsonrpc.MakeID(id)
		if err != nil {
			t.Fatalf("MakeID: %v", err)
		}
		if err := cliConn.Write(ctx, &jsonrpc.Request{
			ID:     reqID,
			Method: method,
			Params: raw,
		}); err != nil {
			t.Fatalf("write %s: %v", method, err)
		}
		msg, err := cliConn.Read(ctx)
		if err != nil {
			t.Fatalf("read %s response: %v", method, err)
		}
		resp, ok := msg.(*jsonrpc.Response)
		if !ok {
			t.Fatalf("expected *jsonrpc.Response, got %T", msg)
		}
		return resp
	}

	// 1. skills/list
	listResp := call("1", "skills/list", nil)
	if listResp.Error != nil {
		t.Fatalf("skills/list error: %v", listResp.Error)
	}
	var listRes skillsListResult
	if err := json.Unmarshal(listResp.Result, &listRes); err != nil {
		t.Fatalf("unmarshal skills/list: %v", err)
	}
	if listRes.ResultType != "complete" {
		t.Fatalf("resultType = %q, want complete", listRes.ResultType)
	}
	if len(listRes.Skills) < len(embeddedSkills) {
		t.Fatalf("len(skills) = %d, want >= %d", len(listRes.Skills), len(embeddedSkills))
	}
	seen := make(map[string]bool, len(listRes.Skills))
	for _, sk := range listRes.Skills {
		seen[sk.URI] = true
	}
	for _, sk := range embeddedSkills {
		if !seen[skillURI(sk.Name, "SKILL.md")] {
			t.Fatalf("missing embedded skill %q in skills/list", sk.Name)
		}
	}

	// 2. skills/get for a valid skill
	wantURI := "skill://preview-rules/SKILL.md"
	getResp := call("2", "skills/get", map[string]any{"uri": wantURI})
	if getResp.Error != nil {
		t.Fatalf("skills/get error: %v", getResp.Error)
	}
	var getRes skillsGetResult
	if err := json.Unmarshal(getResp.Result, &getRes); err != nil {
		t.Fatalf("unmarshal skills/get: %v", err)
	}
	if getRes.Skill.URI != wantURI {
		t.Fatalf("skill.URI = %q, want %q", getRes.Skill.URI, wantURI)
	}
	if len(getRes.Skill.Resources) != 1 {
		t.Fatalf("len(resources) = %d, want 1", len(getRes.Skill.Resources))
	}

	// 3. skills/get for an unknown skill returns JSON-RPC error
	errResp := call("3", "skills/get", map[string]any{"uri": "skill://no-such-skill/SKILL.md"})
	if errResp.Error == nil {
		t.Fatal("expected error for unknown skill URI")
	}

	// 4. Verify skill:// MCP resource returns exact bytes matching SHA-256 digest.
	server := mcp.NewServer(&mcp.Implementation{Name: "xcmcp", Version: "test"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{
			Resources: &mcp.ResourceCapabilities{},
		},
	})
	registerSkillResources(server)

	st2, ct2 := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st2, nil)
	if err != nil {
		t.Fatalf("mcp server connect: %v", err)
	}
	t.Cleanup(func() { _ = ss.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.0"}, nil)
	cs, err := client.Connect(ctx, ct2, nil)
	if err != nil {
		t.Fatalf("mcp client connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })

	res, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: wantURI})
	if err != nil {
		t.Fatalf("ReadResource(%q): %v", wantURI, err)
	}
	if len(res.Contents) != 1 {
		t.Fatalf("len(Contents) = %d, want 1", len(res.Contents))
	}
	sum := sha256.Sum256([]byte(res.Contents[0].Text))
	gotDigest := "sha256:" + hex.EncodeToString(sum[:])
	if gotDigest != getRes.Skill.Resources[0].Digest {
		t.Fatalf("resource digest = %q, want %q", gotDigest, getRes.Skill.Resources[0].Digest)
	}
}
