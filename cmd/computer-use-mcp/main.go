package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/apple/appkit"
	"github.com/tmc/apple/dispatch"
	"github.com/tmc/apple/foundation"
	"github.com/tmc/axmcp/ghostcursor"
	"github.com/tmc/axmcp/internal/cmdflag"
	"github.com/tmc/axmcp/internal/computeruse/intervention"
	"github.com/tmc/axmcp/internal/macsigning"
	"github.com/tmc/axmcp/internal/ui"
	"github.com/tmc/axmcp/internal/ui/permissions"
	"github.com/tmc/macgo"
)

const (
	permissionWaitTimeout  = 120 * time.Second
	permissionPollInterval = 250 * time.Millisecond
)

var (
	diagnosticWriter io.Writer = os.Stderr
	diagnosticFile   *os.File
)

func main() {
	runtime.LockOSThread()
	ghostCursorEnabled := cmdflag.Bool(os.Args[1:], "--ghost-cursor", true)
	interventionMonitorEnabled := cmdflag.Bool(os.Args[1:], "--human-intervention-monitor", envBool("COMPUTER_USE_MCP_HUMAN_INTERVENTION_MONITOR", false))

	if err := configureLogging(); err != nil {
		log.Fatalf("configure logging: %v", err)
	}

	cfg := macgo.NewConfig().
		WithAppName("computer-use-mcp").
		WithPermissions(macgo.Accessibility, macgo.ScreenRecording).
		WithUsageDescription("NSAccessibilityUsageDescription", "computer-use-mcp uses Accessibility to inspect and operate application UI elements.").
		WithUsageDescription("NSAppleEventsUsageDescription", "computer-use-mcp may coordinate with other macOS apps to complete computer-use tasks.").
		WithUsageDescription("NSScreenCaptureUsageDescription", "computer-use-mcp captures application windows and UI state to power stateful computer-use tools.").
		WithInfo("NSSupportsAutomaticTermination", false).
		WithUIMode(macgo.UIModeAccessory)
	cfg.BundleID = "dev.tmc.computerusemcp"
	cfg = macsigning.Configure(cfg)
	ui.ConfigureIdentity("computer-use-mcp", cfg.BundleID)
	permissions.ConfigureIdentity("computer-use-mcp", cfg.BundleID)

	if err := macgo.Start(cfg); err != nil {
		log.Fatalf("macgo start failed: %v", err)
	}
	ghostcursor.Default().Configure(ghostcursor.Config{
		Enabled:  ghostCursorEnabled,
		Theme:    ghostcursor.ThemeCodex,
		Eyecandy: ghostcursor.DefaultEyecandyConfig(),
	})

	rt, err := newRuntimeState(runtimeOptions{
		intervention: interventionConfig(interventionMonitorEnabled),
		blockedURLs:  envList("COMPUTER_USE_MCP_BLOCKED_DOMAINS"),
	})
	if err != nil {
		log.Fatalf("runtime: %v", err)
	}
	server := newComputerUseServer(rt)

	app := appkit.GetNSApplicationClass().SharedApplication()
	delegate := appkit.NewNSApplicationDelegate(appkit.NSApplicationDelegateConfig{
		ShouldTerminate: func(app appkit.NSApplication) appkit.NSApplicationTerminateReply {
			return ui.ShouldTerminateReply(app)
		},
		ShouldTerminateAfterLastWindowClosed: func(_ appkit.NSApplication) bool {
			return false
		},
	})
	app.SetDelegate(delegate)

	procInfo := foundation.GetProcessInfoClass().ProcessInfo()
	procInfo.SetAutomaticTerminationSupportEnabled(false)
	procInfo.DisableAutomaticTermination("computer-use-mcp server")
	procInfo.DisableSuddenTermination()
	_ = procInfo.BeginActivityWithOptionsReason(
		foundation.NSActivitySuddenTerminationDisabled|foundation.NSActivityAutomaticTerminationDisabled,
		"computer-use-mcp server",
	)

	go func() {
		procInfo.SetAutomaticTerminationSupportEnabled(false)
		procInfo.DisableAutomaticTermination("computer-use-mcp server goroutine")
		if err := serveWithOnboarding(context.Background(), func(ctx context.Context) error {
			return server.Run(ctx, &mcp.StdioTransport{})
		}, func(ctx context.Context) error {
			if permissions.Check(permissions.ReqAccessibility) != permissions.StatusGranted || permissions.Check(permissions.ReqScreenRecording) != permissions.StatusGranted {
				return permissions.OnboardingWindow(ctx, permissions.ReqAccessibility, permissions.ReqScreenRecording)
			}
			return nil
		}); err != nil {
			log.Printf("server error: %v", err)
		}
		if rt.native != nil {
			if err := rt.native.close(); err != nil {
				log.Printf("native cleanup: %v", err)
			}
		}
		if rt.sessions != nil {
			_ = rt.sessions.Close()
		}
		if rt.intervention != nil {
			rt.intervention.Close()
		}
		// Onboarding cancellation schedules window closure on the main queue.
		// Join that queue before exit, including cancellation during window creation.
		closed := make(chan struct{})
		dispatch.MainQueue().Async(func() { close(closed) })
		<-closed
		ui.WaitForWindows()
		os.Exit(0)
	}()

	for {
		app.Run()
	}
}

