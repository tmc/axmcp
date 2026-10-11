package appshot

// selectionNote is the native selected-text suffix observed in build 8881.
const selectionNote = "Note: Pay special attention to the content selected by the user. If the user asks a question or refers to the content they are looking at on-screen, they might be referring to the selected content (but they might be referring to something else that's visible, too)."

func selectionRole(role string) bool {
	switch role {
	case "AXTextField", "AXSearchField", "AXTextArea":
		return true
	}
	return false
}

func selectionSuffix(text string) string {
	return "\nSelected text: ```\n" + body(text) + "\n```\n\n" + selectionNote + "\n"
}
