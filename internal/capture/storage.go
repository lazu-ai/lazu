package capture

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/storage"
	"github.com/oklog/ulid/v2"
)

const prefix = "archive/exchanges/v1/"

func (j *Journal) path(name string) string { return filepath.Join(j.cfg.Dir, filepath.FromSlash(name)) }
func (j *Journal) exists(name string) bool {
	_, err := os.Lstat(j.path(name))
	return !errors.Is(err, os.ErrNotExist)
}
func (j *Journal) deleted(key string) bool {
	return j.exists(key+".deleted") || j.exists(key+".erased")
}
func (j *Journal) expired(name string, now time.Time) bool {
	day, _, ok := strings.Cut(name, "/")
	if j.cfg.ShortFrom != "" && day >= j.cfg.ShortFrom {
		return !ok || day <= now.UTC().AddDate(0, 0, -min(j.cfg.KeepDays, packRetention)).Format(time.DateOnly)
	}
	return !ok || day < now.UTC().AddDate(0, 0, -j.cfg.KeepDays).Format(time.DateOnly)
}
func (j *Journal) remoteDeleted(ctx context.Context, key string) (bool, error) {
	if j.cfg.Remote == nil {
		return false, nil
	}
	meta, err := j.cfg.Remote.Head(ctx, prefix+key+".deleted")
	return meta.Exists, err
}

// Tombstones precede the removal of any copy. Repeated DELETE requests,
// interrupted uploads and workers recovering old local files all converge.
func (j *Journal) Delete(ctx context.Context, r Ref) error {
	if r.ID == "" || r.Actor <= 0 {
		return ErrInvalid
	}
	return j.deleteKey(ctx, r.key())
}

// DeleteUnindexed is used only by the audited root erasure endpoint when
// the log expired before its content. It can neither view nor export data.
// Legacy aliases have no trusted partition date. Never guess a day or match
// an arbitrary caller prefix, and never erase across ambiguous principals.
func (j *Journal) DeleteUnindexed(ctx context.Context, id string) error {
	parsed, err := ulid.ParseStrict(strings.TrimPrefix(id, common.RequestIDPrefix))
	if err != nil || id != common.RequestIDPrefix+parsed.String() {
		return ErrInvalid
	}
	locator := Ref{ID: id}.locator()
	var key string
	accept := func(name string) error {
		candidate, _, ok := strings.Cut(name, ".")
		if !ok || !strings.HasPrefix(candidate, locator) {
			return nil
		}
		suffix, err := hex.DecodeString(candidate[len(locator):])
		if err != nil || len(suffix) != sha256.Size || (key != "" && key != candidate) {
			return ErrInvalid
		}
		key = candidate
		return nil
	}
	if j.packs != nil {
		if err := j.packs.requestNames(ctx, locator, accept); err != nil {
			return err
		}
	}
	paths, err := filepath.Glob(j.path(locator + "*.*"))
	if err != nil {
		return err
	}
	for _, path := range paths {
		rel, err := filepath.Rel(j.cfg.Dir, path)
		if err != nil {
			return err
		}
		if err = accept(filepath.ToSlash(rel)); err != nil {
			return err
		}
	}
	if j.cfg.Remote != nil {
		if err = visit(ctx, j.cfg.Remote, prefix+locator, func(item storage.ObjectInfo) error {
			return accept(strings.TrimPrefix(item.Key, prefix))
		}); err != nil {
			return err
		}
	}
	if key == "" {
		return ErrGone
	}
	return j.deleteKey(ctx, key)
}

func (j *Journal) deleteKey(ctx context.Context, key string) error {
	path := j.path(key + ".deleted")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = errors.Join(f.Sync(), f.Close(), syncDir(filepath.Dir(path)))
	if err != nil {
		return err
	}
	return j.erase(ctx, key)
}
func (j *Journal) erase(ctx context.Context, key string) error {
	var remoteErr error
	if dst := j.cfg.Remote; dst != nil {
		mark := prefix + key + ".deleted"
		remoteErr = dst.Put(ctx, mark, bytes.NewReader([]byte("deleted")), "application/octet-stream")
		if remoteErr == nil {
			remoteErr = visit(ctx, dst, prefix+key+".", func(o storage.ObjectInfo) error {
				if o.Key != mark && strings.HasPrefix(o.Key, prefix+key+".") {
					return dst.Delete(ctx, o.Key)
				}
				return nil
			})
		}
	}
	paths, err := filepath.Glob(j.path(key + ".*"))
	if err != nil {
		return errors.Join(err, remoteErr)
	}
	for _, p := range paths {
		if strings.HasSuffix(p, ".deleted") || strings.HasSuffix(p, ".erased") {
			continue
		}
		// Never free an open writer's reservation while it can still grow.
		f, e := os.OpenFile(p, os.O_RDWR, 0)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e == nil {
			var locked bool
			locked, e = common.LockCapture(f)
			if e == nil && !locked {
				e = ErrUnavailable
			}
			if e == nil {
				e = j.remove(p)
			}
			_ = f.Close()
		}
		err = errors.Join(err, e)
	}
	if err == nil && remoteErr == nil {
		if e := os.Rename(j.path(key+".deleted"), j.path(key+".erased")); e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
		return syncDir(filepath.Dir(j.path(key)))
	}
	return errors.Join(err, remoteErr)
}

