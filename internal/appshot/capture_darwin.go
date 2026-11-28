package appshot

import (
	"context"

	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/appshot/core"
	"github.com/tmc/axmcp/internal/computeruse"
)

func ReadProcessStart(pid int) (ProcessStart, error) { return core.ReadProcessStart(pid) }

func Capture(ctx context.Context, selector string, windowID uint32, options Options, access func(context.Context, computeruse.AppInfo) error) (Result, error) {
	return core.Capture(ctx, selector, windowID, options, access)
}

func CaptureWindow(ctx context.Context, app computeruse.AppInfo, window *axuiautomation.Element, start ProcessStart, options Options, access func(context.Context, computeruse.AppInfo) error) (Result, error) {
	return core.CaptureWindow(ctx, app, window, start, options, access)
}
