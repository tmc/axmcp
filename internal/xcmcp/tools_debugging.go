package xcmcp

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/debugger"
)

var debugManager = debugger.NewManager()

type DebugAttachInput struct {
	BundleID       string  `json:"bundle_id,omitempty"`
	Name           string  `json:"name,omitempty"`
	PID            int     `json:"pid,omitempty"`
	TimeoutSeconds float64 `json:"timeout_seconds,omitempty"`
}

type DebugAttachOutput struct {
	Session *debugger.SessionInfo `json:"session,omitempty"`
	Output  string                `json:"output,omitempty"`
}

type DebugSessionsOutput struct {
	Sessions []debugger.SessionInfo `json:"sessions"`
}

type DebugCommandInput struct {
	SessionID      string  `json:"session_id"`
	Command        string  `json:"command"`
	TimeoutSeconds float64 `json:"timeout_seconds,omitempty"`
}

type DebugSessionIDInput struct {
	SessionID      string  `json:"session_id"`
	TimeoutSeconds float64 `json:"timeout_seconds,omitempty"`
}

type DebugBreakpointAddInput struct {
	SessionID      string  `json:"session_id"`
	File           string  `json:"file,omitempty"`
	Line           int     `json:"line,omitempty"`
	Name           string  `json:"name,omitempty"`
	Raw            string  `json:"raw,omitempty"`
	Address        string  `json:"address,omitempty"`
	TimeoutSeconds float64 `json:"timeout_seconds,omitempty"`
}

type DebugBreakpointRemoveInput struct {
	SessionID      string  `json:"session_id"`
	BreakpointID   int     `json:"breakpoint_id"`
	TimeoutSeconds float64 `json:"timeout_seconds,omitempty"`
}

type DebugCommandOutput struct {
	Output string `json:"output,omitempty"`
}

// LLDBMCPSession describes an LLDB MCP session descriptor discovered in
// ~/.lldb/lldb-mcp-*.json.
type LLDBMCPSession struct {
	ConnectionURI string `json:"connection_uri,omitempty"`
	PID           int    `json:"pid,omitempty"`
	Target        string `json:"target,omitempty"`
	Path          string `json:"path"`
	Alive         bool   `json:"alive"`
}

// LLDBMCPSessionsOutput is the structured output of lldb_mcp_sessions.
type LLDBMCPSessionsOutput struct {
	LLDBMcpAvailable bool             `json:"lldb_mcp_available"`
	LLDBMcpPath      string           `json:"lldb_mcp_path,omitempty"`
	Sessions         []LLDBMCPSession `json:"sessions"`
}

func registerDebuggingTools(s *mcp.Server) {
	registerDebugAttach(s)
	registerDebugListSessions(s)
	registerDebugCommand(s)
	registerDebugContinue(s)
	registerDebugStack(s)
	registerDebugVariables(s)
	registerDebugBreakpointAdd(s)
	registerDebugBreakpointRemove(s)
	registerDebugDetach(s)
	registerLLDBMCPSessions(s)
}

func registerDebugAttach(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "debug_attach",
		Description: "Attach LLDB to a running macOS app process identified by bundle id, app name, or pid.",
	}, SafeTool("debug_attach", func(ctx context.Context, req *mcp.CallToolRequest, args DebugAttachInput) (*mcp.CallToolResult, DebugAttachOutput, error) {
		attachCtx, cancel := context.WithTimeout(ctx, secondsWithDefault(args.TimeoutSeconds, 10*time.Second))
		defer cancel()

		session, output, err := debugManager.Attach(attachCtx, debugger.Selector{
			BundleID: args.BundleID,
			Name:     args.Name,
			PID:      args.PID,
		})
		if err != nil {
			return errResult("debug attach failed: " + err.Error()), DebugAttachOutput{}, nil
		}
		return &mcp.CallToolResult{}, DebugAttachOutput{
			Session: &session,
			Output:  output,
		}, nil
	}))
}

func registerDebugListSessions(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "debug_list_sessions",
		Description: "List active LLDB debug sessions started by xcmcp.",
	}, SafeTool("debug_list_sessions", func(ctx context.Context, req *mcp.CallToolRequest, args struct{}) (*mcp.CallToolResult, DebugSessionsOutput, error) {
		return &mcp.CallToolResult{}, DebugSessionsOutput{Sessions: debugManager.List()}, nil
	}))
}

func registerDebugCommand(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "debug_command",
		Description: "Run a raw LLDB command inside an existing debug session.",
	}, SafeTool("debug_command", func(ctx context.Context, req *mcp.CallToolRequest, args DebugCommandInput) (*mcp.CallToolResult, DebugCommandOutput, error) {
		return runDebugCommand(ctx, args.SessionID, args.Command, args.TimeoutSeconds)
	}))
}

