package appstate

import "testing"

func TestContextSelectedText(t *testing.T) {
	for _, tt := range []struct {
		name, role                string
		secure, focused, wantRead bool
	}{
		{"field", "AXTextField", false, true, true},
		{"search", "AXSearchField", false, true, true},
		{"area", "AXTextArea", false, true, true},
		{"secure subrole", "AXTextField", true, true, false},
		{"secure role", "AXSecureTextField", true, true, false},
		{"unfocused", "AXTextField", false, false, false},
		{"web aggregate", "AXWebArea", false, true, false},
		{"group aggregate", "AXGroup", false, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reads := 0
			got := contextSelectedText(tt.role, tt.secure, tt.focused, func() string { reads++; return "selected" })
			if tt.wantRead {
				if got != "selected" || reads != 1 {
					t.Fatalf("selection=%q reads=%d", got, reads)
				}
			} else if got != "" || reads != 0 {
				t.Fatalf("ineligible selection=%q reads=%d", got, reads)
			}
		})
	}
}
