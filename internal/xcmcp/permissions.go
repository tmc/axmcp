package xcmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/tmc/axmcp/internal/ui/permissions"
)

// RunPermissionsCLI implements `xcmcp permissions status|request`, matching
// `axmcp permissions` so users have identical TCC diagnostics across binaries.
func RunPermissionsCLI(args []string, stdout, stderr io.Writer) int {
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "status":
		snap := permissions.CurrentSnapshot(permissions.ReqAccessibility)
		if err := json.NewEncoder(stdout).Encode(snap); err != nil {
			fmt.Fprintf(stderr, "xcmcp permissions status: %v\n", err)
			return 1
		}
		return 0
	case "request":
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		_, _ = permissions.Request(ctx, permissions.ReqAccessibility)
		cancel()
		if err := permissions.OnboardingWindow(context.Background(), permissions.ReqAccessibility); err != nil {
			fmt.Fprintf(stderr, "xcmcp permissions request: %v\n", err)
			return 1
		}
		return 0
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, "Usage: xcmcp permissions [status|request]")
		return 0
	default:
		fmt.Fprintf(stderr, "unknown permissions subcommand %q (want status or request)\n", sub)
		return 2
	}
}