func registerDebugContinue(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "debug_continue",
		Description: "Resume the attached process in an existing LLDB debug session.",
	}, SafeTool("debug_continue", func(ctx context.Context, req *mcp.CallToolRequest, args DebugSessionIDInput) (*mcp.CallToolResult, DebugCommandOutput, error) {
		return withDebugTimeout(ctx, args.TimeoutSeconds, func(runCtx context.Context) (*mcp.CallToolResult, DebugCommandOutput, error) {
			output, err := debugManager.Continue(runCtx, args.SessionID)
			if err != nil {
				return errResult("debug continue failed: " + err.Error()), DebugCommandOutput{}, nil
			}
			return &mcp.CallToolResult{}, DebugCommandOutput{Output: output}, nil
		})
	}))
}

func registerDebugStack(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "debug_stack",
		Description: "Show the current thread backtrace for an existing LLDB debug session.",
	}, SafeTool("debug_stack", func(ctx context.Context, req *mcp.CallToolRequest, args DebugSessionIDInput) (*mcp.CallToolResult, DebugCommandOutput, error) {
		return withDebugTimeout(ctx, args.TimeoutSeconds, func(runCtx context.Context) (*mcp.CallToolResult, DebugCommandOutput, error) {
			output, err := debugManager.Stack(runCtx, args.SessionID)
			if err != nil {
				return errResult("debug stack failed: " + err.Error()), DebugCommandOutput{}, nil
			}
			return &mcp.CallToolResult{}, DebugCommandOutput{Output: output}, nil
		})
	}))
}

func registerDebugVariables(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "debug_variables",
		Description: "Show frame variables for an existing LLDB debug session.",
	}, SafeTool("debug_variables", func(ctx context.Context, req *mcp.CallToolRequest, args DebugSessionIDInput) (*mcp.CallToolResult, DebugCommandOutput, error) {
		return withDebugTimeout(ctx, args.TimeoutSeconds, func(runCtx context.Context) (*mcp.CallToolResult, DebugCommandOutput, error) {
			output, err := debugManager.Variables(runCtx, args.SessionID)
			if err != nil {
				return errResult("debug variables failed: " + err.Error()), DebugCommandOutput{}, nil
			}
			return &mcp.CallToolResult{}, DebugCommandOutput{Output: output}, nil
		})
	}))
}

func registerDebugBreakpointAdd(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "debug_breakpoint_add",
		Description: "Set a breakpoint by symbol, file/line, address, or raw breakpoint arguments in an existing LLDB debug session.",
	}, SafeTool("debug_breakpoint_add", func(ctx context.Context, req *mcp.CallToolRequest, args DebugBreakpointAddInput) (*mcp.CallToolResult, DebugCommandOutput, error) {
		return withDebugTimeout(ctx, args.TimeoutSeconds, func(runCtx context.Context) (*mcp.CallToolResult, DebugCommandOutput, error) {
			output, err := debugManager.AddBreakpoint(runCtx, args.SessionID, debugger.BreakpointSpec{
				File:    args.File,
				Line:    args.Line,
				Name:    args.Name,
				Raw:     args.Raw,
				Address: args.Address,
			})
			if err != nil {
				return errResult("debug breakpoint add failed: " + err.Error()), DebugCommandOutput{}, nil
			}
			return &mcp.CallToolResult{}, DebugCommandOutput{Output: output}, nil
		})
	}))
}

func registerDebugBreakpointRemove(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "debug_breakpoint_remove",
		Description: "Remove a breakpoint by LLDB breakpoint id from an existing debug session.",
	}, SafeTool("debug_breakpoint_remove", func(ctx context.Context, req *mcp.CallToolRequest, args DebugBreakpointRemoveInput) (*mcp.CallToolResult, DebugCommandOutput, error) {
		return withDebugTimeout(ctx, args.TimeoutSeconds, func(runCtx context.Context) (*mcp.CallToolResult, DebugCommandOutput, error) {
			output, err := debugManager.RemoveBreakpoint(runCtx, args.SessionID, args.BreakpointID)
			if err != nil {
				return errResult("debug breakpoint remove failed: " + err.Error()), DebugCommandOutput{}, nil
			}
			return &mcp.CallToolResult{}, DebugCommandOutput{Output: output}, nil
		})
	}))
}

