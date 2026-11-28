package axcmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tmc/apple/x/axuiautomation"
)

// Command identifies an embeddable ax subcommand.
type Command string

const (
	CommandApps  Command = "apps"
	CommandTree  Command = "tree"
	CommandFind  Command = "find"
	CommandClick Command = "click"
	CommandType  Command = "type"
	CommandAttr  Command = "attr"
	CommandMenu  Command = "menu"
	CommandFocus Command = "focus"
	CommandPipe  Command = "pipe"
)

var allCommands = []Command{
	CommandApps,
	CommandTree,
	CommandFind,
	CommandClick,
	CommandType,
	CommandAttr,
	CommandMenu,
	CommandFocus,
	CommandPipe,
}

var readOnlyCommands = []Command{
	CommandApps,
	CommandTree,
	CommandFind,
	CommandAttr,
	CommandFocus,
}

// AllCommands returns all available ax subcommands in canonical order.
func AllCommands() []Command {
	out := make([]Command, len(allCommands))
	copy(out, allCommands)
	return out
}

// ReadOnlyCommands returns the non-mutating ax inspection subcommands.
func ReadOnlyCommands() []Command {
	out := make([]Command, len(readOnlyCommands))
	copy(out, readOnlyCommands)
	return out
}

// Option configures command selection and presentation for NewCommand and Commands.
type Option func(*config)

type config struct {
	use     string
	include []Command
	exclude map[Command]bool
}

// WithUse overrides the root command Use string returned by NewCommand (default "ax").
func WithUse(use string) Option {
	return func(c *config) {
		c.use = use
	}
}

// WithCommands restricts the returned set to the named commands.
// If called multiple times, the lists are combined in order.
func WithCommands(cmds ...Command) Option {
	return func(c *config) {
		c.include = append(c.include, cmds...)
	}
}

// WithExcludeCommands omits the named commands from the returned set.
func WithExcludeCommands(cmds ...Command) Option {
	return func(c *config) {
		if c.exclude == nil {
			c.exclude = make(map[Command]bool, len(cmds))
		}
		for _, cmd := range cmds {
			c.exclude[cmd] = true
		}
	}
}

// ResolveCommands resolves the ordered list of commands selected by opts.
// It returns an error if any requested or excluded command name is unknown.
func ResolveCommands(opts ...Option) ([]Command, error) {
	cfg := &config{use: "ax"}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	for c := range cfg.exclude {
		if !isKnownCommand(c) {
			return nil, fmt.Errorf("unknown ax command %q", c)
		}
	}

	source := allCommands
	if len(cfg.include) > 0 {
		source = cfg.include
	}

	seen := make(map[Command]bool, len(source))
	out := make([]Command, 0, len(source))
	for _, c := range source {
		if !isKnownCommand(c) {
			return nil, fmt.Errorf("unknown ax command %q", c)
		}
		if cfg.exclude[c] || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out, nil
}

func isKnownCommand(c Command) bool {
	_, ok := commandBuilders[c]
	return ok
}

var commandBuilders = map[Command]func() *cobra.Command{
	CommandApps:  NewAppsCommand,
	CommandTree:  NewTreeCommand,
	CommandFind:  NewFindCommand,
	CommandClick: NewClickCommand,
	CommandType:  NewTypeCommand,
	CommandAttr:  NewAttrCommand,
	CommandMenu:  NewMenuCommand,
	CommandFocus: NewFocusCommand,
	CommandPipe:  NewPipeCommand,
}

// AddPersistentFlags registers the shared --json, --depth, and --limit
// persistent flags on cmd if they are not already defined.
func AddPersistentFlags(cmd *cobra.Command) {
	pf := cmd.PersistentFlags()
	if pf.Lookup("json") == nil {
		pf.Bool("json", false, "Output as JSON")
	}
	if pf.Lookup("depth") == nil {
		pf.Int("depth", 4, "Max tree depth")
	}
	if pf.Lookup("limit") == nil {
		pf.Int("limit", 500, "Max elements to search")
	}
}

// NewCommand constructs a fresh parent Cobra command (default Use: "ax")
// with shared persistent flags and the selected subcommands attached.
func NewCommand(opts ...Option) (*cobra.Command, error) {
	cfg := &config{use: "ax"}
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}
	use := cfg.use
	if strings.TrimSpace(use) == "" {
		use = "ax"
	}

	cmds, err := Commands(opts...)
	if err != nil {
		return nil, err
	}

	root := &cobra.Command{
		Use:   use,
		Short: "macOS Accessibility API navigation",
		Long:  "Navigate the macOS Accessibility tree of running applications.\nBundle IDs, roles, and titles complete dynamically via tab completion.",
	}
	AddPersistentFlags(root)
	root.AddCommand(cmds...)
	return root, nil
}

