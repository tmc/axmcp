package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/tmc/axmcp/internal/appshotmcp"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/computeruse"
)

type nativeAppshotInput struct {
	TargetHandle string `json:"target_handle"`
	Image        string `json:"image,omitempty"`
	TimeoutMS    int    `json:"timeout_ms,omitempty"`
	MaxNodes     int    `json:"max_nodes,omitempty"`
	MaxTextBytes int    `json:"max_text_bytes,omitempty"`
}

// CaptureAppshot borrows a retained window without publishing an action session.
// Keeping this separate leaves existing observation backends unchanged.
type nativeAppshotWindowSet interface {
	CaptureAppshot(context.Context, int, appshot.Options, func(context.Context, computeruse.AppInfo) error) (appshot.Result, error)
}

// Native text-only capture need not query Screen Recording at all.
type nativeAppshotAccessBackend interface {
	AppshotAccess(context.Context, computeruse.AppInfo, bool) (computeruse.PermissionState, computeruse.ApprovalState, error)
}

func (g *nativeOSWindowSet) CaptureAppshot(ctx context.Context, index int, options appshot.Options, access func(context.Context, computeruse.AppInfo) error) (appshot.Result, error) {
	if g.app == nil || index < 0 || index >= len(g.windows) {
		return appshot.Result{}, appshot.NewError("target_changed", fmt.Errorf("retained window unavailable"))
	}
	return appshot.CaptureWindow(ctx, g.targets[index].App, g.windows[index], g.start, options, access)
}

func (r *nativeRunner) appshot(ctx context.Context, req *mcp.CallToolRequest, in nativeAppshotInput) (appshot.Result, error) {
	return r.appshotComplete(ctx, req, in, nil)
}

func (r *nativeRunner) appshotComplete(ctx context.Context, req *mcp.CallToolRequest, in nativeAppshotInput, complete func(appshot.Result) error) (appshot.Result, error) {
	var out appshot.Result
	if strings.TrimSpace(in.TargetHandle) == "" {
		return out, appshot.NewError("invalid_argument", fmt.Errorf("target_handle is required"))
	}
	options, err := (appshot.Options{Image: in.Image, TimeoutMS: in.TimeoutMS, MaxNodes: in.MaxNodes, MaxTextBytes: in.MaxTextBytes}).Normalize()
	if err != nil {
		return out, err
	}
	err = r.run(ctx, options.TimeoutMS, func(ctx context.Context) error {
		selected := r.targets[nativeOwner(req)][in.TargetHandle]
		if selected == nil {
			return appshot.NewError("invalid_argument", fmt.Errorf("unknown target_handle; call native_select"))
		}
		backend, ok := r.backend.(nativeDiscoveryBackend)
		if !ok {
			return appshot.NewError("target_changed", fmt.Errorf("native capture backend unavailable"))
		}
		screenRequired := options.Image == "required"
		access := func(ctx context.Context, app computeruse.AppInfo) error {
			var permissions computeruse.PermissionState
			var approval computeruse.ApprovalState
			var err error
			if scoped, ok := backend.(nativeAppshotAccessBackend); ok {
				permissions, approval, err = scoped.AppshotAccess(ctx, app, options.Image != "omit")
			} else {
				permissions, approval, err = backend.DiscoveryAccess(ctx, app)
			}
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return appshot.NewError("permission_denied", err)
			}
			if !permissions.AccessibilityGranted {
				return appshot.NewError("permission_denied", fmt.Errorf("accessibility permission required"))
			}
			if !approval.Approved {
				return appshot.NewError("approval_required", fmt.Errorf("current app approval required"))
			}
			if options.Image != "omit" && permissions.ScreenRecordingGranted {
				screenRequired = true
			}
			if screenRequired && !permissions.ScreenRecordingGranted {
				return appshot.NewError("permission_denied", fmt.Errorf("screen recording permission required"))
			}
			return ctx.Err()
		}
		if err := access(ctx, selected.target.App); err != nil {
			return err
		}
		target, err := selected.windows.Validate(ctx, selected.index)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return appshot.NewError("target_changed", err)
		}
		if !sameNativeInstance(target, selected.target) {
			return appshot.NewError("target_changed", fmt.Errorf("retained target instance changed"))
		}
		capture, ok := selected.windows.nativeWindowSet.(nativeAppshotWindowSet)
		if !ok {
			return appshot.NewError("tree_unavailable", fmt.Errorf("appshot capture unavailable"))
		}
		shot, err := capture.CaptureAppshot(ctx, selected.index, options, access)
		if err != nil {
			return err
		}
		screenRequired = screenRequired || shot.ScreenRecordingRequired()
		if err := ctx.Err(); err != nil {
			return err
		}
		if shot.App != selected.target.App || shot.ProcessStart != selected.target.Start || shot.Window.WindowID != selected.target.Window.WindowID {
			return appshot.NewError("target_changed", fmt.Errorf("capture result target mismatch"))
		}
		if err := access(ctx, target.App); err != nil {
			return err
		}
		after, err := selected.windows.Validate(ctx, selected.index)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return appshot.NewError("target_changed", err)
		}
		if !sameNativeInstance(after, selected.target) {
			return appshot.NewError("target_changed", fmt.Errorf("retained target instance changed"))
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if complete != nil {
			if err := complete(shot); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := access(ctx, target.App); err != nil {
			return err
		}
		out = shot
		return nil
	})
	if err != nil {
		return appshot.Result{}, err
	}
	return out, nil
}

