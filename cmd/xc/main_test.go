package main

import (
	"strings"
	"testing"
)

func TestCommandRegistration(t *testing.T) {
	for _, path := range []string{
		"app logs", "build", "crash read", "device appearance", "ios tree",
		"physical list", "project", "screen shot", "sims list", "test",
		"ui tap", "xcode add-target",
	} {
		cmd, args, err := rootCmd.Find(strings.Fields(path))
		if err != nil || len(args) != 0 || cmd.CommandPath() != "xc "+path {
			t.Errorf("find %q: command %q, remaining args %v, error %v", path, cmd.CommandPath(), args, err)
		}
	}
}

func TestBuildRequiresScheme(t *testing.T) {
	err := buildCmd.RunE(buildCmd, nil)
	if err == nil || err.Error() != "--scheme is required" {
		t.Fatalf("build without --scheme: %v", err)
	}
}
