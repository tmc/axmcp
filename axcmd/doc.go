// Package axcmd provides embeddable Cobra commands for macOS Accessibility API
// navigation, querying, and interaction.
//
// Callers can mount the full command group or a chosen subset into any Cobra
// CLI without pulling in the MCP server or screenshot/OCR dependencies:
//
//	root := &cobra.Command{Use: "mycli"}
//	axRoot, err := axcmd.NewCommand(
//		axcmd.WithCommands(axcmd.CommandApps, axcmd.CommandTree, axcmd.CommandFind),
//	)
//	if err != nil {
//		return err
//	}
//	root.AddCommand(axRoot)
//
// Individual subcommands can also be attached directly to an existing parent:
//
//	axcmd.AddPersistentFlags(root)
//	cmds, err := axcmd.Commands(axcmd.WithCommands(axcmd.ReadOnlyCommands()...))
//	if err != nil {
//		return err
//	}
//	root.AddCommand(cmds...)
package axcmd
