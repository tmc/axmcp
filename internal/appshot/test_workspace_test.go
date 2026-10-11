package appshot

import (
	"os"
	"path/filepath"
	"time"
)

// testWorkspace keeps temporary test and example files in the project workspace.
// The caller removes the returned directory after use.
func testWorkspace(pattern string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	base := filepath.Join(home, "tmp", "axmcp", time.Now().Format("20060102")+"-tests")
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	return os.MkdirTemp(base, pattern)
}
