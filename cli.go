package axmcp

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/axengine"
)

// Command identifies an embeddable axmcp CLI subcommand.
type Command string

const (
	CommandApps        Command = "apps"
	CommandTree        Command = "tree"
	CommandFind        Command = "find"
	CommandPipe        Command = "pipe"
	CommandClick       Command = "click"
	CommandHover       Command = "hover"
	CommandRightClick  Command = "rightclick"
	CommandType        Command = "type"
	CommandMenu        Command = "menu"
	CommandMenuRead    Command = "menu-read"
	CommandFocus       Command = "focus"
	CommandFocusState  Command = "focus-state"
	CommandScreenshot  Command = "screenshot"
	CommandPermissions Command = "permissions"
	CommandAppshot     Command = "appshot"
)

var allCommands = []Command{
	CommandApps,
	CommandTree,
	CommandFind,
	CommandPipe,
	CommandClick,
	CommandHover,
	CommandRightClick,
	CommandType,
	CommandMenu,
	CommandMenuRead,
	CommandFocus,
	CommandFocusState,
	CommandScreenshot,
	CommandPermissions,
	CommandAppshot,
}

var readOnlyCommands = []Command{
	CommandApps,
	CommandTree,
	CommandFind,
	CommandMenuRead,
	CommandFocus,
	CommandFocusState,
	CommandScreenshot,
	CommandPermissions,
	CommandAppshot,
}

var knownCommands = func() map[Command]bool {
	m := make(map[Command]bool, len(allCommands))
	for _, c := range allCommands {
		m[c] = true
	}
	return m
}()

// AllCommands returns all embeddable axmcp CLI subcommands in canonical order.
func AllCommands() []Command {
	out := make([]Command, len(allCommands))
	copy(out, allCommands)
	return out
}

// ReadOnlyCommands returns the non-mutating axmcp CLI inspection and capture subcommands.
func ReadOnlyCommands() []Command {
	out := make([]Command, len(readOnlyCommands))
	copy(out, readOnlyCommands)
	return out
}

// CommandOption configures command selection and presentation for NewCommand and Commands.
type CommandOption func(*commandConfig)

type commandConfig struct {
	use     string
	include []Command
	exclude map[Command]bool
}

// WithUse overrides the parent command Use string returned by NewCommand (default "axmcp").
func WithUse(use string) CommandOption {
	return func(c *commandConfig) {
		c.use = use
	}
}

// WithCommands restricts the returned set to the named CLI subcommands.
func WithCommands(cmds ...Command) CommandOption {
	return func(c *commandConfig) {
		c.include = append(c.include, cmds...)
	}
}

// WithExcludeCommands omits the named CLI subcommands from the returned set.
func WithExcludeCommands(cmds ...Command) CommandOption {
	return func(c *commandConfig) {
		if c.exclude == nil {
			c.exclude = make(map[Command]bool, len(cmds))
		}
		for _, cmd := range cmds {
			c.exclude[cmd] = true
		}
	}
}

// ResolveCommands returns the ordered, deduplicated list of CLI subcommands
// selected by opts. It returns an error if any command name is unknown.
func ResolveCommands(opts ...CommandOption) ([]Command, error) {
	cfg := &commandConfig{use: "axmcp"}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	for c := range cfg.exclude {
		if !knownCommands[c] {
			return nil, fmt.Errorf("unknown axmcp command %q", c)
		}
	}

	source := allCommands
	if len(cfg.include) > 0 {
		source = cfg.include
	}

	seen := make(map[Command]bool, len(source))
	out := make([]Command, 0, len(source))
	for _, c := range source {
		if !knownCommands[c] {
			return nil, fmt.Errorf("unknown axmcp command %q", c)
		}
		if cfg.exclude[c] || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out, nil
}

// Commands constructs fresh Cobra subcommands for the selected subset so they
// can be embedded directly into any host Cobra CLI.
func Commands(opts ...CommandOption) ([]*cobra.Command, error) {
	selected, err := ResolveCommands(opts...)
	if err != nil {
		return nil, err
	}
	out := make([]*cobra.Command, 0, len(selected))
	for _, name := range selected {
		cmd := axengine.NewCLICommand(string(name))
		if cmd == nil {
			return nil, fmt.Errorf("unknown axmcp command %q", name)
		}
		out = append(out, cmd)
	}
	return out, nil
}

// NewCommand constructs a fresh parent Cobra command (default Use: "axmcp")
// with visibility flags and the selected subcommands attached.
func NewCommand(opts ...CommandOption) (*cobra.Command, error) {
	cfg := &commandConfig{use: "axmcp"}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	use := cfg.use
	if strings.TrimSpace(use) == "" {
		use = "axmcp"
	}

	cmds, err := Commands(opts...)
	if err != nil {
		return nil, err
	}

	visibility := true
	visibilityDelay := axengine.DefaultCLIVisibilityDelay
	root := &cobra.Command{
		Use:   use,
		Short: "Accessibility automation CLI",
	}
	root.PersistentFlags().BoolVar(&visibility, "visibility", true, "keep the CLI alive briefly so visual feedback is perceptible")
	root.PersistentFlags().DurationVar(&visibilityDelay, "visibility-delay", axengine.DefaultCLIVisibilityDelay, "how long to linger after visual feedback before exiting")
	var attachVisibilitySync func(*cobra.Command)
	attachVisibilitySync = func(c *cobra.Command) {
		if len(c.Commands()) > 0 {
			for _, child := range c.Commands() {
				attachVisibilitySync(child)
			}
			return
		}
		if c.PreRunE != nil {
			prev := c.PreRunE
			c.PreRunE = func(cmd *cobra.Command, args []string) error {
				axengine.SetCLIVisibility(visibility, visibilityDelay)
				return prev(cmd, args)
			}
			return
		}
		prev := c.PreRun
		c.PreRun = func(cmd *cobra.Command, args []string) {
			axengine.SetCLIVisibility(visibility, visibilityDelay)
			if prev != nil {
				prev(cmd, args)
			}
		}
	}
	for _, c := range cmds {
		attachVisibilitySync(c)
	}
	root.AddCommand(cmds...)
	return root, nil
}

// SetCLIVisibility configures post-action CLI visual feedback lingering.
func SetCLIVisibility(enabled bool, delay time.Duration) {
	axengine.SetCLIVisibility(enabled, delay)
}

// WaitForVisualFeedback sleeps briefly if a CLI command triggered visual
// feedback and visibility lingering is enabled.
func WaitForVisualFeedback() {
	axengine.WaitForCLIVisualFeedback()
}
