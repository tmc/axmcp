package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/xcodewizard"
)

var xcodeCmd = &cobra.Command{
	Use:   "xcode",
	Short: "Drive Xcode via accessibility automation",
}

var xcodeAddTargetCmd = &cobra.Command{
	Use:   "add-target",
	Short: "Add a new target via File > New > Target wizard",
	Example: `  xc xcode add-target --template "Widget Extension" --product NanoclawWidget
  xc xcode add-target --template "Widget Extension" --product NanoclawWidget --platform iOS --embed-in Nanoclaw
  xc xcode add-target --template "App Intent Extension" --product NanoclawIntents --team "My Team"`,
	RunE: func(cmd *cobra.Command, args []string) error {
		template, _ := cmd.Flags().GetString("template")
		product, _ := cmd.Flags().GetString("product")
		bundleID, _ := cmd.Flags().GetString("bundle-id")
		team, _ := cmd.Flags().GetString("team")
		platform, _ := cmd.Flags().GetString("platform")
		embedIn, _ := cmd.Flags().GetString("embed-in")

		if template == "" {
			return errors.New("--template is required")
		}
		if product == "" {
			return errors.New("--product is required")
		}

		app, err := axuiautomation.NewApplication(xcodewizard.XcodeBundleID)
		if err != nil {
			return fmt.Errorf("xcode is not running: %w", err)
		}
		defer app.Close()

		if err := xcodewizard.AddTarget(app, xcodewizard.Options{
			TemplateName: template,
			ProductName:  product,
			BundleID:     bundleID,
			Team:         team,
			Platform:     platform,
			EmbedIn:      embedIn,
		}); err != nil {
			return err
		}

		fmt.Printf("added target %q (template: %s)\n", product, template)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(xcodeCmd)
	xcodeCmd.AddCommand(xcodeAddTargetCmd)

	xcodeAddTargetCmd.Flags().String("template", "", "Target template name (e.g. 'Widget Extension')")
	xcodeAddTargetCmd.Flags().String("product", "", "Product name for the new target")
	xcodeAddTargetCmd.Flags().String("bundle-id", "", "Bundle identifier (optional)")
	xcodeAddTargetCmd.Flags().String("team", "", "Development team name (optional)")
	xcodeAddTargetCmd.Flags().String("platform", "", "Platform tab to select (e.g. iOS, macOS, watchOS, tvOS, visionOS, Multiplatform)")
	xcodeAddTargetCmd.Flags().String("embed-in", "", "Host application target for the 'Embed in Application' popup")
}
