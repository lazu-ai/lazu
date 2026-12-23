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
	"sync"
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

// The unique index is also the deduplication cache. A WAL reader can
// reuse a committed reference while another session owns the writer.
func (r *recordBuilder) knownInput(ref string) (bool, error) {
	var one int
	err := r.p.db.QueryRow("SELECT 1 FROM inputs WHERE name=?", inputName(r.day, ref)).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Most embedded inputs fit in one block. Check those before creating,
// encrypting and syncing a temporary file. Concurrent misses still go
// through INSERT OR IGNORE under the catalog write transaction.
func (r *recordBuilder) singleInput(b *bodyBuilder, data []byte) error {
	if len(b.recipe.Refs) >= maxRefs {
		return ErrFull
	}
	h := hmac.New(sha256.New, r.scope)
	h.Write(data)
	ref := hex.EncodeToString(h.Sum(nil))
	// Concurrent first sightings share the durable registration. The
	// leader owns its temporary file and appends its own recipe entry.
	registered := false
	_, err, _ := r.p.inputs.Do(inputName(r.day, ref), func() (any, error) {
		known, err := r.knownInput(ref)
		if err != nil || known {
			return nil, err
		}
		if err = r.stageInput(b, data); err != nil {
			return nil, err
		}
		registered = true
		return nil, r.finishInput(b)
	})
	if err != nil {
		return err
	}
	if !registered {
		common.IncrementOperationalCounter("capture.input.dedup")
		b.recipe.Refs = append(b.recipe.Refs, "a"+ref)
	}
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
	if w.size > dataBlock {
		known, err := r.knownInput(ref)
		if err != nil {
			return err
		}
		if known {
			if err = w.f.Close(); err != nil {
				return err
			}
			if err = p.j.remove(w.f.Name()); err != nil {
				return err
			}
			common.IncrementOperationalCounter("capture.input.dedup")
			b.recipe.Refs = append(b.recipe.Refs, "a"+ref)
			b.media = nil
			return nil
		}
	}
	if err := w.f.Sync(); err != nil {
		return err
	}
	if err := w.f.Close(); err != nil {
		return err
	}
	p.writer.Lock()
	defer p.writer.Unlock()
	tx, err := p.beginWrite()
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

// Snapshot the dependency boundary before uploading. Read bounded pages
// using pending_inputs, closing the cursor before disk and network I/O.
// A failed object remains pending and prevents dependent pack publication,
// but independent objects in this snapshot can still make progress.
func (p *packStore) publishInputs(ctx context.Context) error {
	var high, after int64
	if err := p.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq),0) FROM inputs").Scan(&high); err != nil {
		return err
	}
	dst, ok := p.j.cfg.Remote.(creator)
	type input struct {
		name string
		size int64
	}
	var first error
	// Rotate past an entirely failed page on the next attempt, but
	// revisit the skipped prefix before allowing any pack to publish.
	after = min(p.resumeInput, high)
	wrap := after
	for after < high || wrap > 0 {
		if after >= high {
			after, high, wrap = 0, wrap, 0
		}
		rows, err := p.db.QueryContext(ctx, "SELECT seq,name,bytes FROM inputs WHERE published=0 AND seq>? AND seq<=? ORDER BY seq LIMIT 64", after, high)
		if err != nil {
			return err
		}
		var page []input
		for rows.Next() {
			var v input
			if err = rows.Scan(&after, &v.name, &v.size); err != nil {
				rows.Close()
				return err
			}
			page = append(page, v)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if len(page) == 0 {
			after = high
			continue
		}
		if !ok {
			return ErrUnavailable
		}
		var wg sync.WaitGroup
		errs := make([]error, len(page))
		work := make(chan int, len(page))
		for i := range page {
			work <- i
		}
		close(work)
		for range min(4, len(page)) {
			wg.Go(func() {
				for i := range work {
					if ctx.Err() != nil {
						return
					}
					v := page[i]
					errs[i] = p.publishInput(ctx, dst, v.name, v.size)
				}
			})
		}
		wg.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		failed := 0
		for _, e := range errs {
			if e != nil {
				failed++
				if first == nil {
					first = e
				}
			}
		}
		if failed == len(page) {
			p.resumeInput = after
			return first
		}
	}
	p.resumeInput = 0
	return first
}

func (p *packStore) publishInput(ctx context.Context, dst creator, name string, expected int64) error {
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
	return nil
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
