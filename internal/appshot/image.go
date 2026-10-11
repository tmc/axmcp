package appshot

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/png"
	"math"

	"github.com/tmc/axmcp/internal/computeruse"
)

// ValidatePNG checks the complete image against its identity and point geometry.
func ValidatePNG(data []byte, m *computeruse.ScreenshotInfo) error {
	fail := func(s string) error { return NewError("image_unavailable", errors.New(s)) }
	if len(data) > 32<<20 {
		return NewError("resource_limit", errors.New("PNG exceeds 32 MiB"))
	}
	c, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fail("invalid PNG header")
	}
	if c.Width <= 0 || c.Height <= 0 || uint64(c.Width)*uint64(c.Height) > 64000000 {
		return NewError("resource_limit", errors.New("PNG exceeds pixel limit"))
	}
	raster := bytes.NewReader(data)
	if _, err = png.Decode(raster); err != nil {
		return fail("invalid PNG data")
	}
	if raster.Len() != 0 {
		return fail("trailing PNG data")
	}
	if m == nil || m.Width != c.Width || m.Height != c.Height || m.SourceKind != "window" || m.TargetWindow == 0 || len(m.Displays) == 0 {
		return fail("PNG metadata mismatch")
	}
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	r := m.GlobalRect
	if !finite(r.X) || !finite(r.Y) || !finite(r.Width) || !finite(r.Height) || r.Width <= 0 || r.Height <= 0 || !finite(m.ScaleX) || !finite(m.ScaleY) || m.ScaleX <= 0 || m.ScaleY <= 0 || m.ScaleX != float64(c.Width)/r.Width || m.ScaleY != float64(c.Height)/r.Height {
		return fail("invalid image geometry")
	}
	h := sha256.Sum256(data)
	if m.ImageID != fmt.Sprintf("%x", h) {
		return fail("PNG hash mismatch")
	}
	for i, d := range m.Displays {
		if d.ID == 0 || (i > 0 && d.ID <= m.Displays[i-1].ID) || d.PixelWidth <= 0 || d.PixelHeight <= 0 || !finite(d.Bounds.X) || !finite(d.Bounds.Y) || !finite(d.Bounds.Width) || !finite(d.Bounds.Height) || d.Bounds.Width <= 0 || d.Bounds.Height <= 0 {
			return fail("invalid display geometry")
		}
	}
	return nil
}

func validateWindowImage(w computeruse.WindowInfo, m *computeruse.ScreenshotInfo) error {
	if m == nil || w.WindowID != m.TargetWindow || w.Width <= 0 || w.Height <= 0 ||
		!roundedWindowValue(m.GlobalRect.X, w.X) || !roundedWindowValue(m.GlobalRect.Y, w.Y) ||
		!roundedWindowValue(m.GlobalRect.Width, w.Width) || !roundedWindowValue(m.GlobalRect.Height, w.Height) ||
		w.ScreenshotWidth != m.Width || w.ScreenshotHeight != m.Height {
		return NewError("image_unavailable", errors.New("window and image geometry mismatch"))
	}
	return nil
}

// roundedWindowValue compares without rounding the integer window value to a
// float. The positive limit is exclusive; the negative limit is representable.
func roundedWindowValue(value float64, window int) bool {
	value = math.Round(value)
	limit := float64(int(^uint(0)>>1)) + 1
	return value >= -limit && value < limit && int(value) == window
}
