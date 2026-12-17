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

// An authenticated table of contents occupies the final page of each pack.
func (p *packStore) footer(ctx context.Context, name string, n int64, remoteOnly bool) ([]location, int64, error) {
	if n <= 4 {
		return nil, 0, ErrInvalid
	}
	tail, err := p.rangeBytes(ctx, pageKey{name, n - 4, 4}, remoteOnly)
	if err != nil {
		return nil, 0, err
	}
	size := int(binary.BigEndian.Uint32(tail))
	off := n - int64(size) - 4
	if off <= 0 || size <= 0 || size > maxFooter+1<<20 {
		return nil, 0, ErrInvalid
	}
	sealed, err := p.rangeBytes(ctx, pageKey{name, off, size}, remoteOnly)
	if err != nil {
		return nil, 0, err
	}
	raw, err := p.openPage(name, off, sealed, maxFooter)
	if err != nil {
		return nil, 0, err
	}
	var items []location
	if json.Unmarshal(raw, &items) != nil || len(items) == 0 {
		return nil, 0, ErrInvalid
	}
	var pos int64
	var last location
	for _, l := range items {
		if len(l.Proof) != 16 || !strings.HasPrefix(l.ID, name[:11]) || l.Off < 0 || l.Size <= 0 || l.Size > maxFrame+1<<20 {
			return nil, 0, ErrInvalid
		}
		if l.Off == pos {
			pos += int64(l.Size)
		} else if last.Off != l.Off || last.Size != l.Size {
			return nil, 0, ErrInvalid
		}
		last = l
	}
	if pos != off {
		return nil, 0, ErrInvalid
	}
	return items, off, nil
}

func (p *packStore) checkSource(ctx context.Context, v packFile, f *os.File) ([]byte, string, error) {
	st, err := f.Stat()
	if err != nil || st.Size() != v.size {
		return nil, "", ErrInvalid
	}
	locs, off, err := p.footer(ctx, v.name, v.size, false)
	if err != nil || len(locs) != v.count {
		return nil, "", ErrInvalid
	}
	sha, md := sha256.New(), md5.New()
	source := io.TeeReader(f, io.MultiWriter(sha, md))
	for len(locs) > 0 {
		if err = ctx.Err(); err != nil {
			return nil, "", err
		}
		first := locs[0]
		page := make([]byte, first.Size)
		if _, err = io.ReadFull(source, page); err != nil {
			return nil, "", err
		}
		plain, err := p.openPage(v.name, first.Off, page, maxFrame)
		if err != nil {
			return nil, "", err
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
			return nil, "", ErrInvalid
		}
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
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !validPackName(v.name) || p.expired(v.name, time.Now()) {
			return ErrInvalid
		}
		call, cancel := context.WithTimeout(ctx, 5*time.Minute)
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
		locs, _, err := p.footer(ctx, name, o.Size, true)
		if err != nil {
			return err
		}
		tx, err := p.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		res, err := tx.Exec("INSERT INTO volumes(day,name,created,bytes,items,sealed,published) VALUES(?,?,?,?,?,?,1)", name[:10], name, o.LastModified.Unix(), o.Size, len(locs), max(1, o.LastModified.Unix()))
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
	for {
		now := time.Now()
		if now.After(retry) {
			if err := p.maintain(ctx, now); err != nil && ctx.Err() == nil {
				common.IncrementOperationalCounter("capture.upload_failed")
				retry = time.Now().Add(time.Minute)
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
			if !file.Type().IsRegular() || !validPackName(name) {
				continue
			}
			if d.Name() > cutoff {
				var published int
				err = p.db.QueryRowContext(ctx, "SELECT published FROM volumes WHERE name=?", name).Scan(&published)
				if errors.Is(err, sql.ErrNoRows) {
					// Initial appends create a file before committing the row.
					info, e := file.Info()
					if e == nil && now.Sub(info.ModTime()) > p.age {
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
