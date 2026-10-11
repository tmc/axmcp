package appshot

import "strings"

// nativeRow renders the scalar rows observed in the controlled AppKit captures.
// Unqualified roles and URL payloads retain a conservative textual fallback.
func nativeRow(n Node) string {
	role := n.RoleDescription
	emptyRole := role == "" && n.RoleDescriptionPresent && (n.Role == "AXButton" || n.Role == "AXCheckBox")
	if role == "" && !emptyRole {
		switch n.Role {
		case "AXWindow":
			role = "standard window"
		case "AXStaticText":
			role = "text"
		case "AXTextField":
			role = "text field"
			if n.Subrole == "AXSecureTextField" {
				role = "secure text field"
			}
		case "AXSecureTextField":
			role = "secure text field"
		case "AXSearchField":
			role = "search field"
		case "AXSlider":
			role = "slider"
		case "AXValueIndicator":
			role = "value indicator"
		case "AXCheckBox":
			role = "checkbox"
		case "AXScrollArea":
			role = "scroll area"
		case "AXTextArea":
			role = "text entry area"
		case "AXScrollBar":
			role = "scroll bar"
		default:
			role = n.Role
		}
	}
	secure := secureNode(n)
	secureField := secureTextField(n)
	row := role
	if n.Settable && (!secure || secureField) {
		modifier := ""
		if n.ValueType.Known {
			if n.ValueType.Present {
				modifier = "(settable)"
				if n.ValueType.Name != "string" {
					modifier = "(settable, " + n.ValueType.Name + ")"
				}
			}
		} else if !secure && n.FloatValue && n.Value != "" {
			modifier = "(settable, float)"
		} else {
			modifier = "(settable)"
		}
		if modifier != "" {
			if row != "" || !emptyRole {
				row += " "
			}
			row += modifier
		}
	}
	var payload []string
	if n.Title != "" {
		payload = append(payload, n.Title)
	}
	fields := []struct{ name, value string }{{"Description", n.Description}, {"Help", n.Help}, {"Value", n.Value}, {"Details", n.ValueDescription}, {"Placeholder", n.Placeholder}, {"URL", n.URL}}
	if n.WebDocument && n.Role == "AXWebArea" {
		fields = []struct{ name, value string }{{"Description", n.Description}, {"URL", nativeWebURL(n.URL)}, {"Value", n.Value}, {"Help", n.Help}, {"Details", n.ValueDescription}, {"Placeholder", n.Placeholder}}
	}
	for _, f := range fields {
		if secure {
			if !secureField && f.name != "Description" || f.name == "URL" {
				continue
			}
			if f.name == "Value" {
				f.value = nativeSecureMask(f.value)
			}
		}
		if f.value == "" {
			continue
		}
		if f.name == "Value" && n.Title == "" && n.Description == "" && n.Help == "" && n.ValueDescription == "" && n.Placeholder == "" && (secure || n.URL == "") {
			payload = append(payload, f.value)
		} else {
			payload = append(payload, f.name+": "+f.value)
		}
	}
	if secure && !secureField {
		payload = append(payload, "[secure value omitted]")
	}
	if len(payload) > 0 {
		if row != "" || !emptyRole {
			row += " "
		}
		row += strings.Join(payload, ", ")
	}
	return row
}

func nativePreamble(app, title string) string {
	return "Window: \"" + title + "\", App: " + app + "."
}

func secureNode(n Node) bool {
	return n.SecureValue || n.Subrole == "AXSecureTextField" || strings.Contains(strings.ToLower(n.Role), "secure")
}

func secureTextField(n Node) bool {
	return n.Role == "AXSecureTextField" || n.Role == "AXTextField" && n.Subrole == "AXSecureTextField"
}

func nativeSecureMask(value string) string {
	if len(value) > 3*16384 {
		return ""
	}
	for _, r := range value {
		if r != 0xf79a {
			return ""
		}
	}
	return value
}

func nativeWebURL(url string) string {
	if strings.HasPrefix(url, "https://") {
		return strings.TrimPrefix(url, "https://")
	}
	return strings.TrimPrefix(url, "http://")
}
