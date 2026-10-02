package appshot

import (
	"os"
	"strconv"
	"testing"

	"github.com/tmc/axmcp/internal/computeruse/appstate"
	"github.com/tmc/axmcp/internal/ui"
)

// TestNativeInitialAXDenial runs in an explicitly supplied fresh signed bundle.
// It checks permission without prompting and targets only its own process.
func TestNativeInitialAXDenial(t *testing.T) {
	if os.Getenv("AXMCP_APPSHOT_DENIED_TEST") != "1" {
		t.Skip("fresh denied test bundle not requested")
	}
	bundleID := os.Getenv("AXMCP_APPSHOT_DENIED_BUNDLE")
	if bundleID == "" {
		t.Fatal("expected denied bundle identity missing")
	}
	if ui.IsTrusted() {
		t.Fatal("fresh test host has Accessibility permission; denial unqualified")
	}
	apps, err := appstate.ListApps(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	app, err := resolveRunningApp(apps, strconv.Itoa(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	if app.BundleID != bundleID {
		t.Fatalf("denied host bundle=%q want %q", app.BundleID, bundleID)
	}
	for _, policy := range []string{"omit", "auto", "required"} {
		t.Run(policy, func(t *testing.T) {
			// AX denial must precede any attempt to resolve this window ID.
			shot, err := Capture(t.Context(), strconv.Itoa(os.Getpid()), 1, Options{Image: policy}, nil)
			if ErrorCode(err) != "permission_denied" || shot.Context != "" || shot.Image != nil || len(shot.PNG) != 0 || shot.AppshotID != "" {
				t.Fatalf("AX denial returned code=%q context=%d pixels=%d metadata=%q", ErrorCode(err), len(shot.Context), len(shot.PNG), shot.AppshotID)
			}
		})
	}
}
