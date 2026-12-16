//go:build linux

package capture

import (
	"os"

	"golang.org/x/sys/unix"
)

func reserveFile(f *os.File, n int64) error {
	return unix.Fallocate(int(f.Fd()), unix.FALLOC_FL_KEEP_SIZE, 0, n)
}
