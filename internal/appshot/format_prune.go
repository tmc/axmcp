package appshot

// nativeRetainedRows removes the observed empty AppKit groups and chrome.
// A truncated raw prefix cannot establish that any subtree is empty.
func nativeRetainedRows(nodes []Node, limit int) []bool {
	count := min(len(nodes), max(0, limit))
	keep := make([]bool, count)
	parents := make([]int, count)
	seen := make(map[int]int, count)
	for i, n := range nodes[:count] {
		parents[i] = -1
		if p, ok := seen[n.ParentIndex]; ok && n.ParentIndex != n.Index {
			parents[i] = p
		}
		seen[n.Index] = i
		keep[i] = len(nodes) > count || parents[i] < 0 || !nativePruneCandidate(n)
	}
	for i := count - 1; i >= 0; i-- {
		if keep[i] && parents[i] >= 0 {
			keep[parents[i]] = true
		}
	}
	return keep
}

func nativePruneCandidate(n Node) bool {
	if secureNode(n) || n.Focused || n.Settable || n.Title != "" || n.Description != "" || n.Value != "" || n.Placeholder != "" || n.ValueDescription != "" || n.URL != "" {
		return false
	}
	switch n.Role {
	case "AXGroup":
		return n.Subrole == "" && n.Help == ""
	case "AXButton":
		// Native omits the standard fullscreen button even with its stock Help.
		switch n.Subrole {
		case "AXCloseButton", "AXFullScreenButton", "AXMinimizeButton", "AXIncrementArrow", "AXDecrementArrow", "AXIncrementPage", "AXDecrementPage":
			return true
		}
	}
	return false
}
