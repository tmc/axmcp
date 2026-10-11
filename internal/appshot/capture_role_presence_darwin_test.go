package appshot

import (
	"testing"

	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

func TestContextNodeRoleDescriptionPresence(t *testing.T) {
	for _, present := range []bool{false, true} {
		n := contextNode(appstate.ContextNode{ElementNode: computeruse.ElementNode{Role: "AXButton"}, RoleDescriptionPresent: present})
		if n.RoleDescriptionPresent != present || n.RoleDescription != "" {
			t.Fatalf("node=%+v present=%v", n, present)
		}
	}
}
