package appshot

import (
	"strings"
	"testing"

	"github.com/tmc/axmcp/internal/appshotlex"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

func presentationTestRow(text string, depth int) appstate.ContextPresentationRow {
	return appstate.ContextPresentationRow{Node: &appshotlex.NativeNode{State: appshotlex.NativeState{Context: 2, Kind: 10, RoleDescription: appshotlex.Text{Value: "text", Present: true}, Value: appshotlex.Text{Value: text, Present: true}}, Payload: []appshotlex.PayloadFact{{Kind: appshotlex.Value, Text: text, FirstEqual: 0, SortClass: true}}}, Depth: depth}
}

func TestPresentationFooter(t *testing.T) {
	for _, test := range []struct {
		name   string
		p      appstate.ContextPresentation
		suffix string
	}{
		{"none", appstate.ContextPresentation{}, ""},
		{"one", appstate.ContextPresentation{Focus: []appstate.ContextPresentationRow{presentationTestRow("focused", 0)}}, "\nThe focused UI element is text focused"},
		{"many", appstate.ContextPresentation{Focus: []appstate.ContextPresentationRow{presentationTestRow("root", 0), presentationTestRow("first", 1), presentationTestRow("second", 1)}}, "\nSelected:\n\ttext first\n\ttext second\n\n" + selectionNote},
		{"selected wins", appstate.ContextPresentation{SelectedText: appstate.ContextPresentationText{Present: true, Text: "<&"}, Focus: []appstate.ContextPresentationRow{presentationTestRow("ignored", 0)}}, "\nSelected text: ```\n<&\n```\n\n" + selectionNote},
		{"present empty", appstate.ContextPresentation{SelectedText: appstate.ContextPresentationText{Present: true}}, "\nSelected text: ```\n\n```\n\n" + selectionNote},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.p.RawNodeCount = 9
			got, info, err := formatPresentation(computeruse.AppInfo{Name: "App"}, computeruse.WindowInfo{Title: "Doc"}, nil, test.p, Options{MaxNodes: 10, MaxTextBytes: 4096}, "Doc")
			want := "<appshot app=\"App\" bundle-identifier=\"\" window-title=\"Doc\">\nWindow: \"Doc\", App: App." + body(test.suffix) + "\n</appshot>"
			if err != nil || got != want || info.NodeCount != 9 {
				t.Fatalf("got %q, %+v, %v; want %q", got, info, err, want)
			}
		})
	}
}

func TestPresentationOccurrencesAndOptions(t *testing.T) {
	row := presentationTestRow("duplicate", 0)
	row.RenderElementID = appstate.ContextPresentationIndex{Present: true, Value: 42}
	row.RawPosition = appstate.ContextPresentationIndex{Present: true, Value: 99}
	row.DetailText = appstate.ContextPresentationText{Present: true, Text: "subset<&"}
	p := appstate.ContextPresentation{RawNodeCount: 20, Body: []appstate.ContextPresentationRow{row, row}, Focus: []appstate.ContextPresentationRow{presentationTestRow("preserved", 0)}}
	got, info, err := formatPresentation(computeruse.AppInfo{Name: "A"}, computeruse.WindowInfo{}, nil, p, Options{MaxNodes: 10, MaxTextBytes: 4096}, "")
	if err != nil || strings.Count(got, "text duplicate subset&lt;&amp;") != 2 || strings.Contains(got, "42") || strings.Contains(got, "99") || !strings.Contains(got, "focused UI element is text preserved") || info.NodeCount != 20 {
		t.Fatalf("got %q, %+v, %v", got, info, err)
	}
}

