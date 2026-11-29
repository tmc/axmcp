package xcmcp

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestDiscoverLLDBMCPSessions(t *testing.T) {
	dir := t.TempDir()

	// Fixture 1: current process PID encoded in filename (matches real ~/.lldb/lldb-mcp-<pid>.json).
	selfPID := os.Getpid()
	liveFile := filepath.Join(dir, fmt.Sprintf("lldb-mcp-%d.json", selfPID))
	if err := os.WriteFile(liveFile, []byte(`{"connection_uri":"connection://[::1]:60479"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Fixture 2: explicit pid + target fields.
	explicitFile := filepath.Join(dir, "lldb-mcp-999999.json")
	if err := os.WriteFile(explicitFile, []byte(`{"connection_uri":"connection://[::1]:61000","pid":999999,"target":"MyApp"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Fixture 3: malformed JSON should be skipped cleanly.
	if err := os.WriteFile(filepath.Join(dir, "lldb-mcp-bad.json"), []byte(`{bad`), 0o644); err != nil {
		t.Fatal(err)
	}

	sessions, err := discoverLLDBMCPSessions(dir)
	if err != nil {
		t.Fatalf("discoverLLDBMCPSessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("len(sessions) = %d, want 2: %+v", len(sessions), sessions)
	}

	byURI := map[string]LLDBMCPSession{}
	for _, s := range sessions {
		byURI[s.ConnectionURI] = s
	}

	live, ok := byURI["connection://[::1]:60479"]
	if !ok {
		t.Fatalf("missing live session in %+v", sessions)
	}
	if live.PID != selfPID {
		t.Errorf("live.PID = %d, want %d", live.PID, selfPID)
	}
	if !live.Alive {
		t.Errorf("live.Alive = false for current process PID %d, want true", selfPID)
	}

	exp, ok := byURI["connection://[::1]:61000"]
	if !ok {
		t.Fatalf("missing explicit session in %+v", sessions)
	}
	if exp.PID != 999999 {
		t.Errorf("exp.PID = %d, want 999999", exp.PID)
	}
	if exp.Target != "MyApp" {
		t.Errorf("exp.Target = %q, want MyApp", exp.Target)
	}
}
