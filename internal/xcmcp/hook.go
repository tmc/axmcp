package xcmcp

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type preToolUseInput struct {
	SessionID string `json:"session_id"`
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		Command string `json:"command"`
	} `json:"tool_input"`
}

type preToolUseOutput struct {
	HookSpecificOutput preToolUseSpecific `json:"hookSpecificOutput"`
}

type preToolUseSpecific struct {
	HookEventName            string `json:"hookEventName"`
	PermissionDecision       string `json:"permissionDecision"`
	PermissionDecisionReason string `json:"permissionDecisionReason"`
}

// xcodebuildCmdRE matches xcodebuild invoked as a shell command (at start of
// line or after shell operators &&, ||, ;, |, or env assignments).
var xcodebuildCmdRE = regexp.MustCompile(`(^|[;&|(\n]\s*(?:env\s+(?:\w+=\S+\s+)*|(?:\w+=\S+\s+)*)?)xcodebuild(?:\s|$)`)

const xcodebuildGuardReason = "Use xcmcp's build, test, show_build_settings, or XcodeRefreshCodeIssuesInFile MCP tools instead of raw xcodebuild so structured diagnostics, scheme inference, and build-product tracking stay intact. Re-run the Bash command if you specifically need raw xcodebuild."

// RunHook implements `xcmcp hook`, a Claude Code PreToolUse hook mirroring
// Xcode 27.3's claude-xcodebuild-guard.sh. It redirects raw xcodebuild Bash
// calls once per session to xcmcp's build/test/diagnostics tools.
func RunHook(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	for _, a := range args {
		switch a {
		case "-h", "--help", "help":
			fmt.Fprintln(stdout, "Usage: xcmcp hook [--print-config]")
			fmt.Fprintln(stdout, "")
			fmt.Fprintln(stdout, "Claude Code PreToolUse hook that redirects raw xcodebuild Bash calls once per session to xcmcp MCP tools.")
			return 0
		case "--print-config":
			fmt.Fprintln(stdout, `{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "xcmcp hook"
          }
        ]
      }
    ]
  }
}`)
			return 0
		}
	}

	raw, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	if err != nil || len(raw) == 0 {
		return 0
	}
	var in preToolUseInput
	if err := json.Unmarshal(raw, &in); err != nil {
		// Fail open on malformed hook payloads.
		return 0
	}
	if in.ToolName != "Bash" || !isRawXcodebuildCommand(in.ToolInput.Command) {
		return 0
	}
	if !markHookWarnedOnce(in.SessionID) {
		return 0
	}

	out := preToolUseOutput{
		HookSpecificOutput: preToolUseSpecific{
			HookEventName:            "PreToolUse",
			PermissionDecision:       "deny",
			PermissionDecisionReason: xcodebuildGuardReason,
		},
	}
	data, err := json.Marshal(out)
	if err != nil {
		fmt.Fprintf(stderr, "xcmcp hook: marshal: %v\n", err)
		return 0
	}
	_, _ = stdout.Write(append(data, '\n'))
	return 0
}

func isRawXcodebuildCommand(cmd string) bool {
	if strings.TrimSpace(cmd) == "" {
		return false
	}
	return xcodebuildCmdRE.MatchString(cmd)
}

var hookStateDirFn = os.TempDir

// markHookWarnedOnce records that sessionID has already been redirected once.
// It returns true on the first call for a session and false on subsequent calls.
func markHookWarnedOnce(sessionID string) bool {
	if strings.TrimSpace(sessionID) == "" {
		return true
	}
	safe := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, sessionID)
	marker := filepath.Join(hookStateDirFn(), "xcmcp-hook-guard-"+safe)
	f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}
