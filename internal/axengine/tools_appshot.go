package axengine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/tmc/axmcp/internal/appshotmcp"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/apple/coregraphics"
	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/computeruse"
	"github.com/tmc/axmcp/internal/ui"
)

type axAppshotInput struct {
	App          string `json:"app"`
	WindowID     uint32 `json:"window_id,omitempty"`
	Image        string `json:"image,omitempty"`
	TimeoutMS    int    `json:"timeout_ms,omitempty"`
	MaxNodes     int    `json:"max_nodes,omitempty"`
	MaxTextBytes int    `json:"max_text_bytes,omitempty"`
}

func (in axAppshotInput) options() appshot.Options {
	return appshot.Options{Image: in.Image, TimeoutMS: in.TimeoutMS, MaxNodes: in.MaxNodes, MaxTextBytes: in.MaxTextBytes}
}

func appshotAccess(ctx context.Context, _ computeruse.AppInfo) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !ui.IsTrusted() {
		return appshot.NewError("permission_denied", errors.New("accessibility permission required"))
	}
	return nil
}

func captureAXAppshot(ctx context.Context, in axAppshotInput) (appshot.Result, error) {
	return appshot.Capture(ctx, in.App, in.WindowID, in.options(), appshotAccess)
}

func appshotPublicationAccess(ctx context.Context, result appshot.Result) error {
	return checkAppshotPublication(ctx, result, appshotAccess, coregraphics.CGPreflightScreenCaptureAccess)
}

func checkAppshotPublication(ctx context.Context, result appshot.Result, access func(context.Context, computeruse.AppInfo) error, screen func() bool) error {
	if err := access(ctx, result.App); err != nil {
		return err
	}
	if result.ScreenRecordingRequired() && !screen() {
		return appshot.NewError("permission_denied", errors.New("screen recording permission revoked"))
	}
	return ctx.Err()
}

func registerAXAppshot(s *mcp.Server) {
	registerAXAppshotCapture(s, captureAXAppshot, appshotPublicationAccess)
}

func registerAXAppshotCapture(s *mcp.Server, capture func(context.Context, axAppshotInput) (appshot.Result, error), access func(context.Context, appshot.Result) error) {
	integer := func(min, max int) map[string]any {
		return map[string]any{"type": "integer", "minimum": min, "maximum": max}
	}
	s.AddTool(&mcp.Tool{
		Name:        "ax_appshot",
		Description: "Capture immutable accessibility context and an optional image of one running app window. Does not launch or activate the app, request permissions, or authorize actions. Image policy is auto, required, or omit.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		Meta:        alwaysLoadMeta(),
		InputSchema: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"app"}, "properties": map[string]any{
			"app":        map[string]any{"type": "string", "minLength": 1},
			"window_id":  integer(1, int(^uint32(0))),
			"image":      map[string]any{"type": "string", "enum": []string{"auto", "required", "omit"}},
			"timeout_ms": integer(1, 30000), "max_nodes": integer(1, 10000), "max_text_bytes": integer(1024, 1048576),
		}},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		in, err := decodeAXAppshot(req.Params.Arguments)
		if err != nil {
			return appshotmcp.ToolError(err), nil
		}
		options, err := in.options().Normalize()
		if err != nil {
			return appshotmcp.ToolError(err), nil
		}
		ctx, cancel := context.WithTimeout(ctx, time.Duration(options.TimeoutMS)*time.Millisecond)
		defer cancel()
		out, err := capture(ctx, in)
		if err != nil {
			return appshotmcp.ToolError(err), nil
		}
		result, err := appshotmcp.ToolResult(out)
		if err != nil {
			return appshotmcp.ToolError(err), nil
		}
		if err := ctx.Err(); err != nil {
			return appshotmcp.ToolError(err), nil
		}
		if access != nil {
			if err := access(ctx, out); err != nil {
				return appshotmcp.ToolError(err), nil
			}
		}
		if err := ctx.Err(); err != nil {
			return appshotmcp.ToolError(err), nil
		}
		return result, nil
	})
}

func decodeAXAppshot(data []byte) (axAppshotInput, error) {
	var in axAppshotInput
	fail := func(err error) (axAppshotInput, error) {
		return axAppshotInput{}, appshot.NewError("invalid_argument", err)
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		return fail(err)
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return fail(errors.New("invalid arguments"))
	}
	fields, err := appshot.ArgumentFields(data)
	if err != nil {
		return fail(err)
	}
	for name := range fields {
		switch name {
		case "app":
		case "window_id":
			if in.WindowID == 0 {
				return fail(errors.New("window_id must be positive"))
			}
		case "timeout_ms":
			if in.TimeoutMS == 0 {
				return fail(errors.New("timeout_ms must be positive"))
			}
		case "max_nodes":
			if in.MaxNodes == 0 {
				return fail(errors.New("max_nodes must be positive"))
			}
		case "max_text_bytes":
			if in.MaxTextBytes == 0 {
				return fail(errors.New("max_text_bytes must be positive"))
			}
		case "image":
			if in.Image == "" {
				return fail(errors.New("image policy must not be empty"))
			}
		default:
			return fail(errors.New("unknown argument"))
		}
	}
	if strings.TrimSpace(in.App) == "" {
		return fail(errors.New("app is required"))
	}
	if _, err := in.options().Normalize(); err != nil {
		return axAppshotInput{}, err
	}
	return in, nil
}
