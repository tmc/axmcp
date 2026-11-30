package main

import (
	"fmt"
	"os"
	"runtime"

	"github.com/spf13/cobra"
	"github.com/tmc/apple/appkit"
	"github.com/tmc/axmcp/internal/macsigning"
	"github.com/tmc/axmcp/internal/ui"
	"github.com/tmc/axmcp/internal/ui/permissions"
	"github.com/tmc/macgo"
)

func main() {
	runtime.LockOSThread()

	// Handle -h/--help before macgo.Start to avoid app bundle relaunch.
	for _, arg := range os.Args[1:] {
		if arg == "-h" || arg == "--help" || arg == "-help" || arg == "help" {
			_ = rootCmd.Help()
			return
		}
	}

	// Initialize macgo for TCC identity (prefers Developer ID so Accessibility
	// grants survive rebuilds; falls back to ad-hoc if no Developer ID exists).
	cfg := macsigning.NewAppConfig(macsigning.AppSpec{
		Name:               "xc",
		BundleID:           "dev.tmc.xc",
		Permissions:        []macgo.Permission{macgo.Accessibility},
		AccessibilityUsage: "xc uses Accessibility to inspect and automate Xcode and Simulator UI.",
	})
	permissions.ConfigureIdentity("xc", cfg.BundleID)
	ui.ConfigureIdentity("xc", cfg.BundleID)

	if err := macgo.Start(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "macgo start failed: %v\n", err)
		os.Exit(1)
	}

	// Initialize AppKit
	_ = appkit.GetNSApplicationClass().SharedApplication()

	ui.CheckTrust()

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "xc: %v\n", err)
		os.Exit(1)
	}
}

var rootCmd = &cobra.Command{
	Use:           "xc",
	SilenceErrors: true,
	SilenceUsage:  true,
	Short:         "Xcode development CLI tool",
	Long:          `xc is a CLI tool for managing Xcode projects, simulators, and UI automation, powered by xcmcp libraries.`,
}

func init() {
	rootCmd.PersistentFlags().String("udid", "", "Target Simulator UDID")
}

// Helper to get UDID from flag or default to "booted"
func getUDID(cmd *cobra.Command) string {
	udid, _ := cmd.Flags().GetString("udid")
	if udid == "" {
		return "booted"
	}
	return udid
}
