package capture

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
)

const inputPrefix = "media/inputs/"

// Each file is a sequence of authenticated chunks. The scoped content ID
// includes the complete plaintext. A pack only contains its ordered reference.
type inputWriter struct {
	f    *os.File
	id   hash.Hash
	size int64
}

func inputName(day, ref string) string {
	return day + "/" + ref[:2] + "/" + ref[2:] + ".bin"
}
func validInputName(name string) bool {
	if len(name) != 80 || name[10] != '/' || name[13] != '/' || !strings.HasSuffix(name, ".bin") {
		return false
	}
	_, err := time.Parse(time.DateOnly, name[:10])
	_, e := hex.DecodeString(name[11:13] + name[14:76])
	return err == nil && e == nil
}

func (r *recordBuilder) stageInput(b *bodyBuilder, data []byte) error {
	if b.media == nil {
		f, err := os.CreateTemp(r.p.dir, ".input-*")
		if err != nil {
			return err
		}
		b.media = &inputWriter{f: f, id: hmac.New(sha256.New, r.scope)}
	}
	w := b.media
	w.id.Write(data)
	page := r.p.sealPage("input", w.size, data)
	raw := binary.BigEndian.AppendUint32(nil, uint32(len(page)))
	raw = append(raw, page...)
	if err := r.p.grow(w.f, w.size, raw); err != nil {
		return err
	}
	w.size += int64(len(raw))
	return nil
}

