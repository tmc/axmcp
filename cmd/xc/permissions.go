package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/ui/permissions"
)

func init() {
	cmd := &cobra.Command{
		Use:   "permissions",
		Short: "Inspect or request macOS TCC permissions",
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "status",
			Short: "Print TCC permission status as JSON",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				snap := permissions.CurrentSnapshot(permissions.ReqAccessibility)
				return json.NewEncoder(cmd.OutOrStdout()).Encode(snap)
			},
		},
		&cobra.Command{
			Use:   "request",
			Short: "Request Accessibility permission and show onboarding",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				ctx, cancel := context.WithTimeout(cmd.Context(), 8*time.Second)
				_, _ = permissions.Request(ctx, permissions.ReqAccessibility)
				cancel()
				return permissions.OnboardingWindow(cmd.Context(), permissions.ReqAccessibility)
			},
		},
	)
	rootCmd.AddCommand(cmd)
}
