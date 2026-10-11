//go:build darwin || linux

package appshot

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tmc/axmcp/internal/computeruse"
)

func TestExportStageReplacement(t *testing.T) {
	for _, kind := range []string{"symlink", "directory", "moved"} {
		for _, reject := range []bool{false, true} {
			name := kind
			if reject {
				name += "/rejected callback"
			}
			t.Run(name, func(t *testing.T) {
				base, err := testWorkspace("appshot-stage-replacement-")
				if err != nil {
					t.Fatal(err)
				}
				defer os.RemoveAll(base)
				other := filepath.Join(base, "other")
				if err := os.Mkdir(other, 0700); err != nil {
					t.Fatal(err)
				}
				marker := []byte("foreign-container-marker")
				if err := os.WriteFile(filepath.Join(other, "foreign.txt"), marker, 0600); err != nil {
					t.Fatal(err)
				}
				now := time.Now()
				shot, err := Build(computeruse.AppInfo{}, computeruse.WindowInfo{}, ProcessStart{}, []Node{{}}, nil, nil, Options{Image: "omit"}, now, now)
				if err != nil {
					t.Fatal(err)
				}
				dest := filepath.Join(base, "capture")
				moved := filepath.Join(base, "moved-container")
				var stage string
				var replacement os.FileInfo
				denied := errors.New("publication denied")
				calls := 0
				err = ExportChecked(t.Context(), dest, shot, func(context.Context) error {
					calls++
					entries, err := os.ReadDir(base)
					if err != nil {
						return err
					}
					for _, entry := range entries {
						if !strings.HasPrefix(entry.Name(), ".appshot-") {
							continue
						}
						stage = filepath.Join(base, entry.Name())
						if err := os.Rename(stage, moved); err != nil {
							return err
						}
						switch kind {
						case "symlink":
							if err := os.Symlink(other, stage); err != nil {
								return err
							}
						case "directory":
							if err := os.Mkdir(stage, 0755); err != nil {
								return err
							}
							if err := os.WriteFile(filepath.Join(stage, "foreign.txt"), marker, 0644); err != nil {
								return err
							}
						}
						if kind != "moved" {
							replacement, err = os.Lstat(stage)
							if err != nil {
								return err
							}
						}
						if reject {
							return denied
						}
						return nil
					}
					return errors.New("prepared container not found")
				})
				if calls != 1 || stage == "" {
					t.Fatal("did not exercise prepared container substitution")
				}
				if reject {
					if !errors.Is(err, denied) {
						t.Fatalf("error=%v want callback rejection", err)
					}
				} else if err == nil || !strings.Contains(err.Error(), "export staging directory changed") {
					t.Fatalf("replacement published: %v", err)
				}
				if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("rejected export published: %v", err)
				}
				if kind != "moved" {
					after, err := os.Lstat(stage)
					if err != nil || !os.SameFile(replacement, after) || after.Mode() != replacement.Mode() {
						t.Fatalf("replacement removed or changed: %v", err)
					}
					data, err := os.ReadFile(filepath.Join(stage, "foreign.txt"))
					if err != nil || !bytes.Equal(data, marker) {
						t.Fatalf("replacement contents changed: %v", err)
					}
				}
				data, err := os.ReadFile(filepath.Join(other, "foreign.txt"))
				if err != nil || !bytes.Equal(data, marker) {
					t.Fatalf("foreign target changed: %v", err)
				}
				entries, err := os.ReadDir(moved)
				if err != nil || len(entries) != 0 {
					t.Fatalf("retained original payload not cleaned: %v %v", entries, err)
				}
			})
		}
	}
}

// The production rename must use the retained source descriptor even if the
// container's parent name changes after the final identity check. This directly
// exercises that syscall seam without a production-only interleaving hook.
func TestExportRenamePinnedSource(t *testing.T) {
	base, err := testWorkspace("appshot-pinned-source-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	original := filepath.Join(base, "container")
	moved := filepath.Join(base, "moved")
	if err := os.MkdirAll(filepath.Join(original, "payload"), 0700); err != nil {
		t.Fatal(err)
	}
	prepared := []byte("prepared-artifact-marker")
	if err := os.WriteFile(filepath.Join(original, "payload", "context.txt"), prepared, 0600); err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(original)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	parent, err := os.Open(base)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	if err := os.Rename(original, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(original, "payload"), 0700); err != nil {
		t.Fatal(err)
	}
	foreign := []byte("replacement-artifact-marker")
	if err := os.WriteFile(filepath.Join(original, "payload", "context.txt"), foreign, 0600); err != nil {
		t.Fatal(err)
	}
	// A decoy in the destination parent catches a helper using its descriptor
	// for both sides, as the original exporter did.
	if err := os.Mkdir(filepath.Join(base, "payload"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "payload", "context.txt"), foreign, 0600); err != nil {
		t.Fatal(err)
	}
	if err := renameNoReplace(source, "payload", parent, "capture"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(base, "capture", "context.txt"))
	if err != nil || !bytes.Equal(data, prepared) {
		t.Fatalf("rename published foreign payload: %v", err)
	}
	data, err = os.ReadFile(filepath.Join(original, "payload", "context.txt"))
	if err != nil || !bytes.Equal(data, foreign) {
		t.Fatalf("outer replacement changed: %v", err)
	}
	entries, err := os.ReadDir(moved)
	if err != nil || len(entries) != 0 {
		t.Fatalf("prepared payload not moved: %v %v", entries, err)
	}
	// Preserve existing destination identity and bytes even when another
	// complete payload is ready for the same publication name.
	if err := os.Mkdir(filepath.Join(moved, "payload"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := renameNoReplace(source, "payload", parent, "capture"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing destination replaced: %v", err)
	}
	data, err = os.ReadFile(filepath.Join(base, "capture", "context.txt"))
	if err != nil || !bytes.Equal(data, prepared) {
		t.Fatalf("published artifact changed: %v", err)
	}
}
