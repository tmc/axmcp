package appshot

import (
	"errors"
	"math"
)

// captureImageSize applies the native appshot's two floating bounds. Local
// positive floor/min-one conversion is explicit policy, not universal native rounding.
func captureImageSize(width, height int) (int, int, error) {
	if width <= 0 || height <= 0 {
		return 0, 0, NewError("image_unavailable", errors.New("invalid image dimensions"))
	}
	w, h := float64(width), float64(height)
	s1 := math.Min(1, 1024/math.Max(w, h))
	s2 := math.Min(1, 768/math.Min(w*s1, h*s1))
	if s1 == 1 && s2 == 1 {
		return width, height, nil
	}
	outW := min(width, 1024, max(1, int(math.Floor(w*s1*s2))))
	outH := min(height, 1024, max(1, int(math.Floor(h*s1*s2))))
	if width <= height {
		outW = min(outW, 768)
	}
	if height <= width {
		outH = min(outH, 768)
	}
	return outW, outH, nil
}
