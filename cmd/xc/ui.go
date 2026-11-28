package main

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/ui"
)

var uiCmd = &cobra.Command{
	Use:   "ui",
	Short: "Interact with Simulator UI",
}

// ...

var uiTapCmd = &cobra.Command{
	Use:   "tap",
	Short: "Tap an element or coordinate",
	Example: `  xc ui tap --id "login_button"
  xc ui tap --udid booted --x 100 --y 200`,
	RunE: func(cmd *cobra.Command, args []string) error {
		id, _ := cmd.Flags().GetString("id")
		x, _ := cmd.Flags().GetFloat64("x")
		y, _ := cmd.Flags().GetFloat64("y")
		udid, _ := cmd.Flags().GetString("udid")
		if udid == "" {
			udid = getUDID(cmd)
		}

		pid, _ := cmd.Flags().GetInt("pid")
		udidChanged := cmd.Flags().Changed("udid") || cmd.InheritedFlags().Changed("udid") || pid != 0

		if udidChanged {
			// iOS Smart Tap
			if x == 0 && y == 0 && id == "" {
				return errors.New("must specify --id or --x and --y")
			}

			device, err := getIOSDevice(udid)
			if err != nil {
				return err
			}

			if id != "" {
				targetX, targetY, found := findElementCenterByID(device, id, pid)
				if !found {
					return fmt.Errorf("element '%s' not found on device %s", id, device.Name())
				}
				x, y = targetX, targetY
				fmt.Printf("Resolved '%s' to (%.1f, %.1f)\n", id, x, y)
			}

			fmt.Printf("Tapping at %.1f, %.1f on device %s (%s)...\n", x, y, device.Name(), device.UDID())
			err = device.Tap(x, y)
			if err != nil {
				return fmt.Errorf("tap failed: %w", err)
			}
			fmt.Println("Tap sent.")
			return nil
		}

		if x != 0 || y != 0 {
			return errors.New("coordinate taps require --udid")
		}
		if id != "" {
			el := ui.ElementByID(id)
			if el == nil {
				return fmt.Errorf("element '%s' not found", id)
			}
			el.Tap()
			fmt.Printf("Tapped element '%s'\n", id)
		} else {
			fmt.Println("Error: must specify --id")
			cmd.Usage()
		}
		return nil
	},
}

var uiTreeCmd = &cobra.Command{
	Use:   "tree",
	Short: "Dump UI hierarchy",
	Example: `  xc ui tree --bundle-id com.apple.finder
  xc ui tree (dumps Simulator)`,
	RunE: func(cmd *cobra.Command, args []string) error {
		bid, _ := cmd.Flags().GetString("bundle-id")
		app := ui.Application()
		if bid != "" {
			app = ui.ApplicationWithBundleID(bid)
		}
		if !app.Exists() {
			target := bid
			if target == "" {
				target = "Simulator (Default)"
			}
			msg := fmt.Sprintf("Error: Application '%s' not found or not accessible.\nPlease check Accessibility Permissions for Terminal/xc.\n", target)
			fmt.Println(msg)
			return nil
		}
		el := app.Element()
		if el == nil {
			fmt.Println("Error: application element is not accessible.")
			return nil
		}
		fmt.Println(el.VisualTree())
		return nil
	},
}

var uiInspectCmd = &cobra.Command{
	Use:   "inspect",
	Short: "Inspect element attributes (JSON)",
	Example: `  xc ui inspect --bundle-id com.apple.finder
  xc ui inspect "accessibility_id"`,
	RunE: func(cmd *cobra.Command, args []string) error {
		var el *ui.Element
		bid, _ := cmd.Flags().GetString("bundle-id")

		if bid != "" {
			app := ui.NewApp(bid)
			app.Activate()
			el = app.Element()
		} else if len(args) > 0 {
			el = ui.ElementByID(args[0])
		} else {
			el = ui.Application().Element()
		}
		if el == nil {
			return errors.New("element not found")
		}

		attrs := el.Attributes()
		fmt.Printf("{\n")
		fmt.Printf("  \"label\": %q,\n", attrs.Label)
		fmt.Printf("  \"identifier\": %q,\n", attrs.Identifier)
		fmt.Printf("  \"title\": %q,\n", attrs.Title)
		fmt.Printf("  \"value\": %q,\n", attrs.Value)
		fmt.Printf("  \"frame\": {\"x\": %f, \"y\": %f, \"w\": %f, \"h\": %f},\n", attrs.Frame.Origin.X, attrs.Frame.Origin.Y, attrs.Frame.Size.Width, attrs.Frame.Size.Height)
		fmt.Printf("  \"enabled\": %v,\n", attrs.Enabled)
		fmt.Printf("  \"selected\": %v,\n", attrs.Selected)
		fmt.Printf("  \"has_focus\": %v\n", attrs.HasFocus)
		fmt.Printf("}\n")
		return nil
	},
}

