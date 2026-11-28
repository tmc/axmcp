package main

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/simctl"
)

var simsCmd = &cobra.Command{
	Use:   "sims",
	Short: "Manage simulators",
}

var simsListCmd = &cobra.Command{
	Use:   "list",
	Short: "List simulators (default)",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		sims, err := simctl.List(ctx)
		if err != nil {
			return err
		}
		for _, s := range sims {
			status := "🔴"
			if s.State == "Booted" {
				status = "🟢"
			} else if !s.IsAvailable {
				status = "⚪️"
			}
			fmt.Printf("%s %-40s %s (%s)\n", status, s.Name, s.UDID, s.Runtime)
		}
		return nil
	},
}

var simsBootCmd = &cobra.Command{
	Use:   "boot [udid]",
	Short: "Boot a simulator",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := simctl.Boot(cmd.Context(), args[0]); err != nil {
			return err
		}
		fmt.Println("Booted.")
		return nil
	},
}

var simsShutdownCmd = &cobra.Command{
	Use:   "shutdown [udid]",
	Short: "Shutdown a simulator",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := simctl.Shutdown(cmd.Context(), args[0]); err != nil {
			return err
		}
		fmt.Println("Shutdown.")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(simsCmd)
	simsCmd.AddCommand(simsListCmd)
	simsCmd.AddCommand(simsBootCmd)
	simsCmd.AddCommand(simsShutdownCmd)
}
