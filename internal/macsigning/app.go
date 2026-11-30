package macsigning

import (
	"slices"

	"github.com/tmc/macgo"
)

const appleEventsEntitlement = "com.apple.security.automation.apple-events"

// AppSpec describes a macgo-launched binary's macOS TCC identity, requested
// permissions, and Info.plist usage descriptions.
type AppSpec struct {
	Name                 string
	BundleID             string
	Permissions          []macgo.Permission
	CustomEntitlements   []string
	AccessibilityUsage   string
	ScreenCaptureUsage   string
	AppleEventsUsage     string
	ForceDirectExecution bool
	Debug                bool
}

// NewAppConfig builds a consistently configured *macgo.Config for a local
// macOS CLI or MCP server. It always sets UIModeAccessory and
// NSSupportsAutomaticTermination=false, populates Info.plist usage descriptions
// for requested permissions, and delegates signing to Configure so Developer ID
// certificates are preferred over ad-hoc signing (preserving TCC grants across
// rebuilds).
func NewAppConfig(spec AppSpec) *macgo.Config {
	name := spec.Name
	if name == "" {
		name = "axmcp"
	}
	cfg := macgo.NewConfig().
		WithAppName(name).
		WithInfo("NSSupportsAutomaticTermination", false).
		WithUIMode(macgo.UIModeAccessory)

	if len(spec.Permissions) > 0 {
		cfg = cfg.WithPermissions(spec.Permissions...)
	}
	if len(spec.CustomEntitlements) > 0 {
		cfg = cfg.WithCustom(spec.CustomEntitlements...)
	}

	if spec.AccessibilityUsage != "" {
		cfg = cfg.WithUsageDescription("NSAccessibilityUsageDescription", spec.AccessibilityUsage)
	} else if slices.Contains(spec.Permissions, macgo.Accessibility) {
		cfg = cfg.WithUsageDescription("NSAccessibilityUsageDescription", name+" uses Accessibility to inspect and interact with user interface elements.")
	}

	if spec.ScreenCaptureUsage != "" {
		cfg = cfg.WithUsageDescription("NSScreenCaptureUsageDescription", spec.ScreenCaptureUsage)
	} else if slices.Contains(spec.Permissions, macgo.ScreenRecording) {
		cfg = cfg.WithUsageDescription("NSScreenCaptureUsageDescription", name+" needs Screen Recording to capture windows and UI elements.")
	}

	if spec.AppleEventsUsage != "" {
		cfg = cfg.WithUsageDescription("NSAppleEventsUsageDescription", spec.AppleEventsUsage)
	} else if slices.Contains(spec.CustomEntitlements, appleEventsEntitlement) {
		cfg = cfg.WithUsageDescription("NSAppleEventsUsageDescription", name+" uses Apple Events to automate scriptable macOS applications.")
	}

	if spec.Debug {
		cfg = cfg.WithDebug()
	}
	if spec.BundleID != "" {
		cfg.BundleID = spec.BundleID
	}
	cfg.ForceDirectExecution = spec.ForceDirectExecution
	return Configure(cfg)
}
