// Command ax is a CLI for macOS Accessibility API navigation with dynamic tab completion.
package main

import (
	"fmt"
	"os"
	"runtime"

	"github.com/tmc/axmcp/axcmd"
	"github.com/tmc/axmcp/internal/macsigning"
	"github.com/tmc/axmcp/internal/ui"
	"github.com/tmc/axmcp/internal/ui/permissions"
	"github.com/tmc/macgo"
)

func main() {
	runtime.LockOSThread()

	rootCmd, err := axcmd.NewCommand()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ax: %v\n", err)
		os.Exit(1)
	}

	// Handle -h/--help before macgo.Start to avoid app bundle relaunch.
	for _, arg := range os.Args[1:] {
		if arg == "-h" || arg == "--help" || arg == "-help" || arg == "help" {
			_ = rootCmd.Help()
			os.Exit(0)
		}
	}

	cfg := macgo.NewConfig().
		WithAppName("ax").
		WithPermissions(macgo.Accessibility).
		WithAdHocSign()
	cfg.BundleID = "dev.tmc.ax"
	cfg = macsigning.Configure(cfg)
	permissions.ConfigureIdentity("ax", cfg.BundleID)
	ui.ConfigureIdentity("ax", cfg.BundleID)

	if err := macgo.Start(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "macgo start failed: %v\n", err)
		os.Exit(1)
	}

	ui.CheckTrust()

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
