package appstate

import (
	"context"
	"github.com/tmc/axmcp/internal/computeruse"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/ui"
)

// TestContextNativeWebTimeoutReset runs only against an explicitly supplied
// controlled AppshotFixture process with web content loaded. It never requests
// system permissions.
func TestContextNativeWebTimeoutReset(t *testing.T) {
	if os.Getenv("AXMCP_APPSHOT_NATIVE_TEST") != "1" {
		t.Skip("controlled native fixture not requested")
	}
	pid, err := strconv.Atoi(os.Getenv("AXMCP_APPSHOT_FIXTURE_PID"))
	if err != nil || pid <= 0 {
		t.Skip("controlled AppshotFixture PID not supplied")
	}
	if !ui.IsTrusted() {
		t.Skip("Accessibility permission missing; timeout restoration unqualified")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	apps, err := ListApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, app := range apps {
		if app.PID == pid && app.BundleID == "dev.tmc.axmcp.appshotfixture" {
			found = true
		}
	}
	if !found {
		t.Fatal("PID is not the controlled AppshotFixture")
	}
	app := axuiautomation.NewApplicationFromPID(int32(pid))
	if app == nil {
		t.Fatal("fixture unavailable")
	}
	defer app.Close()
	windows := app.WindowList()
	defer releaseContextElements(windows)
	if len(windows) != 2 {
		t.Fatalf("fixture window count=%d", len(windows))
	}
	original := axSetMessagingTimeout
	defer func() { axSetMessagingTimeout = original }()
	updates := make(map[uintptr][]float32)
	axSetMessagingTimeout = func(ref uintptr, seconds float32) int32 {
		updates[ref] = append(updates[ref], seconds)
		return original(ref, seconds)
	}
	web, heading := false, false
	for _, window := range windows {
		capture, err := CaptureContextWindow(ctx, computeruse.AppInfo{PID: pid}, window.WindowID(), window, 2000, "omit")
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range capture.Nodes {
			if node.Role == "AXWebArea" {
				web = true
			}
			if strings.Contains(node.Value, "appshot-web-visible-heading") {
				heading = true
			}
		}
	}
	if !web || !heading {
		t.Fatal("controlled web fixture not supplied; visible-range reset unqualified")
	}
	// A visible-range attempt installs a full per-call timeout, including when
	// the provider rejects the advertised-range query. On that same
	// element, later scalar/child requests must receive a shared budget again.
	restored := false
	for _, values := range updates {
		for i := 1; i < len(values); i++ {
			if values[i-1] == axTimeout && values[i] > 0 && values[i] <= 10.0/12 && values[i] > 10.0/16 {
				restored = true
			}
		}
	}
	if !restored {
		t.Fatal("visible text left the full per-call timeout on subsequent reads")
	}
	t.Log("web visible-range attempts restored the grouped attribute budget")
}
