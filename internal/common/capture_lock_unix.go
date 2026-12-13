//go:build !windows

package common

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// LockCapture holds ownership until the descriptor closes, including on process exit.
func LockCapture(f *os.File) (bool, error) {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}
