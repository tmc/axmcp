package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/appshot"
	"github.com/tmc/axmcp/internal/computeruse"
)

func TestAppshotPublicationScreenPermission(t *testing.T) {
	for _, policy := range []string{"auto", "required", "omit"} {
		t.Run(policy, func(t *testing.T) {
			shot := appshotFixture(t)
			if policy == "omit" {
				now := time.Now()
				var err error
				shot, err = appshot.Build(shot.App, shot.Window, shot.ProcessStart, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}, nil, nil, appshot.Options{Image: "omit"}, now, now)
				if err != nil {
					t.Fatal(err)
				}
			}
			queries := 0
			err := checkAppshotPublication(t.Context(), shot, func(context.Context, computeruse.AppInfo) error { return nil }, func() bool { queries++; return false })
			if policy == "omit" {
				if err != nil || queries != 0 {
					t.Fatalf("omit queried screen: %v, %d", err, queries)
				}
			} else if appshot.ErrorCode(err) != "permission_denied" || queries != 1 {
				t.Fatalf("pixels published without screen access: %v, %d", err, queries)
			}
		})
	}
}

func TestAppshotCLIPublicationGates(t *testing.T) {
	for _, denied := range []int{1, 2} {
		t.Run(string(rune('0'+denied)), func(t *testing.T) {
			base, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-publication-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(base)
			dest := filepath.Join(base, "capture")
			calls := 0
			cmd := appshotCommand(func(context.Context, axAppshotInput) (appshot.Result, error) { return appshotFixture(t), nil }, func(context.Context, appshot.Result) error {
				calls++
				if calls == denied {
					return appshot.NewError("permission_denied", errors.New("revoked"))
				}
				return nil
			})
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetArgs([]string{"--app", "Fixture", "--output", dest})
			err = cmd.ExecuteContext(t.Context())
			if appshot.ErrorCode(err) != "permission_denied" || stdout.Len() != 0 || calls != denied {
				t.Fatalf("err=%v stdout=%d checks=%d", err, stdout.Len(), calls)
			}
			_, err = os.Stat(dest)
			if denied == 1 && !os.IsNotExist(err) {
				t.Fatalf("revoked export published: %v", err)
			}
			if denied == 2 && err != nil {
				t.Fatalf("removed published export: %v", err)
			}
			items, err := os.ReadDir(base)
			if err != nil {
				t.Fatal(err)
			}
			for _, item := range items {
				if item.Name() != "capture" {
					t.Fatalf("staging left: %s", item.Name())
				}
			}
		})
	}
}

func TestAppshotCLIJSONPublicationGate(t *testing.T) {
	checks := 0
	cmd := appshotCommand(func(context.Context, axAppshotInput) (appshot.Result, error) { return appshotFixture(t), nil }, func(context.Context, appshot.Result) error {
		checks++
		return appshot.NewError("permission_denied", errors.New("revoked"))
	})
	var stdout bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetArgs([]string{"--app", "Fixture"})
	err := cmd.ExecuteContext(t.Context())
	if appshot.ErrorCode(err) != "permission_denied" || stdout.Len() != 0 || checks != 1 {
		t.Fatalf("err=%v stdout=%d checks=%d", err, stdout.Len(), checks)
	}
}

type shortAppshotWriter struct{}

func (shortAppshotWriter) Write(p []byte) (int, error) { return len(p) / 2, nil }

func TestAppshotCLIShortWrite(t *testing.T) {
	cmd := appshotCommand(func(context.Context, axAppshotInput) (appshot.Result, error) { return appshotFixture(t), nil }, nil)
	cmd.SetOut(shortAppshotWriter{})
	cmd.SetArgs([]string{"--app", "Fixture"})
	if err := cmd.ExecuteContext(t.Context()); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short stdout write reported success: %v", err)
	}
}

func TestAppshotCLICancellationBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name     string
		output   bool
		gate     int
		deadline bool
	}{
		{"capture", false, 0, false},
		{"capture deadline", true, 0, true},
		{"stdout", false, 1, false},
		{"export", true, 1, false},
		{"stdout after export", true, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-cli-cancel-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(base)
			dest := filepath.Join(base, "capture")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			checks := 0
			cmd := appshotCommand(func(ctx context.Context, _ axAppshotInput) (appshot.Result, error) {
				if tc.gate == 0 {
					if tc.deadline {
						<-ctx.Done()
					} else {
						cancel()
					}
				}
				// A successful backend return must not override cancellation.
				return appshotFixture(t), nil
			}, func(context.Context, appshot.Result) error {
				checks++
				if checks == tc.gate {
					cancel()
				}
				// The CLI/exporter must check context after this callback.
				return nil
			})
			args := []string{"--app", "Fixture"}
			if tc.output {
				args = append(args, "--output", dest)
			}
			if tc.deadline {
				args = append(args, "--timeout-ms", "5")
			}
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetArgs(args)
			err = cmd.ExecuteContext(ctx)
			want := "cancelled"
			if tc.deadline {
				want = "deadline_exceeded"
			}
			if appshot.ErrorCode(err) != want || stdout.Len() != 0 || checks != tc.gate {
				t.Fatalf("error=%v stdout=%d checks=%d", err, stdout.Len(), checks)
			}
			items, err := os.ReadDir(base)
			if err != nil {
				t.Fatal(err)
			}
			if tc.output && tc.gate == 2 {
				if len(items) != 1 || items[0].Name() != "capture" {
					t.Fatal("previously published export removed or staging leaked")
				}
				data, err := os.ReadFile(filepath.Join(dest, "metadata.json"))
				if err != nil || len(data) == 0 {
					t.Fatalf("published export damaged: %v", err)
				}
			} else if len(items) != 0 {
				t.Fatal("cancelled operation published or left staging")
			}
		})
	}
}

func TestAppshotCLIAuthorizationMatrix(t *testing.T) {
	for _, policy := range []string{"auto", "required", "omit"} {
		for _, permission := range []string{"ax", "screen"} {
			for _, boundary := range []string{"stdout", "rename", "stdout after export"} {
				t.Run(policy+"/"+permission+"/"+boundary, func(t *testing.T) {
					base, err := os.MkdirTemp(filepath.Join(os.Getenv("HOME"), "tmp"), "appshot-cli-auth-")
					if err != nil {
						t.Fatal(err)
					}
					defer os.RemoveAll(base)
					shot := appshotFixture(t)
					if policy == "omit" {
						now := time.Now()
						shot, err = appshot.Build(shot.App, shot.Window, shot.ProcessStart, []appshot.Node{{ElementNode: computeruse.ElementNode{Role: "AXWindow", ParentIndex: -1}}}, nil, nil, appshot.Options{Image: "omit"}, now, now)
						if err != nil {
							t.Fatal(err)
						}
					}
					denied := 1
					if boundary == "stdout after export" {
						denied = 2
					}
					gates, screenQueries := 0, 0
					cmd := appshotCommand(func(context.Context, axAppshotInput) (appshot.Result, error) { return shot, nil }, func(ctx context.Context, r appshot.Result) error {
						gates++
						return checkAppshotPublication(ctx, r, func(context.Context, computeruse.AppInfo) error {
							if permission == "ax" && gates == denied {
								return appshot.NewError("permission_denied", errors.New("revoked"))
							}
							return nil
						}, func() bool { screenQueries++; return permission != "screen" || gates != denied })
					})
					dest := filepath.Join(base, "capture")
					args := []string{"--app", "Fixture", "--image", policy}
					if boundary != "stdout" {
						args = append(args, "--output", dest)
					}
					var stdout bytes.Buffer
					cmd.SetArgs(args)
					cmd.SetOut(&stdout)
					err = cmd.ExecuteContext(t.Context())
					success := policy == "omit" && permission == "screen"
					if success {
						if err != nil || stdout.Len() == 0 || screenQueries != 0 {
							t.Fatalf("omit screen denial: error=%v stdout=%d queries=%d", err, stdout.Len(), screenQueries)
						}
					} else if appshot.ErrorCode(err) != "permission_denied" || stdout.Len() != 0 || gates != denied {
						t.Fatalf("publication not rejected: error=%v stdout=%d gates=%d", err, stdout.Len(), gates)
					}
					published := boundary != "stdout" && (success || denied == 2)
					_, statErr := os.Stat(dest)
					if published && statErr != nil || !published && !os.IsNotExist(statErr) {
						t.Fatalf("published=%t stat=%v", published, statErr)
					}
					if published {
						data, err := os.ReadFile(filepath.Join(dest, "context.txt"))
						if err != nil || string(data) != shot.Context {
							t.Fatalf("published context changed: %v", err)
						}
					}
					entries, err := os.ReadDir(base)
					if err != nil {
						t.Fatal(err)
					}
					want := 0
					if published {
						want = 1
					}
					if len(entries) != want {
						t.Fatalf("staging leak: %v", entries)
					}
				})
			}
		}
	}
}
