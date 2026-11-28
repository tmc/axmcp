package main

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/devicectl"
)

var physicalCmd = &cobra.Command{
	Use:   "physical",
	Short: "Manage physical iOS/macOS devices",
	Long:  `Commands for interacting with physical devices connected via USB or network.`,
}

var physicalListCmd = &cobra.Command{
	Use:   "list",
	Short: "List connected physical devices",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		devices, err := devicectl.ListDevices(ctx)
		if err != nil {
			return err
		}

		if len(devices) == 0 {
			fmt.Println("No physical devices found.")
			return nil
		}

		fmt.Printf("Found %d device(s):\n\n", len(devices))
		for _, d := range devices {
			conn := d.ConnectionType
			if conn == "" {
				conn = "unknown"
			}
			fmt.Printf("%-40s %s (%s %s, %s)\n", d.Name, d.Identifier, d.Platform, d.OSVersion, conn)
		}
		return nil
	},
}

var physicalInfoCmd = &cobra.Command{
	Use:   "info [identifier]",
	Short: "Get detailed info about a physical device",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		info, err := devicectl.DeviceInfo(ctx, args[0])
		if err != nil {
			return err
		}

		jsonData, _ := json.MarshalIndent(info, "", "  ")
		fmt.Println(string(jsonData))
		return nil
	},
}

var physicalInstallCmd = &cobra.Command{
	Use:   "install [identifier] [app-path]",
	Short: "Install an app (.app or .ipa) on a physical device",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if err := devicectl.InstallApp(ctx, args[0], args[1]); err != nil {
			return err
		}
		fmt.Println("App installed successfully.")
		return nil
	},
}

var physicalUninstallCmd = &cobra.Command{
	Use:   "uninstall [identifier] [bundle-id]",
	Short: "Uninstall an app from a physical device",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if err := devicectl.UninstallApp(ctx, args[0], args[1]); err != nil {
			return err
		}
		fmt.Println("App uninstalled successfully.")
		return nil
	},
}

var physicalLaunchCmd = &cobra.Command{
	Use:   "launch [identifier] [bundle-id]",
	Short: "Launch an app on a physical device",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if err := devicectl.LaunchApp(ctx, args[0], args[1]); err != nil {
			return err
		}
		fmt.Println("App launched successfully.")
		return nil
	},
}

var physicalTerminateCmd = &cobra.Command{
	Use:   "terminate [identifier] [bundle-id]",
	Short: "Terminate an app on a physical device",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if err := devicectl.TerminateApp(ctx, args[0], args[1]); err != nil {
			return err
		}
		fmt.Println("App terminated successfully.")
		return nil
	},
}

var physicalRebootCmd = &cobra.Command{
	Use:   "reboot [identifier]",
	Short: "Reboot a physical device",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if err := devicectl.RebootDevice(ctx, args[0]); err != nil {
			return err
		}
		fmt.Println("Device rebooting...")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(physicalCmd)

	physicalCmd.AddCommand(physicalListCmd)
	physicalCmd.AddCommand(physicalInfoCmd)
	physicalCmd.AddCommand(physicalInstallCmd)
	physicalCmd.AddCommand(physicalUninstallCmd)
	physicalCmd.AddCommand(physicalLaunchCmd)
	physicalCmd.AddCommand(physicalTerminateCmd)
	physicalCmd.AddCommand(physicalRebootCmd)
}
