package axengine

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/computeruse/magnify"
)

func TestPreferredClickPoint(t *testing.T) {
	tests := []struct {
		name   string
		record elementRecord
		wantX  int
		wantY  int
		wantOK bool
	}{
		{
			name:   "row uses left inset",
			record: elementRecord{role: "AXRow", w: 120, h: 28},
			wantX:  12,
			wantY:  14,
			wantOK: true,
		},
		{
			name:   "small row falls back to center x",
			record: elementRecord{role: "AXCell", w: 8, h: 10},
			wantX:  4,
			wantY:  5,
			wantOK: true,
		},
		{
			name:   "non row has no preferred point",
			record: elementRecord{role: "AXButton", w: 120, h: 28},
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotX, gotY, gotOK := preferredClickPoint(elementSnapshot{record: tt.record})
			if gotOK != tt.wantOK {
				t.Fatalf("preferredClickPoint ok = %v, want %v", gotOK, tt.wantOK)
			}
			if !tt.wantOK {
				return
			}
			if gotX != tt.wantX || gotY != tt.wantY {
				t.Fatalf("preferredClickPoint = (%d,%d), want (%d,%d)", gotX, gotY, tt.wantX, tt.wantY)
			}
		})
	}
}

func TestCenterClickPoint(t *testing.T) {
	tests := []struct {
		name   string
		record elementRecord
		wantX  int
		wantY  int
		wantOK bool
	}{
		{
			name:   "regular element uses midpoint",
			record: elementRecord{w: 120, h: 28},
			wantX:  60,
			wantY:  14,
			wantOK: true,
		},
		{
			name:   "single pixel element stays in bounds",
			record: elementRecord{w: 1, h: 1},
			wantX:  0,
			wantY:  0,
			wantOK: true,
		},
		{
			name:   "zero width is invalid",
			record: elementRecord{w: 0, h: 20},
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotX, gotY, gotOK := centerClickPoint(elementSnapshot{record: tt.record})
			if gotOK != tt.wantOK {
				t.Fatalf("centerClickPoint ok = %v, want %v", gotOK, tt.wantOK)
			}
			if !tt.wantOK {
				return
			}
			if gotX != tt.wantX || gotY != tt.wantY {
				t.Fatalf("centerClickPoint = (%d,%d), want (%d,%d)", gotX, gotY, tt.wantX, tt.wantY)
			}
		})
	}
}

func TestPrefersAXPress(t *testing.T) {
	tests := []struct {
		role string
		want bool
	}{
		{role: "AXButton", want: true},
		{role: "AXMenuItem", want: true},
		{role: "AXRadioButton", want: false},
		{role: "AXTextField", want: false},
		{role: "AXSearchField", want: false},
		{role: "AXRow", want: false},
	}

	for _, tt := range tests {
		if got := prefersAXPress(tt.role); got != tt.want {
			t.Fatalf("prefersAXPress(%q) = %v, want %v", tt.role, got, tt.want)
		}
	}
}

func TestOCRToolCallFormatting(t *testing.T) {
	if got := ocrToolCall("workbench-ui", "Surface Workbench", "Planner"); got != `ax_ocr(app="workbench-ui", window="Surface Workbench", find="Planner")` {
		t.Fatalf("ocrToolCall = %q", got)
	}
	if got := ocrClickToolCall("workbench-ui", "", "Planner"); got != `ax_ocr_click(app="workbench-ui", find="Planner")` {
		t.Fatalf("ocrClickToolCall = %q", got)
	}
}

func TestWindowPointResultFormatting(t *testing.T) {
	if got := windowPointResult("clicked", `window "Surface Workbench"`, 12, 20); got != `clicked window "Surface Workbench" at local 12,20` {
		t.Fatalf("windowPointResult(click) = %q", got)
	}
	if got := windowPointResult("hovered", `window "Surface Workbench"`, 12, 20); got != `hovered window "Surface Workbench" at local 12,20` {
		t.Fatalf("windowPointResult(hover) = %q", got)
	}
}

func TestDragStartPoint(t *testing.T) {
	startX := 3
	startY := 7
	tests := []struct {
		name     string
		snapshot elementSnapshot
		startX   *int
		startY   *int
		wantX    int
		wantY    int
		wantErr  bool
	}{
		{
			name:     "explicit start wins",
			snapshot: elementSnapshot{record: elementRecord{role: "AXRow", w: 120, h: 28}},
			startX:   &startX,
			startY:   &startY,
			wantX:    3,
			wantY:    7,
		},
		{
			name:     "preferred row point",
			snapshot: elementSnapshot{record: elementRecord{role: "AXRow", w: 120, h: 28}},
			wantX:    12,
			wantY:    14,
		},
		{
			name:     "falls back to center",
			snapshot: elementSnapshot{record: elementRecord{role: "AXButton", w: 120, h: 28}},
			wantX:    60,
			wantY:    14,
		},
		{
			name:     "no usable point",
			snapshot: elementSnapshot{record: elementRecord{role: "AXButton", w: 0, h: 0}},
			wantErr:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotX, gotY, err := dragStartPoint(tt.snapshot, tt.startX, tt.startY)
			if (err != nil) != tt.wantErr {
				t.Fatalf("dragStartPoint error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if gotX != tt.wantX || gotY != tt.wantY {
				t.Fatalf("dragStartPoint = (%d,%d), want (%d,%d)", gotX, gotY, tt.wantX, tt.wantY)
			}
		})
	}
}

