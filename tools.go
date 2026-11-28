package axmcp

import (
	"fmt"
	"io"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/axengine"
)

// Tool identifies an embeddable AX MCP tool.
type Tool string

const (
	ToolApps             Tool = "ax_apps"
	ToolTree             Tool = "ax_tree"
	ToolSnapshot         Tool = "ax_snapshot"
	ToolFind             Tool = "ax_find"
	ToolPipe             Tool = "ax_pipe"
	ToolClick            Tool = "ax_click"
	ToolType             Tool = "ax_type"
	ToolMenu             Tool = "ax_menu"
	ToolMenuRead         Tool = "ax_menu_read"
	ToolFocus            Tool = "ax_focus"
	ToolListWindows      Tool = "ax_list_windows"
	ToolScreenshot       Tool = "ax_screenshot"
	ToolAppshot          Tool = "ax_appshot"
	ToolOCR              Tool = "ax_ocr"
	ToolOCRDiff          Tool = "ax_ocr_diff"
	ToolScroll           Tool = "ax_scroll"
	ToolDrag             Tool = "ax_drag"
	ToolZoom             Tool = "ax_zoom"
	ToolPinch            Tool = "ax_pinch"
	ToolActionScreenshot Tool = "ax_action_screenshot"
	ToolOCRActionDiff    Tool = "ax_ocr_action_diff"
	ToolOCRClick         Tool = "ax_ocr_click"
	ToolOCRHover         Tool = "ax_ocr_hover"
	ToolDoubleClick      Tool = "ax_double_click"
	ToolSetValue         Tool = "ax_set_value"
	ToolKeystroke        Tool = "ax_keystroke"
	ToolPerformAction    Tool = "ax_perform_action"
	ToolWindowClick      Tool = "ax_window_click"
	ToolWindowHover      Tool = "ax_window_hover"
	ToolWindowDrag       Tool = "ax_window_drag"
	ToolWindowDragPath   Tool = "ax_window_drag_path"
	ToolWindowMove       Tool = "ax_window_move"
	ToolWindowRaise      Tool = "ax_window_raise"
	ToolWindowAction     Tool = "ax_window_action"
)

// Group identifies a logical subset of AX MCP tools.
type Group string

const (
	GroupInspect  Group = "inspect"
	GroupInteract Group = "interact"
	GroupMenu     Group = "menu"
	GroupWindow   Group = "window"
	GroupCapture  Group = "capture"
	GroupOCR      Group = "ocr"
	GroupPipe     Group = "pipe"
)

var allTools = []Tool{
	ToolApps,
	ToolTree,
	ToolSnapshot,
	ToolFind,
	ToolPipe,
	ToolClick,
	ToolType,
	ToolMenu,
	ToolMenuRead,
	ToolFocus,
	ToolListWindows,
	ToolScreenshot,
	ToolAppshot,
	ToolOCR,
	ToolOCRDiff,
	ToolScroll,
	ToolDrag,
	ToolZoom,
	ToolPinch,
	ToolActionScreenshot,
	ToolOCRActionDiff,
	ToolOCRClick,
	ToolOCRHover,
	ToolDoubleClick,
	ToolSetValue,
	ToolKeystroke,
	ToolPerformAction,
	ToolWindowClick,
	ToolWindowHover,
	ToolWindowDrag,
	ToolWindowDragPath,
	ToolWindowMove,
	ToolWindowRaise,
	ToolWindowAction,
}

var knownTools = func() map[Tool]bool {
	m := make(map[Tool]bool, len(allTools))
	for _, t := range allTools {
		m[t] = true
	}
	return m
}()

var allGroups = []Group{
	GroupInspect,
	GroupInteract,
	GroupMenu,
	GroupWindow,
	GroupCapture,
	GroupOCR,
	GroupPipe,
}

