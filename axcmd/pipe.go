package axcmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/apple/x/axuiautomation"
)

// pipeContext holds the current state as the pipeline executes.
type pipeContext struct {
	app      *axuiautomation.Application
	element  *axuiautomation.Element
	elements []*axuiautomation.Element
	out      io.Writer
}

func (pc *pipeContext) close() {
	if pc.app != nil {
		pc.app.Close()
	}
}

func stagesAfterContext(pc *pipeContext) []string {
	if pc == nil || pc.app == nil {
		return []string{"app"}
	}
	base := []string{".", "window", "windows", "find", "focus", "tree", "json", "click-menu"}
	if pc.element != nil {
		base = append(base, "click", "type", "attr", "children", "list", "json")
	}
	if len(pc.elements) > 0 {
		base = append(base, "first", "list", "json", "click")
	}
	return base
}

var terminalStages = map[string]bool{
	".": true, "tree": true, "list": true, "json": true,
	"click": true, "type": true, "attr": true, "click-menu": true,
}

func parseAndExecutePipeline(w io.Writer, expr string) error {
	stages := splitPipelineExec(expr)
	if len(stages) == 0 {
		return fmt.Errorf("empty pipeline")
	}

	pc := &pipeContext{out: w}
	defer pc.close()

	axuiautomation.SpinRunLoop(200 * time.Millisecond)

	var lastCmd string
	for _, stage := range stages {
		parts := tokenize(stage)
		if len(parts) == 0 {
			continue
		}
		lastCmd = parts[0]
		if err := execStage(pc, parts); err != nil {
			return fmt.Errorf("stage %q: %w", stage, err)
		}
	}

	if !terminalStages[lastCmd] {
		printContext(pc)
	}
	return nil
}

func printContext(pc *pipeContext) {
	switch {
	case len(pc.elements) > 0:
		for i, e := range pc.elements {
			printElement(pc.out, i, e)
		}
	case pc.element != nil:
		printElement(pc.out, -1, pc.element)
	case pc.app != nil:
		fmt.Fprintf(pc.out, "app pid=%d bundle=%q\n", pc.app.PID(), pc.app.BundleID())
	}
}

func printElement(w io.Writer, idx int, e *axuiautomation.Element) {
	role := e.Role()
	title := e.Title()
	val := e.Value()
	var parts []string
	if idx >= 0 {
		parts = append(parts, fmt.Sprintf("[%d]", idx))
	}
	parts = append(parts, role)
	if title != "" {
		parts = append(parts, fmt.Sprintf("%q", title))
	}
	if val != "" && val != title {
		parts = append(parts, fmt.Sprintf("= %q", val))
	}
	fmt.Fprintln(w, strings.Join(parts, " "))
}

func splitPipelineExec(s string) []string {
	stages := splitPipeline(s)
	for i, st := range stages {
		stages[i] = strings.TrimSpace(st)
	}
	return stages
}

func splitPipeline(s string) []string {
	var stages []string
	var cur strings.Builder
	inQ := false
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		switch {
		case ch == '\'' || ch == '"':
			inQ = !inQ
			cur.WriteRune(ch)
		case ch == '/' && !inQ && i+1 < len(runes) && runes[i+1] == '/':
			stages = append(stages, strings.TrimSpace(cur.String()))
			cur.Reset()
			i++
		default:
			cur.WriteRune(ch)
		}
	}
	if last := cur.String(); strings.TrimSpace(last) != "" || strings.HasSuffix(last, " ") {
		stages = append(stages, last)
	}
	return stages
}

