package appstate

import "testing"

func TestContextValueDoesNotReadSecureValues(t *testing.T) {
	for _, tt := range []struct {
		name, role, subrole string
		secure              bool
	}{
		{"secure role", "AXSecureTextField", "", true},
		{"secure subrole", "AXTextField", "AXSecureTextField", true},
		{"plain field", "AXTextField", "", false},
		{"text area", "AXTextArea", "", false},
		{"secure text area", "AXTextArea", "AXSecureTextField", true},
		{"scroll bar", "AXScrollBar", "", false},
		{"splitter", "AXSplitter", "", false},
		{"secure scroll bar", "AXScrollBar", "AXSecureTextField", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reads := 0
			value, secure := contextValue(tt.role, tt.subrole, func() string { reads++; return "value" })
			if secure != tt.secure {
				t.Fatalf("secure=%v", secure)
			}
			if tt.secure && (reads != 0 || value != "") {
				t.Fatalf("secure value read %d times: %q", reads, value)
			}
			if !tt.secure && (reads != 1 || value != "value") {
				t.Fatalf("plain value read %d times: %q", reads, value)
			}
		})
	}
}

func TestContextValueOmitsAggregateDocuments(t *testing.T) {
	for _, role := range []string{"AXScrollArea", "AXWebArea", "AXGroup"} {
		value, secure := contextValue(role, "", func() string { t.Fatalf("read aggregate value for %s", role); return "hidden document" })
		if value != "" || secure {
			t.Fatalf("%s value=%q secure=%v", role, value, secure)
		}
	}
}
