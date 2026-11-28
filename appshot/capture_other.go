//go:build !darwin

package appshot

import "context"

// Capture returns [ErrUnsupported] on platforms other than macOS.
func Capture(ctx context.Context, app string, windowID uint32, opts Options) (Result, error) {
	return Result{}, ErrUnsupported
}