func registerDebugDetach(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "debug_detach",
		Description: "Detach LLDB from an existing debug session and forget the session.",
	}, SafeTool("debug_detach", func(ctx context.Context, req *mcp.CallToolRequest, args DebugSessionIDInput) (*mcp.CallToolResult, DebugCommandOutput, error) {
		return withDebugTimeout(ctx, args.TimeoutSeconds, func(runCtx context.Context) (*mcp.CallToolResult, DebugCommandOutput, error) {
			output, err := debugManager.Detach(runCtx, args.SessionID)
			if err != nil {
				return errResult("debug detach failed: " + err.Error()), DebugCommandOutput{}, nil
			}
			return &mcp.CallToolResult{}, DebugCommandOutput{Output: output}, nil
		})
	}))
}

func runDebugCommand(ctx context.Context, sessionID, command string, timeoutSeconds float64) (*mcp.CallToolResult, DebugCommandOutput, error) {
	if command == "" {
		return errResult("command is required"), DebugCommandOutput{}, nil
	}
	return withDebugTimeout(ctx, timeoutSeconds, func(runCtx context.Context) (*mcp.CallToolResult, DebugCommandOutput, error) {
		output, err := debugManager.Run(runCtx, sessionID, command)
		if err != nil {
			return errResult("debug command failed: " + err.Error()), DebugCommandOutput{}, nil
		}
		return &mcp.CallToolResult{}, DebugCommandOutput{Output: output}, nil
	})
}

func withDebugTimeout(ctx context.Context, timeoutSeconds float64, fn func(context.Context) (*mcp.CallToolResult, DebugCommandOutput, error)) (*mcp.CallToolResult, DebugCommandOutput, error) {
	runCtx, cancel := context.WithTimeout(ctx, secondsWithDefault(timeoutSeconds, 5*time.Second))
	defer cancel()
	return fn(runCtx)
}

func registerLLDBMCPSessions(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "lldb_mcp_sessions",
		Title:       "LLDB MCP Sessions",
		Description: "Discover active ~/.lldb/lldb-mcp-*.json session descriptors and report whether xcrun lldb-mcp is available for structured MCP debugging.",
		Annotations: readOnlyTool("LLDB MCP Sessions"),
	}, SafeTool("lldb_mcp_sessions", func(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, LLDBMCPSessionsOutput, error) {
		home, err := os.UserHomeDir()
		if err != nil {
			return errResult("resolve home directory: " + err.Error()), LLDBMCPSessionsOutput{Sessions: []LLDBMCPSession{}}, nil
		}
		sessions, err := discoverLLDBMCPSessions(filepath.Join(home, ".lldb"))
		if err != nil {
			return errResult("discover lldb-mcp sessions: " + err.Error()), LLDBMCPSessionsOutput{Sessions: []LLDBMCPSession{}}, nil
		}
		path, available := findLLDBMCPBinary(ctx)
		return &mcp.CallToolResult{}, LLDBMCPSessionsOutput{
			LLDBMcpAvailable: available,
			LLDBMcpPath:      path,
			Sessions:         sessions,
		}, nil
	}))
}

type lldbMCPDescriptor struct {
	ConnectionURI string `json:"connection_uri"`
	PID           int    `json:"pid"`
	Target        string `json:"target"`
}

func discoverLLDBMCPSessions(lldbDir string) ([]LLDBMCPSession, error) {
	matches, err := filepath.Glob(filepath.Join(lldbDir, "lldb-mcp-*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(matches)
	sessions := make([]LLDBMCPSession, 0, len(matches))
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var desc lldbMCPDescriptor
		if err := json.Unmarshal(data, &desc); err != nil {
			continue
		}
		pid := desc.PID
		if pid == 0 {
			pid = parseLLDBMCPFilenamePID(filepath.Base(path))
		}
		sessions = append(sessions, LLDBMCPSession{
			ConnectionURI: desc.ConnectionURI,
			PID:           pid,
			Target:        desc.Target,
			Path:          path,
			Alive:         pid > 0 && processAlive(pid),
		})
	}
	return sessions, nil
}

func parseLLDBMCPFilenamePID(base string) int {
	s := strings.TrimPrefix(base, "lldb-mcp-")
	s = strings.TrimSuffix(s, ".json")
	pid, err := strconv.Atoi(s)
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

func processAlive(pid int) bool {
	return syscall.Kill(pid, 0) == nil
}

func findLLDBMCPBinary(ctx context.Context) (string, bool) {
	findCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(findCtx, "xcrun", "-f", "lldb-mcp").Output()
	if err != nil {
		return "", false
	}
	path := strings.TrimSpace(string(out))
	return path, path != ""
}
