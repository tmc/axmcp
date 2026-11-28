package axengine

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

var (
	diagMu           sync.RWMutex
	diagnosticWriter io.Writer = os.Stderr
)

// SetDiagnosticWriter directs diagnostic log lines to w.
// Passing nil restores os.Stderr.
func SetDiagnosticWriter(w io.Writer) {
	if w == nil {
		w = os.Stderr
	}
	diagMu.Lock()
	diagnosticWriter = w
	diagMu.Unlock()
}

func diagf(format string, args ...any) {
	diagMu.RLock()
	w := diagnosticWriter
	diagMu.RUnlock()
	_, _ = fmt.Fprintf(w, format, args...)
}

// SetAccessibilityWait configures how long AX operations wait for Accessibility
// permission to be granted before returning an error.
func SetAccessibilityWait(d time.Duration) {
	accessibilityWait.Store(int64(d))
}

// DefaultCLIVisibilityDelay is the default post-action linger duration for CLI
// visual feedback overlays.
const DefaultCLIVisibilityDelay = defaultCLIVisibilityDelay

// SetCLIVisibility configures post-action CLI visual feedback lingering.
func SetCLIVisibility(enabled bool, delay time.Duration) {
	setCLIVisibility(enabled, delay)
}

// WaitForCLIVisualFeedback sleeps briefly if a CLI command triggered visual
// feedback and visibility lingering is enabled.
func WaitForCLIVisualFeedback() {
	waitForCLIVisualFeedback()
}

// IsTTY reports whether stdin is an interactive terminal.
func IsTTY() bool {
	return isTTY()
}

// EnvFlag reads a boolean feature flag from AXMCP_FLAGS or AXMCP_FLAG_*.
func EnvFlag(name string, def bool) bool {
	return envFlag(name, def)
}

// CaptureWindowByName captures the first window of appName as PNG bytes.
func CaptureWindowByName(appName string) ([]byte, error) {
	return captureWindowByName(appName)
}

// WriteScreenshot writes png bytes to out (or a timestamped file if out is empty)
// and reports the saved path to os.Stdout.
func WriteScreenshot(out string, png []byte) error {
	return WriteScreenshotTo(os.Stdout, out, png)
}

// WriteScreenshotTo writes png bytes to out (or a timestamped file if out is empty)
// and reports the saved path to w.
func WriteScreenshotTo(w io.Writer, out string, png []byte) error {
	return writeScreenshotTo(w, out, png)
}

// RunAppshotCLI executes the appshot subcommand directly with args and streams.
func RunAppshotCLI(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	return runAppshotCLI(ctx, args, stdout, stderr)
}

var toolRegistrars = map[string]func(*mcp.Server){
	"ax_apps":              registerAXApps,
	"ax_tree":              registerAXTree,
	"ax_snapshot":          registerAXSnapshot,
	"ax_find":              registerAXFind,
	"ax_pipe":              registerAXPipe,
	"ax_click":             registerAXClick,
	"ax_type":              registerAXType,
	"ax_menu":              registerAXMenu,
	"ax_menu_read":         registerAXMenuRead,
	"ax_focus":             registerAXFocus,
	"ax_list_windows":      registerAXListWindows,
	"ax_screenshot":        registerAXScreenshot,
	"ax_appshot":           registerAXAppshot,
	"ax_ocr":               registerAXOCR,
	"ax_ocr_diff":          registerAXOCRDiff,
	"ax_scroll":            registerAXScroll,
	"ax_drag":              registerAXDrag,
	"ax_zoom":              registerAXZoom,
	"ax_pinch":             registerAXPinch,
	"ax_action_screenshot": registerAXActionScreenshot,
	"ax_ocr_action_diff":   registerAXOCRActionDiff,
	"ax_ocr_click":         registerAXOCRClick,
	"ax_ocr_hover":         registerAXOCRHover,
	"ax_double_click":      registerAXDoubleClick,
	"ax_set_value":         registerAXSetValue,
	"ax_keystroke":         registerAXKeyStroke,
	"ax_perform_action":    registerAXPerformAction,
	"ax_window_click":      registerAXWindowClick,
	"ax_window_hover":      registerAXWindowHover,
	"ax_window_drag":       registerAXWindowDrag,
	"ax_window_drag_path":  registerAXWindowDragPath,
	"ax_window_move":       registerAXWindowMove,
	"ax_window_raise":      registerAXWindowRaise,
	"ax_window_action":     registerAXWindowAction,
}

// RegisterTool registers the named AX MCP tool on s.
// It returns false if name is not a known AX tool.
func RegisterTool(s *mcp.Server, name string) bool {
	fn, ok := toolRegistrars[name]
	if !ok {
		return false
	}
	fn(s)
	return true
}

var cliCommandBuilders = map[string]func() *cobra.Command{
	"apps":        cliApps,
	"tree":        cliTree,
	"find":        cliFind,
	"pipe":        cliPipe,
	"click":       cliClick,
	"hover":       cliHover,
	"rightclick":  cliRightClick,
	"type":        cliType,
	"menu":        cliMenu,
	"menu-read":   cliMenuRead,
	"focus":       cliFocus,
	"focus-state": cliFocusState,
	"screenshot":  cliScreenshot,
	"permissions": cliPermissions,
	"appshot": func() *cobra.Command {
		return appshotCommand(captureAXAppshot, appshotPublicationAccess)
	},
}

// NewCLICommand constructs a fresh Cobra subcommand for name.
// It returns nil if name is not a known axmcp CLI subcommand.
func NewCLICommand(name string) *cobra.Command {
	fn, ok := cliCommandBuilders[name]
	if !ok {
		return nil
	}
	return fn()
}