func tokenize(s string) []string {
	var tokens []string
	var cur strings.Builder
	inQ := rune(0)
	for _, ch := range s {
		switch {
		case inQ != 0 && ch == inQ:
			inQ = 0
		case inQ == 0 && (ch == '\'' || ch == '"'):
			inQ = ch
		case inQ == 0 && ch == ' ':
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(ch)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func execStage(pc *pipeContext, parts []string) error {
	cmd := parts[0]
	args := parts[1:]

	switch cmd {
	case "app":
		if len(args) == 0 {
			return fmt.Errorf("app: requires bundle-id or pid")
		}
		app, err := openApp(args[0])
		if err != nil {
			return err
		}
		if pc.app != nil {
			pc.app.Close()
		}
		pc.app = app
		pc.element = app.Root()
		pc.elements = nil

	case "window":
		if pc.app == nil {
			return fmt.Errorf("window: no app in context")
		}
		wins := pc.app.WindowList()
		if len(args) > 0 {
			substr := strings.ToLower(args[0])
			for _, w := range wins {
				if strings.Contains(strings.ToLower(w.Title()), substr) {
					pc.element = w
					break
				}
			}
		} else if len(wins) > 0 {
			pc.element = wins[0]
		}
		pc.elements = nil
		if pc.element == nil {
			return fmt.Errorf("window: not found")
		}

	case "windows":
		if pc.app == nil {
			return fmt.Errorf("windows: no app in context")
		}
		pc.elements = pc.app.WindowList()
		pc.element = nil

	case "focus":
		if pc.app == nil {
			return fmt.Errorf("focus: no app in context")
		}
		pc.element = pc.app.FocusedElement()
		pc.elements = nil
		if pc.element == nil {
			return fmt.Errorf("focus: no focused element")
		}

	case "children":
		if pc.element == nil {
			return fmt.Errorf("children: no element in context")
		}
		pc.elements = pc.element.Children()
		pc.element = nil

	case "first":
		if len(pc.elements) == 0 {
			return fmt.Errorf("first: no elements in context")
		}
		pc.element = pc.elements[0]
		pc.elements = nil

	case "find":
		root := pc.element
		if root == nil && pc.app != nil {
			root = pc.app.Root()
		}
		if root == nil {
			return fmt.Errorf("find: no context")
		}
		q := root.Descendants()
		for i := 0; i < len(args); i++ {
			switch args[i] {
			case "--role", "-r":
				if i+1 < len(args) {
					q = q.ByRole(args[i+1])
					i++
				}
			case "--title", "-t":
				if i+1 < len(args) {
					q = q.ByTitle(args[i+1])
					i++
				}
			case "--contains", "-c":
				if i+1 < len(args) {
					q = q.ByTitleContains(args[i+1])
					i++
				}
			}
		}
		pc.elements = q.AllElements()
		pc.element = nil

	case "click":
		el := pc.element
		if el == nil && len(pc.elements) > 0 {
			el = pc.elements[0]
		}
		if el == nil {
			return fmt.Errorf("click: no element in context")
		}
		if err := el.Click(); err != nil {
			return err
		}
		fmt.Fprintf(pc.out, "clicked %s %q\n", el.Role(), el.Title())

	case "type":
		if len(args) == 0 {
			return fmt.Errorf("type: requires text argument")
		}
		el := pc.element
		if el == nil {
			return fmt.Errorf("type: no element in context")
		}
		if err := el.TypeText(strings.Join(args, " ")); err != nil {
			return err
		}
		fmt.Fprintf(pc.out, "typed %q into %s\n", strings.Join(args, " "), el.Role())

	case "attr":
		if len(args) == 0 {
			return fmt.Errorf("attr: requires attribute name")
		}
		el := pc.element
		if el == nil {
			return fmt.Errorf("attr: no element in context")
		}
		var val string
		switch args[0] {
		case "AXRole":
			val = el.Role()
		case "AXTitle":
			val = el.Title()
		case "AXValue":
			val = el.Value()
		case "AXSubrole":
			val = el.Subrole()
		default:
			return fmt.Errorf("attr: unknown attribute %q", args[0])
		}
		fmt.Fprintln(pc.out, val)

	case "click-menu":
		if pc.app == nil {
			return fmt.Errorf("click-menu: no app in context")
		}
		if len(args) == 0 {
			return fmt.Errorf("click-menu: requires menu path (e.g. 'File->New->Target')")
		}
		var path []string
		if strings.Contains(args[0], "->") {
			path = strings.Split(args[0], "->")
		} else {
			path = args
		}
		if err := pc.app.ClickMenuItem(path); err != nil {
			return err
		}
		fmt.Fprintf(pc.out, "clicked menu: %s\n", strings.Join(path, " > "))

	case "tree":
		root := pc.element
		if root == nil && pc.app != nil {
			root = pc.app.Root()
		}
		if root == nil {
			return fmt.Errorf("tree: no element in context")
		}
		depth := 4
		for i := 0; i < len(args); i++ {
			if args[i] == "--depth" || args[i] == "-d" {
				if i+1 < len(args) {
					if d, err := strconv.Atoi(args[i+1]); err == nil {
						depth = d
					}
					i++
				}
			}
		}
		printTree(pc.out, root, 0, depth)

	case ".":
		printContext(pc)

	case "list":
		els := pc.elements
		if els == nil && pc.element != nil {
			els = []*axuiautomation.Element{pc.element}
		}
		for i, e := range els {
			fmt.Fprintf(pc.out, "[%d] %s %q\n", i, e.Role(), e.Title())
		}

	case "json":
		var out any
		if pc.elements != nil {
			var arr []map[string]any
			for _, e := range pc.elements {
				arr = append(arr, elementAttrs(e))
			}
			out = arr
		} else if pc.element != nil {
			out = elementAttrs(pc.element)
		} else {
			out = map[string]any{}
		}
		return json.NewEncoder(pc.out).Encode(out)

	default:
		return fmt.Errorf("unknown stage %q", cmd)
	}
	return nil
}

func completePipeline(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	return completePipelineWords(args, toComplete)
}

func completePipelineWords(args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	allWords := append(args, toComplete)

	var stages [][]string
	cur := []string{}
	for _, w := range allWords {
		if w == "//" {
			stages = append(stages, cur)
			cur = []string{}
		} else {
			cur = append(cur, w)
		}
	}
	stages = append(stages, cur)

	pc := &pipeContext{out: io.Discard}
	defer pc.close()
	for _, stage := range stages[:len(stages)-1] {
		if len(stage) == 0 {
			continue
		}
		_ = execStage(pc, stage)
	}

	lastStage := stages[len(stages)-1]

	if len(lastStage) == 0 || (len(lastStage) == 1 && toComplete == lastStage[0]) {
		partial := ""
		if len(lastStage) == 1 {
			partial = lastStage[0]
		}
		var out []string
		for _, s := range stagesAfterContext(pc) {
			if strings.HasPrefix(s, partial) {
				out = append(out, s)
			}
		}
		return out, cobra.ShellCompDirectiveNoSpace | cobra.ShellCompDirectiveNoFileComp
	}

	stageName := lastStage[0]
	stageArgs := lastStage[1:]
	if len(stageArgs) > 0 && stageArgs[len(stageArgs)-1] == toComplete {
		stageArgs = stageArgs[:len(stageArgs)-1]
	}

	switch stageName {
	case "app":
		if len(stageArgs) >= 1 && strings.HasPrefix("//", toComplete) {
			return []string{"//"}, cobra.ShellCompDirectiveNoFileComp
		}
		ids, _ := completeBundleIDs(nil, nil, toComplete)
		return ids, cobra.ShellCompDirectiveNoFileComp

	case "window":
		if len(stageArgs) >= 1 && strings.HasPrefix("//", toComplete) {
			return []string{"//"}, cobra.ShellCompDirectiveNoFileComp
		}
		if pc.app != nil {
			var out []string
			for _, w := range pc.app.Windows().AllElements() {
				t := w.Title()
				if t != "" && strings.HasPrefix(strings.ToLower(t), strings.ToLower(toComplete)) {
					out = append(out, t)
				}
			}
			return out, cobra.ShellCompDirectiveNoFileComp
		}

	case "find":
		if len(stageArgs) > 0 && (stageArgs[len(stageArgs)-1] == "--role" || stageArgs[len(stageArgs)-1] == "-r") {
			return completeRoles(nil, nil, toComplete)
		}
		flags := []string{"--role", "--title", "--contains"}
		var out []string
		for _, f := range flags {
			if strings.HasPrefix(f, toComplete) {
				out = append(out, f)
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp

	case "attr":
		var out []string
		for _, a := range attrNames {
			if strings.HasPrefix(a, toComplete) {
				out = append(out, a)
			}
		}
		return out, cobra.ShellCompDirectiveNoFileComp

	case "click-menu":
		if pc.app != nil {
			menuBar := pc.app.MenuBar()
			if menuBar != nil {
				arrowIdx := strings.LastIndex(toComplete, "->")
				prefix, partial := "", toComplete
				if arrowIdx >= 0 {
					prefix = toComplete[:arrowIdx+2]
					partial = toComplete[arrowIdx+2:]
				}
				var out []string
				for _, child := range menuBar.Children() {
					t := child.Title()
					if t != "" && strings.HasPrefix(strings.ToLower(t), strings.ToLower(partial)) {
						out = append(out, prefix+t)
					}
				}
				return out, cobra.ShellCompDirectiveNoFileComp
			}
		}

	case ".", "tree", "list", "json", "click", "focus", "children", "windows", "first":
		if strings.HasPrefix("//", toComplete) {
			return []string{"//"}, cobra.ShellCompDirectiveNoFileComp
		}
		return nil, cobra.ShellCompDirectiveNoFileComp
	}

	return nil, cobra.ShellCompDirectiveNoFileComp
}

// NewPipeCommand returns a Cobra command that executes an AX pipeline expression.
func NewPipeCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "pipe <stage> [args] [// <stage> [args]]...",
		Short: "Run a pipeline expression (e.g. app Xcode // window // list)",
		Long: `Execute a pipeline of AX navigation stages separated by //.

Stages:
  app <bundle-id|pid>              open an application
  window [title-contains]          focus a window
  windows                          list all windows
  focus                            get focused element
  children                         get children of current element
  first                            take first element from list
  find [--role R] [--title T]      search descendants

Actions (terminate pipeline):
  tree [--depth N]                 print element tree
  click                            click current element
  type <text>                      type text into current element
  attr <AXAttr>                    print attribute value
  click-menu <A->B->C>             click menu path
  list                             print element list
  json                             print as JSON

Examples:
  ax pipe app com.apple.dt.Xcode // window // click-menu 'File->New->Target...'
  ax pipe app Xcode // find --role AXButton // list
  ax pipe app Finder // focus // attr AXTitle`,
		Args:              cobra.ArbitraryArgs,
		ValidArgsFunction: completePipeline,
		RunE: func(cmd *cobra.Command, args []string) error {
			return parseAndExecutePipeline(cmd.OutOrStdout(), strings.Join(args, " "))
		},
	}
}