func TestPresentationBudget(t *testing.T) {
	p := appstate.ContextPresentation{RawNodeCount: 2, Body: []appstate.ContextPresentationRow{presentationTestRow("one", 0), presentationTestRow("two", 0)}, Focus: []appstate.ContextPresentationRow{presentationTestRow("independent", 0)}}
	o := Options{MaxNodes: 1, MaxTextBytes: 1024}
	got, info, err := formatPresentation(computeruse.AppInfo{Name: "A"}, computeruse.WindowInfo{}, nil, p, o, "")
	if err != nil || !info.Truncated || info.Limit != "max_nodes" || strings.Contains(got, "text two") || !strings.Contains(got, "text independent") {
		t.Fatalf("got %q, %+v, %v", got, info, err)
	}
	p.Body = nil
	p.SelectedText = appstate.ContextPresentationText{Present: true, Text: strings.Repeat("&", 400)}
	got, info, err = formatPresentation(computeruse.AppInfo{Name: "A"}, computeruse.WindowInfo{}, nil, p, o, "")
	if ErrorCode(err) != "resource_limit" || got != "" || info.NodeCount != 0 {
		t.Fatalf("oversized footer = %q, %+v, %v", got, info, err)
	}
	p = appstate.ContextPresentation{RawNodeCount: 1, Body: []appstate.ContextPresentationRow{presentationTestRow("bad", 1)}}
	if _, _, err := formatPresentation(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, p, o, ""); ErrorCode(err) != "tree_unavailable" {
		t.Fatalf("invalid depth error = %v", err)
	}
}

func TestPresentationTextBoundary(t *testing.T) {
	p := appstate.ContextPresentation{RawNodeCount: 3, Body: []appstate.ContextPresentationRow{presentationTestRow("<&", 0), presentationTestRow("child", 1)}, Focus: []appstate.ContextPresentationRow{presentationTestRow("focus", 0)}}
	app := computeruse.AppInfo{Name: "A"}
	o := Options{MaxNodes: 10, MaxTextBytes: 4096}
	full, _, err := formatPresentation(app, computeruse.WindowInfo{}, nil, p, o, "")
	if err != nil {
		t.Fatal(err)
	}
	// The formatter reserves its own complete truncation marker in addition
	// to the exact footer and framing.
	o.MaxTextBytes = len(full) + len("\n[accessibility tree truncated]")
	got, info, err := formatPresentation(app, computeruse.WindowInfo{}, nil, p, o, "")
	if err != nil || got != full || info.Truncated {
		t.Fatalf("exact boundary = %q, %+v, %v", got, info, err)
	}
	o.MaxTextBytes--
	got, info, err = formatPresentation(app, computeruse.WindowInfo{}, nil, p, o, "")
	if err != nil || !info.Truncated || info.Limit != "max_text_bytes" || strings.Contains(got, "text child") || !strings.Contains(got, "focused UI element is text focus") || len(got) > o.MaxTextBytes {
		t.Fatalf("below boundary = %q, %+v, %v", got, info, err)
	}
}

func TestPresentationUncopiedInputBounds(t *testing.T) {
	p := appstate.ContextPresentation{RawNodeCount: 1, Body: []appstate.ContextPresentationRow{{}}}
	if _, _, err := formatPresentation(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, p, Options{MaxNodes: 10, MaxTextBytes: 4096}, ""); ErrorCode(err) != "tree_unavailable" {
		t.Fatal(err)
	}
	row := presentationTestRow("x", 0)
	row.Node.State.SecondaryActions = make([]string, 4097)
	p.Body = []appstate.ContextPresentationRow{row}
	if _, _, err := formatPresentation(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, p, Options{MaxNodes: 10, MaxTextBytes: 4096}, ""); ErrorCode(err) != "resource_limit" {
		t.Fatal(err)
	}
	row = presentationTestRow("x", 0)
	row.Node.State.Identifier = appshotlex.Text{Value: "visible-id", Present: true}
	row.Node.Payload = append(row.Node.Payload, appshotlex.PayloadFact{Kind: appshotlex.Identifier, Text: "visible-id", FirstEqual: 1, SortClass: true})
	p.Body = []appstate.ContextPresentationRow{row}
	got, _, err := formatPresentation(computeruse.AppInfo{}, computeruse.WindowInfo{}, nil, p, Options{MaxNodes: 10, MaxTextBytes: 4096}, "")
	if err != nil || !strings.Contains(got, "ID: visible-id") {
		t.Fatal(got, err)
	}
}