func (j *Journal) open(ctx context.Context, r Ref) (io.ReadCloser, string, error) {
	key := r.key()
	if j.expired(key, time.Now()) || j.deleted(key) {
		return nil, "deleted", ErrGone
	}
	if !j.Allows(r) {
		return nil, "excluded", ErrGone
	}
	if j.exists(r.name() + ".open") {
		return nil, "queued", nil
	}
	gone, err := j.remoteDeleted(ctx, key)
	if err != nil {
		return nil, "unavailable", err
	}
	if gone {
		return nil, "deleted", ErrGone
	}
	name := r.name() + ".ready"
	f, err := os.Open(j.path(name))
	if err == nil {
		return f, "local", nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, "unavailable", err
	}
	if j.cfg.Remote == nil {
		return nil, "missing", nil
	}
	meta, err := j.cfg.Remote.Head(ctx, prefix+name)
	if err != nil {
		return nil, "unavailable", err
	}
	if !meta.Exists {
		return nil, "missing", nil
	}
	if meta.ContentLength < 1 || meta.ContentLength > j.cfg.MaxBytes {
		return nil, "invalid", ErrInvalid
	}
	remote, err := j.cfg.Remote.Get(ctx, prefix+name)
	if err != nil {
		return nil, "unavailable", err
	}
	return remote, "verified", nil
}

// Inspect authenticates the manifest. Compact records resolve the index
// first and verify content digests when exporting the requested body.
func (j *Journal) Inspect(ctx context.Context, r Ref) (Manifest, error) {
	return j.read(ctx, r, -1, nil)
}

type writerFunc func([]byte) (int, error)

func (w writerFunc) Write(p []byte) (int, error) { return w(p) }
func (j *Journal) read(ctx context.Context, r Ref, index int, receive receiver) (Manifest, error) {
	select {
	case j.reads <- struct{}{}:
		defer func() { <-j.reads }()
	default:
		return Manifest{}, ErrFull
	}
	if j.packs != nil {
		if m, found, err := j.packs.resolve(ctx, r); found || err != nil {
			if err == nil && m.packed != nil && receive != nil {
				err = m.packed.export(ctx, index, writerFunc(func(data []byte) (int, error) { return len(data), receive(index, data) }))
			}
			return m, err
		}
	}
	reader, state, err := j.open(ctx, r)
	if errors.Is(err, ErrGone) {
		err = nil
	}
	if reader == nil || err != nil {
		return Manifest{Ref: r, State: state, Missing: state == "missing"}, err
	}
	defer reader.Close()
	m, err := j.scan(ctx, r.name(), reader, receive)
	if err != nil || m.Ref.name() != r.name() {
		return Manifest{Ref: r, State: "invalid", Missing: true}, ErrInvalid
	}
	m.State = state
	if m.Missing {
		m.State = "missing"
	}
	return m, nil
}
func (j *Journal) Export(ctx context.Context, r Ref, index int, w io.Writer) error {
	if index < 0 || index >= maxStreams {
		return ErrInvalid
	}
	m, err := j.read(ctx, r, index, func(i int, data []byte) error {
		if index != i {
			return nil
		}
		if j.deleted(r.key()) {
			return ErrGone
		}
		n, err := w.Write(data)
		if err == nil && n != len(data) {
			return io.ErrShortWrite
		}
		return err
	})
	if err == nil && len(m.Bodies) <= index {
		return ErrUnavailable
	}
	return err
}

type creator interface {
	CreateArchive(context.Context, string, io.ReadSeeker, int64, string, string) error
}
type visitor interface {
	VisitPrefix(context.Context, string, func(storage.ObjectInfo) error) error
}

func visit(ctx context.Context, dst storage.ObjectStorage, key string, fn func(storage.ObjectInfo) error) error {
	if v, ok := dst.(visitor); ok {
		return v.VisitPrefix(ctx, key, fn)
	}
	rows, err := dst.ListByPrefix(ctx, key)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := fn(r); err != nil {
			return err
		}
	}
	return nil
}

