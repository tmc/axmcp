package appshot

import (
	"errors"
	"fmt"
	"time"

	"github.com/tmc/axmcp/internal/appshot/core"
)

// ErrUnsupported reports that native capture is unavailable on this platform.
var ErrUnsupported = NewError("unsupported", errors.New("appshot capture requires macOS"))

// ImagePolicy controls whether capture includes a window image.
type ImagePolicy string

const (
	// ImageAuto includes an image when available and otherwise returns context alone.
	ImageAuto ImagePolicy = "auto"
	// ImageRequired makes an unavailable image a capture error.
	ImageRequired ImagePolicy = "required"
	// ImageOmit captures accessibility context alone.
	ImageOmit ImagePolicy = "omit"
)

// Options sets the limits and image policy for a capture.
// Zero values select the defaults documented by [Options.Normalize].
type Options struct {
	Image        ImagePolicy `json:"image,omitempty"`
	TimeoutMS    int         `json:"timeout_ms,omitempty"`
	MaxNodes     int         `json:"max_nodes,omitempty"`
	MaxTextBytes int         `json:"max_text_bytes,omitempty"`
}

// Normalize returns the options with defaults applied and validates their limits.
// The defaults are [ImageAuto], 30000 milliseconds, 2000 nodes, and 262144 bytes.
func (o Options) Normalize() (Options, error) {
	normalized, err := coreOptions(o).Normalize()
	return Options{
		Image: ImagePolicy(normalized.Image), TimeoutMS: normalized.TimeoutMS,
		MaxNodes: normalized.MaxNodes, MaxTextBytes: normalized.MaxTextBytes,
	}, translateError(err)
}

func coreOptions(o Options) core.Options {
	return core.Options{
		Image: string(o.Image), TimeoutMS: o.TimeoutMS,
		MaxNodes: o.MaxNodes, MaxTextBytes: o.MaxTextBytes,
	}
}

// AppInfo identifies the running process observed by capture.
type AppInfo struct {
	Name     string `json:"name,omitempty"`
	BundleID string `json:"bundle_id,omitempty"`
	PID      int    `json:"pid,omitempty"`
}

// WindowInfo describes the target window in logical points and the PNG size in pixels.
type WindowInfo struct {
	WindowID         uint32 `json:"window_id,omitempty"`
	Title            string `json:"title,omitempty"`
	X                int    `json:"x,omitempty"`
	Y                int    `json:"y,omitempty"`
	Width            int    `json:"width,omitempty"`
	Height           int    `json:"height,omitempty"`
	ScreenshotWidth  int    `json:"screenshot_width,omitempty"`
	ScreenshotHeight int    `json:"screenshot_height,omitempty"`
}

// Rect describes a rectangle in global macOS logical points.
type Rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// DisplayInfo describes a display's logical bounds and physical dimensions.
type DisplayInfo struct {
	ID          uint32 `json:"id"`
	Bounds      Rect   `json:"bounds"`
	PixelWidth  int    `json:"pixel_width"`
	PixelHeight int    `json:"pixel_height"`
}

// ProcessStart records when the operating system started the captured process.
type ProcessStart struct {
	Seconds      int64 `json:"seconds"`
	Microseconds int64 `json:"microseconds"`
}

// TreeInfo describes traversal and output limits for the accessibility context.
type TreeInfo struct {
	NodeCount           int    `json:"node_count"`
	Truncated           bool   `json:"truncated"`
	OmittedSecureValues int    `json:"omitted_secure_values"`
	Limit               string `json:"limit,omitempty"`
}

// ImageInfo describes the optional PNG attachment.
type ImageInfo struct {
	Name     string        `json:"name"`
	MIMEType string        `json:"mime_type"`
	Metadata ImageMetadata `json:"metadata"`
}

// ImageMetadata binds PNG pixels to their source window. Scale factors measure
// pixels per logical point on each axis.
type ImageMetadata struct {
	ImageID      string        `json:"image_id"`
	Width        int           `json:"width"`
	Height       int           `json:"height"`
	SourceKind   string        `json:"source_kind"`
	TargetWindow uint32        `json:"target_window"`
	GlobalRect   Rect          `json:"global_rect"`
	ScaleX       float64       `json:"scale_x"`
	ScaleY       float64       `json:"scale_y"`
	Displays     []DisplayInfo `json:"displays"`
}

// Result holds an owned capture. Its JSON encoding uses version-1 metadata
// with PNG bytes kept in the separate PNG field.
type Result struct {
	Version           int          `json:"version"`
	AppshotID         string       `json:"appshot_id"`
	CapturedAt        time.Time    `json:"captured_at"`
	CaptureStartedAt  time.Time    `json:"capture_started_at"`
	CaptureFinishedAt time.Time    `json:"capture_finished_at"`
	App               AppInfo      `json:"app"`
	ProcessStart      ProcessStart `json:"process_start"`
	Window            WindowInfo   `json:"window"`
	Context           string       `json:"context"`
	Tree              TreeInfo     `json:"tree"`
	Image             *ImageInfo   `json:"image,omitempty"`
	Warnings          []string     `json:"warnings"`
	PNG               []byte       `json:"-"`
	screenRequired    bool
}

// ScreenRecordingRequired reports whether the capture needs screen recording
// access when it is published. A capture that observed a grant can require
// this check even when its result contains context alone.
func (r Result) ScreenRecordingRequired() bool {
	return r.screenRequired || r.Image != nil || len(r.PNG) != 0
}

// Error carries a stable failure code and its underlying cause.
type Error struct {
	Code string
	Err  error
}

// Error returns the failure code and cause.
func (e *Error) Error() string { return fmt.Sprintf("%s: %v", e.Code, e.Err) }

// Unwrap returns the underlying cause.
func (e *Error) Unwrap() error { return e.Err }

// NewError returns an error with the given code and cause.
func NewError(code string, err error) error { return &Error{Code: code, Err: err} }

// ErrorCode returns the stable failure code or an empty string for unclassified
// errors. It recognizes context cancellation and deadline errors.
func ErrorCode(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return core.ErrorCode(err)
}

func translateError(err error) error {
	if e, ok := err.(*core.Error); ok {
		return NewError(e.Code, translateError(e.Err))
	}
	return err
}
