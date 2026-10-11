package appshot

import "testing"

func TestCaptureImageSize(t *testing.T) {
	for _, tt := range []struct {
		name               string
		w, h, wantW, wantH int
	}{
		{"small", 40, 30, 40, 30}, {"bounds", 1024, 768, 1024, 768},
		{"long side", 2048, 1000, 1024, 500}, {"short side", 1024, 1024, 768, 768},
		{"both", 1600, 1600, 768, 768}, {"portrait", 1000, 2048, 500, 1024},
		{"floor", 2049, 1001, 1024, 500}, {"min one", 10000000, 1, 1024, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w, h, err := captureImageSize(tt.w, tt.h)
			if err != nil || w != tt.wantW || h != tt.wantH {
				t.Fatalf("size=%dx%d err=%v want=%dx%d", w, h, err, tt.wantW, tt.wantH)
			}
		})
	}
	for _, size := range [][2]int{{0, 1}, {1, 0}, {-1, 10}} {
		if _, _, err := captureImageSize(size[0], size[1]); ErrorCode(err) != "image_unavailable" {
			t.Fatalf("invalid size %v: %v", size, err)
		}
	}
}

func TestCaptureImageSizeBounds(t *testing.T) {
	for w := 1; w <= 10000; w += 97 {
		for h := 1; h <= 10000; h += 101 {
			gotW, gotH, err := captureImageSize(w, h)
			if err != nil || gotW < 1 || gotH < 1 || gotW > w || gotH > h || max(gotW, gotH) > 1024 || min(gotW, gotH) > 768 {
				t.Fatalf("%dx%d -> %dx%d: %v", w, h, gotW, gotH, err)
			}
		}
	}
}