// Publish one immutable object including the index. Existing objects must
// verify identically. Keep the spool on every upload or integrity failure.
func (j *Journal) publish(ctx context.Context, name string, f *os.File) error {
	remote := j.cfg.Remote
	if remote == nil {
		return nil
	}
	key := strings.SplitN(name, ".", 2)[0]
	if gone, err := j.remoteDeleted(ctx, key); err != nil {
		return err
	} else if gone || j.deleted(key) {
		return j.remove(f.Name())
	}
	c, ok := remote.(creator)
	if !ok {
		return ErrUnavailable
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	stat, err := f.Stat()
	if err != nil {
		return err
	}
	n := stat.Size()
	if n <= 0 || n > j.cfg.MaxBytes {
		return ErrInvalid
	}
	md, sha := md5.New(), sha256.New()
	// Validate the index while hashing the local bytes. A corrupted source
	// must not be acknowledged just because its upload has the same hash.
	if _, err = j.scan(ctx, strings.TrimSuffix(name, ".ready"), io.TeeReader(f, io.MultiWriter(md, sha)), nil); err != nil {
		return ErrInvalid
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err = c.CreateArchive(ctx, prefix+name, f, n, hex.EncodeToString(sha.Sum(nil)), base64.StdEncoding.EncodeToString(md.Sum(nil))); err != nil {
		return err
	}
	// Read back the ciphertext as well as checking the signed metadata. A
	// storage proxy acknowledging an incorrect payload cannot free the spool.
	body, err := remote.Get(ctx, prefix+name)
	if err != nil {
		return err
	}
	actual := sha256.New()
	read, err := io.Copy(actual, io.LimitReader(body, n+1))
	closeErr := body.Close()
	if err != nil || closeErr != nil || read != n || !bytes.Equal(actual.Sum(nil), sha.Sum(nil)) {
		return ErrInvalid
	}
	if gone, err := j.remoteDeleted(ctx, key); err != nil {
		return err
	} else if gone || j.deleted(key) {
		if err := remote.Delete(ctx, prefix+name); err != nil {
			return err
		}
	} else {
		common.IncrementOperationalCounter("capture.verified")
	}
	return j.remove(f.Name())
}

func (j *Journal) process(ctx context.Context, name string, now time.Time) error {
	if strings.HasPrefix(filepath.Base(name), ".claim-") {
		path := j.path(name)
		if st, err := os.Stat(path); err == nil && now.Sub(st.ModTime()) > time.Minute {
			return os.Remove(path)
		}
		return nil
	}
	if !strings.HasSuffix(name, ".ready") && !strings.HasSuffix(name, ".open") && !strings.HasSuffix(name, ".deleted") && !strings.HasSuffix(name, ".erased") {
		return nil
	}
	path := j.path(name)
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	locked, err := common.LockCapture(f)
	if err != nil || !locked {
		return err
	}
	if j.expired(name, now) {
		return j.remove(path)
	}
	if strings.HasSuffix(name, ".erased") {
		return nil
	}
	if strings.HasSuffix(name, ".deleted") {
		key := strings.TrimSuffix(name, ".deleted")
		return j.erase(ctx, key)
	}
	if j.deleted(strings.SplitN(name, ".", 2)[0]) {
		return j.remove(path)
	}
	if strings.HasSuffix(name, ".open") {
		// The OS lock was released by the old process. No terminal manifest
		// is fabricated for the readable prefix.
		base := strings.TrimSuffix(name, ".open")
		validated := verifiedPrefix{recoverOpen: true}
		m, err := j.verify(ctx, base, f, nil, &validated)
		if err != nil || m.Missing {
			common.IncrementOperationalCounter("capture.interrupted")
		}
		if err != nil {
			return err
		}
		if err = j.resize(f, validated.offset); err != nil {
			return err
		}
		if !validated.sealed {
			// Trim only the torn tail of a dead writer. Preserve every
			// authenticated frame and sign an explicit missing manifest.
			raw, err := common.Marshal(m)
			if err != nil || len(raw) > maxManifest {
				return ErrInvalid
			}
			if _, err = f.Seek(validated.offset, io.SeekStart); err != nil {
				return err
			}
			recovery := Session{j: j, file: f, ref: m.Ref, sequence: validated.frames, written: validated.offset}
			if err = recovery.frame(manifestTag, raw); err != nil {
				return err
			}
		}
		if err = f.Sync(); err != nil {
			return err
		}
		if err = j.markReady(path, j.path(base+".ready")); err != nil {
			return err
		}
		if err = syncDir(filepath.Dir(path)); err != nil {
			return err
		}
		return nil
	}
	return j.publish(ctx, name, f)
}

func (j *Journal) walk(ctx context.Context, fn func(string) error) error {
	return filepath.WalkDir(j.cfg.Dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && path == j.path(packDir) {
			return filepath.SkipDir
		}
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return ErrInvalid
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(j.cfg.Dir, path)
		if err != nil {
			return err
		}
		return fn(filepath.ToSlash(rel))
	})
}

// Recover replays storage work only. No callback can restart execution.
func (j *Journal) Recover(ctx context.Context, now time.Time) error {
	var failure error
	if j.packs != nil {
		failure = j.packs.maintain(ctx, now)
	}
	err := j.walk(ctx, func(name string) error {
		if err := j.process(ctx, name, now); err != nil {
			failure = err
		}
		return nil
	})
	return errors.Join(err, failure)
}

// RunAPI leaves recovery and upload to jobs on split installations.
func (j *Journal) RunAPI(ctx context.Context, allInOne bool) {
	if allInOne || j.packs == nil {
		j.Run(ctx)
		return
	}
	j.readerOnly.Store(true)
	j.sampleCapacity(ctx)
}
func (j *Journal) sampleCapacity(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	var before int64
	var since time.Time
	for {
		if err := j.withQuota(false, nil); err != nil {
			common.IncrementOperationalCounter("capture.storage_failed")
		}
		now := time.Now()
		j.packs.refresh()
		if since.IsZero() || now.Sub(since) >= time.Minute {
			used := j.used.Load() + j.packs.indexBytes.Load()
			if !since.IsZero() {
				j.packs.growth.Store(max(0, (used-before)/max(1, int64(now.Sub(since).Seconds()))))
			}
			before, since = used, now
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Run consumes the bounded fast queue and periodically rescans durable
// shards. A failed upload or a full in-memory queue never unlinks a capture.
func (j *Journal) Run(ctx context.Context) {
	var wg sync.WaitGroup
	period := time.Minute
	workers := 4
	if j.packs != nil {
		wg.Go(func() { j.packs.run(ctx) })
		wg.Go(func() { j.sampleCapacity(ctx) })
		if j.cfg.PackPercent < 100 {
			// Keep the combined legacy upload budget during a partial cutover.
			workers = 8
			period = 3 * time.Second
		}
	}
	defer wg.Wait()
	for range workers {
		wg.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case name := <-j.uploads:
					call, cancel := context.WithTimeout(ctx, 3*time.Minute)
					err := j.process(call, name, time.Now())
					cancel()
					if err != nil && ctx.Err() == nil {
						common.IncrementOperationalCounter("capture.upload_failed")
					}
				}
			}
		})
	}
	ticker := time.NewTicker(period)
	defer ticker.Stop()
	for {
		if j.packs == nil {
			if err := j.withQuota(false, nil); err != nil {
				common.IncrementOperationalCounter("capture.storage_failed")
			}
		}
		var oldest, backlog int64
		scanTime := time.Now()
		if err := j.walk(ctx, func(name string) error {
			if !j.expired(name, scanTime) {
				if strings.HasSuffix(name, ".erased") {
					return nil
				}
				if strings.HasSuffix(name, ".ready") {
					if j.cfg.Remote == nil {
						return nil
					}
					info, err := os.Lstat(j.path(name))
					if errors.Is(err, os.ErrNotExist) {
						return nil
					}
					if err != nil {
						return err
					}
					backlog++
					if stamp := info.ModTime().Unix(); oldest == 0 || stamp < oldest {
						oldest = stamp
						j.oldest.Store(oldest)
					}
				}
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case j.uploads <- name:
				return nil
			}
		}); err == nil {
			j.oldest.Store(oldest)
			j.backlog.Store(backlog)
		} else if ctx.Err() == nil {
			common.IncrementOperationalCounter("capture.scan_failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

var endOfExpiredDays = errors.New("end of expired capture dates")

// SweepRemote uses ordered S3 keys, paging only through expired days.
// Storage adapters without an ordered visitor are traversed completely.
func SweepRemote(ctx context.Context, dst storage.ObjectStorage, days int, now time.Time) (int, error) {
	if dst == nil || days <= 0 {
		return 0, nil
	}
	cutover, err := retentionCutover()
	if err != nil {
		return 0, err
	}
	shortEnd := now.UTC().AddDate(0, 0, 1-min(days, packRetention)).Format(time.DateOnly)
	legacyEnd := now.UTC().AddDate(0, 0, -days).Format(time.DateOnly)
	total, err := sweepWindow(ctx, dst, packPrefix, "", shortEnd)
	if err != nil {
		return total, err
	}
	removed, err := sweepWindow(ctx, dst, inputPrefix, "", shortEnd)
	total += removed
	if err != nil {
		return total, err
	}
	if cutover != "" && cutover < shortEnd {
		if cutover <= legacyEnd {
			legacyEnd = shortEnd
		} else {
			n, err := sweepWindow(ctx, dst, prefix, cutover, shortEnd)
			total += n
			if err != nil {
				return total, err
			}
		}
	}
	n, err := sweepWindow(ctx, dst, prefix, "", legacyEnd)
	return total + n, err
}

type cursorVisitor interface {
	VisitPrefixAfter(context.Context, string, string, func(storage.ObjectInfo) error) error
}
type batchDeleter interface {
	DeleteBatch(context.Context, []string) error
}

// Expire only UTC partitions in the half-open interval [from,until).
// The server-side cursor is an optimization, not authorization to delete.
func sweepWindow(ctx context.Context, dst storage.ObjectStorage, root, from, until string) (int, error) {
	var pending []string
	count := 0
	remove := func() error {
		if len(pending) == 0 {
			return nil
		}
		if batch, ok := dst.(batchDeleter); ok {
			if err := batch.DeleteBatch(ctx, pending); err != nil {
				return err
			}
			count += len(pending)
		} else {
			for _, key := range pending {
				if err := dst.Delete(ctx, key); err != nil {
					return err
				}
				count++
			}
		}
		pending = pending[:0]
		return nil
	}
	_, ordered := dst.(visitor)
	collect := func(o storage.ObjectInfo) error {
		name, ok := strings.CutPrefix(o.Key, root)
		if !ok {
			return nil
		}
		day, _, ok := strings.Cut(name, "/")
		if !ok || day < from {
			return nil
		}
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			return nil
		}
		if day >= until {
			if ordered {
				return endOfExpiredDays
			}
			return nil
		}
		if root == inputPrefix && !validInputName(name) {
			return nil
		}
		if root == packPrefix && !validPackName(name) {
			return nil
		}
		pending = append(pending, o.Key)
		if len(pending) == 500 {
			return remove()
		}
		return nil
	}
	var err error
	if cursor, ok := dst.(cursorVisitor); ok && from != "" {
		err = cursor.VisitPrefixAfter(ctx, root, root+from+"/", collect)
	} else {
		err = visit(ctx, dst, root, collect)
	}
	if err != nil && !errors.Is(err, endOfExpiredDays) {
		return count, err
	}
	err = remove()
	return count, err
}

// Parts enumerates only the exact authenticated request prefix, including
// recovery attempts owned by workers. Never accepts an object key as input.
func (j *Journal) Parts(ctx context.Context, r Ref) ([]int, error) {
	key := r.key()
	if !j.Allows(r) || j.deleted(key) || j.expired(key, time.Now()) {
		return nil, nil
	}
	if gone, err := j.remoteDeleted(ctx, key); gone || err != nil {
		return nil, err
	}
	found := map[int]struct{}{}
	observe := func(name string) error {
		suffix, ok := strings.CutPrefix(name, key+".")
		if !ok {
			return nil
		}
		raw, kind, ok := strings.Cut(suffix, ".")
		if !ok || len(raw) != 6 || kind != "ready" && kind != "open" {
			return nil
		}
		part, err := strconv.Atoi(raw)
		if err != nil || part < 0 {
			return nil
		}
		found[part] = struct{}{}
		if len(found) > 4096 {
			return ErrFull
		}
		return nil
	}
	if j.packs != nil {
		if err := j.packs.requestNames(ctx, key+".", observe); err != nil {
			return nil, err
		}
	}
	local, err := filepath.Glob(j.path(key + ".*"))
	if err != nil {
		return nil, err
	}
	for _, path := range local {
		rel, err := filepath.Rel(j.cfg.Dir, path)
		if err != nil {
			return nil, err
		}
		if err = observe(filepath.ToSlash(rel)); err != nil {
			return nil, err
		}
	}
	if j.cfg.Remote != nil {
		if err := visit(ctx, j.cfg.Remote, prefix+key+".", func(item storage.ObjectInfo) error {
			return observe(strings.TrimPrefix(item.Key, prefix))
		}); err != nil {
			return nil, err
		}
	}
	parts := make([]int, 0, len(found))
	for i := range found {
		parts = append(parts, i)
	}
	slices.Sort(parts)
	return parts, nil
}
