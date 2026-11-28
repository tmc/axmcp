package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/simctl"
	"github.com/tmc/axmcp/internal/ui"
)

var appCmd = &cobra.Command{
	Use:   "app",
	Short: "Control application lifecycle",
}

var appLaunchCmd = &cobra.Command{
	Use:   "launch [bundleID]",
	Short: "Launch an application",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		bid := ""
		if len(args) > 0 {
			bid = args[0]
		}

		udid := getUDID(cmd)
		udidChanged := cmd.Flags().Changed("udid") || cmd.InheritedFlags().Changed("udid")

		if udidChanged {
			fmt.Printf("Launching %s on device %s...\n", bid, udid)
			ctx := cmd.Context()

			// iOS Launch via simctl
			if err := simctl.LaunchApp(ctx, udid, bid, nil); err != nil {
				return fmt.Errorf("error launching app: %w", err)
			}
			fmt.Printf("Launched %s\n", bid)
		} else {
			// macOS Launch
			ui.NewApp(bid).Launch()
			fmt.Printf("Launched %s\n", bid)
		}
		return nil
	},
}

var appTerminateCmd = &cobra.Command{
	Use:   "terminate [bundleID]",
	Short: "Terminate an application",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		bid := ""
		if len(args) > 0 {
			bid = args[0]
		}

		udid := getUDID(cmd)
		udidChanged := cmd.Flags().Changed("udid") || cmd.InheritedFlags().Changed("udid")

		if udidChanged {
			ctx := cmd.Context()
			if err := simctl.Terminate(ctx, udid, bid); err != nil {
				return fmt.Errorf("error terminating app: %w", err)
			}
			fmt.Printf("Terminated %s on device %s\n", bid, udid)
		} else {
			ui.NewApp(bid).Terminate()
			fmt.Printf("Terminated %s\n", bid)
		}
		return nil
	},
}

var appInstallCmd = &cobra.Command{
	Use:   "install [path]",
	Short: "Install an application (.app)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		path := args[0]
		udid := getUDID(cmd)
		udidChanged := cmd.Flags().Changed("udid") || cmd.InheritedFlags().Changed("udid")

		if udidChanged {
			if err := simctl.InstallApp(cmd.Context(), udid, path); err != nil {
				return fmt.Errorf("error installing app: %w", err)
			}
			fmt.Printf("Installed %s on device %s\n", path, udid)
		} else {
			return errors.New("'install' for macOS is not supported. Use --udid to install on Simulator")
		}
		return nil
	},
}

var appUninstallCmd = &cobra.Command{
	Use:   "uninstall [bundleID]",
	Short: "Uninstall an application",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		bid := args[0]
		udid := getUDID(cmd)
		udidChanged := cmd.Flags().Changed("udid") || cmd.InheritedFlags().Changed("udid")

		if udidChanged {
			if err := simctl.UninstallApp(cmd.Context(), udid, bid); err != nil {
				return fmt.Errorf("error uninstalling app: %w", err)
			}
			fmt.Printf("Uninstalled %s from device %s\n", bid, udid)
		} else {
			return errors.New("'uninstall' for macOS is not supported. Use --udid to uninstall from Simulator")
		}
		return nil
	},
}

var appLogsCmd = &cobra.Command{
	Use:   "logs [bundleID|processName]",
	Short: "Get application logs",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		query := args[0]
		duration, _ := cmd.Flags().GetString("duration")

		logs, err := simctl.AppLogs(cmd.Context(), getUDID(cmd), query, duration)
		if err != nil {
			return fmt.Errorf("error getting logs: %w", err)
		}
		fmt.Println(logs)
		return nil
	},
}

var appListCmd = &cobra.Command{
	Use:   "list [udid]",
	Short: "List installed applications",
	RunE: func(cmd *cobra.Command, args []string) error {
		udid := getUDID(cmd)
		if len(args) > 0 {
			udid = args[0]
		}
		showAll, _ := cmd.Flags().GetBool("all")

		out, err := simctl.ListApps(cmd.Context(), udid)
		if err != nil {
			return err
		}

		lines := strings.Split(out, "\n")
		for _, line := range lines {
			if !showAll && strings.Contains(line, "com.apple.") {
				continue
			}
			if strings.TrimSpace(line) == "" {
				continue
			}
			fmt.Println(line)
		}
		return nil
	},
}

var appRunningCmd = &cobra.Command{
	Use:   "running [udid]",
	Short: "List running applications/services",
	RunE: func(cmd *cobra.Command, args []string) error {
		udid := getUDID(cmd)
		if len(args) > 0 {
			udid = args[0]
		}
		showAll, _ := cmd.Flags().GetBool("all")

		out, err := simctl.ListRunningApps(cmd.Context(), udid)
		if err != nil {
			return err
		}

		// out is already []string
		lines := out
		for _, line := range lines {
			if !showAll && strings.Contains(line, "com.apple.") {
				continue
			}
			if strings.TrimSpace(line) == "" {
				continue
			}
			fmt.Println(line)
		}
		return nil
	},
}

// xc app container <bundleID>
var appContainerCmd = &cobra.Command{
	Use:   "container [bundleID]",
	Short: "Get app container path",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		udid := getUDID(cmd)
		bid := args[0]

		path, err := simctl.AppContainer(ctx, udid, bid, "data")
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(appCmd)
	appCmd.AddCommand(appLaunchCmd)
	appCmd.AddCommand(appTerminateCmd)
	appCmd.AddCommand(appListCmd)
	appCmd.AddCommand(appRunningCmd)
	appCmd.AddCommand(appInstallCmd)
	appCmd.AddCommand(appUninstallCmd)
	appCmd.AddCommand(appLogsCmd)
	appCmd.AddCommand(appContainerCmd)
	appListCmd.Flags().Bool("all", false, "Show system applications (com.apple.*)")
	appRunningCmd.Flags().Bool("all", false, "Show system applications (com.apple.*)")
	appLogsCmd.Flags().String("duration", "5m", "Lookback duration (e.g. 1h, 15m)")
}
