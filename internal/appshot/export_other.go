//go:build !darwin && !linux

package appshot

import (
	"errors"
	"os"
)

func renameNoReplace(parent *os.File, from, to string) error {
	return errors.New("atomic appshot export unsupported on this platform")
}

func openExportRoot(path string) (*os.Root, error) {
	return nil, errors.New("private appshot export unsupported on this platform")
}
