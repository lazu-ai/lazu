package capture

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/storage"
)

type indexSpan struct {
	Offset int64 `json:"o"`
	Size   int   `json:"n"`
}
type packRoot struct {
	Version int         `json:"version"`
	Items   int         `json:"items"`
	DataEnd int64       `json:"end"`
	Pages   []indexSpan `json:"pages"`
}

// walkIndex supports legacy single-page tables and authenticated paged roots.
// The visitor consumes one complete group of data pages at a time.
func (p *packStore) walkIndex(ctx context.Context, name string, n int64, remoteOnly bool, visit func([]location) error) (int, int64, error) {
	if n <= 4 {
		return 0, 0, ErrInvalid
	}
	tail, err := p.rangeBytes(ctx, pageKey{name, n - 4, 4}, remoteOnly)
	if err != nil {
		return 0, 0, err
	}
	size := int(binary.BigEndian.Uint32(tail))
	off := n - int64(size) - 4
	if off <= 0 {
		return 0, 0, ErrInvalid
	}
	read := func(offset int64, length int) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sealed, e := p.rangeBytes(ctx, pageKey{name, offset, length}, remoteOnly)
		if e != nil {
			return nil, e
		}
		return p.openPage(name, offset, sealed, maxFooter)
	}
	raw, err := read(off, size)
	if err != nil {
		return 0, 0, err
	}
	var pos int64
	count := 0
	consume := func(data []byte) error {
		var items []location
		if json.Unmarshal(data, &items) != nil || len(items) == 0 {
			return ErrInvalid
		}
		var last location
		for i, l := range items {
			if len(l.Proof) != 16 || !strings.HasPrefix(l.ID, name[:11]) || l.Off < 0 || l.Size <= 0 || l.Size > maxFrame+1<<20 {
				return ErrInvalid
			}
			if l.Off == pos {
				pos += int64(l.Size)
			} else if i == 0 || last.Off != l.Off || last.Size != l.Size {
				return ErrInvalid
			}
			last = l
		}
		count += len(items)
		return visit(items)
	}
	if len(raw) > 0 && raw[0] == '[' {
		if err = consume(raw); err != nil {
			return 0, 0, err
		}
		if pos != off {
			return 0, 0, ErrInvalid
		}
		return count, off, nil
	}
	var root packRoot
	if json.Unmarshal(raw, &root) != nil || root.Version != 3 || root.Items <= 0 || root.DataEnd <= 0 || root.DataEnd >= off || len(root.Pages) < 2 || len(root.Pages) > 2048 {
		return 0, 0, ErrInvalid
	}
	next := root.DataEnd
	for _, span := range root.Pages {
		if span.Offset != next || span.Size <= 0 || int64(span.Size) > off-next {
			return 0, 0, ErrInvalid
		}
		data, e := read(next, span.Size)
		if e != nil {
			return 0, 0, e
		}
		if e = consume(data); e != nil {
			return 0, 0, e
		}
		next += int64(span.Size)
	}
	if next != off || pos != root.DataEnd || count != root.Items {
		return 0, 0, ErrInvalid
	}
	return count, root.DataEnd, nil
}

