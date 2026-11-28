// Package testfixture supplies Appshot image fixtures.
package testfixture

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"testing"

	"github.com/tmc/axmcp/internal/computeruse"
)

// PNG returns a 2-by-2 window image and its metadata.
func PNG(t testing.TB) ([]byte, *computeruse.ScreenshotInfo) {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	d := b.Bytes()
	h := sha256.Sum256(d)
	return d, &computeruse.ScreenshotInfo{ImageID: fmt.Sprintf("%x", h), Width: 2, Height: 2, SourceKind: "window", TargetWindow: 7, GlobalRect: computeruse.CaptureRect{Width: 1, Height: 1}, ScaleX: 2, ScaleY: 2, Displays: []computeruse.DisplayInfo{{ID: 1, PixelWidth: 2, PixelHeight: 2, Bounds: computeruse.CaptureRect{Width: 1, Height: 1}}}}
}
