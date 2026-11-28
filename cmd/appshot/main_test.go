package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/tmc/axmcp/internal/buildversion"
)

func TestInformationalFlags(t *testing.T) {
	for _, test := range []struct {
		name string
		want string
	}{
		{"-h", "--max-text-bytes"},
		{"--help", "--max-text-bytes"},
		{"-v", "appshot version " + buildversion.String()},
		{"--version", "appshot version " + buildversion.String()},
	} {
		t.Run(test.name, func(t *testing.T) {
			cmd := newCommand(func() error {
				t.Fatal("informational flag attempted macOS bootstrap")
				return nil
			})
			var stdout, stderr bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetErr(&stderr)
			cmd.SetArgs([]string{test.name})
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(stdout.String(), test.want) || stderr.Len() != 0 {
				t.Fatalf("stdout = %q, stderr = %q, want stdout containing %q and empty stderr", &stdout, &stderr, test.want)
			}
		})
	}
}

func TestCaptureBootstrapsBeforeRunning(t *testing.T) {
	stop := errors.New("test bootstrap failure")
	cmd := newCommand(func() error { return stop })
	cmd.SetArgs([]string{
		"--app", "Finder", "--window-id", "42", "--image", "omit",
		"--timeout-ms", "500", "--max-nodes", "200", "--max-text-bytes", "4096",
		"--output", "shot",
	})
	if err := cmd.Execute(); !errors.Is(err, stop) {
		t.Fatalf("execute: %v, want %v", err, stop)
	}
}
