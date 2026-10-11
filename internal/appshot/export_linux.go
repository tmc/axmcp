package appshot

import (
	"golang.org/x/sys/unix"
	"os"
)

func renameNoReplace(source *os.File, from string, parent *os.File, to string) error {
	return unix.Renameat2(int(source.Fd()), from, int(parent.Fd()), to, unix.RENAME_NOREPLACE)
}
