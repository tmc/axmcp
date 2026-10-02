package appstate

import (
	"math"
	"testing"
)

func TestVisibleText(t *testing.T) {
	for _, tt := range []struct {
		name             string
		location, length int
		available        bool
		read             bool
	}{
		{"visible range", 23, 12, true, true}, {"unsupported", 0, 0, false, false}, {"negative", -1, 4, true, false}, {"empty", 1, 0, true, false}, {"excessive", 0, 16385, true, false}, {"overflow", math.MaxInt, 2, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reads := 0
			result := visibleText(func() (int, int, bool) { return tt.location, tt.length, tt.available }, func(location, length int) string {
				reads++
				if location != tt.location || length != tt.length {
					t.Fatal("read outside advertised visible range")
				}
				return "visible text"
			})
			if tt.read && (reads != 1 || result != "visible text") {
				t.Fatalf("reads=%d result=%q", reads, result)
			}
			if !tt.read && (reads != 0 || result != "") {
				t.Fatalf("invalid range read %d times", reads)
			}
		})
	}
}
