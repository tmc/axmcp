package macosapp

import "testing"

func TestParseLSAppInfoList(t *testing.T) {
	apps := ParseLSAppInfoList(`ASN:0x0-0x1) "Finder"
bundleID="com.apple.finder"
pid = 123
ASN:0x0-0x2) "Mesh"
bundleID="dev.tmc.Mesh"
pid = 456`)

	if len(apps) != 2 {
		t.Fatalf("len(apps) = %d, want 2", len(apps))
	}
	if apps[1].BundleID != "dev.tmc.Mesh" || apps[1].PID != 456 {
		t.Fatalf("apps[1] = %+v", apps[1])
	}
}

func TestFindRunningApp(t *testing.T) {
	apps := []RunningApp{
		{Name: "Finder", BundleID: "com.apple.finder", PID: 123},
		{Name: "Mesh", BundleID: "dev.tmc.Mesh", PID: 456},
	}
	if app := FindRunningApp(apps, AppSelector{BundleID: "dev.tmc.Mesh"}); app == nil || app.PID != 456 {
		t.Fatalf("FindRunningApp by bundle id = %+v", app)
	}
	if app := FindRunningApp(apps, AppSelector{PID: 123}); app == nil || app.Name != "Finder" {
		t.Fatalf("FindRunningApp by pid = %+v", app)
	}
}

func TestChooseReadyWindow(t *testing.T) {
	window, ok := ChooseReadyWindow([]WindowInfo{
		{Title: "", Width: 0, Height: 0, ChildCount: 0},
		{Title: "Mesh", Width: 900, Height: 700, ChildCount: 4},
	}, WaitOptions{
		RequireWindow:      true,
		RequireWindowTitle: true,
		RequireContent:     true,
	})
	if !ok {
		t.Fatal("ChooseReadyWindow returned no window")
	}
	if window.Title != "Mesh" {
		t.Fatalf("window.Title = %q, want Mesh", window.Title)
	}
}

// An observed lsappinfo list boundary: unnamed records have no ASN or quotes.
func TestParseLSAppInfoListUnnamedRecords(t *testing.T) {
	input := `348) "AppshotFixture" ASN:0x0-0x5c9bc96:
    bundleID="dev.tmc.axmcp.appshotfixture"
    pid = 1026 type="Foreground" flavor=3
349) [ NULL ]  [ NULL ]
    bundleID=[ NULL ]
    pid =  !cgsConnection !signalled type=[ NULL ]
350) [ NULL ]  [ NULL ]
    bundleID=[ NULL ]
    pid =  !cgsConnection !signalled type=[ NULL ]
351) "OtherFixture" ASN:0x0-0x5c9bc97:
    bundleID="dev.tmc.axmcp.otherfixture"
    pid = 1027 type="Foreground"
352) [ NULL ]  [ NULL ]
    bundleID=[ NULL ]
    pid =  !cgsConnection !signalled type=[ NULL ]`
	apps := ParseLSAppInfoList(input)
	want := []RunningApp{
		{Name: "AppshotFixture", BundleID: "dev.tmc.axmcp.appshotfixture", PID: 1026},
		{Name: "OtherFixture", BundleID: "dev.tmc.axmcp.otherfixture", PID: 1027},
	}
	if len(apps) != len(want) {
		t.Fatalf("apps = %+v, want %+v", apps, want)
	}
	for i := range want {
		if apps[i] != want[i] {
			t.Errorf("apps[%d] = %+v, want %+v", i, apps[i], want[i])
		}
	}
}

func TestParseLSAppInfoListNames(t *testing.T) {
	for _, tt := range []struct {
		name   string
		header string
		want   string
	}{
		{"numbered", `1) "Fixture" ASN:0x0-0x1:`, "Fixture"},
		{"legacy", `ASN:0x0-0x1) "Fixture"`, "Fixture"},
		{"unnamed", `1) [ NULL ] [ NULL ]`, ""},
		{"empty", `1) "" ASN:0x0-0x1:`, ""},
		{"unterminated", `1) "Fixture ASN:0x0-0x1:`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			apps := ParseLSAppInfoList(tt.header + "\nbundleID=\"dev.tmc.fixture\"\npid = 42")
			if len(apps) != 1 || apps[0] != (RunningApp{Name: tt.want, BundleID: "dev.tmc.fixture", PID: 42}) {
				t.Fatalf("apps = %+v, want name %q, bundle dev.tmc.fixture, pid 42", apps, tt.want)
			}
		})
	}
}
