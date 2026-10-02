//go:build darwin || linux

package appshot

import (
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"runtime"
	"strings"
)

// Open components with O_NOFOLLOW so even concurrent symlink replacement cannot
// redirect the export. OpenRoot then takes ownership of a separate descriptor.
func openExportRoot(path string) (*os.Root, error) {
	fd, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	defer func() { unix.Close(fd) }()
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		next, err := unix.Openat(fd, part, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, err
		}
		unix.Close(fd)
		fd = next
	}
	descriptorPath := fmt.Sprintf("/dev/fd/%d", fd)
	if runtime.GOOS == "linux" {
		descriptorPath = fmt.Sprintf("/proc/self/fd/%d", fd)
	}
	return os.OpenRoot(descriptorPath)
}
