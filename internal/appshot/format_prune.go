package appshot

// nativeRetainedRows removes the observed empty AppKit groups and chrome.
// A truncated raw prefix cannot establish that any subtree is empty.
func nativeRetainedRows(nodes []Node, limit int) []bool {
	count := min(len(nodes), max(0, limit))
	keep := make([]bool, count)
	lifted := nativeWebWrappers(nodes, limit)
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
		if keep[i] && parents[i] >= 0 && !lifted[parents[i]] {
			keep[parents[i]] = true
		}
	}
	for i := range keep {
		if lifted[i] {
			keep[i] = false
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

// nativeWebWrappers recognizes the complete anonymous container chain recorded
// above the controlled WKWebView. It does not modify capture-local node identity.
func nativeWebWrappers(nodes []Node, limit int) []bool {
	count := min(len(nodes), max(0, limit))
	lifted := make([]bool, count)
	if len(nodes) > count {
		return lifted
	}
	positions := make(map[int]int, count)
	parents := make([]int, count)
	children := make([]int, count)
	for i, n := range nodes {
		if _, duplicate := positions[n.Index]; duplicate {
			return lifted
		}
		parents[i] = -1
		if n.Index != n.ParentIndex {
			if parent, ok := positions[n.ParentIndex]; ok {
				parents[i] = parent
				children[parent]++
			}
		}
		positions[n.Index] = i
	}
	for i, n := range nodes {
		if n.Role != "AXWebArea" || !n.WebDocument {
			continue
		}
		scroll := parents[i]
		if scroll < 0 || nodes[scroll].Role != "AXScrollArea" {
			continue
		}
		current := parents[scroll]
		var chain []int
		for current >= 0 && nodes[current].Role == "AXGroup" {
			group := nodes[current]
			if children[current] != 1 || !nativePruneCandidate(group) || group.RoleDescription != "group" {
				break
			}
			chain = append(chain, current)
			current = parents[current]
		}
		if current >= 0 && nodes[current].Role == "AXWindow" {
			for _, wrapper := range chain {
				lifted[wrapper] = true
			}
		}
	}
	return lifted
}
