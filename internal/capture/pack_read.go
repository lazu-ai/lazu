package capture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/lazu-ai/lazu/internal/storage"
)

type pageKey struct {
	name string
	off  int64
	size int
}
type packedRead struct {
	p        *packStore
	rec      packedRecord
	pages    map[string]pageKey
	cached   pageKey
	page     map[string]block
	previous pageKey
	prior    map[string]block
}

func (p *packStore) cutoff(now time.Time) string {
	return now.UTC().AddDate(0, 0, -min(packRetention, p.j.cfg.KeepDays)).Format(time.DateOnly)
}

func (p *packStore) expired(name string, now time.Time) bool {
	day, _, ok := strings.Cut(name, "/")
	return !ok || day <= p.cutoff(now)
}

func (p *packStore) rangeBytes(ctx context.Context, k pageKey, remoteOnly bool) ([]byte, error) {
	if k.off < 0 || k.size <= 0 || k.size > maxFooter+(1<<20) || !validPackName(k.name) {
		return nil, ErrInvalid
	}
	if !remoteOnly {
		f, err := os.Open(p.path(k.name))
		if err == nil {
			defer f.Close()
			raw := make([]byte, k.size)
			_, err = f.ReadAt(raw, k.off)
			return raw, err
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	var err error
	dst := p.j.cfg.Remote
	if dst == nil {
		return nil, ErrUnavailable
	}
	var src io.ReadCloser
	if ranged, ok := dst.(storage.ObjectRangeStorage); ok {
		src, err = ranged.GetRange(ctx, packPrefix+k.name, k.off, k.off+int64(k.size)-1)
	} else {
		src, err = dst.Get(ctx, packPrefix+k.name)
		if err == nil {
			if _, err = io.CopyN(io.Discard, src, k.off); err != nil {
				src.Close()
				return nil, err
			}
		}
	}
	if err != nil {
		return nil, err
	}
	defer src.Close()
	raw := make([]byte, k.size)
	_, err = io.ReadFull(src, raw)
	return raw, err
}

func validPackName(name string) bool {
	day, id, ok := strings.Cut(name, "/")
	if !ok || len(id) != 37 || !strings.HasSuffix(id, ".pack") {
		return false
	}
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return false
	}
	_, err := hex.DecodeString(id[:32])
	return err == nil
}

func (rd *packedRead) block(ctx context.Context, id string) (block, error) {
	key, ok := rd.pages[id]
	if !ok {
		return block{}, ErrInvalid
	}
	if key == rd.previous {
		rd.previous, rd.cached = rd.cached, rd.previous
		rd.prior, rd.page = rd.page, rd.prior
	}
	if key != rd.cached {
		raw, err := rd.p.rangeBytes(ctx, key, false)
		if err != nil {
			return block{}, err
		}
		data, err := rd.p.openPage(key.name, key.off, raw, maxFrame)
		if err != nil {
			return block{}, err
		}
		page := make(map[string]block)
		if err = decodePage(data, func(b block) error {
			if _, dup := page[b.id]; dup {
				return ErrInvalid
			}
			page[b.id] = b
			return nil
		}); err != nil {
			return block{}, err
		}
		rd.previous, rd.prior = rd.cached, rd.page
		rd.cached = key
		rd.page = page
	}
	v, ok := rd.page[id]
	if !ok {
		return block{}, ErrInvalid
	}
	return v, nil
}

func (p *packStore) resolve(ctx context.Context, r Ref) (Manifest, bool, error) {
	id := r.name()
	if p.expired(id, time.Now()) {
		return Manifest{}, false, nil
	}
	if !p.j.Allows(r) {
		return Manifest{Ref: r, State: "excluded"}, true, nil
	}
	if p.j.deleted(r.key()) {
		return Manifest{Ref: r, State: "deleted"}, true, nil
	}
	var k pageKey
	var published int
	err := p.db.QueryRowContext(ctx, `SELECT v.name,e.off,e.sz,v.published FROM entries e JOIN volumes v ON e.volume=v.seq WHERE e.id=?`, id).Scan(&k.name, &k.off, &k.size, &published)
	if errors.Is(err, sql.ErrNoRows) {
		return Manifest{}, false, nil
	}
	if err != nil {
		return Manifest{}, true, err
	}
	gone, err := p.j.remoteDeleted(ctx, r.key())
	if err != nil {
		return Manifest{}, true, err
	}
	if gone {
		return Manifest{Ref: r, State: "deleted"}, true, nil
	}
	state := "local"
	if published != 0 {
		state = "verified"
	}
	rd := &packedRead{p: p, pages: map[string]pageKey{id: k}}
	b, err := rd.block(ctx, id)
	if err != nil {
		return Manifest{}, true, err
	}
	rec := &rd.rec
	if json.Unmarshal(b.data, rec) != nil || rec.Version != 2 || rec.Ref.name() != id || len(rec.Bodies) != len(rec.Content) || len(rec.Content) > maxStreams {
		return Manifest{}, true, ErrInvalid
	}
	inputs := make(map[string]struct{})
	ids := make(map[string]struct{})
	for i, part := range rec.Content {
		body := rec.Bodies[i]
		if body.Bytes < 0 || body.Bytes > p.j.cfg.MaxBytes || len(part.Refs) > maxRefs {
			return Manifest{}, true, ErrInvalid
		}
		if a := part.Alias; a != nil {
			if *a < 0 || *a >= i || rec.Content[*a].Alias != nil || body.Digest != rec.Bodies[*a].Digest || body.Bytes != rec.Bodies[*a].Bytes {
				return Manifest{}, true, ErrInvalid
			}
			continue
		}
		for _, ref := range part.Refs {
			if len(ref) < 1 {
				return Manifest{}, true, ErrInvalid
			}
			if ref[0] == '=' {
				continue
			}
			if ref[0] == 'a' && len(ref) == 65 && validInputName(inputName(id[:10], ref[1:])) {
				inputs[inputName(id[:10], ref[1:])] = struct{}{}
				continue
			}
			if len(ref) != 23 || !strings.ContainsRune("rmtb", rune(ref[0])) {
				return Manifest{}, true, ErrInvalid
			}
			ids[id[:10]+"/b/"+ref[1:]] = struct{}{}
		}
	}
	// Resolve every dependency before reporting a manifest as usable.
	args := make([]any, 0, 400)
	load := func() error {
		if len(args) == 0 {
			return nil
		}
		rows, err := p.db.QueryContext(ctx, "SELECT e.id,v.name,e.off,e.sz,v.published FROM entries e JOIN volumes v ON v.seq=e.volume WHERE e.id IN ("+strings.Repeat("?,", len(args)-1)+"?)", args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			var name string
			var page pageKey
			var ready int
			if err := rows.Scan(&name, &page.name, &page.off, &page.size, &ready); err != nil {
				return err
			}
			if ready == 0 && published != 0 {
				return ErrInvalid
			}
			rd.pages[name] = page
			n++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if n != len(args) {
			return ErrInvalid
		}
		args = args[:0]
		return nil
	}
	left := len(inputs)
	for key := range inputs {
		left--
		args = append(args, key)
		if len(args) < cap(args) && left > 0 {
			continue
		}
		var count, ready int
		if err := p.db.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(MIN(published),0) FROM inputs WHERE name IN ("+strings.Repeat("?,", len(args)-1)+"?)", args...).Scan(&count, &ready); err != nil {
			return Manifest{}, true, err
		}
		if count != len(args) || published != 0 && ready == 0 {
			return Manifest{}, true, ErrInvalid
		}
		args = args[:0]
	}
	for key := range ids {
		args = append(args, key)
		if len(args) == cap(args) {
			if err := load(); err != nil {
				return Manifest{}, true, err
			}
		}
	}
	if err := load(); err != nil {
		return Manifest{}, true, err
	}
	if p.j.deleted(r.key()) {
		return Manifest{Ref: r, State: "deleted"}, true, nil
	}
	m := rec.Manifest
	m.State = state
	if m.Missing {
		m.State = "missing"
	}
	m.packed = rd
	return m, true, nil
}

// ExportManifest reuses the authenticated lookup from a single audited
// operation. V1 still verifies the independent frame stream on export.
func (j *Journal) ExportManifest(ctx context.Context, m Manifest, index int, w io.Writer) error {
	rd := m.packed
	if rd == nil {
		return j.Export(ctx, m.Ref, index, w)
	}
	if rd.p != j.packs {
		return ErrInvalid
	}
	select {
	case j.reads <- struct{}{}:
		defer func() { <-j.reads }()
	default:
		return ErrFull
	}
	return rd.export(ctx, index, w)
}

func (rd *packedRead) export(ctx context.Context, index int, w io.Writer) error {
	rec := rd.rec
	if index < 0 || index >= len(rec.Content) {
		return ErrUnavailable
	}
	ref := rec.Ref
	if !rd.p.j.Allows(ref) || rd.p.expired(ref.name(), time.Now()) || rd.p.j.deleted(ref.key()) {
		return ErrGone
	}
	recipe := rec.Content[index]
	if a := recipe.Alias; a != nil {
		recipe = rec.Content[*a]
	}
	sum := sha256.New()
	scope := rd.p.scope(ref)
	key := ref.key()
	day := key[:10]
	remaining := rec.Bodies[index].Bytes
	buffer := make([]byte, 0, 64<<10)
	flush := func(v []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if rd.p.j.deleted(key) {
			return ErrGone
		}
		n, err := w.Write(v)
		if err == nil && n != len(v) {
			err = io.ErrShortWrite
		}
		return err
	}
	for _, part := range recipe.Refs {
		var data []byte
		if part[0] == 'a' {
			if len(buffer) > 0 {
				if err := flush(buffer); err != nil {
					return err
				}
				buffer = buffer[:0]
			}
			err := rd.p.readInput(ctx, day, part[1:], scope, func(raw []byte) error {
				encoded := base64.StdEncoding.AppendEncode(nil, raw)
				remaining -= int64(len(encoded))
				if remaining < 0 {
					return ErrInvalid
				}
				_, _ = sum.Write(encoded)
				return flush(encoded)
			})
			if err != nil {
				return err
			}
			continue
		}
		if part[0] == '=' {
			data = []byte(part[1:])
		} else {
			b, err := rd.block(ctx, day+"/b/"+part[1:])
			if err != nil {
				return err
			}
			want := contentBlock(scope, day, b.data)
			if want.id != b.id || want.proof != b.proof {
				return ErrInvalid
			}
			data = b.data
			if part[0] == 'b' {
				data = base64.StdEncoding.AppendEncode(nil, b.data)
			}
		}
		remaining -= int64(len(data))
		if remaining < 0 {
			return ErrInvalid
		}
		_, _ = sum.Write(data)
		if len(buffer)+len(data) > cap(buffer) {
			if len(buffer) > 0 {
				if err := flush(buffer); err != nil {
					return err
				}
			}
			buffer = buffer[:0]
			if len(data) > cap(buffer) {
				if err := flush(data); err != nil {
					return err
				}
				continue
			}
		}
		buffer = append(buffer, data...)
	}
	digest, err := hex.DecodeString(rec.Bodies[index].Digest)
	if remaining != 0 || err != nil || !bytes.Equal(sum.Sum(nil), digest) {
		return ErrInvalid
	}
	if len(buffer) > 0 {
		return flush(buffer)
	}
	return nil
}

func (p *packStore) requestNames(ctx context.Context, key string, fn func(string) error) error {
	rows, err := p.db.QueryContext(ctx, "SELECT id FROM entries WHERE id>=? AND id<? LIMIT 4097", key, key+"~")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		if strings.HasPrefix(id, key) && !p.expired(id, time.Now()) {
			if err = fn(id + ".ready"); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}