func TestParseMouseButton(t *testing.T) {
	tests := []struct {
		input   string
		want    int32
		wantErr bool
	}{
		{input: "", want: cgMouseButtonLeft},
		{input: "left", want: cgMouseButtonLeft},
		{input: "right", want: cgMouseButtonRight},
		{input: "middle", wantErr: true},
	}

	for _, tt := range tests {
		got, err := parseMouseButton(tt.input)
		if (err != nil) != tt.wantErr {
			t.Fatalf("parseMouseButton(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
		}
		if tt.wantErr {
			continue
		}
		if got != tt.want {
			t.Fatalf("parseMouseButton(%q) = %d, want %d", tt.input, got, tt.want)
		}
	}
}

func TestZoomShortcutForAction(t *testing.T) {
	tests := []struct {
		action  string
		want    magnify.Shortcut
		wantErr bool
	}{
		{action: "in", want: magnify.Shortcut{Keys: "cmd+shift+=", Label: "in"}},
		{action: "out", want: magnify.Shortcut{Keys: "cmd+-", Label: "out"}},
		{action: "reset", want: magnify.Shortcut{Keys: "cmd+0", Label: "reset"}},
		{action: "bogus", wantErr: true},
	}

	for _, tt := range tests {
		action, err := magnify.ParseZoomAction(tt.action)
		if (err != nil) != tt.wantErr {
			t.Fatalf("ParseZoomAction(%q) error = %v, wantErr %v", tt.action, err, tt.wantErr)
		}
		if tt.wantErr {
			continue
		}
		got, err := magnify.ShortcutForAction(action)
		if err != nil {
			t.Fatalf("ShortcutForAction(%q): %v", tt.action, err)
		}
		if got != tt.want {
			t.Fatalf("ShortcutForAction(%q) = %+v, want %+v", tt.action, got, tt.want)
		}
	}
}

func TestSyntheticClickCaveat(t *testing.T) {
	// A click posted as a global mouse event after AXPress failed must say so,
	// or a click that misses reads exactly like one that landed.
	onscreen := elementSnapshot{record: elementRecord{role: "AXButton", w: 84, h: 24}}
	if got := syntheticClickCaveat(onscreen, nil); got != "" {
		t.Errorf("syntheticClickCaveat with no AXPress failure = %q, want empty", got)
	}
	got := syntheticClickCaveat(onscreen, errors.New("action unsupported"))
	for _, want := range []string{"AXPress failed: action unsupported", "synthetic mouse click", "Verify the effect"} {
		if !strings.Contains(got, want) {
			t.Errorf("syntheticClickCaveat = %q, missing %q", got, want)
		}
	}
}

func TestOffDisplays(t *testing.T) {
	if offDisplays(elementSnapshot{record: elementRecord{w: 0, h: 0}}) {
		t.Error("offDisplays reported a zero-sized element as off-display")
	}
	// A frame far outside any plausible display bounds is off-display wherever
	// this test runs; a frame at the main display's origin never is.
	if !offDisplays(elementSnapshot{record: elementRecord{x: 900000, y: 900000, w: 84, h: 24}}) {
		t.Error("offDisplays missed a frame outside every display")
	}
	if offDisplays(elementSnapshot{record: elementRecord{x: 10, y: 10, w: 84, h: 24}}) {
		t.Error("offDisplays reported a frame on the main display as off-display")
	}
}

func TestClickAnchorZeroValueKeepsCallerPoint(t *testing.T) {
	// The OCR path has only a screen point — no element to re-read — so the
	// zero anchor must pass the caller's coordinates straight through rather
	// than resolving to the origin.
	var a clickAnchor
	if a.owner() != nil {
		t.Error("zero clickAnchor.owner() != nil")
	}
	if x, y := a.resolve(4209, -876); x != 4209 || y != -876 {
		t.Errorf("zero clickAnchor.resolve(4209,-876) = (%d,%d), want unchanged", x, y)
	}
}

func TestClickAnchorTracksElement(t *testing.T) {
	// anchorTo(nil, ...) must not claim to track; a nil element would resolve
	// every click to (0,0), which is worse than the stale point.
	if anchorTo(nil, 42, 12).tracks {
		t.Error("anchorTo(nil) claims to track")
	}
	if x, y := anchorTo(nil, 42, 12).resolve(3993, -1100); x != 3993 || y != -1100 {
		t.Errorf("nil anchor resolve = (%d,%d), want caller point", x, y)
	}
}

func TestClampOffset(t *testing.T) {
	// A control that shrinks mid-glide must still be hit, not clicked just
	// past its edge.
	tests := []struct{ v, size, want int }{
		{42, 84, 42}, // inside, unchanged
		{42, 30, 15}, // shrank past the offset: fall back to the new center
		{29, 30, 29}, // last pixel inside
		{-1, 30, 0},  // never negative
	}
	for _, tt := range tests {
		if got := clampOffset(tt.v, tt.size); got != tt.want {
			t.Errorf("clampOffset(%d, %d) = %d, want %d", tt.v, tt.size, got, tt.want)
		}
	}
}

func TestGlideTrackSegmentsDividesGlide(t *testing.T) {
	// Segments must be long enough to animate and short enough to re-aim
	// before a drifting control leaves the cursor behind.
	if glideTrackSegments < 2 {
		t.Fatalf("glideTrackSegments = %d, want at least 2 for tracking", glideTrackSegments)
	}
	if seg := defaultCursorGlide / glideTrackSegments; seg < 25*time.Millisecond {
		t.Errorf("glide segment = %v, too short to animate", seg)
	}
}
