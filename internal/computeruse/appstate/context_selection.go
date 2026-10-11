package appstate

// contextSelectedText restricts selection reads to focused nonsecure text controls.
func contextSelectedText(role string, secure, focused bool, read func() string) string {
	if secure || !focused {
		return ""
	}
	switch role {
	case "AXTextField", "AXSearchField", "AXTextArea":
		return read()
	}
	return ""
}
