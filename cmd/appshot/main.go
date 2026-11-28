// Command appshot captures a running window as accessibility context and an
// optional image.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/axengine"
	"github.com/tmc/axmcp/internal/buildversion"
	"github.com/tmc/axmcp/internal/macsigning"
	"github.com/tmc/axmcp/internal/ui"
	"github.com/tmc/axmcp/internal/ui/permissions"
	"github.com/tmc/macgo"
)

func main() {
	runtime.LockOSThread()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := newCommand(startApp).ExecuteContext(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		os.Exit(1)
	}
}

func newCommand(start func() error) *cobra.Command {
	cmd := axengine.NewAppshotCommand()
	cmd.Version = buildversion.String()
	// Cobra handles help and version before it calls PreRunE.
	cmd.PreRunE = func(*cobra.Command, []string) error {
		if err := start(); err != nil {
			return fmt.Errorf("start appshot: %w", err)
		}
		return nil
	}
	return cmd
}

func startApp() error {
	const name = "appshot"
	cfg := macgo.NewConfig().
		WithAppName(name).
		WithPermissions(macgo.Accessibility, macgo.ScreenRecording).
		WithUsageDescription("NSAccessibilityUsageDescription", "Appshot uses Accessibility to capture the structure of a running window.").
		WithUsageDescription("NSScreenCaptureUsageDescription", "Appshot uses Screen Recording to capture an image of a running window.").
		WithInfo("NSSupportsAutomaticTermination", false).
		WithUIMode(macgo.UIModeAccessory)
	cfg.BundleID = "dev.tmc.appshot"
	cfg.ForceDirectExecution = true
	cfg = macsigning.Configure(cfg)
	ui.ConfigureIdentity(name, cfg.BundleID)
	permissions.ConfigureIdentity(name, cfg.BundleID)
	return macgo.Start(cfg)
}
