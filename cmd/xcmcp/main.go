// Command xcmcp is a MCP server that exposes various tools for interacting with Xcode projects, simulators, devices, and related resources. It is designed to be used as a companion process for development tools that need to perform operations on Xcode projects or simulators without directly invoking xcodebuild or simctl from the client side.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"

	"github.com/tmc/axmcp/internal/macsigning"
	"github.com/tmc/axmcp/internal/ui"
	"github.com/tmc/axmcp/internal/ui/permissions"
	"github.com/tmc/axmcp/internal/xcmcp"
	"github.com/tmc/macgo"
)

func main() {
	// Handle `xcmcp hook` before macgo.Start so PreToolUse hooks execute in <5ms
	// without launching an app bundle.
	if len(os.Args) > 1 && os.Args[1] == "hook" {
		os.Exit(xcmcp.RunHook(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}

	runtime.LockOSThread()
	var opts xcmcp.Options
	opts.RegisterFlags(flag.CommandLine)

	// Handle -h/--help before macgo.Start to avoid unnecessary app bundle relaunch.
	for _, arg := range os.Args[1:] {
		if arg == "-h" || arg == "--help" || arg == "-help" {
			fmt.Fprintf(os.Stderr, "Usage: xcmcp [flags]\n\nxcmcp is an MCP server for Xcode projects, simulators, and devices.\n\nFlags:\n")
			flag.PrintDefaults()
			os.Exit(0)
		}
	}

	// Force new instance to ensure each CLI invocation gets a dedicated app instance with fresh pipes
	os.Setenv("MACGO_OPEN_NEW_INSTANCE", "1")

	// Initialize macgo for TCC identity (prefers Developer ID so Accessibility
	// grants survive rebuilds; falls back to ad-hoc if no Developer ID exists).
	cfg := macsigning.NewAppConfig(macsigning.AppSpec{
		Name:        "xcmcp",
		BundleID:    "dev.tmc.xcmcp",
		Permissions: []macgo.Permission{macgo.Accessibility},
		AccessibilityUsage: "xcmcp uses Accessibility to automate Xcode dialogs, targets, and Simulator UI.",
		AppleEventsUsage:   "xcmcp may coordinate with Xcode and Simulator via Apple Events.",
	})
	permissions.ConfigureIdentity("xcmcp", cfg.BundleID)
	ui.ConfigureIdentity("xcmcp", cfg.BundleID)
	// ForceDirectExecution is off so macgo manages the signed app bundle for TCC.

	if err := macgo.Start(cfg); err != nil {
		log.Fatalf("macgo start failed: %v", err)
	}
	if len(os.Args) > 1 && os.Args[1] == "permissions" {
		os.Exit(xcmcp.RunPermissionsCLI(os.Args[2:], os.Stdout, os.Stderr))
	}
	flag.Parse()
	opts.Run()
}
