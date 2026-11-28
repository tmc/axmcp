package axmcp_test

import (
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"github.com/tmc/axmcp"
)

func ExampleRegisterTools() {
	server := mcp.NewServer(&mcp.Implementation{Name: "my-mcp", Version: "1.0.0"}, nil)
	if err := axmcp.RegisterTools(server,
		axmcp.WithGroups(axmcp.GroupInspect),
		axmcp.WithExcludeTools(axmcp.ToolMenuRead),
	); err != nil {
		panic(err)
	}
	tools, _ := axmcp.ResolveTools(
		axmcp.WithGroups(axmcp.GroupInspect),
		axmcp.WithExcludeTools(axmcp.ToolMenuRead),
	)
	fmt.Println(len(tools))
	// Output:
	// 6
}

func ExampleNewCommand() {
	host := &cobra.Command{Use: "mytool"}
	sub, err := axmcp.NewCommand(
		axmcp.WithUse("ax"),
		axmcp.WithCommands(axmcp.CommandApps, axmcp.CommandFind, axmcp.CommandScreenshot),
	)
	if err != nil {
		panic(err)
	}
	host.AddCommand(sub)
	for _, c := range sub.Commands() {
		fmt.Println(c.Name())
	}
	// Output:
	// apps
	// find
	// screenshot
}
