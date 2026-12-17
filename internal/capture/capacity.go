package capture

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
)

// API and recovery workers can own different shards on the same volume.
// Under one short filesystem lock, reserve before growth and release only
// after shrink/unlink. Never hold this lock across compression, physical
// preallocation, fsync or network I/O. Boot recounts the logical extents,
// including active reservations, so a dead writer can only over-count.
const quotaFile = ".capacity"

func (j *Journal) withQuota(recount bool, fn func(*os.File, int64) error) error {
	j.quotaMu.Lock()
	defer j.quotaMu.Unlock()
	f, err := os.OpenFile(j.path(quotaFile), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	deadline := time.Now().Add(100 * time.Millisecond)
	if recount {
		deadline = time.Now().Add(30 * time.Second)
	}
	for {
		locked, err := common.LockCapture(f)
		if err != nil {
			return err
		}
		if locked {
			break
		}
		if time.Now().After(deadline) {
			return ErrUnavailable
		}
		time.Sleep(time.Millisecond)
	}
	var buf [16]byte
	_, err = io.ReadFull(f, buf[:])
	n := int64(binary.BigEndian.Uint64(buf[:]))
	if recount {
		n = 0
		err = filepath.WalkDir(j.cfg.Dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if !d.Type().IsRegular() {
				return ErrInvalid
			}
			if filepath.Dir(path) == j.path(packDir) && strings.HasPrefix(d.Name(), "catalog.db") {
				return nil
			}
			if d.Name() == quotaFile || strings.HasPrefix(d.Name(), ".claim-") {
				return nil
			}
			stat, err := d.Info()
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			n += stat.Size()
			return nil
		})
		if err != nil {
			return err
		}
		return j.setQuota(f, n)
	}
	if err != nil || n < 0 || binary.BigEndian.Uint64(buf[8:]) != ^uint64(n) {
		return ErrInvalid
	}
	j.used.Store(n)
	if fn == nil {
		return nil
	}
	return fn(f, n)
}

func (j *Journal) setQuota(f *os.File, n int64) error {
	var buf [16]byte
	binary.BigEndian.PutUint64(buf[:], uint64(n))
	binary.BigEndian.PutUint64(buf[8:], ^uint64(n))
	if _, err := f.WriteAt(buf[:], 0); err != nil {
		return err
	}
	j.used.Store(n)
	return nil
}

func (j *Journal) resize(f *os.File, size int64) error {
	return j.withQuota(false, func(q *os.File, used int64) error {
		info, err := f.Stat()
		if err != nil {
			return err
		}
		delta := size - info.Size()
		if delta == 0 {
			return nil
		}
		if delta > 0 {
			limit := j.cfg.DiskBytes
			if j.packs != nil {
				limit -= j.packs.indexBytes.Load()
				if j.cfg.MinFreeBytes > 0 && int64(common.DiskSpaceAt(j.packs.dir).Free)-delta < j.cfg.MinFreeBytes {
					return ErrFull
				}
			}
			if delta > limit-used {
				return ErrFull
			}
			if err = j.setQuota(q, used+delta); err != nil {
				return err
			}
		}
		if err = f.Truncate(size); err != nil {
			if delta > 0 {
				return errors.Join(err, j.setQuota(q, used))
			}
			return err
		}
		if delta < 0 {
			return j.setQuota(q, max(0, used+delta))
		}
		return nil
	})
}

func (j *Journal) remove(path string) error {
	err := j.withQuota(false, func(q *os.File, used int64) error {
		stat, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = os.Remove(path); err != nil {
			return err
		}
		return j.setQuota(q, max(0, used-stat.Size()))
	})
	if err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

func (j *Journal) markReady(path, next string) error {
	return j.withQuota(false, func(*os.File, int64) error { return os.Rename(path, next) })
}