// Commands constructs fresh Cobra subcommands for the selected subset.
// Each returned command can be added directly to any host Cobra command.
func Commands(opts ...Option) ([]*cobra.Command, error) {
	selected, err := ResolveCommands(opts...)
	if err != nil {
		return nil, err
	}
	out := make([]*cobra.Command, 0, len(selected))
	for _, name := range selected {
		out = append(out, commandBuilders[name]())
	}
	return out, nil
}

// flagBool reads a bool flag from cmd, falling back to def if unregistered.
func flagBool(cmd *cobra.Command, name string, def bool) bool {
	if cmd == nil || cmd.Flags().Lookup(name) == nil {
		return def
	}
	v, err := cmd.Flags().GetBool(name)
	if err != nil {
		return def
	}
	return v
}

// flagInt reads an int flag from cmd, falling back to def if unregistered.
func flagInt(cmd *cobra.Command, name string, def int) int {
	if cmd == nil || cmd.Flags().Lookup(name) == nil {
		return def
	}
	v, err := cmd.Flags().GetInt(name)
	if err != nil {
		return def
	}
	return v
}

// completeBundleIDs returns running app bundle IDs for tab completion.
func completeBundleIDs(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	out, err := exec.Command("lsappinfo", "list").Output()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var ids []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "bundleID=") {
			continue
		}
		id := strings.Trim(strings.TrimPrefix(line, "bundleID="), `"`)
		if id == "" || id == "[ NULL ]" {
			continue
		}
		if strings.HasPrefix(id, toComplete) {
			ids = append(ids, id)
		}
	}
	return ids, cobra.ShellCompDirectiveNoFileComp
}

// completeRoles returns AX role names for tab completion.
func completeRoles(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	roles := []string{
		"AXApplication", "AXWindow", "AXSheet", "AXDialog",
		"AXButton", "AXCheckBox", "AXRadioButton", "AXMenuItem", "AXMenuBarItem",
		"AXTextField", "AXTextArea", "AXSearchField", "AXStaticText",
		"AXTable", "AXOutline", "AXRow", "AXColumn", "AXCell",
		"AXScrollArea", "AXScrollBar", "AXSplitter", "AXTabGroup", "AXTab",
		"AXToolbar", "AXGroup", "AXList", "AXImage", "AXSlider",
		"AXProgressIndicator", "AXPopUpButton", "AXComboBox", "AXDisclosureTriangle",
		"AXMenu", "AXMenuButton", "AXLink", "AXWebArea",
	}
	var filtered []string
	for _, r := range roles {
		if strings.HasPrefix(strings.ToLower(r), strings.ToLower(toComplete)) {
			filtered = append(filtered, r)
		}
	}
	return filtered, cobra.ShellCompDirectiveNoFileComp
}

