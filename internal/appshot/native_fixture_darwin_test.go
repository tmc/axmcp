package appshot

import (
	"testing"
	"time"

	"github.com/tmc/apple/x/axuiautomation"
)

// Fixture readiness does not establish that its AX windows have CGWindowIDs.
func waitFixtureWindows(t *testing.T, app *axuiautomation.Application) []*axuiautomation.Element {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	backoff := 100 * time.Millisecond
	for {
		windows := app.WindowList()
		seen := make(map[uint32]bool)
		ready := len(windows) == 2
		for _, w := range windows {
			if w == nil {
				ready = false
				continue
			}
			axuiautomation.AXUIElementSetMessagingTimeout(w.Ref(), 0.5)
			var id uint32
			status := axuiautomation.AXUIElementGetWindow(w.Ref(), &id)
			if status != 0 || id == 0 || seen[id] {
				t.Logf("fixture window identity not ready: status=%d id=%d", status, id)
				ready = false
			}
			seen[id] = true
		}
		if ready {
			return windows
		}
		for _, w := range windows {
			if w != nil {
				w.Release()
			}
		}
		if time.Now().After(until) {
			t.Fatal("fixture window identity deadline")
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(backoff):
		}
		backoff = min(2*backoff, time.Second)
	}
}
