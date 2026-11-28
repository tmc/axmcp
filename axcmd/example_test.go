package axcmd_test

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/axcmd"
)

func ExampleNewCommand() {
	host := &cobra.Command{Use: "mytool"}
	axGroup, err := axcmd.NewCommand(
		axcmd.WithCommands(axcmd.CommandApps, axcmd.CommandTree, axcmd.CommandFind),
	)
	if err != nil {
		panic(err)
	}
	host.AddCommand(axGroup)

	for _, c := range axGroup.Commands() {
		fmt.Println(c.Name())
	}
	// Output:
	// apps
	// find
	// tree
}