// completeTitles returns element titles from the given app for tab completion.
func completeTitles(bundleIDArgIndex int) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) <= bundleIDArgIndex {
			return completeBundleIDs(cmd, args, toComplete)
		}
		app, err := openApp(args[bundleIDArgIndex])
		if err != nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		defer app.Close()

		limit := flagInt(cmd, "limit", 500)
		seen := map[string]bool{}
		var titles []string
		app.Descendants().WithLimit(limit).ForEach(func(e *axuiautomation.Element) bool {
			t := e.Title()
			if t != "" && !seen[t] && strings.HasPrefix(strings.ToLower(t), strings.ToLower(toComplete)) {
				seen[t] = true
				titles = append(titles, t)
			}
			return true
		})
		return titles, cobra.ShellCompDirectiveNoFileComp
	}
}

// openApp opens an app by bundle ID or numeric PID string.
func openApp(arg string) (*axuiautomation.Application, error) {
	if pid, err := strconv.ParseInt(arg, 10, 32); err == nil {
		app := axuiautomation.NewApplicationFromPID(int32(pid))
		if app == nil {
			return nil, fmt.Errorf("cannot connect to PID %d", pid)
		}
		return app, nil
	}
	return axuiautomation.NewApplication(arg)
}

// --- individual command constructors ---

// NewAppsCommand returns a Cobra command that lists running apps with bundle IDs.
func NewAppsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "apps",
		Short: "List running apps with bundle IDs",
		RunE: func(cmd *cobra.Command, args []string) error {
			out, err := exec.Command("lsappinfo", "list").Output()
			if err != nil {
				return err
			}
			type appInfo struct {
				Name     string `json:"name"`
				BundleID string `json:"bundle_id"`
				PID      int    `json:"pid"`
			}
			var apps []appInfo
			var cur appInfo
			for _, line := range strings.Split(string(out), "\n") {
				line = strings.TrimSpace(line)
				if strings.Contains(line, ") \"") && strings.Contains(line, "ASN:") {
					if cur.BundleID != "" {
						apps = append(apps, cur)
					}
					cur = appInfo{}
					if _, after, ok := strings.Cut(line, `"`); ok {
						if name, _, ok := strings.Cut(after, `"`); ok {
							cur.Name = name
						}
					}
				} else if strings.HasPrefix(line, "bundleID=") {
					id := strings.Trim(strings.TrimPrefix(line, "bundleID="), `"`)
					if id != "[ NULL ]" {
						cur.BundleID = id
					}
				} else if strings.HasPrefix(line, "pid = ") {
					rest := strings.TrimPrefix(line, "pid = ")
					if i := strings.IndexAny(rest, " \t"); i > 0 {
						rest = rest[:i]
					}
					cur.PID, _ = strconv.Atoi(rest)
				}
			}
			if cur.BundleID != "" {
				apps = append(apps, cur)
			}
			w := cmd.OutOrStdout()
			if flagBool(cmd, "json", false) {
				return json.NewEncoder(w).Encode(apps)
			}
			for _, a := range apps {
				fmt.Fprintf(w, "%-45s  pid=%-6d  %s\n", a.BundleID, a.PID, a.Name)
			}
			return nil
		},
	}
}

// NewTreeCommand returns a Cobra command that prints an app's AX element tree.
func NewTreeCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "tree <bundle-id|pid>",
		Short:             "Print AX element tree",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeBundleIDs,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := openApp(args[0])
			if err != nil {
				return err
			}
			defer app.Close()
			depth := flagInt(cmd, "depth", 4)
			w := cmd.OutOrStdout()
			if flagBool(cmd, "json", false) {
				return json.NewEncoder(w).Encode(elementToMap(app.Root(), depth))
			}
			printTree(w, app.Root(), 0, depth)
			return nil
		},
	}
}