var groupTools = map[Group][]Tool{
	GroupInspect: {
		ToolApps,
		ToolTree,
		ToolSnapshot,
		ToolFind,
		ToolFocus,
		ToolListWindows,
		ToolMenuRead,
	},
	GroupInteract: {
		ToolClick,
		ToolDoubleClick,
		ToolType,
		ToolKeystroke,
		ToolSetValue,
		ToolPerformAction,
		ToolScroll,
		ToolDrag,
		ToolZoom,
		ToolPinch,
	},
	GroupMenu: {
		ToolMenu,
		ToolMenuRead,
	},
	GroupWindow: {
		ToolListWindows,
		ToolWindowClick,
		ToolWindowHover,
		ToolWindowDrag,
		ToolWindowDragPath,
		ToolWindowMove,
		ToolWindowRaise,
		ToolWindowAction,
	},
	GroupCapture: {
		ToolScreenshot,
		ToolAppshot,
		ToolActionScreenshot,
	},
	GroupOCR: {
		ToolOCR,
		ToolOCRDiff,
		ToolOCRActionDiff,
		ToolOCRClick,
		ToolOCRHover,
	},
	GroupPipe: {
		ToolPipe,
	},
}

// AllTools returns every AX MCP tool in canonical registration order.
func AllTools() []Tool {
	out := make([]Tool, len(allTools))
	copy(out, allTools)
	return out
}

// AllGroups returns every logical AX MCP tool group.
func AllGroups() []Group {
	out := make([]Group, len(allGroups))
	copy(out, allGroups)
	return out
}

// GroupTools returns the tools belonging to g, or nil if g is unknown.
func GroupTools(g Group) []Tool {
	src, ok := groupTools[g]
	if !ok {
		return nil
	}
	out := make([]Tool, len(src))
	copy(out, src)
	return out
}

// ToolOption configures which AX MCP tools are registered by RegisterTools.
type ToolOption func(*toolConfig)

type toolConfig struct {
	includeTools  []Tool
	includeGroups []Group
	excludeTools  map[Tool]bool
}

// WithTools restricts registration to the named tools (combined with any
// tools selected by WithGroups).
func WithTools(tools ...Tool) ToolOption {
	return func(c *toolConfig) {
		c.includeTools = append(c.includeTools, tools...)
	}
}

// WithGroups restricts registration to tools in the named groups (combined
// with any tools selected by WithTools).
func WithGroups(groups ...Group) ToolOption {
	return func(c *toolConfig) {
		c.includeGroups = append(c.includeGroups, groups...)
	}
}

// WithExcludeTools omits the named tools from registration.
func WithExcludeTools(tools ...Tool) ToolOption {
	return func(c *toolConfig) {
		if c.excludeTools == nil {
			c.excludeTools = make(map[Tool]bool, len(tools))
		}
		for _, t := range tools {
			c.excludeTools[t] = true
		}
	}
}

// ResolveTools returns the ordered, deduplicated list of AX MCP tools selected
// by opts. It returns an error if any tool or group name is unknown.
func ResolveTools(opts ...ToolOption) ([]Tool, error) {
	cfg := &toolConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	for t := range cfg.excludeTools {
		if !knownTools[t] {
			return nil, fmt.Errorf("unknown axmcp tool %q", t)
		}
	}

	var source []Tool
	if len(cfg.includeTools) == 0 && len(cfg.includeGroups) == 0 {
		source = allTools
	} else {
		for _, g := range cfg.includeGroups {
			members, ok := groupTools[g]
			if !ok {
				return nil, fmt.Errorf("unknown axmcp tool group %q", g)
			}
			source = append(source, members...)
		}
		for _, t := range cfg.includeTools {
			if !knownTools[t] {
				return nil, fmt.Errorf("unknown axmcp tool %q", t)
			}
			source = append(source, t)
		}
	}

	seen := make(map[Tool]bool, len(source))
	out := make([]Tool, 0, len(source))
	for _, t := range source {
		if cfg.excludeTools[t] || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out, nil
}

// RegisterTools registers the selected AX MCP tools on server.
// With no options, all 34 AX tools are registered.
func RegisterTools(server *mcp.Server, opts ...ToolOption) error {
	if server == nil {
		return fmt.Errorf("axmcp: nil mcp server")
	}
	tools, err := ResolveTools(opts...)
	if err != nil {
		return err
	}
	for _, t := range tools {
		if !axengine.RegisterTool(server, string(t)) {
			return fmt.Errorf("unknown axmcp tool %q", t)
		}
	}
	return nil
}

// SetDiagnosticWriter directs axmcp diagnostic output to w.
// Passing nil restores os.Stderr.
func SetDiagnosticWriter(w io.Writer) {
	axengine.SetDiagnosticWriter(w)
}

// SetAccessibilityWait configures how long AX operations wait for Accessibility
// permission before failing.
func SetAccessibilityWait(d time.Duration) {
	axengine.SetAccessibilityWait(d)
}
