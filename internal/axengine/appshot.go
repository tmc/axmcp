package axengine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/internal/appshot"
)

func appshotCommand(capture func(context.Context, axAppshotInput) (appshot.Result, error), access func(context.Context, appshot.Result) error) *cobra.Command {
	var in axAppshotInput
	var output string
	cmd := &cobra.Command{
		Use:   "appshot --app APP [--window-id ID] [--output DIRECTORY]",
		Short: "Capture one running window as accessibility context and an optional image",
		Args:  cobra.NoArgs, SilenceUsage: true, SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(in.App) == "" {
				return appshot.NewError("invalid_argument", errors.New("app is required"))
			}
			// Defaults are populated by flags. An explicit zero is invalid.
			if in.TimeoutMS == 0 || in.MaxNodes == 0 || in.MaxTextBytes == 0 || (cmd.Flags().Changed("window-id") && in.WindowID == 0) || in.Image == "" {
				return appshot.NewError("invalid_argument", errors.New("invalid capture options"))
			}
			options, err := in.options().Normalize()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), time.Duration(options.TimeoutMS)*time.Millisecond)
			defer cancel()
			result, err := capture(ctx, in)
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if output != "" {
				if err := appshot.ExportChecked(ctx, output, result, func(ctx context.Context) error {
					if access != nil {
						return access(ctx, result)
					}
					return ctx.Err()
				}); err != nil {
					return err
				}
			}
			// JSON contains metadata/context only. Pixels are exported explicitly.
			data, err := json.Marshal(result)
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			data = append(data, '\n')
			if access != nil {
				if err := access(ctx, result); err != nil {
					return err
				}
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			n, err := cmd.OutOrStdout().Write(data)
			if err == nil && n != len(data) {
				err = io.ErrShortWrite
			}
			return err
		},
	}
	cmd.Flags().StringVar(&in.App, "app", "", "running PID, unique full app name or bundle identifier")
	cmd.Flags().Uint32Var(&in.WindowID, "window-id", 0, "exact window ID; default is the focused window")
	cmd.Flags().StringVar(&in.Image, "image", "auto", "image policy: auto, required or omit")
	cmd.Flags().IntVar(&in.TimeoutMS, "timeout-ms", 30000, "capture deadline in milliseconds (1–30000)")
	cmd.Flags().IntVar(&in.MaxNodes, "max-nodes", 2000, "maximum accessibility nodes (1–10000)")
	cmd.Flags().IntVar(&in.MaxTextBytes, "max-text-bytes", 262144, "maximum context bytes (1024–1048576)")
	cmd.Flags().StringVar(&output, "output", "", "new private artifact directory")
	return cmd
}

// NewAppshotCommand returns the shared appshot capture command.
func NewAppshotCommand() *cobra.Command {
	return appshotCommand(captureAXAppshot, appshotPublicationAccess)
}

func runAppshotCLI(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	cmd := NewAppshotCommand()
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	return cmd.ExecuteContext(ctx)
}
