//go:build !linux

package capture

import (
	"io"
	"os"
)

// Portable reservation for installations without fallocate. Writing the
// extent before admission detects ENOSPC. A sparse truncate would not.
func reserveFile(f *os.File, n int64) error {
	zero := make([]byte, chunkSize)
	for n > 0 {
		written, err := f.Write(zero[:min(n, int64(len(zero)))])
		if err != nil {
			return err
		}
		n -= int64(written)
	}
	_, err := f.Seek(0, io.SeekStart)
	return err
}
