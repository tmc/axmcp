package axcmd_test

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
	"github.com/tmc/axmcp/axcmd"
)

func TestResolveCommands(t *testing.T) {
	tests := []struct {
		name    string
		opts    []axcmd.Option
		want    []axcmd.Command
		wantErr bool
	}{
		{
			name: "default all",
			want: axcmd.AllCommands(),
		},
		{
			name: "subset",
			opts: []axcmd.Option{axcmd.WithCommands(axcmd.CommandApps, axcmd.CommandTree, axcmd.CommandFind)},
			want: []axcmd.Command{axcmd.CommandApps, axcmd.CommandTree, axcmd.CommandFind},
		},
		{
			name: "deduplicate and exclude",
			opts: []axcmd.Option{
				axcmd.WithCommands(axcmd.CommandApps, axcmd.CommandTree, axcmd.CommandApps),
				axcmd.WithExcludeCommands(axcmd.CommandTree),
			},
			want: []axcmd.Command{axcmd.CommandApps},
		},
		{
			name: "readonly",
			opts: []axcmd.Option{axcmd.WithCommands(axcmd.ReadOnlyCommands()...)},
			want: axcmd.ReadOnlyCommands(),
		},
		{
			name:    "unknown include",
			opts:    []axcmd.Option{axcmd.WithCommands("bogus")},
			wantErr: true,
		},
		{
			name:    "unknown exclude",
			opts:    []axcmd.Option{axcmd.WithExcludeCommands("bogus")},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := axcmd.ResolveCommands(tt.opts...)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ResolveCommands() err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr && !slices.Equal(got, tt.want) {
				t.Fatalf("ResolveCommands() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEmbedIntoHostCommand(t *testing.T) {
	host := &cobra.Command{Use: "mycli"}
	sub, err := axcmd.NewCommand(
		axcmd.WithUse("ui"),
		axcmd.WithCommands(axcmd.CommandApps, axcmd.CommandTree, axcmd.CommandFind),
	)
	if err != nil {
		t.Fatalf("NewCommand: %v", err)
	}
	host.AddCommand(sub)

	if sub.Name() != "ui" {
		t.Fatalf("sub.Name() = %q, want %q", sub.Name(), "ui")
	}
	var names []string
	for _, c := range sub.Commands() {
		names = append(names, c.Name())
	}
	want := []string{"apps", "find", "tree"}
	if !slices.Equal(names, want) {
		t.Fatalf("subcommands = %v, want %v", names, want)
	}
	for _, flag := range []string{"json", "depth", "limit"} {
		if sub.PersistentFlags().Lookup(flag) == nil {
			t.Fatalf("missing persistent flag --%s", flag)
		}
	}
}

func TestDirectCommandsEmbedding(t *testing.T) {
	host := &cobra.Command{Use: "mycli"}
	axcmd.AddPersistentFlags(host)
	cmds, err := axcmd.Commands(axcmd.WithCommands(axcmd.CommandTree, axcmd.CommandFocus))
	if err != nil {
		t.Fatalf("Commands: %v", err)
	}
	host.AddCommand(cmds...)

	var names []string
	for _, c := range host.Commands() {
		names = append(names, c.Name())
	}
	want := []string{"focus", "tree"}
	if !slices.Equal(names, want) {
		t.Fatalf("host subcommands = %v, want %v", names, want)
	}
}
