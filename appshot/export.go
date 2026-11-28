package appshot

import (
	"context"
	"io"

	"github.com/tmc/axmcp/internal/appshot/core"
	"github.com/tmc/axmcp/internal/computeruse"
)

// WriteContext writes the capture's formatted accessibility context to w.
func WriteContext(w io.Writer, result Result) error {
	return translateError(core.WriteContext(w, core.Result{Context: result.Context}))
}

// Export writes the capture to a new private directory. It fails if dir
// already exists and leaves the existing path intact. The parent directory
// must exist and its path must be free of symbolic links.
func Export(dir string, result Result) error {
	return ExportChecked(context.Background(), dir, result, nil)
}

// ExportChecked writes the capture to a new private directory. If access is
// non-nil, it runs immediately before publication. A failed check prevents
// publication. The caller supplies any live authorization checks.
func ExportChecked(ctx context.Context, dir string, result Result, access func(context.Context) error) error {
	return translateError(core.ExportChecked(ctx, dir, coreResult(result), access))
}

func coreResult(result Result) core.Result {
	out := core.Result{
		Version: result.Version, AppshotID: result.AppshotID, CapturedAt: result.CapturedAt,
		CaptureStartedAt: result.CaptureStartedAt, CaptureFinishedAt: result.CaptureFinishedAt,
		App: computeruse.AppInfo(result.App), ProcessStart: core.ProcessStart(result.ProcessStart),
		Window: computeruse.WindowInfo(result.Window), Context: result.Context, Tree: core.TreeInfo(result.Tree),
		Warnings: result.Warnings, PNG: result.PNG,
	}
	if image := result.Image; image != nil {
		src := image.Metadata
		metadata := computeruse.ScreenshotInfo{
			ImageID: src.ImageID, Width: src.Width, Height: src.Height,
			SourceKind: src.SourceKind, TargetWindow: src.TargetWindow, GlobalRect: computeruse.CaptureRect(src.GlobalRect),
			ScaleX: src.ScaleX, ScaleY: src.ScaleY,
		}
		for _, d := range src.Displays {
			metadata.Displays = append(metadata.Displays, computeruse.DisplayInfo{
				ID: d.ID, Bounds: computeruse.CaptureRect(d.Bounds), PixelWidth: d.PixelWidth, PixelHeight: d.PixelHeight,
			})
		}
		out.Image = &core.ImageInfo{Name: image.Name, MIMEType: image.MIMEType, Metadata: metadata}
	}
	return out
}
