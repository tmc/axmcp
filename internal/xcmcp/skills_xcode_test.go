package xcmcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestLoadXcodeSkillsCachedAndExposed(t *testing.T) {
	// Reset global cache state around test.
	xcodeSkillsMu.Lock()
	oldKey, oldSkills := xcodeSkillsLoadedKey, xcodeSkillsLoaded
	xcodeSkillsLoadedKey, xcodeSkillsLoaded = "", nil
	xcodeSkillsMu.Unlock()
	defer func() {
		xcodeSkillsMu.Lock()
		xcodeSkillsLoadedKey, xcodeSkillsLoaded = oldKey, oldSkills
		xcodeSkillsMu.Unlock()
	}()

	cacheRoot := t.TempDir()
	oldCacheRootFn := xcodeSkillsCacheRootFn
	oldExportFn := xcodeSkillsExportFn
	defer func() {
		xcodeSkillsCacheRootFn = oldCacheRootFn
		xcodeSkillsExportFn = oldExportFn
	}()

	// Ensure deterministic non-empty Xcode fingerprint via DEVELOPER_DIR.
	fakeDev := filepath.Join(t.TempDir(), "Xcode.app", "Contents", "Developer")
	plistDir := filepath.Dir(fakeDev)
	if err := os.MkdirAll(fakeDev, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plistDir, "Info.plist"), []byte("plist-v27.3"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MCP_XCODE_PID", "")
	t.Setenv("DEVELOPER_DIR", fakeDev)

	var exportCalls int
	xcodeSkillsCacheRootFn = func() (string, error) { return cacheRoot, nil }
	xcodeSkillsExportFn = func(_ context.Context, outputDir string) error {
		exportCalls++
		skillDir := filepath.Join(outputDir, "foundation-models-specialist")
		refDir := filepath.Join(skillDir, "references")
		if err := os.MkdirAll(refDir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: foundation-models-specialist\ndescription: Apple Foundation Models guidance\n---\n# Body\n"), 0o644); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(refDir, "generable.md"), []byte("# Generable\n"), 0o644)
	}

	raw, err := skillsList(context.Background())
	if err != nil {
		t.Fatalf("skillsList: %v", err)
	}
	res := raw.(skillsListResult)
	if exportCalls != 1 {
		t.Fatalf("exportCalls = %d, want 1", exportCalls)
	}
	var found *skillEntry
	for i := range res.Skills {
		if res.Skills[i].Frontmatter["name"] == "foundation-models-specialist" {
			found = &res.Skills[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("exported Xcode skill not found in skills/list: %+v", res.Skills)
	}
	if found.Frontmatter["description"] != "Apple Foundation Models guidance" {
		t.Fatalf("description = %q", found.Frontmatter["description"])
	}
	if len(found.Resources) != 2 {
		t.Fatalf("resources count = %d, want 2: %+v", len(found.Resources), found.Resources)
	}

	// Second call must hit in-memory cache without re-running export.
	if _, err := skillsList(context.Background()); err != nil {
		t.Fatalf("second skillsList: %v", err)
	}
	if exportCalls != 1 {
		t.Fatalf("exportCalls after cache hit = %d, want 1", exportCalls)
	}

	// skills/get should resolve the exported skill.
	params, _ := json.Marshal(skillsGetParams{URI: "skill://foundation-models-specialist/SKILL.md"})
	gotRaw, err := skillsGet(context.Background(), params)
	if err != nil {
		t.Fatalf("skillsGet: %v", err)
	}
	got := gotRaw.(skillsGetResult)
	if got.Skill.URI != "skill://foundation-models-specialist/SKILL.md" {
		t.Fatalf("skillsGet URI = %q", got.Skill.URI)
	}

	// Verify skill:// resource template and list_skills / get_skill fallback tools.
	server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0.0.1"}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{
			Tools:     &mcp.ToolCapabilities{},
			Resources: &mcp.ResourceCapabilities{},
		},
	})
	registerSkillResources(server)
	registerSkillTools(server)
	ct, st := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server.Connect: %v", err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0.0.1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	defer cs.Close()

	readRes, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: "skill://foundation-models-specialist/references/generable.md"})
	if err != nil {
		t.Fatalf("ReadResource nested ref: %v", err)
	}
	if len(readRes.Contents) != 1 || !strings.Contains(readRes.Contents[0].Text, "# Generable") {
		t.Fatalf("unexpected resource contents: %+v", readRes.Contents)
	}

	listToolRes, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_skills"})
	if err != nil || listToolRes.IsError {
		t.Fatalf("list_skills failed: err=%v res=%+v", err, listToolRes)
	}
	getToolRes, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name:      "get_skill",
		Arguments: map[string]any{"name": "foundation_models_specialist", "file": "references/generable.md"},
	})
	if err != nil || getToolRes.IsError {
		t.Fatalf("get_skill failed: err=%v res=%+v", err, getToolRes)
	}
	if len(getToolRes.Content) == 0 || !strings.Contains(getToolRes.Content[0].(*mcp.TextContent).Text, "# Generable") {
		t.Fatalf("unexpected get_skill content: %+v", getToolRes.Content)
	}
}
