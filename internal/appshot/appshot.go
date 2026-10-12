package appshot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/computeruse/appstate"
)

const maxTextBytes = 1 << 20

// Options bounds one capture. Normalize applies defaults and checks limits.
type Options struct {
	Image        string `json:"image,omitempty"`
	TimeoutMS    int    `json:"timeout_ms,omitempty"`
	MaxNodes     int    `json:"max_nodes,omitempty"`
	MaxTextBytes int    `json:"max_text_bytes,omitempty"`
}

// Normalize returns capture options with defaults applied.
func (o Options) Normalize() (Options, error) {
	if o.Image == "" {
		o.Image = "auto"
	}
	if o.TimeoutMS == 0 {
		o.TimeoutMS = 30000
	}
	if o.MaxNodes == 0 {
		o.MaxNodes = 2000
	}
	if o.MaxTextBytes == 0 {
		o.MaxTextBytes = 262144
	}
	if (o.Image != "auto" && o.Image != "required" && o.Image != "omit") || o.TimeoutMS < 1 || o.TimeoutMS > 30000 || o.MaxNodes < 1 || o.MaxNodes > 10000 || o.MaxTextBytes < 1024 || o.MaxTextBytes > maxTextBytes {
		return o, NewError("invalid_argument", errors.New("invalid capture options"))
	}
	return o, nil
}

// ProcessStart identifies the native process birth time.
type ProcessStart struct {
	Seconds      int64 `json:"seconds"`
	Microseconds int64 `json:"microseconds"`
}

// Node is a plain accessibility value. Secure fields may contain validated masks.
type Node struct {
	computeruse.ElementNode
	Subrole         string                `json:"subrole,omitempty"`
	SecureValue     bool                  `json:"secure_value,omitempty"`
	FloatValue      bool                  `json:"float_value,omitempty"`
	ValueType       computeruse.ValueType `json:"value_type,omitzero"`
	Focused         bool                  `json:"focused,omitempty"`
	SelectedText    string                `json:"selected_text,omitempty"`
	WebFocus        *Node                 `json:"web_focus,omitempty"`
	WebDocument     bool                  `json:"web_document,omitempty"`
	RoleDescription string                `json:"role_description,omitempty"`
	// RoleDescriptionPresent distinguishes a present empty button/checkbox label
	// from an unavailable description. Nonempty descriptions take precedence.
	RoleDescriptionPresent bool   `json:"role_description_present,omitempty"`
	URL                    string `json:"url,omitempty"`
	Help                   string `json:"help,omitempty"`
	Placeholder            string `json:"placeholder,omitempty"`
	ValueDescription       string `json:"value_description,omitempty"`
}

// TreeInfo reports traversal and formatting limits.
type TreeInfo struct {
	NodeCount           int    `json:"node_count"`
	Truncated           bool   `json:"truncated"`
	OmittedSecureValues int    `json:"omitted_secure_values"`
	Limit               string `json:"limit,omitempty"`
}

// ImageInfo describes the separate PNG attachment.
type ImageInfo struct {
	Name     string                     `json:"name"`
	MIMEType string                     `json:"mime_type"`
	Metadata computeruse.ScreenshotInfo `json:"metadata"`
}

// Result owns copied capture values. PNG is excluded from metadata JSON.
type Result struct {
	Version           int                    `json:"version"`
	AppshotID         string                 `json:"appshot_id"`
	CapturedAt        time.Time              `json:"captured_at"`
	CaptureStartedAt  time.Time              `json:"capture_started_at"`
	CaptureFinishedAt time.Time              `json:"capture_finished_at"`
	App               computeruse.AppInfo    `json:"app"`
	ProcessStart      ProcessStart           `json:"process_start"`
	Window            computeruse.WindowInfo `json:"window"`
	Context           string                 `json:"context"`
	Tree              TreeInfo               `json:"tree"`
	Image             *ImageInfo             `json:"image,omitempty"`
	Warnings          []string               `json:"warnings"`
	PNG               []byte                 `json:"-"`
	screenRequired    bool
}

// ScreenRecordingRequired reports whether publication requires screen access.
// It remains true when capture observed a grant but returned text only.
// The capture-local grant history is not included in wire metadata.
func (r Result) ScreenRecordingRequired() bool {
	return r.screenRequired || r.Image != nil || len(r.PNG) > 0
}

