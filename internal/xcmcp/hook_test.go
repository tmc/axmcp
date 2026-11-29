package xcmcp

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRunHookPrintConfig(t *testing.T) {
	var out, errOut bytes.Buffer
	code := RunHook([]string{"--print-config"}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("RunHook(--print-config) = %d, want 0", code)
	}
	var parsed map[string]any
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("--print-config output is not valid JSON: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), `"xcmcp hook"`) {
		t.Fatalf("missing xcmcp hook command in config:\n%s", out.String())
	}
}

func TestRunHookRedirectsXcodebuildOncePerSession(t *testing.T) {
	dir := t.TempDir()
	oldDirFn := hookStateDirFn
	hookStateDirFn = func() string { return dir }
	defer func() { hookStateDirFn = oldDirFn }()

	payload := `{"session_id":"sess-1","tool_name":"Bash","tool_input":{"command":"xcodebuild -scheme App build"}}`

	// First call in session -> deny with redirect reason.
	var out1, err1 bytes.Buffer
	if code := RunHook(nil, strings.NewReader(payload), &out1, &err1); code != 0 {
		t.Fatalf("first RunHook exit = %d, want 0", code)
	}
	var resp preToolUseOutput
	if err := json.Unmarshal(out1.Bytes(), &resp); err != nil {
		t.Fatalf("first RunHook output not valid JSON: %v (%q)", err, out1.String())
	}
	if resp.HookSpecificOutput.HookEventName != "PreToolUse" || resp.HookSpecificOutput.PermissionDecision != "deny" {
		t.Fatalf("unexpected hook response: %+v", resp)
	}

	// Second call in same session -> allow (empty stdout).
	var out2, err2 bytes.Buffer
	if code := RunHook(nil, strings.NewReader(payload), &out2, &err2); code != 0 {
		t.Fatalf("second RunHook exit = %d, want 0", code)
	}
	if out2.Len() != 0 {
		t.Fatalf("second RunHook in same session produced output %q, want empty", out2.String())
	}
}

func TestRunHookAllowsNonXcodebuildAndNonBash(t *testing.T) {
	dir := t.TempDir()
	oldDirFn := hookStateDirFn
	hookStateDirFn = func() string { return dir }
	defer func() { hookStateDirFn = oldDirFn }()

	cases := []string{
		`{"session_id":"s2","tool_name":"Read","tool_input":{"command":"xcodebuild build"}}`,
		`{"session_id":"s2","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`,
		`{"session_id":"s2","tool_name":"Bash","tool_input":{"command":"echo xcodebuild"}}`,
		`not valid json`,
	}
	for _, tc := range cases {
		var out, errOut bytes.Buffer
		if code := RunHook(nil, strings.NewReader(tc), &out, &errOut); code != 0 {
			t.Fatalf("RunHook(%q) exit = %d, want 0", tc, code)
		}
		if out.Len() != 0 {
			t.Fatalf("RunHook(%q) output = %q, want empty", tc, out.String())
		}
	}
}