func (r *recordBuilder) finishInput(b *bodyBuilder) error {
	w := b.media
	if w == nil {
		return nil
	}
	if len(b.recipe.Refs) >= maxRefs {
		return ErrFull
	}
	ref := hex.EncodeToString(w.id.Sum(nil))
	name := inputName(r.day, ref)
	if !validInputName(name) {
		return ErrInvalid
	}
	p := r.p
	path := p.path(name)
	if err := w.f.Sync(); err != nil {
		return err
	}
	if err := w.f.Close(); err != nil {
		return err
	}
	tx, err := p.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec("INSERT OR IGNORE INTO inputs(name,bytes) VALUES(?,?)", name, w.size)
	if err != nil {
		return err
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 1 {
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err = os.Rename(w.f.Name(), path); err != nil {
			return err
		}
		if err = syncDir(filepath.Dir(path)); err != nil {
			return err
		}
		if err = syncDir(p.dir); err != nil {
			return err
		}
		if err = syncDir(filepath.Dir(filepath.Dir(path))); err != nil {
			return err
		}
	} else {
		if err = p.j.remove(w.f.Name()); err != nil {
			return err
		}
		common.IncrementOperationalCounter("capture.input.dedup")
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	b.media = nil
	b.recipe.Refs = append(b.recipe.Refs, "a"+ref)
	return nil
}

func inputMedia(data []byte) bool {
	kind := http.DetectContentType(data)
	return strings.HasPrefix(kind, "image/") || strings.HasPrefix(kind, "audio/") || strings.HasPrefix(kind, "video/") || kind == "application/pdf"
}

func (p *packStore) readInput(ctx context.Context, day, ref string, scope []byte, emit func([]byte) error) error {
	if len(ref) != 64 {
		return ErrInvalid
	}
	name := inputName(day, ref)
	if !validInputName(name) {
		return ErrInvalid
	}
	var src io.ReadCloser
	f, err := os.Open(p.path(name))
	if err == nil {
		src = f
	} else if errors.Is(err, os.ErrNotExist) && p.j.cfg.Remote != nil {
		src, err = p.j.cfg.Remote.Get(ctx, inputPrefix+name)
	}
	if err != nil {
		return err
	}
	defer src.Close()
	h := hmac.New(sha256.New, scope)
	var off, total int64
	for {
		if err = ctx.Err(); err != nil {
			return err
		}
		var header [4]byte
		_, err = io.ReadFull(src, header[:])
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		n := binary.BigEndian.Uint32(header[:])
		if n == 0 || n > maxFrame {
			return ErrInvalid
		}
		sealed := make([]byte, n)
		if _, err = io.ReadFull(src, sealed); err != nil {
			return err
		}
		data, e := p.openPage("input", off, sealed, dataBlock)
		if e != nil || len(data) == 0 {
			return ErrInvalid
		}
		off += int64(n) + 4
		total += int64(len(data))
		if total > p.j.cfg.MaxBytes {
			return ErrFull
		}
		h.Write(data)
		if err = emit(data); err != nil {
			return err
		}
	}
	if total == 0 || hex.EncodeToString(h.Sum(nil)) != ref {
		return ErrInvalid
	}
	return nil
}

// Poll the oldest durable queue row. Never hold a database lock over S3.
func (p *packStore) publishInputs(ctx context.Context) error {
	// Snapshot after selecting the sealed volume. Later arrivals belong
	// to a future volume and must not starve this publication.
	var high int64
	if err := p.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM inputs").Scan(&high); err != nil {
		return err
	}
	dst, ok := p.j.cfg.Remote.(creator)
	for {
		var name string
		var expected int64
		err := p.db.QueryRowContext(ctx, "SELECT name,bytes FROM inputs WHERE published=0 AND seq<=? ORDER BY seq LIMIT 1", high).Scan(&name, &expected)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !ok {
			return ErrUnavailable
		}
		if !validInputName(name) {
			return ErrInvalid
		}
		f, err := os.Open(p.path(name))
		if err != nil {
			return err
		}
		sha, md, plain := sha256.New(), md5.New(), sha256.New()
		n, err := p.checkInput(ctx, f, io.MultiWriter(sha, md), plain)
		if err == nil && n != expected {
			err = ErrInvalid
		}
		if err == nil {
			_, err = f.Seek(0, io.SeekStart)
		}
		if err == nil {
			call, cancel := context.WithTimeout(ctx, 15*time.Minute)
			err = dst.CreateArchive(call, inputPrefix+name, f, n, hex.EncodeToString(sha.Sum(nil)), base64.StdEncoding.EncodeToString(md.Sum(nil)))
			// A catalog rebuild may race a fresh write with a different
			// nonce. Accept only a byte-equivalent authenticated remote file.
			if err != nil && call.Err() == nil {
				if remote, e := p.j.cfg.Remote.Get(call, inputPrefix+name); e == nil {
					got := sha256.New()
					_, e = p.checkInput(call, remote, io.Discard, got)
					remote.Close()
					if e == nil && hmac.Equal(got.Sum(nil), plain.Sum(nil)) {
						err = nil
					}
				}
			}
			cancel()
		}
		f.Close()
		if err != nil {
			return err
		}
		if _, err = p.db.ExecContext(ctx, "UPDATE inputs SET published=1 WHERE name=?", name); err != nil {
			return err
		}
		if err = p.j.remove(f.Name()); err != nil {
			return err
		}
		common.IncrementOperationalCounter("capture.input.uploaded")
	}
}

// Verify the encrypted frames before publication, including ordering and total size.
func (p *packStore) checkInput(ctx context.Context, f io.Reader, dest, plain io.Writer) (int64, error) {
	stream := io.TeeReader(f, dest)
	var off int64
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		var header [4]byte
		_, err := io.ReadFull(stream, header[:])
		if err == io.EOF && off > 0 {
			return off, nil
		}
		if err != nil {
			return 0, err
		}
		n := binary.BigEndian.Uint32(header[:])
		if n == 0 || n > maxFrame {
			return 0, ErrInvalid
		}
		raw := make([]byte, n)
		if _, err = io.ReadFull(stream, raw); err != nil {
			return 0, err
		}
		data, err := p.openPage("input", off, raw, dataBlock)
		if err != nil {
			return 0, err
		}
		plain.Write(data)
		off += 4 + int64(n)
		if off > p.j.cfg.DiskBytes {
			return 0, ErrFull
		}
	}
}
