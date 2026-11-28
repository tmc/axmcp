package appshot

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"github.com/tmc/axmcp/internal/appshot/core"
	"github.com/tmc/axmcp/internal/computeruse"
)

type (
	Options      = core.Options
	ProcessStart = core.ProcessStart
	Node         = core.Node
	TreeInfo     = core.TreeInfo
	ImageInfo    = core.ImageInfo
	Result       = core.Result
	Error        = core.Error
)

func NewError(code string, err error) error { return core.NewError(code, err) }

func ErrorCode(err error) string { return core.ErrorCode(err) }

func ArgumentFields(data []byte) (map[string]json.RawMessage, error) {
	return core.ArgumentFields(data)
}

func Build(app computeruse.AppInfo, window computeruse.WindowInfo, birth ProcessStart, nodes []Node, data []byte, metadata *computeruse.ScreenshotInfo, options Options, started, finished time.Time) (Result, error) {
	return core.Build(app, window, birth, nodes, data, metadata, options, started, finished)
}

func WriteContext(w io.Writer, result Result) error { return core.WriteContext(w, result) }

func Export(ctx context.Context, directory string, result Result) error {
	return core.Export(ctx, directory, result)
}

func ExportChecked(ctx context.Context, directory string, result Result, check func(context.Context) error) error {
	return core.ExportChecked(ctx, directory, result, check)
}

func ValidatePNG(data []byte, metadata *computeruse.ScreenshotInfo) error {
	return core.ValidatePNG(data, metadata)
}