func (p *packStore) checkSource(ctx context.Context, v packFile, f *os.File) ([]byte, string, error) {
	st, err := f.Stat()
	if err != nil || st.Size() != v.size {
		return nil, "", ErrInvalid
	}
	sha, md := sha256.New(), md5.New()
	source := io.TeeReader(f, io.MultiWriter(sha, md))
	count, off, err := p.walkIndex(ctx, v.name, v.size, false, func(locs []location) error {
		for len(locs) > 0 {
			if err = ctx.Err(); err != nil {
				return err
			}
			first := locs[0]
			page := make([]byte, first.Size)
			if _, err = io.ReadFull(source, page); err != nil {
				return err
			}
			plain, err := p.openPage(v.name, first.Off, page, maxFrame)
			if err != nil {
				return err
			}
			records := map[string][16]byte{}
			for len(locs) > 0 && locs[0].Off == first.Off {
				records[locs[0].ID] = [16]byte(locs[0].Proof)
				locs = locs[1:]
			}
			err = decodePage(plain, func(b block) error {
				if proof, ok := records[b.id]; !ok || proof != b.proof {
					return ErrInvalid
				}
				delete(records, b.id)
				return nil
			})
			if err != nil || len(records) != 0 {
				return ErrInvalid
			}
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if count != v.count {
		return nil, "", ErrInvalid
	}
	if n, err := io.Copy(io.Discard, source); err != nil || n != v.size-off {
		return nil, "", ErrInvalid
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	return sha.Sum(nil), base64.StdEncoding.EncodeToString(md.Sum(nil)), nil
}

func (p *packStore) upload(ctx context.Context, v packFile) error {
	dst := p.j.cfg.Remote
	create, ok := dst.(creator)
	if !ok {
		return ErrUnavailable
	}
	f, err := os.Open(p.path(v.name))
	if err != nil {
		return err
	}
	defer f.Close()
	sha, md, err := p.checkSource(ctx, v, f)
	if err != nil {
		return err
	}
	key := packPrefix + v.name
	// CreateArchive requires conditional creation, Content-MD5, and a signed
	// HEAD comparing length and SHA-256 even on a 412 retry.
	if err = create.CreateArchive(ctx, key, f, v.size, hex.EncodeToString(sha), md); err != nil {
		return err
	}
	// Verify the first upload, then one in a hundred. Never release a failed
	// sample. The next attempt checks the same immutable bytes.
	if v.number%100 == 1 {
		body, err := dst.Get(ctx, key)
		if err != nil {
			return err
		}
		actual := sha256.New()
		n, err := io.Copy(actual, io.LimitReader(body, v.size+1))
		if errors.Join(err, body.Close()) != nil || n != v.size || !bytes.Equal(actual.Sum(nil), sha) {
			return ErrInvalid
		}
		common.IncrementOperationalCounter("capture.pack.readback")
	}
	if _, err = p.db.ExecContext(ctx, "UPDATE volumes SET published=1 WHERE seq=? AND sealed>0", v.number); err != nil {
		return err
	}
	common.IncrementOperationalCounter("capture.pack.uploaded")
	common.AddOperationalCounter("capture.pack.upload_bytes", uint64(v.size))
	err = p.j.remove(f.Name())
	if err != nil {
		p.reconciledDay = ""
	}
	return err
}

// Committing a later pack is forbidden if an earlier dependency failed.
// Within each UTC day writes always append to exactly one unsealed pack.
// A worker crash after PUT but before commit simply repeats the same key.
func (p *packStore) publish(ctx context.Context) error {
	if p.j.cfg.Remote == nil {
		return nil
	}
	for {
		var v packFile
		err := p.db.QueryRowContext(ctx, "SELECT seq,name,bytes,items FROM volumes WHERE published=0 AND sealed>0 ORDER BY seq LIMIT 1").Scan(&v.number, &v.name, &v.size, &v.count)
		if err == nil || errors.Is(err, sql.ErrNoRows) {
			if e := p.publishInputs(ctx); e != nil {
				return e
			}
		}
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !validPackName(v.name) || p.expired(v.name, time.Now()) {
			return ErrInvalid
		}
		call, cancel := context.WithTimeout(ctx, 15*time.Minute)
		err = p.upload(call, v)
		cancel()
		if err != nil {
			return err
		}
	}
}

// Restore a lost local index using only encrypted remote footers. A shared
// volume marker prevents repeated listing on healthy restarts.
func (p *packStore) restore(ctx context.Context) error {
	remote := p.j.cfg.Remote
	if remote == nil {
		return nil
	}
	var done int
	if err := p.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM recovery").Scan(&done); err != nil || done > 0 {
		return err
	}
	if err := visit(ctx, remote, inputPrefix, func(o storage.ObjectInfo) error {
		name := strings.TrimPrefix(o.Key, inputPrefix)
		if !validInputName(name) || p.expired(name, time.Now()) {
			return nil
		}
		_, e := p.db.ExecContext(ctx, "INSERT OR IGNORE INTO inputs(name,published) VALUES(?,1)", name)
		return e
	}); err != nil {
		return err
	}
	if err := visit(ctx, remote, packPrefix, func(o storage.ObjectInfo) error {
		name := strings.TrimPrefix(o.Key, packPrefix)
		if !validPackName(name) || p.expired(name, time.Now()) {
			return nil
		}
		var known int
		if err := p.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM volumes WHERE name=?", name).Scan(&known); err != nil || known != 0 {
			return err
		}
		if o.Size == 0 {
			meta, err := remote.Head(ctx, o.Key)
			if err != nil {
				return err
			}
			o.Size = meta.ContentLength
		}
		// Stage opaque locations locally so no SQL write lock spans a remote read.
		tmp, err := os.CreateTemp(p.dir, ".reindex-*")
		if err != nil {
			return err
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		enc := json.NewEncoder(tmp)
		total, _, err := p.walkIndex(ctx, name, o.Size, true, func(page []location) error { return enc.Encode(page) })
		if err != nil {
			return err
		}
		if _, err = tmp.Seek(0, io.SeekStart); err != nil {
			return err
		}
		tx, err := p.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		res, err := tx.Exec("INSERT INTO volumes(day,name,created,bytes,items,sealed,published) VALUES(?,?,?,?,?,?,1)", name[:10], name, o.LastModified.Unix(), o.Size, total, max(1, o.LastModified.Unix()))
		if err != nil {
			return err
		}
		seq, err := res.LastInsertId()
		if err != nil {
			return err
		}
		stmt, err := tx.Prepare("INSERT OR IGNORE INTO entries VALUES(?,?,?,?,?)")
		if err != nil {
			return err
		}
		defer stmt.Close()
		decoder := json.NewDecoder(tmp)
		for remaining := total; remaining > 0; {
			var locs []location
			if err := decoder.Decode(&locs); err != nil {
				return err
			}
			if len(locs) == 0 || len(locs) > remaining {
				return ErrInvalid
			}
			remaining -= len(locs)
			for _, l := range locs {
				res, err := stmt.Exec(l.ID, l.Proof, seq, l.Off, l.Size)
				if err != nil {
					return err
				}
				if changed, _ := res.RowsAffected(); changed == 0 {
					var guard []byte
					if err := tx.QueryRow("SELECT proof FROM entries WHERE id=?", l.ID).Scan(&guard); err != nil || !bytes.Equal(guard, l.Proof) {
						return ErrInvalid
					}
				}
			}
		}
		return tx.Commit()
	}); err != nil {
		return err
	}
	_, err := p.db.ExecContext(ctx, "INSERT OR IGNORE INTO recovery VALUES(1)")
	return err
}

func (p *packStore) expire(ctx context.Context, now time.Time) error {
	cutoff := p.cutoff(now)
	for {
		var name string
		err := p.db.QueryRowContext(ctx, "SELECT name FROM inputs WHERE name<? ORDER BY name LIMIT 1", cutoff+"0").Scan(&name)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return err
		}
		if !validInputName(name) {
			return ErrInvalid
		}
		if _, e := os.Stat(p.path(name)); e == nil {
			if e = p.j.remove(p.path(name)); e != nil {
				return e
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
		if _, err = p.db.ExecContext(ctx, "DELETE FROM inputs WHERE name=?", name); err != nil {
			return err
		}
	}
	for {
		var seq int64
		var name string
		err := p.db.QueryRowContext(ctx, "SELECT seq,name FROM volumes WHERE day<=? ORDER BY day LIMIT 1", cutoff).Scan(&seq, &name)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !validPackName(name) {
			return ErrInvalid
		}
		if _, e := os.Stat(p.path(name)); e == nil {
			err = p.j.remove(p.path(name))
		} else if !errors.Is(e, os.ErrNotExist) {
			err = e
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		// Bound each write transaction. No network access under this lock.
		res, err := p.db.ExecContext(ctx, "DELETE FROM entries WHERE id IN (SELECT id FROM entries WHERE volume=? LIMIT 2048)", seq)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			if _, err = p.db.ExecContext(ctx, "DELETE FROM volumes WHERE seq=?", seq); err != nil {
				return err
			}
		}
	}
}

// API and jobs share a volume. Only the jobs process (or an all-in-one
// installation) runs the uploader. A second candidate cannot race publication.
func (p *packStore) maintain(ctx context.Context, now time.Time) error {
	owner, err := os.OpenFile(filepath.Join(p.dir, "owner"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer owner.Close()
	if locked, err := common.LockCapture(owner); !locked || err != nil {
		return err
	}
	if err = p.expire(ctx, now); err != nil {
		return err
	}
	if err = p.sealDue(ctx, now); err != nil {
		return err
	}
	if err = p.restore(ctx); err != nil {
		return err
	}
	day := now.UTC().Format(time.DateOnly)
	if p.reconciledDay != day {
		if err = p.reconcile(ctx, now); err != nil {
			return err
		}
		p.reconciledDay = day
	}
	return p.publish(ctx)
}

func (p *packStore) run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	retry := time.Time{}
	delay := 5 * time.Second
	for {
		now := time.Now()
		if now.After(retry) {
			if err := p.maintain(ctx, now); err != nil && ctx.Err() == nil {
				common.IncrementOperationalCounter("capture.upload_failed")
				reportPackFailure("maintenance", err, "")
				retry = time.Now().Add(delay)
				delay = min(time.Minute, delay*2)
			} else {
				delay = 5 * time.Second
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Reconcile the rare crash after committing publication but before unlink.
// Never discard an unindexed, unexpired pack. A catalog loss is different
// from a failed upload and may require the operator's volume backup.
func (p *packStore) reconcile(ctx context.Context, now time.Time) error {
	cutoff := p.cutoff(now)
	days, err := os.ReadDir(p.dir)
	if err != nil {
		return err
	}
	for _, d := range days {
		if d.Type().IsRegular() && (strings.HasPrefix(d.Name(), ".input-") || strings.HasPrefix(d.Name(), ".reindex-")) {
			if info, e := d.Info(); e == nil && now.Sub(info.ModTime()) > 48*time.Hour {
				if e = p.j.remove(p.path(d.Name())); e != nil {
					return e
				}
			}
		}
		if !d.IsDir() {
			continue
		}
		if _, err := time.Parse(time.DateOnly, d.Name()); err != nil {
			continue
		}
		files, err := os.ReadDir(p.path(d.Name()))
		if err != nil {
			return err
		}
		for _, file := range files {
			name := d.Name() + "/" + file.Name()
			if file.IsDir() && len(file.Name()) == 2 {
				shards, e := os.ReadDir(p.path(name))
				if e != nil {
					return e
				}
				for _, item := range shards {
					path := name + "/" + item.Name()
					if !item.Type().IsRegular() || !validInputName(path) {
						continue
					}
					if d.Name() > cutoff {
						var published int
						e = p.db.QueryRowContext(ctx, "SELECT published FROM inputs WHERE name=?", path).Scan(&published)
						if errors.Is(e, sql.ErrNoRows) {
							common.IncrementOperationalCounter("capture.input.orphan")
							continue
						}
						if e != nil {
							return e
						}
						if published == 0 {
							continue
						}
					}
					if e = p.j.remove(p.path(path)); e != nil {
						return e
					}
				}
				continue
			}
			if !file.Type().IsRegular() || !validPackName(name) {
				continue
			}
			if d.Name() > cutoff {
				var published int
				err = p.db.QueryRowContext(ctx, "SELECT published FROM volumes WHERE name=?", name).Scan(&published)
				if errors.Is(err, sql.ErrNoRows) {
					// Initial appends create a file before committing the row.
					info, e := file.Info()
					if e == nil && now.Sub(info.ModTime()) > 15*time.Minute {
						common.IncrementOperationalCounter("capture.pack.orphan")
					}
					continue
				}
				if err != nil {
					return err
				}
				if published == 0 {
					continue
				}
			}
			if err = p.j.remove(p.path(name)); err != nil {
				return err
			}
		}
	}
	return nil
}
