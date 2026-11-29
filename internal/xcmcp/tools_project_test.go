package xcmcp

import (
	"slices"
	"testing"
)

func TestFilterBuildSettings(t *testing.T) {
	all := map[string]string{
		"PRODUCT_BUNDLE_IDENTIFIER": "dev.tmc.demo",
		"SWIFT_VERSION":             "6.0",
		"SDKROOT":                   "macosx",
	}

	gotAll, notFound := filterBuildSettings(all, nil)
	if len(gotAll) != 3 || len(notFound) != 0 {
		t.Fatalf("nil filter = (%v, %v), want all 3 and empty notFound", gotAll, notFound)
	}

	got, missing := filterBuildSettings(all, []string{"SWIFT_VERSION", "MISSING_KEY", " SWIFT_VERSION ", "OTHER_MISSING"})
	if len(got) != 1 || got["SWIFT_VERSION"] != "6.0" {
		t.Fatalf("filtered settings = %v, want only SWIFT_VERSION=6.0", got)
	}
	wantMissing := []string{"MISSING_KEY", "OTHER_MISSING"}
	if !slices.Equal(missing, wantMissing) {
		t.Fatalf("notFound = %v, want %v", missing, wantMissing)
	}
}
