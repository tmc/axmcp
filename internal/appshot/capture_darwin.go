package appshot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tmc/apple/coregraphics"
	"github.com/tmc/apple/x/axuiautomation"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
	"github.com/tmc/axmcp/internal/ui"
	"golang.org/x/sys/unix"
)

// ReadProcessStart reads the native process birth identity without inspecting content.
func ReadProcessStart(pid int) (ProcessStart, error) {
	p, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return ProcessStart{}, NewError("app_not_running", fmt.Errorf("process identity: %w", err))
	}
	if p == nil || p.Proc.P_pid != int32(pid) || p.Proc.P_starttime.Sec == 0 {
		return ProcessStart{}, NewError("app_not_running", errors.New("process identity unavailable"))
	}
	return ProcessStart{Seconds: p.Proc.P_starttime.Sec, Microseconds: int64(p.Proc.P_starttime.Usec)}, nil
}

// Capture resolves exactly one running app and captures one window without launching it.
func Capture(ctx context.Context, selector string, windowID uint32, options Options, access func(context.Context, computeruse.AppInfo) error) (Result, error) {
	o, err := options.Normalize()
	if err != nil {
		return Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(o.TimeoutMS)*time.Millisecond)
	defer cancel()
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return Result{}, NewError("invalid_argument", errors.New("app is required"))
	}
	apps, err := appstate.ListApps(ctx)
	if err != nil {
		return Result{}, err
	}
	app, err := resolveRunningApp(apps, selector)
	if err != nil {
		return Result{}, err
	}
	start, err := ReadProcessStart(app.PID)
	if err != nil {
		return Result{}, err
	}
	return captureWindow(ctx, app, windowID, nil, start, o, access)
}

func resolveRunningApp(apps []computeruse.AppInfo, selector string) (computeruse.AppInfo, error) {
	var found computeruse.AppInfo
	count := 0
	for _, app := range apps {
		if selector == strconv.Itoa(app.PID) || strings.EqualFold(selector, app.Name) || (app.BundleID != "" && strings.EqualFold(selector, app.BundleID)) {
			found = app
			count++
		}
	}
	if count == 0 || found.PID <= 0 {
		return computeruse.AppInfo{}, NewError("app_not_running", errors.New("no matching running process"))
	}
	if count != 1 {
		return computeruse.AppInfo{}, NewError("ambiguous_app", errors.New("app matches multiple running processes"))
	}
	return found, nil
}

// CaptureWindow borrows a retained exact AX reference; it neither releases the
// caller's reference nor creates or changes any action session.
func CaptureWindow(ctx context.Context, app computeruse.AppInfo, window *axuiautomation.Element, start ProcessStart, options Options, access func(context.Context, computeruse.AppInfo) error) (Result, error) {
	o, err := options.Normalize()
	if err != nil {
		return Result{}, err
	}
	if window == nil || window.Ref() == 0 {
		return Result{}, NewError("window_not_found", errors.New("retained window is required"))
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(o.TimeoutMS)*time.Millisecond)
	defer cancel()
	return captureWindow(ctx, app, 0, window, start, o, access)
}

func captureWindow(ctx context.Context, app computeruse.AppInfo, id uint32, window *axuiautomation.Element, start ProcessStart, o Options, access func(context.Context, computeruse.AppInfo) error) (Result, error) {
	return captureWith(ctx, app, id, window, start, o, access, captureFunctions{
		processStart: ReadProcessStart, trusted: ui.IsTrusted, screenTrusted: coregraphics.CGPreflightScreenCaptureAccess, capture: appstate.CaptureContextWindow, resize: resizeCapturePNG,
	})
}

type captureFunctions struct {
	processStart  func(int) (ProcessStart, error)
	trusted       func() bool
	screenTrusted func() bool
	capture       func(context.Context, computeruse.AppInfo, uint32, *axuiautomation.Element, int, string) (appstate.ContextCapture, error)
	resize        func(context.Context, []byte, *computeruse.ScreenshotInfo) ([]byte, *computeruse.ScreenshotInfo, error)
}