// NewFindCommand returns a Cobra command that finds AX elements by role/title.
func NewFindCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:               "find <bundle-id|pid>",
		Short:             "Find elements by role/title",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeBundleIDs,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := openApp(args[0])
			if err != nil {
				return err
			}
			defer app.Close()

			role, _ := cmd.Flags().GetString("role")
			title, _ := cmd.Flags().GetString("title")
			contains, _ := cmd.Flags().GetString("contains")
			limit := flagInt(cmd, "limit", 500)

			q := app.Descendants().WithLimit(limit)
			if role != "" {
				q = q.ByRole(role)
			}
			if title != "" {
				q = q.ByTitle(title)
			}
			if contains != "" {
				q = q.ByTitleContains(contains)
			}

			els := q.AllElements()
			w := cmd.OutOrStdout()
			if flagBool(cmd, "json", false) {
				var out []map[string]any
				for _, e := range els {
					out = append(out, elementAttrs(e))
				}
				return json.NewEncoder(w).Encode(out)
			}
			fmt.Fprintf(w, "found %d elements\n", len(els))
			for i, e := range els {
				fmt.Fprintf(w, "[%d] %s %q\n", i, e.Role(), e.Title())
			}
			return nil
		},
	}
	cmd.Flags().StringP("role", "r", "", "Filter by AX role")
	cmd.Flags().StringP("title", "t", "", "Filter by exact title")
	cmd.Flags().StringP("contains", "c", "", "Filter by title substring")
	_ = cmd.RegisterFlagCompletionFunc("role", completeRoles)
	_ = cmd.RegisterFlagCompletionFunc("title", completeTitles(0))
	_ = cmd.RegisterFlagCompletionFunc("contains", completeTitles(0))
	return cmd
}

// NewClickCommand returns a Cobra command that clicks an element by title.
func NewClickCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "click <bundle-id|pid> <title-contains>",
		Short:             "Click an element by title",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: completeTitles(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := openApp(args[0])
			if err != nil {
				return err
			}
			defer app.Close()
			limit := flagInt(cmd, "limit", 500)
			el := app.Descendants().WithLimit(limit).ByTitleContains(args[1]).First()
			if el == nil {
				return fmt.Errorf("element %q not found", args[1])
			}
			if err := el.Click(); err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if flagBool(cmd, "json", false) {
				return json.NewEncoder(w).Encode(map[string]any{"clicked": el.Title(), "role": el.Role()})
			}
			fmt.Fprintf(w, "clicked %s %q\n", el.Role(), el.Title())
			return nil
		},
	}
}

// NewTypeCommand returns a Cobra command that types text into an element.
func NewTypeCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "type <bundle-id|pid> <title-contains> <text>",
		Short:             "Type text into an element",
		Args:              cobra.ExactArgs(3),
		ValidArgsFunction: completeTitles(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := openApp(args[0])
			if err != nil {
				return err
			}
			defer app.Close()
			limit := flagInt(cmd, "limit", 500)
			el := app.Descendants().WithLimit(limit).ByTitleContains(args[1]).First()
			if el == nil {
				el = app.Descendants().WithLimit(limit).ByRole("AXTextField").ByTitleContains(args[1]).First()
			}
			if el == nil {
				return fmt.Errorf("element %q not found", args[1])
			}
			if err := el.Click(); err != nil {
				return fmt.Errorf("focus: %w", err)
			}
			if err := el.TypeText(args[2]); err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if flagBool(cmd, "json", false) {
				return json.NewEncoder(w).Encode(map[string]any{"typed": args[2], "into": el.Title()})
			}
			fmt.Fprintf(w, "typed into %s %q\n", el.Role(), el.Title())
			return nil
		},
	}
}

var attrNames = []string{"AXRole", "AXTitle", "AXValue", "AXSubrole"}

