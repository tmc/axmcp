package appshot

import (
	"context"

	"github.com/tmc/axmcp/internal/appshot/core"
)

// Capture captures one window of a running macOS application. The app may be
// identified by its name, bundle ID, or PID. A zero window ID selects the
// window containing the app's focused accessibility element. Capture requires
// Accessibility permission.
// Including a window image also requires Screen Recording permission.
func Capture(ctx context.Context, app string, windowID uint32, opts Options) (Result, error) {
	result, err := core.Capture(ctx, app, windowID, coreOptions(opts), nil)
	if err != nil {
		return Result{}, translateError(err)
	}
	out := Result{
		Version: result.Version, AppshotID: result.AppshotID, CapturedAt: result.CapturedAt,
		CaptureStartedAt: result.CaptureStartedAt, CaptureFinishedAt: result.CaptureFinishedAt,
		App: AppInfo(result.App), ProcessStart: ProcessStart(result.ProcessStart), Window: WindowInfo(result.Window),
		Context: result.Context, Tree: TreeInfo(result.Tree), Warnings: result.Warnings, PNG: result.PNG,
		screenRequired: result.ScreenRecordingRequired(),
	}
	if image := result.Image; image != nil {
		src := image.Metadata
		metadata := ImageMetadata{
			ImageID: src.ImageID, Width: src.Width, Height: src.Height,
			SourceKind: src.SourceKind, TargetWindow: src.TargetWindow, GlobalRect: Rect(src.GlobalRect),
			ScaleX: src.ScaleX, ScaleY: src.ScaleY,
		}
		for _, d := range src.Displays {
			metadata.Displays = append(metadata.Displays, DisplayInfo{
				ID: d.ID, Bounds: Rect(d.Bounds), PixelWidth: d.PixelWidth, PixelHeight: d.PixelHeight,
			})
		}
		out.Image = &ImageInfo{Name: image.Name, MIMEType: image.MIMEType, Metadata: metadata}
	}
	return out, nil
}