func captureWith(ctx context.Context, app computeruse.AppInfo, id uint32, window *axuiautomation.Element, start ProcessStart, o Options, access func(context.Context, computeruse.AppInfo) error, f captureFunctions) (Result, error) {
	started := time.Now().UTC()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if app.PID <= 0 || app.PID > math.MaxInt32 {
		return Result{}, NewError("invalid_argument", errors.New("invalid process ID"))
	}
	current, err := f.processStart(app.PID)
	if err != nil {
		return Result{}, NewError("target_changed", err)
	}
	if current != start {
		return Result{}, NewError("target_changed", errors.New("process changed before capture"))
	}
	if access != nil {
		if err := access(ctx, app); err != nil {
			return Result{}, err
		}
	}
	if !f.trusted() {
		return Result{}, NewError("permission_denied", errors.New("accessibility permission required"))
	}
	screenWasGranted := o.Image != "omit" && f.screenTrusted != nil && f.screenTrusted()
	if o.Image == "required" && !screenWasGranted {
		return Result{}, NewError("permission_denied", errors.New("screen recording permission required"))
	}
	raw, err := f.capture(ctx, app, id, window, o.MaxNodes, o.Image)
	if err != nil {
		return Result{}, captureError(err)
	}
	preambleTitle := raw.Window.Title
	if raw.Title != nil {
		title := *raw.Title
		preambleTitle = "Unknown"
		if title.Present {
			preambleTitle = title.Text
		}
	}
	current, err = f.processStart(app.PID)
	if err != nil || current != start {
		return Result{}, NewError("target_changed", errors.New("process changed during capture"))
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	// Never downgrade original identity or integrity failures as image processing.
	originalPixels := o.Image != "omit" && len(raw.PNG) > 0
	if o.Image != "omit" && originalPixels {
		if raw.Screenshot == nil {
			return Result{}, NewError("image_unavailable", errors.New("image metadata missing"))
		}
		if raw.Screenshot.TargetWindow != raw.Window.WindowID {
			return Result{}, NewError("target_changed", errors.New("image belongs to another window"))
		}
		if len(raw.PNG) > 32<<20 {
			return Result{}, NewError("resource_limit", errors.New("PNG exceeds 32 MiB"))
		}
		config, err := png.DecodeConfig(bytes.NewReader(raw.PNG))
		if err != nil {
			return Result{}, NewError("image_unavailable", errors.New("invalid PNG header"))
		}
		w, h, err := captureImageSize(config.Width, config.Height)
		if err != nil {
			return Result{}, err
		}
		if (w != config.Width || h != config.Height) && uint64(config.Width)*uint64(config.Height) > 16000000 {
			return Result{}, NewError("resource_limit", errors.New("image processing source exceeds pixel limit"))
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		validationErr := ValidatePNG(raw.PNG, raw.Screenshot)
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if validationErr != nil {
			return Result{}, validationErr
		}
		local := raw.Window
		if local.ScreenshotWidth == 0 {
			local.ScreenshotWidth = raw.Screenshot.Width
		}
		if local.ScreenshotHeight == 0 {
			local.ScreenshotHeight = raw.Screenshot.Height
		}
		if err := validateWindowImage(local, raw.Screenshot); err != nil {
			return Result{}, err
		}
		if f.resize == nil {
			return Result{}, NewError("image_unavailable", errors.New("image processor unavailable"))
		}
		metadata := *raw.Screenshot
		metadata.Displays = append([]computeruse.DisplayInfo(nil), raw.Screenshot.Displays...)
		input := append([]byte(nil), raw.PNG...)
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		pixels, image, err := f.resize(ctx, input, &metadata)
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if err != nil {
			if o.Image != "auto" || ErrorCode(err) != "image_unavailable" {
				return Result{}, err
			}
			raw.PNG, raw.Screenshot = nil, nil
			local.ScreenshotWidth, local.ScreenshotHeight = 0, 0
		} else {
			if image == nil || image.TargetWindow != raw.Screenshot.TargetWindow || image.GlobalRect != raw.Screenshot.GlobalRect || !slices.Equal(image.Displays, raw.Screenshot.Displays) {
				return Result{}, NewError("target_changed", errors.New("processed image target geometry changed"))
			}
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
			validationErr := ValidatePNG(pixels, image)
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
			if validationErr != nil {
				return Result{}, validationErr
			}
			raw.PNG, raw.Screenshot = pixels, image
			local.ScreenshotWidth, local.ScreenshotHeight = image.Width, image.Height
		}
		raw.Window = local
		current, err = f.processStart(app.PID)
		if err != nil || current != start {
			return Result{}, NewError("target_changed", errors.New("process changed during image processing"))
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
	}
	var result Result
	if raw.Presentation != nil {
		result, err = buildPresentation(app, raw.Window, start, raw.Presentation, raw.PNG, raw.Screenshot, o, started, time.Now().UTC(), preambleTitle)
	} else {
		nodes := make([]Node, len(raw.Nodes))
		for i, n := range raw.Nodes {
			nodes[i] = contextNode(n)
			if n.WebFocus != nil {
				f := contextNode(*n.WebFocus)
				nodes[i].WebFocus = &f
			}
		}
		result, err = build(app, raw.Window, start, nodes, raw.PNG, raw.Screenshot, o, started, time.Now().UTC(), preambleTitle)
	}
	if err != nil {
		return Result{}, err
	}
	result.screenRequired = screenWasGranted || originalPixels
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if access != nil {
		if err := access(ctx, app); err != nil {
			return Result{}, err
		}
	}
	if !f.trusted() {
		return Result{}, NewError("permission_denied", errors.New("accessibility permission revoked"))
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if (screenWasGranted || originalPixels) && f.screenTrusted != nil && !f.screenTrusted() {
		return Result{}, NewError("permission_denied", errors.New("screen recording permission revoked"))
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	return result, nil
}

func captureError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	code := "tree_unavailable"
	switch {
	case errors.Is(err, appstate.ErrCaptureResourceLimit):
		code = "resource_limit"
	case errors.Is(err, appstate.ErrCaptureUnstable):
		code = "capture_unstable"
	case errors.Is(err, appstate.ErrContextTargetChanged):
		code = "target_changed"
	case errors.Is(err, appstate.ErrContextWindowNotFound):
		code = "window_not_found"
	case errors.Is(err, appstate.ErrContextImageUnavailable):
		code = "image_unavailable"
	}
	return NewError(code, err)
}

func contextNode(n appstate.ContextNode) Node {
	return Node{ElementNode: n.ElementNode, Subrole: n.Subrole, SecureValue: n.SecureValue, FloatValue: n.FloatValue, ValueType: n.ValueType, Focused: n.Focused, SelectedText: n.SelectedText, RoleDescription: n.RoleDescription, RoleDescriptionPresent: n.RoleDescriptionPresent, WebDocument: n.WebDocument, URL: n.URL, Help: n.Help, Placeholder: n.Placeholder, ValueDescription: n.ValueDescription}
}
