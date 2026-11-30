package ui

import (
	"strings"
	"testing"

	"github.com/tmc/apple/corefoundation"
)

func TestCurrentPermissionSnapshotMissing(t *testing.T) {
	oldTrusted := axIsProcessTrusted
	oldTrustedWithOptions := axIsProcessTrustedWithOptions
	oldScreen := screenRecordingAvailable
	origAccess := permissionInProgress("Accessibility")
	origScreen := permissionInProgress("ScreenCapture")
	defer func() {
		axIsProcessTrusted = oldTrusted
		axIsProcessTrustedWithOptions = oldTrustedWithOptions
		screenRecordingAvailable = oldScreen
		setPermissionInProgress("Accessibility", origAccess)
		setPermissionInProgress("ScreenCapture", origScreen)
	}()

	axIsProcessTrusted = func() bool { return false }
	axIsProcessTrustedWithOptions = nil
	screenRecordingAvailable = func() bool { return false }
	setPermissionInProgress("Accessibility", false)
	setPermissionInProgress("ScreenCapture", false)

	snapshot := CurrentPermissionSnapshot()
	if got := snapshot.Accessibility; got != PermissionStatusMissing {
		t.Fatalf("Accessibility = %q, want %q", got, PermissionStatusMissing)
	}
	if got := snapshot.ScreenRecording; got != PermissionStatusMissing {
		t.Fatalf("ScreenRecording = %q, want %q", got, PermissionStatusMissing)
	}
	if !snapshot.Pending {
		t.Fatal("Pending = false, want true")
	}
	if snapshot.Message == "" {
		t.Fatal("Message = empty, want explanatory text")
	}
}

func TestCurrentPermissionSnapshotInProgress(t *testing.T) {
	oldTrusted := axIsProcessTrusted
	oldTrustedWithOptions := axIsProcessTrustedWithOptions
	oldScreen := screenRecordingAvailable
	origAccess := permissionInProgress("Accessibility")
	origScreen := permissionInProgress("ScreenCapture")
	defer func() {
		axIsProcessTrusted = oldTrusted
		axIsProcessTrustedWithOptions = oldTrustedWithOptions
		screenRecordingAvailable = oldScreen
		setPermissionInProgress("Accessibility", origAccess)
		setPermissionInProgress("ScreenCapture", origScreen)
	}()

	axIsProcessTrusted = func() bool { return false }
	axIsProcessTrustedWithOptions = nil
	screenRecordingAvailable = func() bool { return false }
	setPermissionInProgress("Accessibility", true)
	setPermissionInProgress("ScreenCapture", false)

	snapshot := CurrentPermissionSnapshot()
	if got := snapshot.Accessibility; got != PermissionStatusInProgress {
		t.Fatalf("Accessibility = %q, want %q", got, PermissionStatusInProgress)
	}
	if !strings.HasPrefix(snapshot.Message, "permission") {
		t.Fatalf("Message = %q, want onboarding text", snapshot.Message)
	}
}

func TestHelperWindowOrigin(t *testing.T) {
	vis := corefoundation.CGRect{
		Origin: corefoundation.CGPoint{X: 0, Y: 40},
		Size:   corefoundation.CGSize{Width: 1728, Height: 1040},
	}
	winSize := corefoundation.CGSize{Width: 560, Height: 234}

	got := helperWindowOrigin(vis, winSize)
	wantX := 1728.0 - 560.0 - helperWindowMargin
	wantY := 40.0 + 1040.0 - 234.0 - helperWindowMargin
	if got.X != wantX || got.Y != wantY {
		t.Fatalf("helperWindowOrigin = (%v, %v), want (%v, %v)", got.X, got.Y, wantX, wantY)
	}
	// Verify it stays well clear of the screen center where macOS TCC dialogs appear.
	centerX := vis.Origin.X + vis.Size.Width/2
	if got.X <= centerX {
		t.Fatalf("helperWindowOrigin.X = %v overlaps screen center %v", got.X, centerX)
	}

	// Clamp to visible origin if the screen is narrower than the window.
	small := corefoundation.CGRect{
		Origin: corefoundation.CGPoint{X: 10, Y: 20},
		Size:   corefoundation.CGSize{Width: 400, Height: 200},
	}
	clamped := helperWindowOrigin(small, winSize)
	if clamped.X != 10 || clamped.Y != 20 {
		t.Fatalf("clamped origin = (%v, %v), want (10, 20)", clamped.X, clamped.Y)
	}
}