var uiQueryCmd = &cobra.Command{
	Use:   "query",
	Short: "Query UI elements",
	Long: `Query UI elements with various filters.
Filters matches using AND logic (all conditions must match).
Supports searching by Role, Title (contains), Label (contains), and Accessibility Identifier (exact).`,
	Example: `  xc ui query --bundle-id com.apple.finder --role AXWindow
  xc ui query --bundle-id com.apple.dt.Xcode --title "Welcome"
  xc ui query --id "submit_button" --count
  xc ui query --role AXButton --label "Save"`,
	RunE: func(cmd *cobra.Command, args []string) error {
		bid, _ := cmd.Flags().GetString("bundle-id")
		role, _ := cmd.Flags().GetString("role")
		title, _ := cmd.Flags().GetString("title")
		label, _ := cmd.Flags().GetString("label")
		id, _ := cmd.Flags().GetString("id")
		countOnly, _ := cmd.Flags().GetBool("count")

		var app *ui.App
		if bid != "" {
			app = ui.ApplicationWithBundleID(bid)
		} else {
			app = ui.Application()
		}

		if !app.Exists() {
			return errors.New("application not found or not running")
		}

		query := ui.QueryParams{
			Role:       role,
			Title:      title,
			Label:      label,
			Identifier: id,
		}

		matches := app.Element().Query(query)

		if countOnly {
			fmt.Printf("%d\n", len(matches))
			return nil
		}

		for _, m := range matches {
			attrs := m.Attributes()
			var idStr, labelStr, titleStr string
			if attrs.Identifier != "" {
				idStr = fmt.Sprintf("id=%q ", attrs.Identifier)
			}
			if attrs.Label != "" {
				labelStr = fmt.Sprintf("label=%q ", attrs.Label)
			}
			if attrs.Title != "" {
				titleStr = fmt.Sprintf("title=%q ", attrs.Title)
			}
			fmt.Printf("- %s: %s%s%s\n", m.Role(), idStr, labelStr, titleStr)
		}
		return nil
	},
}

var uiScreenshotCmd = &cobra.Command{
	Use:   "screenshot",
	Short: "Take a screenshot of an element",
	Example: `  xc ui screenshot --id "login_button"
  xc ui screenshot --bundle-id com.apple.finder --output finder.png`,
	RunE: func(cmd *cobra.Command, args []string) error {
		bid, _ := cmd.Flags().GetString("bundle-id")
		id, _ := cmd.Flags().GetString("id")
		output, _ := cmd.Flags().GetString("output")

		var el *ui.Element

		if bid != "" {
			app := ui.ApplicationWithBundleID(bid)
			if !app.Exists() {
				return errors.New("application not found or not running")
			}
			if id != "" {
				matches := app.Element().Query(ui.QueryParams{Identifier: id})
				if len(matches) > 0 {
					el = matches[0]
				} else {
					return fmt.Errorf("element with id '%s' not found in app '%s'", id, bid)
				}
			} else {
				el = app.Element()
				attr := el.Attributes()
				if attr.Frame.Size.Width == 0 && attr.Frame.Size.Height == 0 {
					windows := el.Windows()
					if len(windows) > 0 {
						fmt.Printf("Using first window: '%s'\n", windows[0].Title())
						el = windows[0]
					}
				}
			}
		} else if id != "" {
			el = ui.ElementByID(id)
		} else {
			el = ui.Application().Element()
		}

		if el == nil {
			return errors.New("element not found")
		}

		data, err := el.Screenshot()
		if err != nil {
			return fmt.Errorf("screenshot failed: %w", err)
		}
		if err := os.WriteFile(output, data, 0644); err != nil {
			return fmt.Errorf("failed to write to %s: %v", output, err)
		}
		fmt.Printf("Screenshot saved to %s\n", output)
		return nil
	},
}

var uiWaitCmd = &cobra.Command{
	Use:   "wait",
	Short: "Wait for an element to exist",
	Example: `  xc ui wait --id "loaded_content"
  xc ui wait --id "login_button" --timeout 10`,
	RunE: func(cmd *cobra.Command, args []string) error {
		id, _ := cmd.Flags().GetString("id")
		timeout, _ := cmd.Flags().GetFloat64("timeout")

		if id == "" {
			return errors.New("--id is required")
		}

		if timeout == 0 {
			timeout = 5.0
		}

		start := time.Now()
		found := false
		for time.Since(start).Seconds() < timeout {
			el := ui.ElementByID(id)
			if el != nil && el.Exists() {
				found = true
				break
			}
			time.Sleep(200 * time.Millisecond)
		}

		if found {
			fmt.Printf("Element '%s' found.\n", id)
		} else {
			return fmt.Errorf("element '%s' not found after %.1fs", id, timeout)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(uiCmd)
	uiCmd.AddCommand(uiTreeCmd)
	uiCmd.AddCommand(uiTapCmd)
	uiCmd.AddCommand(uiInspectCmd)
	uiCmd.AddCommand(uiQueryCmd)
	uiCmd.AddCommand(uiScreenshotCmd)
	uiCmd.AddCommand(uiWaitCmd)
	uiTapCmd.Flags().String("id", "", "Accessibility Identifier")
	uiTapCmd.Flags().Float64("x", 0, "X coordinate")
	uiTapCmd.Flags().Float64("y", 0, "Y coordinate")
	uiTapCmd.Flags().Int("pid", 0, "Target Process ID (iOS only)")
	uiInspectCmd.Flags().String("bundle-id", "", "Target application Bundle ID")
	uiTreeCmd.Flags().String("bundle-id", "", "Target application Bundle ID")
	uiScreenshotCmd.Flags().String("bundle-id", "", "Target application Bundle ID")
	uiScreenshotCmd.Flags().String("id", "", "Accessibility Identifier")
	uiScreenshotCmd.Flags().String("output", "screenshot.png", "Output filename")
	uiWaitCmd.Flags().String("id", "", "Accessibility Identifier to wait for")
	uiWaitCmd.Flags().Float64("timeout", 5.0, "Timeout in seconds")
	uiQueryCmd.Flags().String("bundle-id", "", "Target application Bundle ID")
	uiQueryCmd.Flags().String("role", "", "Filter by AXRole (e.g. AXButton)")
	uiQueryCmd.Flags().String("title", "", "Filter by Title (contains)")
	uiQueryCmd.Flags().String("label", "", "Filter by Label (contains)")
	uiQueryCmd.Flags().String("id", "", "Filter by Accessibility Identifier (exact)")
	uiQueryCmd.Flags().Bool("count", false, "Only print count of matches")
}
