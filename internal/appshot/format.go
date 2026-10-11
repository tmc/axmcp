package appshot

import (
	"errors"
	"io"
	"strings"
	"unicode"

	"github.com/tmc/axmcp/internal/computeruse"
)

func normalized(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || (!unicode.IsControl(r) && r != '\uFFFE' && r != '\uFFFF') {
			return r
		}
		return '\uFFFD'
	}, strings.ToValidUTF8(s, "\uFFFD"))
}
func body(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(normalized(s))
}
func attribute(s string) string { return strings.ReplaceAll(body(s), "\"", "&quot;") }

// contextTitle follows the installed client's ECMAScript String.trim rules.
// U+FEFF is whitespace there; U+0085 is not.
func contextTitle(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return r == '\uFEFF' || r == '\t' || r == '\n' || r == '\v' || r == '\f' || r == '\r' || r == '\u2028' || r == '\u2029' || unicode.Is(unicode.Zs, r)
	})
}

// WriteContext writes the already bounded attachment text to w.
func WriteContext(w io.Writer, result Result) error {
	n, err := io.WriteString(w, result.Context)
	if err == nil && n != len(result.Context) {
		err = io.ErrShortWrite
	}
	return err
}

func format(app computeruse.AppInfo, window computeruse.WindowInfo, image *ImageInfo, nodes []Node, o Options) (string, TreeInfo, error) {
	return formatWithTitle(app, window, image, nodes, o, window.Title)
}

func formatWithTitle(app computeruse.AppInfo, window computeruse.WindowInfo, image *ImageInfo, nodes []Node, o Options, preambleTitle string) (string, TreeInfo, error) {
	if len(app.Name) > o.MaxTextBytes || len(app.BundleID) > o.MaxTextBytes || len(window.Title) > o.MaxTextBytes || len(preambleTitle) > o.MaxTextBytes {
		return "", TreeInfo{}, NewError("resource_limit", errors.New("attachment attributes exceed text budget"))
	}
	header := contextHeader(app, window, image)
	const footer = "</appshot>"
	const truncated = "[accessibility tree truncated]\n"
	if len(header)+len(footer)+len(truncated) > o.MaxTextBytes {
		return "", TreeInfo{}, NewError("resource_limit", errors.New("attachment attributes exceed text budget"))
	}
	var b strings.Builder
	b.WriteString(header)
	preamble := body(nativePreamble(app.Name, preambleTitle)) + "\n"
	if b.Len()+len(preamble)+len(truncated)+len(footer) > o.MaxTextBytes {
		return "", TreeInfo{}, NewError("resource_limit", errors.New("attachment preamble exceeds text budget"))
	}
	b.WriteString(preamble)
	info := TreeInfo{}
	depths := map[int]int{}
	selectedText := ""
	focusedRow := ""
	retained := nativeRetainedRows(nodes, o.MaxNodes)
	lifted := nativeWebWrappers(nodes, o.MaxNodes)
	for i, n := range nodes {
		if i >= o.MaxNodes {
			info.Truncated = true
			info.Limit = "max_nodes"
			break
		}
		info.NodeCount++

		depth := 0
		if d, ok := depths[n.ParentIndex]; ok && n.ParentIndex != n.Index {
			depth = d + 1
		}
		depths[n.Index] = depth
		if lifted[i] {
			depths[n.Index] = depth - 1
		}
		if depth > 64 {
			depth = 64
		}
		if !retained[i] {
			continue
		}
		secure := secureNode(n)
		selected := !secure && (n.Focused && selectionRole(n.Role) || n.WebDocument && n.Role == "AXWebArea")
		if (selected && len(n.SelectedText) > o.MaxTextBytes) || len(n.Role) > o.MaxTextBytes || len(n.RoleDescription) > o.MaxTextBytes || len(n.URL) > o.MaxTextBytes || len(n.Title) > o.MaxTextBytes || len(n.Description) > o.MaxTextBytes || ((!secure || secureTextField(n)) && (len(n.Value) > o.MaxTextBytes || len(n.Help) > o.MaxTextBytes || len(n.Placeholder) > o.MaxTextBytes || len(n.ValueDescription) > o.MaxTextBytes)) {
			info.Truncated = true
			info.Limit = "max_text_bytes"
			break
		}
		line := body(strings.Repeat("\t", depth)+nativeRow(n)) + "\n"
		if b.Len()+len(line)+len(truncated)+len(footer) > o.MaxTextBytes {
			info.Truncated = true
			info.Limit = "max_text_bytes"
			break
		}
		b.WriteString(line)
		if !secure && n.WebDocument && n.Role == "AXWebArea" && n.WebFocus != nil && n.WebFocus.Focused && n.WebFocus.Role == "AXTextField" && !secureNode(*n.WebFocus) {
			f := *n.WebFocus
			oversized := false
			for _, v := range []string{f.Role, f.Subrole, f.RoleDescription, f.Title, f.Description, f.Value, f.Help, f.Placeholder, f.ValueDescription, f.URL} {
				if len(v) > o.MaxTextBytes {
					oversized = true
					break
				}
			}
			if oversized {
				info.Truncated = true
				info.Limit = "max_text_bytes"
				break
			}
			if f.Title == f.Description {
				f.Description = ""
			}
			row := nativeRow(f)
			if len(row) > o.MaxTextBytes {
				info.Truncated = true
				info.Limit = "max_text_bytes"
				break
			}
			focusedRow = row
		} else if focusedRow == "" && n.Focused {
			focusedRow = nativeRow(n)
		}
		if selectedText == "" && selected {
			selectedText = n.SelectedText
		}
		if secure {
			info.OmittedSecureValues++
		}
	}
	suffix := ""
	if selectedText != "" {
		suffix = selectionSuffix(selectedText)
	} else if focusedRow != "" {
		suffix = "\nThe focused UI element is " + body(focusedRow) + "\n"
	}
	if suffix != "" {
		if b.Len()+len(suffix)+len(truncated)+len(footer) <= o.MaxTextBytes {
			b.WriteString(suffix)
		} else if !info.Truncated {
			info.Truncated = true
			info.Limit = "max_text_bytes"
		}
	}
	if info.Truncated {
		b.WriteString(truncated)
	}
	b.WriteString(footer)
	return b.String(), info, nil
}

func contextHeader(app computeruse.AppInfo, window computeruse.WindowInfo, image *ImageInfo) string {
	header := `<appshot app="` + attribute(app.Name) + `" bundle-identifier="` + attribute(app.BundleID) + `"`
	if title := contextTitle(window.Title); title != "" {
		header += ` window-title="` + attribute(title) + `"`
	}
	if image != nil {
		header += ` image="` + attribute(image.Name) + `"`
	}
	header += ">\n"
	return header
}
