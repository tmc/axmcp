package appshot

import (
	"golang.org/x/sys/unix"
	"os"
)

func renameNoReplace(parent *os.File, from, to string) error {
	fd := int(parent.Fd())
	return unix.RenameatxNp(fd, from, fd, to, unix.RENAME_EXCL)
}
