package main

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/xcodebuild"
)

var buildCmd = &cobra.Command{
	Use:   "build",
	Short: "Build current scheme",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		scheme, _ := cmd.Flags().GetString("scheme")
		dest, _ := cmd.Flags().GetString("destination")

		if scheme == "" {
			return errors.New("--scheme is required")
		}

		res, err := xcodebuild.Build(ctx, xcodebuild.BuildOptions{
			Scheme:      scheme,
			Destination: dest,
		})
		if err != nil {
			return fmt.Errorf("build failed: %w", err)
		}
		printBuildResult(res)
		return nil
	},
}

var testCmd = &cobra.Command{
	Use:   "test",
	Short: "Test current scheme",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		scheme, _ := cmd.Flags().GetString("scheme")
		dest, _ := cmd.Flags().GetString("destination")

		if scheme == "" {
			return errors.New("--scheme is required")
		}

		res, err := xcodebuild.Test(ctx, xcodebuild.BuildOptions{
			Scheme:      scheme,
			Destination: dest,
		})
		if err != nil {
			return fmt.Errorf("test failed: %w", err)
		}
		printBuildResult(res)
		return nil
	},
}

func printBuildResult(res *xcodebuild.BuildResult) {
	if res.Success {
		fmt.Println("✅ Succeeded")
	} else {
		fmt.Println("❌ Failed")
	}
	fmt.Printf("Duration: %d ms\n", res.Duration.Milliseconds())
	if len(res.Errors) > 0 {
		fmt.Println("\nErrors:")
		for _, e := range res.Errors {
			fmt.Printf("- %s\n", e)
		}
	}
}

func init() {
	rootCmd.AddCommand(buildCmd)
	rootCmd.AddCommand(testCmd)
	buildCmd.Flags().String("scheme", "", "Scheme to build")
	buildCmd.Flags().String("destination", "", "Destination specifier")
	testCmd.Flags().String("scheme", "", "Scheme to test")
	testCmd.Flags().String("destination", "", "Destination specifier")
}
