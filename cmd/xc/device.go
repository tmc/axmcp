package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/simctl"
	"github.com/tmc/axmcp/internal/ui"
)

var deviceCmd = &cobra.Command{
	Use:   "device",
	Short: "Control device hardware",
}

var deviceOrientationCmd = &cobra.Command{
	Use:   "orientation [portrait|landscape|...]",
	Short: "Get or set device orientation",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			val, err := simctl.Orientation(cmd.Context(), "booted")
			if err != nil {
				return fmt.Errorf("error getting orientation: %w", err)
			}
			fmt.Printf("Current orientation: %s\n", val)
			return nil
		}

		val := 1 // Portrait
		switch args[0] {
		case "portrait":
			val = 1
		case "landscape":
			val = 3 // LandscapeLeft
		case "landscape-left":
			val = 3
		case "landscape-right":
			val = 4
		case "upside-down":
			val = 2
		default:
			return errors.New("unknown orientation. Use portrait, landscape, landscape-left, landscape-right, or upside-down")
		}
		ui.SharedDevice().SetOrientation(val)
		fmt.Printf("Set orientation to %s\n", args[0])
		return nil
	},
}

var deviceAppearanceCmd = &cobra.Command{
	Use:   "appearance [light|dark]",
	Short: "Set device appearance",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		mode := args[0]
		if mode != "light" && mode != "dark" {
			return errors.New("use 'light' or 'dark'")
		}
		if err := simctl.SetAppearance(cmd.Context(), "booted", mode); err != nil {
			return err
		}
		fmt.Printf("Set appearance to %s\n", mode)
		return nil
	},
}

var deviceHomeCmd = &cobra.Command{
	Use:   "home",
	Short: "Press Home button",
	Run:   func(cmd *cobra.Command, args []string) { ui.SharedDevice().PressHome() },
}

var deviceVolumeUpCmd = &cobra.Command{
	Use:   "volume-up",
	Short: "Press Volume Up",
	Run:   func(cmd *cobra.Command, args []string) { ui.SharedDevice().PressVolumeUp() },
}

var deviceVolumeDownCmd = &cobra.Command{
	Use:   "volume-down",
	Short: "Press Volume Down",
	Run:   func(cmd *cobra.Command, args []string) { ui.SharedDevice().PressVolumeDown() },
}

var deviceLockCmd = &cobra.Command{
	Use:   "lock",
	Short: "Press Lock/Side button",
	Run:   func(cmd *cobra.Command, args []string) { ui.SharedDevice().PressLock() },
}

// xc device privacy <action> <service> <bundleID>
var devicePrivacyCmd = &cobra.Command{
	Use:   "privacy [action] [service] [bundleID]",
	Short: "Manage privacy permissions",
	Long: `Manage privacy permissions for a bundle identifier.
Actions: grant, revoke, reset
Services: all, calendar, contacts, location, location-always, photos, microphone, camera, etc.`,
	Args: cobra.RangeArgs(2, 3),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		action := args[0]
		service := args[1]
		bid := ""
		if len(args) > 2 {
			bid = args[2]
		}
		udid := getUDID(cmd)

		if err := simctl.SetPrivacy(ctx, udid, action, service, bid); err != nil {
			return err
		}
		fmt.Printf("Privacy %s %s %s\n", action, service, bid)
		return nil
	},
}

// xc device location <lat> <lon>
var deviceLocationCmd = &cobra.Command{
	Use:   "location [lat] [lon]",
	Short: "Set device location",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		var lat, lon float64
		fmt.Sscanf(args[0], "%f", &lat)
		fmt.Sscanf(args[1], "%f", &lon)
		udid := getUDID(cmd)

		if err := simctl.SetLocation(ctx, udid, lat, lon); err != nil {
			return err
		}
		fmt.Printf("Location set to %f, %f\n", lat, lon)
		return nil
	},
}

// xc device open-url <url>
var deviceOpenURLCmd = &cobra.Command{
	Use:   "open-url [url]",
	Short: "Open a URL on the device",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		udid := getUDID(cmd)
		if err := simctl.OpenURL(ctx, udid, args[0]); err != nil {
			return err
		}
		fmt.Printf("Opened URL: %s\n", args[0])
		return nil
	},
}

// xc device add-media <path>
var deviceAddMediaCmd = &cobra.Command{
	Use:   "add-media [path]",
	Short: "Add photo/video to device library",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		udid := getUDID(cmd)
		path := args[0]
		if err := simctl.AddMedia(ctx, udid, path); err != nil {
			return err
		}
		fmt.Printf("Added media: %s\n", path)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(deviceCmd)
	deviceCmd.AddCommand(deviceHomeCmd)
	deviceCmd.AddCommand(deviceVolumeUpCmd)
	deviceCmd.AddCommand(deviceVolumeDownCmd)
	deviceCmd.AddCommand(deviceLockCmd)
	deviceCmd.AddCommand(deviceOrientationCmd)
	deviceCmd.AddCommand(deviceAppearanceCmd)

	// New commands
	deviceCmd.AddCommand(devicePrivacyCmd)
	deviceCmd.AddCommand(deviceLocationCmd)
	deviceCmd.AddCommand(deviceOpenURLCmd)
	deviceCmd.AddCommand(deviceAddMediaCmd)
}