func diagf(format string, args ...any) {
	_, _ = fmt.Fprintf(diagnosticWriter, format, args...)
}

func configureLogging() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("user home dir: %w", err)
	}
	logDir := filepath.Join(home, ".computer-use-mcp")
	if err := os.MkdirAll(logDir, 0700); err != nil {
		return fmt.Errorf("mkdir %s: %w", logDir, err)
	}
	logPath := filepath.Join(logDir, fmt.Sprintf("computer-use-mcp-%d.log", os.Getpid()))
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("open log file %s: %w", logPath, err)
	}
	diagnosticFile = f
	w := io.MultiWriter(os.Stderr, f)
	diagnosticWriter = w
	log.SetOutput(w)
	slog.SetDefault(slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelWarn})))
	return nil
}

func envBool(name string, def bool) bool {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return def
	}
	switch strings.ToLower(raw) {
	case "1", "t", "true", "yes", "y", "on":
		return true
	case "0", "f", "false", "no", "n", "off":
		return false
	default:
		return def
	}
}

func envList(name string) []string {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func interventionConfig(enabled bool) intervention.Config {
	return intervention.Config{
		Enabled:     enabled,
		QuietPeriod: 750 * time.Millisecond,
	}
}

func permissionPane(service string) string {
	switch service {
	case "Screen Recording":
		return "Screen Recording"
	default:
		return service
	}
}

func waitForPermission(service string, timeout, interval time.Duration, check func() bool) error {
	if check() {
		return nil
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		time.Sleep(interval)
		if check() {
			return nil
		}
	}
	return fmt.Errorf("%s permission not granted for computer-use-mcp.app; grant access in System Settings > Privacy & Security > %s", service, permissionPane(service))
}

func failPermission(err error) {
	diagf("computer-use-mcp: %v\n", err)
	os.Exit(1)
}

func computerUseInstructions() string {
	return strings.Join([]string{
		"Computer Use tools let you interact with macOS apps by performing UI actions.",
		"",
		"Some apps might have a separate dedicated plugin or skill. You may want to use that plugin or skill instead of Computer Use when it seems like a good fit for the task. While the separate plugin or skill may not expose every feature in the app, if the plugin can perform the task with its available features, prefer it. If the needed capability is not exposed there, use Computer Use may be appropriate for the missing interaction.",
		"",
		"Begin each turn with `native_observe` for `native_act`, or `get_app_state` for the legacy action tools. Use the state_id from the matching observation API.",
		"Pass the returned `state_id` to every action tool. If a legacy action reports `requires_refresh`, call `get_app_state` again before deciding whether to act. Never replay an action whose effects are uncertain.",
		"",
		"Use native_revoke_approval with exact bundle_id to withdraw app approval, including stopped apps. This affects cooperating backends, not macOS permissions. Never automatically retry a failed or uncertain revocation.",
		"Use native_request_approval to explicitly request persistent approval for one running app before discovery. This does not grant macOS permissions, capture a window, or perform an action.",
		"Use native_discover to list approved app windows without activating them. Pass its selection_id to native_observe on the same connection within 60 seconds. Discovery does not replace the current observation; a selection_id cannot be used directly for actions.",
		"Use native_observe/native_act for exact process/window identity, single-use observations and separate execution/observation/postcondition outcomes. A completed native call does not prove application effect. Never replay an uncertain native action.",
		"Use native_select before candidate expiry to retain an exact window; observe its target_handle on the same connection and native_release it when finished. Handles survive discovery expiry but not disconnect. The available tools are native_revoke_approval, native_request_approval, native_discover, native_select, native_release, native_observe, native_act, native_recover_pointer, list_apps, get_app_state, click, perform_secondary_action, scroll, drag, type_text, press_key, and set_value. If any of these are not available in your environment, use tool_search to surface one before calling any Computer Use action tools.",
		"",
		"Computer Use tools allow you to use the user's apps in the background, so while you're using an app, the user can continue to use other apps on their computer. Avoid doing anything that would disrupt the user's active session, such as overwriting the contents of their clipboard, unless they asked you to!",
		"",
		"The physical-user intervention monitor is disabled by default. If the server is started with --human-intervention-monitor or COMPUTER_USE_MCP_HUMAN_INTERVENTION_MONITOR=1, recent physical mouse or keyboard input pauses action tools and requires a fresh get_app_state before continuing.",
		"Set COMPUTER_USE_MCP_BLOCKED_DOMAINS to a comma-separated list of domains to block action tools on matching browser URLs.",
		"",
		"After each action, use the action result or fetch the latest state to verify the UI changed as expected.",
		"Prefer element-targeted interactions over coordinate clicks when an index for the targeted element is available. Note that element indices are the sequential integers from the app state's accessibility tree.",
		"Prefer type_text with element_index when a text target is available; omit element_index only when you intentionally want to type into the app's currently focused element.",
		"Avoid falling back to AppleScript during a computer use session. Prefer Computer Use tools as much as possible to complete tasks.",
		"Ask the user before taking destructive or externally visible actions such as sending, deleting, or purchasing. If helpful, you can ask follow-up questions before taking action to make sure you’re understanding the user’s request correctly.",
	}, "\n")
}
