package appshot_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/tmc/axmcp/appshot"
)

func TestOptionsNormalize(t *testing.T) {
	for _, tt := range []struct {
		name string
		in   appshot.Options
		want appshot.Options
		code string
	}{
		{
			name: "defaults",
			want: appshot.Options{Image: appshot.ImageAuto, TimeoutMS: 30000, MaxNodes: 2000, MaxTextBytes: 262144},
		},
		{
			name: "overrides",
			in:   appshot.Options{Image: appshot.ImageOmit, TimeoutMS: 2, MaxNodes: 1, MaxTextBytes: 1024},
			want: appshot.Options{Image: appshot.ImageOmit, TimeoutMS: 2, MaxNodes: 1, MaxTextBytes: 1024},
		},
		{name: "bad image", in: appshot.Options{Image: "png"}, code: "invalid_argument"},
		{name: "bad timeout", in: appshot.Options{TimeoutMS: 30001}, code: "invalid_argument"},
		{name: "bad node limit", in: appshot.Options{MaxNodes: 10001}, code: "invalid_argument"},
		{name: "bad text limit", in: appshot.Options{MaxTextBytes: 1023}, code: "invalid_argument"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.in.Normalize()
			if code := appshot.ErrorCode(err); code != tt.code || (err != nil) != (tt.code != "") {
				t.Fatalf("Normalize() error = %v, want code %q", err, tt.code)
			}
			if err == nil && got != tt.want {
				t.Errorf("Normalize() = %+v, want %+v", got, tt.want)
			}
			if err != nil {
				var captureErr *appshot.Error
				if !errors.As(err, &captureErr) {
					t.Errorf("Normalize() error is %T, want *appshot.Error", err)
				}
			}
		})
	}
}

func TestCaptureUnsupported(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("the unsupported capture path is for other operating systems")
	}
	_, err := appshot.Capture(context.Background(), "TextEdit", 0, appshot.Options{})
	if !errors.Is(err, appshot.ErrUnsupported) {
		t.Fatalf("Capture() error = %v, want ErrUnsupported", err)
	}
}

func TestModelInputs(t *testing.T) {
	result := imageResult(t)
	got, err := appshot.ModelInputs(result)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (appshot.ModelInput{Type: "input_text", Text: result.Context}) {
		t.Fatalf("ModelInputs() returned unexpected text or item count")
	}
	want := appshot.ModelInput{
		Type: "input_image", Detail: "original",
		ImageURL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(result.PNG),
	}
	if got[1] != want {
		t.Errorf("ModelInputs() did not return the captured PNG")
	}

	result.Image.Metadata.ImageID = "invalid"
	if got, err := appshot.ModelInputs(result); got != nil || appshot.ErrorCode(err) != "image_unavailable" {
		t.Errorf("ModelInputs() for bad hash = %v, %v; want image_unavailable", got, err)
	}

	result.Image, result.PNG = nil, nil
	result.Context = `<appshot app="Other app" bundle-identifier="dev.test.fixture">context</appshot>`
	if got, err := appshot.ModelInputs(result); got != nil || appshot.ErrorCode(err) != "tree_unavailable" {
		t.Errorf("ModelInputs() for mismatched context = %v, %v; want tree_unavailable", got, err)
	}
}

func TestExport(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("atomic export requires macOS or Linux")
	}
	result := imageResult(t)
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "capture")
	denied := errors.New("export denied")
	if err := appshot.ExportChecked(context.Background(), dir, result, func(context.Context) error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("ExportChecked() error = %v, want %v", err, denied)
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatalf("export parent after denial = %v, %v", entries, err)
	}
	if err := appshot.Export(dir, result); err != nil {
		t.Fatal(err)
	}
	var text bytes.Buffer
	if err := appshot.WriteContext(&text, result); err != nil {
		t.Fatal(err)
	}
	metadata, err := json.MarshalIndent(struct {
		appshot.Result
		ImageFile string `json:"image_file"`
	}{result, "image.png"}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]byte{
		"context.txt": text.Bytes(), "metadata.json": append(metadata, '\n'), "image.png": result.PNG,
	} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("exported %s does not match capture: %v", name, err)
		}
	}
	if err := appshot.Export(dir, result); err == nil {
		t.Error("second Export() to the same directory succeeded")
	}
}

func imageResult(t *testing.T) appshot.Result {
	t.Helper()
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	data := imageData.Bytes()
	rect := appshot.Rect{Width: 1, Height: 1}
	return appshot.Result{
		Version: 1, AppshotID: "fixture",
		App:     appshot.AppInfo{Name: "Fixture", BundleID: "dev.test.fixture"},
		Window:  appshot.WindowInfo{WindowID: 1, Width: 1, Height: 1, ScreenshotWidth: 1, ScreenshotHeight: 1},
		Context: `<appshot app="Fixture" bundle-identifier="dev.test.fixture" image="appshot-fixture.png">context</appshot>`,
		Image: &appshot.ImageInfo{
			Name: "appshot-fixture.png", MIMEType: "image/png",
			Metadata: appshot.ImageMetadata{
				ImageID: fmt.Sprintf("%x", sha256.Sum256(data)), SourceKind: "window",
				TargetWindow: 1, Width: 1, Height: 1, GlobalRect: rect, ScaleX: 1, ScaleY: 1,
				Displays: []appshot.DisplayInfo{{ID: 1, Bounds: rect, PixelWidth: 1, PixelHeight: 1}},
			},
		},
		PNG: data,
	}
}
