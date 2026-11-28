package main

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/project"
)

var projectCmd = &cobra.Command{
	Use:   "project [path]",
	Short: "Discover project info",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		path := "."
		if len(args) > 0 {
			path = args[0]
		}
		projs, err := project.Discover(path)
		if err != nil {
			return err
		}
		for _, p := range projs {
			fmt.Printf("Project: %s (%s)\n", p.Name, p.Path)
			schemes, _ := p.Schemes(cmd.Context())
			fmt.Println("  Schemes:")
			for _, s := range schemes {
				fmt.Printf("    - %s\n", s)
			}
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(projectCmd)
}