func registerNativeAppshotTool(server *mcp.Server, r *nativeRunner) {
	server.AddTool(&mcp.Tool{Name: "native_appshot", Description: "Capture immutable accessibility context and optional image of this client's retained target_handle. Requires current app approval. Does not activate the app, publish an observation, or authorize actions.", Annotations: readOnlyToolAnnotations(), InputSchema: exactObjectSchema(map[string]any{
		"target_handle":  stringProperty("This client's retained native_select target handle"),
		"image":          enumStringProperty("Image policy (default auto)", "auto", "required", "omit"),
		"timeout_ms":     map[string]any{"type": "integer", "minimum": 1, "maximum": 30000},
		"max_nodes":      map[string]any{"type": "integer", "minimum": 1, "maximum": 10000},
		"max_text_bytes": map[string]any{"type": "integer", "minimum": 1024, "maximum": 1048576},
	}, "target_handle")}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var in nativeAppshotInput
		decoder := json.NewDecoder(bytes.NewReader(req.Params.Arguments))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&in); err != nil {
			return appshotmcp.ToolError(appshot.NewError("invalid_argument", err)), nil
		}
		var extra any
		if err := decoder.Decode(&extra); err != io.EOF {
			return appshotmcp.ToolError(appshot.NewError("invalid_argument", fmt.Errorf("invalid arguments"))), nil
		}
		fields, err := appshot.ArgumentFields(req.Params.Arguments)
		if err != nil {
			return appshotmcp.ToolError(appshot.NewError("invalid_argument", err)), nil
		}
		for name := range fields {
			switch name {
			case "target_handle", "image", "timeout_ms", "max_nodes", "max_text_bytes":
			default:
				return appshotmcp.ToolError(appshot.NewError("invalid_argument", fmt.Errorf("unknown argument"))), nil
			}
		}
		for name, value := range map[string]int{"timeout_ms": in.TimeoutMS, "max_nodes": in.MaxNodes, "max_text_bytes": in.MaxTextBytes} {
			if _, present := fields[name]; present && value == 0 {
				return appshotmcp.ToolError(appshot.NewError("invalid_argument", fmt.Errorf("%s must be positive", name))), nil
			}
		}
		if _, present := fields["image"]; present && in.Image == "" {
			return appshotmcp.ToolError(appshot.NewError("invalid_argument", fmt.Errorf("image must not be empty"))), nil
		}
		options, err := (appshot.Options{Image: in.Image, TimeoutMS: in.TimeoutMS, MaxNodes: in.MaxNodes, MaxTextBytes: in.MaxTextBytes}).Normalize()
		if err != nil {
			return appshotmcp.ToolError(err), nil
		}
		ctx, cancel := context.WithTimeout(ctx, time.Duration(options.TimeoutMS)*time.Millisecond)
		defer cancel()
		var result *mcp.CallToolResult
		_, err = r.appshotComplete(ctx, req, in, func(out appshot.Result) error { var err error; result, err = appshotmcp.ToolResult(out); return err })
		if err != nil {
			return appshotmcp.ToolError(err), nil
		}
		if err := ctx.Err(); err != nil {
			return appshotmcp.ToolError(err), nil
		}
		return result, nil
	})
}
