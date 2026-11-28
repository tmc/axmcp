package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/screen"
)

var screenCmd = &cobra.Command{
	Use:   "screen",
	Short: "Screen capture and recording",
}

var screenShotCmd = &cobra.Command{
	Use:   "shot [filename]",
	Short: "Take a screenshot",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		filename := "screenshot.png"
		if len(args) > 0 {
			filename = args[0]
		}

		udid := getUDID(cmd)
		data, err := screen.CaptureSimulator(cmd.Context(), udid)
		if err != nil {
			return err
		}

		if filename == "-" {
			os.Stdout.Write(data)
		} else {
			if err := os.WriteFile(filename, data, 0644); err != nil {
				return fmt.Errorf("failed to write file: %w", err)
			}
			fmt.Printf("Screenshot saved to %s\n", filename)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(screenCmd)
	screenCmd.AddCommand(screenShotCmd)
}
