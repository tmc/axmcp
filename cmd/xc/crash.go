package main

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/crash"
)

var crashCmd = &cobra.Command{
	Use:   "crash",
	Short: "Diagnostics and crash reporting",
}

var crashListCmd = &cobra.Command{
	Use:   "list",
	Short: "List crash reports",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		query, _ := cmd.Flags().GetString("query")
		limit, _ := cmd.Flags().GetInt("limit")
		afterStr, _ := cmd.Flags().GetString("after")

		var after time.Time
		if afterStr != "" {
			d, err := time.ParseDuration(afterStr)
			if err == nil {
				after = time.Now().Add(-d)
			} else {
				return fmt.Errorf("invalid duration: %w", err)
			}
		}

		opts := crash.ListOptions{
			Query: query,
			Limit: limit,
			After: after,
		}

		reports, err := crash.List(ctx, opts)
		if err != nil {
			return err
		}

		for _, r := range reports {
			fmt.Printf("%s\t%s\t%s\n", r.ModTime.Format(time.Kitchen), r.Process, r.Name)
		}
		return nil
	},
}

var crashReadCmd = &cobra.Command{
	Use:   "read [path]",
	Short: "Read a crash report",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		content, err := crash.Read(ctx, args[0])
		if err != nil {
			return err
		}
		fmt.Println(content)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(crashCmd)
	crashCmd.AddCommand(crashListCmd)
	crashCmd.AddCommand(crashReadCmd)
	crashListCmd.Flags().String("query", "", "Filter by process name")
	crashListCmd.Flags().Int("limit", 10, "Limit results")
	crashListCmd.Flags().String("after", "", "Show crashes after duration (e.g. 24h)")
}
