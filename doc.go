// Package axmcp exposes embeddable macOS Accessibility MCP tools and Cobra
// CLI commands for reuse in other servers and command-line tools, and
// documents the axmcp module.
//
// # Embedding MCP tools
//
// Register all AX tools or a chosen subset on any *mcp.Server:
//
//	if err := axmcp.RegisterTools(server,
//		axmcp.WithGroups(axmcp.GroupInspect, axmcp.GroupInteract),
//		axmcp.WithExcludeTools(axmcp.ToolPinch),
//	); err != nil {
//		return err
//	}
//
// # Embedding CLI commands
//
// Mount the full axmcp CLI command set or a subset into another Cobra CLI:
//
//	axCmd, err := axmcp.NewCommand(
//		axmcp.WithUse("ax"),
//		axmcp.WithCommands(axmcp.CommandApps, axmcp.CommandTree, axmcp.CommandFind),
//	)
//	if err != nil {
//		return err
//	}
//	root.AddCommand(axCmd)
//
// # Related packages
//
//   - [github.com/tmc/axmcp/appshot] captures and exports window context and images.
//   - [github.com/tmc/axmcp/axcmd] provides embeddable Accessibility CLI commands.
//   - [github.com/tmc/axmcp/ghostcursor] draws animated cursor overlays.
//
// # Commands
//
// The module provides the following entry points:
//
//   - cmd/appshot, a CLI for capturing one running macOS window
//   - cmd/axmcp, a stdio MCP server and CLI for macOS Accessibility automation
//   - cmd/xcmcp, a stdio MCP server for project inspection, build and test,
//     simulator control, device control, UI inspection, and Xcode integration
//   - cmd/computer-use-mcp, a stdio MCP server implementing the Codex
//     Computer Use contract with per-session application state
//   - cmd/xc, a direct CLI built on the same Xcode packages
//   - cmd/ax, a direct CLI for the macOS Accessibility API
//   - cmd/ascript and cmd/ascriptmcp, tools for scriptable macOS applications
//
// # Environment
//
// axmcp targets macOS and assumes Xcode and the simulator tooling are
// installed. Packages that drive the UI require Accessibility permission
// in System Settings > Privacy & Security > Accessibility.
package axmcp
