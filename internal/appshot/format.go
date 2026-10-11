package appshot

import (
	"errors"
	"fmt"
	"io"
	"strconv"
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
	if len(app.Name) > o.MaxTextBytes || len(app.BundleID) > o.MaxTextBytes || len(window.Title) > o.MaxTextBytes {
		return "", TreeInfo{}, NewError("resource_limit", errors.New("attachment attributes exceed text budget"))
	}
	header := `<appshot app="` + attribute(app.Name) + `" bundle-identifier="` + attribute(app.BundleID) + `"`
	if title := contextTitle(window.Title); title != "" {
		header += ` window-title="` + attribute(title) + `"`
	}
	if image != nil {
		header += ` image="` + attribute(image.Name) + `"`
	}
	header += ">\n"
	const footer = "</appshot>"
	const truncated = "[accessibility tree truncated]\n"
	if len(header)+len(footer)+len(truncated) > o.MaxTextBytes {
		return "", TreeInfo{}, NewError("resource_limit", errors.New("attachment attributes exceed text budget"))
	}
	var b strings.Builder
	b.WriteString(header)
	info := TreeInfo{}
	depths := map[int]int{}
	selectedText := ""
	for i, n := range nodes {
		if i >= o.MaxNodes {
			info.Truncated = true
			info.Limit = "max_nodes"
			break
		}
		info.NodeCount++
		secure := n.SecureValue || strings.Contains(strings.ToLower(n.Role), "secure")
		selected := n.Focused && !secure && selectionRole(n.Role)
		if (selected && len(n.SelectedText) > o.MaxTextBytes) || len(n.Role) > o.MaxTextBytes || len(n.RoleDescription) > o.MaxTextBytes || len(n.URL) > o.MaxTextBytes || len(n.Title) > o.MaxTextBytes || len(n.Description) > o.MaxTextBytes || len(n.Identifier) > o.MaxTextBytes || (!secure && (len(n.Value) > o.MaxTextBytes || len(n.Help) > o.MaxTextBytes || len(n.Placeholder) > o.MaxTextBytes || len(n.ValueDescription) > o.MaxTextBytes)) {
			info.Truncated = true
			info.Limit = "max_text_bytes"
			break
		}
		depth := 0
		if d, ok := depths[n.ParentIndex]; ok && n.ParentIndex != n.Index {
			depth = d + 1
		}
		depths[n.Index] = depth
		if depth > 64 {
			depth = 64
		}
		line := strings.Repeat("  ", depth) + fmt.Sprintf("[%d] %s", i, normalized(n.Role))
		for _, f := range []struct{ name, value string }{{"role_description", n.RoleDescription}, {"title", n.Title}, {"description", n.Description}, {"identifier", n.Identifier}, {"url", n.URL}} {
			if f.value != "" {
				line += " " + f.name + "=" + strconv.Quote(normalized(f.value))
			}
		}
		if !secure {
			for _, f := range []struct{ name, value string }{{"help", n.Help}, {"placeholder", n.Placeholder}, {"value_description", n.ValueDescription}} {
				if f.value != "" {
					line += " " + f.name + "=" + strconv.Quote(normalized(f.value))
				}
			}
		}
		if secure {
			line += " value=[secure value omitted]"
		} else if n.Value != "" {
			line += " value=" + strconv.Quote(normalized(n.Value))
			if n.FloatValue {
				line += ` value_type="float"`
			}
		}
		line += fmt.Sprintf(" enabled=%t settable=%t", n.Enabled, n.Settable)
		line = body(line) + "\n"
		if b.Len()+len(line)+len(truncated)+len(footer) > o.MaxTextBytes {
			info.Truncated = true
			info.Limit = "max_text_bytes"
			break
		}
		b.WriteString(line)
		if selectedText == "" && selected {
			selectedText = n.SelectedText
		}
		if secure {
			info.OmittedSecureValues++
		}
	}
	if selectedText != "" {
		suffix := selectionSuffix(selectedText)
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
