package main

import (
	"log"
	"os"
	"runtime"

	"github.com/tmc/axmcp/internal/computeruse/server"
	"github.com/tmc/axmcp/internal/macsigning"
	"github.com/tmc/axmcp/internal/ui"
	"github.com/tmc/axmcp/internal/ui/permissions"
	"github.com/tmc/macgo"
)

func main() {
	runtime.LockOSThread()
	if err := server.ConfigureLogging(); err != nil {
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
	server.Run(os.Args[1:])
}
