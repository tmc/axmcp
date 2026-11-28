// Package appshot captures a running macOS application's accessibility context
// and an optional PNG of the same window.
//
// Use [Capture] to collect an appshot. [WriteContext] writes the formatted
// accessibility context, [Export] saves the capture as a directory, and
// [ModelInputs] prepares text and image inputs for a model client.
//
// The context and image may contain sensitive information visible in the window.
package appshot