// NewAttrCommand returns a Cobra command that reads an AX attribute from the
// focused element or application root.
func NewAttrCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "attr <bundle-id|pid> <attribute>",
		Short: "Get an attribute of the focused element or root",
		Args:  cobra.ExactArgs(2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 0 {
				return completeBundleIDs(cmd, args, toComplete)
			}
			var out []string
			for _, a := range attrNames {
				if strings.HasPrefix(a, toComplete) {
					out = append(out, a)
				}
			}
			return out, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := openApp(args[0])
			if err != nil {
				return err
			}
			defer app.Close()

			el := app.FocusedElement()
			if el == nil {
				el = app.Root()
			}
			var val string
			switch args[1] {
			case "AXRole":
				val = el.Role()
			case "AXTitle":
				val = el.Title()
			case "AXValue":
				val = el.Value()
			case "AXSubrole":
				val = el.Subrole()
			default:
				return fmt.Errorf("unknown attribute %q; supported: AXRole AXTitle AXValue AXSubrole", args[1])
			}
			w := cmd.OutOrStdout()
			if flagBool(cmd, "json", false) {
				return json.NewEncoder(w).Encode(map[string]string{args[1]: val})
			}
			fmt.Fprintln(w, val)
			return nil
		},
	}
}

// NewMenuCommand returns a Cobra command that clicks a menu item by path.
func NewMenuCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "menu <bundle-id|pid> <item> [subitem...]",
		Short:             "Click a menu item by path",
		Args:              cobra.MinimumNArgs(2),
		ValidArgsFunction: completeBundleIDs,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := openApp(args[0])
			if err != nil {
				return err
			}
			defer app.Close()
			path := args[1:]
			if err := app.ClickMenuItem(path); err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			if flagBool(cmd, "json", false) {
				return json.NewEncoder(w).Encode(map[string]any{"clicked_menu": path})
			}
			fmt.Fprintf(w, "clicked menu: %s\n", strings.Join(path, " > "))
			return nil
		},
	}
}

// NewFocusCommand returns a Cobra command that shows the currently focused element.
func NewFocusCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "focus <bundle-id|pid>",
		Short:             "Show the currently focused element",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: completeBundleIDs,
		RunE: func(cmd *cobra.Command, args []string) error {
			app, err := openApp(args[0])
			if err != nil {
				return err
			}
			defer app.Close()
			el := app.FocusedElement()
			if el == nil {
				return fmt.Errorf("no focused element")
			}
			w := cmd.OutOrStdout()
			if flagBool(cmd, "json", false) {
				return json.NewEncoder(w).Encode(elementAttrs(el))
			}
			fmt.Fprintf(w, "role=%s title=%q value=%q\n", el.Role(), el.Title(), el.Value())
			return nil
		},
	}
}

// --- helpers ---

func printTree(w io.Writer, el *axuiautomation.Element, indent, maxDepth int) {
	if el == nil || indent > maxDepth {
		return
	}
	prefix := strings.Repeat("  ", indent)
	role := el.Role()
	var parts []string
	if t := el.Title(); t != "" {
		parts = append(parts, fmt.Sprintf("title=%q", t))
	}
	if v := el.Value(); v != "" && v != "0" {
		parts = append(parts, fmt.Sprintf("value=%q", v))
	}
	if len(parts) > 0 {
		fmt.Fprintf(w, "%s%s [%s]\n", prefix, role, strings.Join(parts, " "))
	} else {
		fmt.Fprintf(w, "%s%s\n", prefix, role)
	}
	for _, c := range el.Children() {
		printTree(w, c, indent+1, maxDepth)
	}
}

func elementAttrs(e *axuiautomation.Element) map[string]any {
	x, y := e.Position()
	w, h := e.Size()
	return map[string]any{
		"role": e.Role(), "title": e.Title(), "value": e.Value(),
		"subrole": e.Subrole(), "enabled": e.IsEnabled(),
		"x": x, "y": y, "w": w, "h": h,
	}
}

func elementToMap(e *axuiautomation.Element, depth int) map[string]any {
	if e == nil {
		return nil
	}
	m := elementAttrs(e)
	if depth > 0 {
		var children []map[string]any
		for _, c := range e.Children() {
			children = append(children, elementToMap(c, depth-1))
		}
		if len(children) > 0 {
			m["children"] = children
		}
	}
	return m
}