// Error carries a stable capture failure code and its cause.
type Error struct {
	Code string
	Err  error
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %v", e.Code, e.Err) }
func (e *Error) Unwrap() error { return e.Err }

// NewError wraps err with a stable appshot error code.
func NewError(code string, err error) error { return &Error{Code: code, Err: err} }

// ErrorCode returns the stable code, including cancellation and deadline errors.
func ErrorCode(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline_exceeded"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	return ""
}

// Build copies and validates a capture before formatting its attachment context.
// Image captures require logical window geometry matching the rounded capture
// rectangle. Zero screenshot dimensions are filled from the validated PNG.
func Build(app computeruse.AppInfo, window computeruse.WindowInfo, birth ProcessStart, nodes []Node, data []byte, metadata *computeruse.ScreenshotInfo, options Options, started, finished time.Time) (Result, error) {
	return build(app, window, birth, nodes, data, metadata, options, started, finished, window.Title)
}

func build(app computeruse.AppInfo, window computeruse.WindowInfo, birth ProcessStart, nodes []Node, data []byte, metadata *computeruse.ScreenshotInfo, options Options, started, finished time.Time, preambleTitle string) (Result, error) {
	return buildCapture(app, window, birth, nodes, nil, data, metadata, options, started, finished, preambleTitle)
}

func buildPresentation(app computeruse.AppInfo, window computeruse.WindowInfo, birth ProcessStart, presentation *appstate.ContextPresentation, data []byte, metadata *computeruse.ScreenshotInfo, options Options, started, finished time.Time, preambleTitle string) (Result, error) {
	if presentation == nil {
		return Result{}, NewError("tree_unavailable", errors.New("missing native presentation"))
	}
	return buildCapture(app, window, birth, nil, presentation, data, metadata, options, started, finished, preambleTitle)
}

func buildCapture(app computeruse.AppInfo, window computeruse.WindowInfo, birth ProcessStart, nodes []Node, presentation *appstate.ContextPresentation, data []byte, metadata *computeruse.ScreenshotInfo, options Options, started, finished time.Time, preambleTitle string) (Result, error) {
	o, err := options.Normalize()
	if err != nil {
		return Result{}, err
	}
	if presentation == nil && len(nodes) == 0 {
		return Result{}, NewError("tree_unavailable", errors.New("empty accessibility tree"))
	}
	for _, n := range nodes {
		if err := validateValueType(n.ValueType, o.MaxTextBytes); err != nil {
			return Result{}, err
		}
		if n.WebFocus != nil {
			if err := validateValueType(n.WebFocus.ValueType, o.MaxTextBytes); err != nil {
				return Result{}, err
			}
		}
	}
	if finished.Before(started) {
		return Result{}, NewError("invalid_argument", errors.New("capture ends before it starts"))
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return Result{}, err
	}
	r := Result{Version: 1, AppshotID: hex.EncodeToString(id), App: app, Window: window, ProcessStart: birth, CapturedAt: finished, CaptureStartedAt: started, CaptureFinishedAt: finished, Warnings: []string{}}
	if o.Image != "omit" && len(data) > 0 {
		if err := ValidatePNG(data, metadata); err != nil {
			return Result{}, err
		}
		if metadata.TargetWindow != window.WindowID {
			return Result{}, NewError("target_changed", errors.New("image belongs to another window"))
		}
		if r.Window.ScreenshotWidth == 0 {
			r.Window.ScreenshotWidth = metadata.Width
		}
		if r.Window.ScreenshotHeight == 0 {
			r.Window.ScreenshotHeight = metadata.Height
		}
		if err := validateWindowImage(r.Window, metadata); err != nil {
			return Result{}, err
		}
		m := *metadata
		m.Displays = append([]computeruse.DisplayInfo(nil), metadata.Displays...)
		r.Image = &ImageInfo{Name: "appshot-" + r.AppshotID + ".png", MIMEType: "image/png", Metadata: m}
		r.PNG = append([]byte(nil), data...)
	} else if o.Image == "required" {
		return Result{}, NewError("image_unavailable", errors.New("capture has no image"))
	} else if o.Image == "auto" {
		r.Warnings = append(r.Warnings, "image_unavailable")
	}
	if presentation != nil {
		r.Context, r.Tree, err = formatPresentation(app, window, r.Image, *presentation, o, preambleTitle)
	} else {
		r.Context, r.Tree, err = formatWithTitle(app, window, r.Image, nodes, o, preambleTitle)
	}
	if err != nil {
		return Result{}, err
	}
	return r, nil
}

func validateValueType(v computeruse.ValueType, limit int) error {
	if len(v.Name) > limit {
		return NewError("resource_limit", errors.New("value type name exceeds text budget"))
	}
	if !v.Known && (v.Present || v.Name != "") || !v.Present && v.Name != "" {
		return NewError("invalid_argument", errors.New("inconsistent value type"))
	}
	return nil
}
