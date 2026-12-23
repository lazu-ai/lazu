package capture

import (
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/glebarez/go-sqlite"
	"github.com/klauspost/compress/zstd"
	"github.com/lazu-ai/lazu/internal/common"
	"golang.org/x/sync/singleflight"
)

const (
	packDir       = ".packed"
	packPrefix    = "archive/exchanges/v2/"
	packTarget    = 128 << 20
	packAge       = 15 * time.Minute
	maxFrame      = 2 << 20
	maxItems      = 1 << 20
	indexBatch    = 4096
	maxFooter     = 24 << 20
	packRetention = 30
)

// The index contains opaque IDs and byte ranges only. A committed offset is
// always backed by synced file data. Writers take SQLite's immediate lock on
// this local volume only on the background path. No lock spans an upload.
type packStore struct {
	j                *Journal
	db               *sql.DB
	dir              string
	secret           []byte
	cipher           cipher.AEAD
	encoder          *zstd.Encoder
	decoder          *zstd.Decoder
	target           int64
	age              time.Duration
	inputs           singleflight.Group // one registration per scoped name in flight
	writer           sync.Mutex         // serialize local input registrations with pack appends
	writes           chan batch
	stop             sync.Once
	finished         chan struct{}
	indexBytes, free atomic.Int64
	backlog, since   atomic.Int64
	growth, resident atomic.Int64
	committing       atomic.Int64
	pressure         atomic.Bool
	resumeInput      int64  // next maintenance pass starts after a failed page
	reconciledDay    string // accessed only by the maintenance owner
}

type block struct {
	id    string
	proof [16]byte
	data  []byte
}
type batch struct {
	day    string
	blocks []block
	result chan error
}
type packFile struct {
	number  int64
	name    string
	size    int64
	count   int
	created int64
}
type location struct {
	ID    string `json:"i"`
	Proof []byte `json:"h"`
	Off   int64  `json:"o"`
	Size  int    `json:"n"`
}

func derive(key []byte, name string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = io.WriteString(mac, "exchange/v2/"+name)
	return mac.Sum(nil)
}

func newPackStore(j *Journal, key []byte) (*packStore, error) {
	// A relative file URI would parse the first directory as an authority.
	dir, err := filepath.Abs(j.path(packDir))
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return nil, ErrInvalid
	}
	secret := derive(key, "index")
	c, err := aes.NewCipher(derive(key, "frames"))
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(c)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.Join(dir, "catalog.db")}
	db, err := sql.Open("sqlite", u.String()+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)&_pragma=cache_size(-8192)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(3)
	ok := false
	defer func() {
		if !ok {
			_ = db.Close()
		}
	}()
	if _, err = db.Exec(`
        CREATE TABLE IF NOT EXISTS inputs(seq INTEGER PRIMARY KEY, name TEXT UNIQUE NOT NULL, published INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL DEFAULT (unixepoch()), bytes INTEGER NOT NULL DEFAULT 0);
        CREATE INDEX IF NOT EXISTS pending_inputs ON inputs(published,seq);
        CREATE TABLE IF NOT EXISTS volumes (
            seq INTEGER PRIMARY KEY AUTOINCREMENT, day TEXT NOT NULL, name TEXT UNIQUE NOT NULL,
            created INTEGER NOT NULL, bytes INTEGER NOT NULL DEFAULT 0, items INTEGER NOT NULL DEFAULT 0,
            sealed INTEGER NOT NULL DEFAULT 0, published INTEGER NOT NULL DEFAULT 0);
        CREATE UNIQUE INDEX IF NOT EXISTS one_writer ON volumes(day) WHERE sealed=0;
        CREATE INDEX IF NOT EXISTS pending_packs ON volumes(published,seq);
        CREATE TABLE IF NOT EXISTS entries (
            id TEXT PRIMARY KEY, proof BLOB NOT NULL, volume INTEGER NOT NULL, off INTEGER NOT NULL, sz INTEGER NOT NULL
        ) WITHOUT ROWID;
        CREATE INDEX IF NOT EXISTS pack_ranges ON entries(volume,off);
        CREATE TABLE IF NOT EXISTS recovery (singleton INTEGER PRIMARY KEY);
        CREATE INDEX IF NOT EXISTS volume_days ON volumes(day,seq);
        CREATE TABLE IF NOT EXISTS identity (singleton INTEGER PRIMARY KEY, witness BLOB NOT NULL);
    `); err != nil {
		return nil, err
	}
	// A wrong key must never start a second dedup namespace in a live store.
	witness := derive(key, "identity")
	if _, err = db.Exec("INSERT OR IGNORE INTO identity VALUES(1,?)", witness); err != nil {
		return nil, err
	}
	var actual []byte
	if err = db.QueryRow("SELECT witness FROM identity WHERE singleton=1").Scan(&actual); err != nil || !hmac.Equal(actual, witness) {
		return nil, ErrInvalid
	}
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithWindowSize(1<<20))
	if err != nil {
		return nil, err
	}
	dec, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxFooter), zstd.WithDecoderMaxWindow(1<<20))
	if err != nil {
		return nil, err
	}
	p := &packStore{j: j, db: db, dir: dir, secret: secret, cipher: aead, encoder: enc, decoder: dec, target: cmp.Or(j.cfg.PackTarget, int64(packTarget)), age: cmp.Or(j.cfg.PackAge, packAge), writes: make(chan batch, j.cfg.Slots), finished: make(chan struct{})}
	p.refresh()
	ok = true
	go p.writeLoop()
	return p, nil
}

// One batch is owned by the session goroutine until the writer acknowledges
// it. Never block a relay on a batch, fsync, catalog lookup or network call.
func (p *packStore) enqueue(day string, blocks []block) <-chan error {
	b := batch{day: day, blocks: blocks, result: make(chan error, 1)}
	p.writes <- b
	return b.result
}

func (p *packStore) writeLoop() {
	defer close(p.finished)
	for first := range p.writes {
		group := []batch{first}
		size, items := 0, len(first.blocks)
		for _, b := range first.blocks {
			size += len(b.data)
		}
		timer := time.NewTimer(time.Second)
	collect:
		for size < 1<<20 && items < 4096 && len(group) < min(128, max(1, p.j.cfg.Slots/2)) {
			select {
			case b, ok := <-p.writes:
				if !ok {
					break collect
				}
				group = append(group, b)
				items += len(b.blocks)
				for _, v := range b.blocks {
					size += len(v.data)
				}
			case <-timer.C:
				break collect
			}
		}
		timer.Stop()
		days := map[string][]block{}
		for _, b := range group {
			days[b.day] = append(days[b.day], b.blocks...)
		}
		results := map[string]error{}
		for day, list := range days {
			results[day] = p.append(day, list)
		}
		for _, b := range group {
			err := results[b.day]
			if len(group) > 1 && errors.Is(err, ErrInvalid) {
				// Isolate a duplicate operation or a digest collision.
				err = p.append(b.day, b.blocks)
			}
			b.result <- err
		}
	}
}

func (p *packStore) drain() {
	p.stop.Do(func() { close(p.writes) })
	<-p.finished
}

func (p *packStore) refresh() {
	var n int64
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if info, err := os.Stat(filepath.Join(p.dir, "catalog.db"+suffix)); err == nil {
			n += info.Size()
		}
	}
	p.indexBytes.Store(n)
	info := common.DiskSpaceAt(p.dir)
	free := int64(info.Free)
	p.free.Store(free)
	used := p.j.used.Load() + n
	p.pressure.Store(used >= p.j.cfg.DiskBytes-p.j.cfg.ReserveBytes ||
		p.j.cfg.MinFreeBytes > 0 && free <= p.j.cfg.MinFreeBytes ||
		p.j.cfg.DiskPaused != nil && info.UsedPercent >= DiskPausePercent)
	var count, stamp int64
	if err := p.db.QueryRow("SELECT COUNT(*),COALESCE(MIN(sealed),0) FROM volumes WHERE published=0 AND sealed>0").Scan(&count, &stamp); err == nil {
		var inputs, first int64
		if err := p.db.QueryRow("SELECT COUNT(*),COALESCE(MIN(created),0) FROM inputs WHERE published=0").Scan(&inputs, &first); err == nil {
			count += inputs
			if first > 0 && (stamp == 0 || first < stamp) {
				stamp = first
			}
		}
		p.backlog.Store(count)
		p.since.Store(stamp)
	}
}

func (p *packStore) path(name string) string { return filepath.Join(p.dir, filepath.FromSlash(name)) }
func (p *packStore) sealPage(name string, off int64, body []byte) []byte {
	compressed := p.encoder.EncodeAll(body, nil)
	return p.cipher.Seal(nil, nil, compressed, binary.BigEndian.AppendUint64([]byte(name), uint64(off)))
}
func (p *packStore) openPage(name string, off int64, body []byte, maxSize int) ([]byte, error) {
	compressed, err := p.cipher.Open(nil, nil, body, binary.BigEndian.AppendUint64([]byte(name), uint64(off)))
	if err != nil {
		return nil, ErrInvalid
	}
	plain, err := p.decoder.DecodeAll(compressed, nil)
	if err != nil || len(plain) > maxSize {
		return nil, ErrInvalid
	}
	return plain, nil
}

// A page can mix many small records. Each encoded block has a 16-bit ID
// length, the ID, its collision guard, a 32-bit data length and the data.
func encodePage(blocks []block) []byte {
	var buf []byte
	for _, b := range blocks {
		buf = binary.BigEndian.AppendUint16(buf, uint16(len(b.id)))
		buf = append(buf, b.id...)
		buf = append(buf, b.proof[:]...)
		buf = binary.BigEndian.AppendUint32(buf, uint32(len(b.data)))
		buf = append(buf, b.data...)
	}
	return buf
}

func decodePage(buf []byte, fn func(block) error) error {
	for len(buf) > 0 {
		if len(buf) < 22 {
			return ErrInvalid
		}
		n := int(binary.BigEndian.Uint16(buf))
		if n == 0 || n > 256 || len(buf) < 22+n {
			return ErrInvalid
		}
		b := block{id: string(buf[2 : 2+n]), proof: [16]byte(buf[2+n : 18+n])}
		size := int(binary.BigEndian.Uint32(buf[n+18:]))
		if size < 0 || size > len(buf)-22-n {
			return ErrInvalid
		}
		b.data = buf[n+22 : n+22+size]
		if err := fn(b); err != nil {
			return err
		}
		buf = buf[n+22+size:]
	}
	return nil
}

func (p *packStore) grow(f *os.File, off int64, body []byte) error {
	if err := p.j.resize(f, off+int64(len(body))); err != nil {
		return err
	}
	if _, err := f.WriteAt(body, off); err != nil {
		return err
	}
	return nil
}

func (p *packStore) volume(tx *sql.Tx, day string) (packFile, *os.File, error) {
	var v packFile
	err := tx.QueryRow("SELECT seq,name,bytes,items,created FROM volumes WHERE day=? AND sealed=0", day).Scan(&v.number, &v.name, &v.size, &v.count, &v.created)
	flags := os.O_RDWR
	if errors.Is(err, sql.ErrNoRows) {
		var id [16]byte
		rand.Read(id[:])
		v.name = day + "/" + hex.EncodeToString(id[:]) + ".pack"
		v.created = time.Now().Unix()
		res, e := tx.Exec("INSERT INTO volumes(day,name,created) VALUES(?,?,?)", day, v.name, v.created)
		if e != nil {
			return v, nil, e
		}
		v.number, err = res.LastInsertId()
		flags |= os.O_CREATE | os.O_EXCL
		if err == nil {
			err = os.MkdirAll(filepath.Dir(p.path(v.name)), 0700)
		}
	}
	if err != nil {
		return v, nil, err
	}
	f, err := os.OpenFile(p.path(v.name), flags, 0600)
	if err != nil {
		return v, nil, err
	}
	stat, err := f.Stat()
	if err == nil && stat.Size() < v.size {
		err = ErrInvalid
	}
	if err == nil && stat.Size() > v.size {
		err = p.j.resize(f, v.size)
	}
	if err != nil {
		f.Close()
		return v, nil, err
	}
	return v, f, nil
}

// Retry only the acquisition of an immediate transaction. Once a file
// has moved or a commit has started, replay would be ambiguous.
func (p *packStore) beginWrite() (*sql.Tx, error) {
	tx, err := p.db.Begin()
	if err != nil && packFailure(err) == "sqlite_busy" {
		common.IncrementOperationalCounter("capture.pack.busy_retry")
		time.Sleep(25 * time.Millisecond)
		return p.db.Begin()
	}
	return tx, err
}

// Never include paths, object names, remote error text or request data.
func packFailure(err error) string {
	var code interface{ Code() int }
	var status interface{ HTTPStatusCode() int }
	var path *os.PathError
	switch {
	case errors.As(err, &code):
		if code.Code()&255 == 5 {
			return "sqlite_busy"
		}
		return "sqlite"
	case errors.Is(err, errPackBuffer):
		return "buffer"
	case errors.Is(err, ErrFull):
		return "capacity"
	case errors.Is(err, ErrInvalid):
		return "invalid"
	case errors.As(err, &status):
		return "remote"
	case errors.As(err, &path):
		return "filesystem"
	case errors.Is(err, ErrUnavailable):
		return "unavailable"
	default:
		return "other"
	}
}

func reportPackFailure(stage string, err error, locator string) {
	reason := packFailure(err)
	common.IncrementOperationalCounter("capture.pack." + stage + "." + reason)
	var status interface{ HTTPStatusCode() int }
	var code interface{ Code() int }
	detail := ""
	if errors.As(err, &status) {
		detail = fmt.Sprintf(" http=%d", status.HTTPStatusCode())
	}
	if errors.As(err, &code) {
		detail = fmt.Sprintf(" sqlite=%d", code.Code())
	}
	common.SysError(fmt.Sprintf("capture %s failed reason=%s%s locator=%s", stage, reason, detail, locator))
}

func (p *packStore) append(day string, blocks []block) error {
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return ErrInvalid
	}
	p.writer.Lock()
	defer p.writer.Unlock()
	tx, err := p.beginWrite()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	unique, err := unseen(tx, blocks)
	if err != nil {
		return err
	}
	hits := len(blocks) - len(unique)
	if len(unique) == 0 {
		common.AddOperationalCounter("capture.pack.dedup_hits", uint64(hits))
		return nil
	}
	v, f, err := p.volume(tx, day)
	if err != nil {
		return err
	}
	defer f.Close()
	// Roll back a failed append without dropping the previously committed
	// prefix. An ambiguous commit is reconciled against the catalog on reopen.
	original := v.size
	committing := false
	defer func() {
		if committing {
			return
		}
		if original == 0 {
			_ = p.j.remove(f.Name())
		} else {
			_ = p.j.resize(f, original)
		}
	}()
	stmt, err := tx.Prepare("INSERT INTO entries(id,proof,volume,off,sz) VALUES(?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for len(unique) > 0 {
		n, total := 0, 0
		for _, b := range unique {
			cost := len(b.id) + len(b.data) + 22
			if total+cost > maxFrame || n >= indexBatch {
				break
			}
			n++
			total += cost
		}
		if n == 0 {
			return ErrFull
		}
		sealed := p.sealPage(v.name, v.size, encodePage(unique[:n]))
		if err = p.grow(f, v.size, sealed); err != nil {
			return err
		}
		for _, b := range unique[:n] {
			if _, err = stmt.Exec(b.id, b.proof[:], v.number, v.size, len(sealed)); err != nil {
				return err
			}
		}
		v.size += int64(len(sealed))
		v.count += n
		unique = unique[n:]
	}
	if v.size >= p.target || v.count >= maxItems || p.pressure.Load() {
		if err = p.finish(tx, &v, f, time.Now()); err != nil {
			return err
		}
	} else if _, err = tx.Exec("UPDATE volumes SET bytes=?,items=? WHERE seq=?", v.size, v.count, v.number); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = syncDir(filepath.Dir(f.Name())); err != nil {
		return err
	}
	if original == 0 {
		if err = syncDir(p.dir); err != nil {
			return err
		}
	}
	committing = true
	if err = tx.Commit(); err != nil {
		return err
	}
	common.AddOperationalCounter("capture.pack.dedup_hits", uint64(hits))
	return nil
}

// Batch membership lookups so long conversations do not cause a query per
// message. A colliding short ID is never treated as identical content.
func unseen(tx *sql.Tx, blocks []block) ([]block, error) {
	known := make(map[string][16]byte, len(blocks))
	for i := 0; i < len(blocks); i += 400 {
		end := min(i+400, len(blocks))
		ids := make([]any, 0, end-i)
		for _, b := range blocks[i:end] {
			ids = append(ids, b.id)
		}
		q := "SELECT id,proof FROM entries WHERE id IN (" + strings.Repeat("?,", len(ids)-1) + "?)"
		rows, err := tx.Query(q, ids...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var guard []byte
			if err = rows.Scan(&id, &guard); err != nil || len(guard) != 16 {
				rows.Close()
				return nil, ErrInvalid
			}
			known[id] = [16]byte(guard)
		}
		if err = errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	unique := make([]block, 0, len(blocks))
	for _, b := range blocks {
		if guard, ok := known[b.id]; ok {
			if guard != b.proof {
				return nil, ErrInvalid
			}
			continue
		}
		known[b.id] = b.proof
		unique = append(unique, b)
	}
	return unique, nil
}

// An authenticated footer makes the local catalog disposable after upload.
// A pack is sealed in the same transaction that commits its last page.
func (p *packStore) finish(tx *sql.Tx, v *packFile, f *os.File, now time.Time) error {
	rows, err := tx.Query("SELECT id,proof,off,sz FROM entries WHERE volume=? ORDER BY off", v.number)
	if err != nil {
		return err
	}
	defer rows.Close()
	// The authenticated root commits to the ordered index ranges. Never
	// split a data page across index pages. This also bounds upload validation.
	root := packRoot{Version: 3, Items: v.count, DataEnd: v.size}
	locs := make([]location, 0, indexBatch)
	write := func(value any, tail bool) error {
		raw, e := json.Marshal(value)
		if e != nil || len(raw) > maxFooter {
			return ErrFull
		}
		page := p.sealPage(v.name, v.size, raw)
		if tail {
			page = binary.BigEndian.AppendUint32(page, uint32(len(page)))
		} else {
			root.Pages = append(root.Pages, indexSpan{Offset: v.size, Size: len(page)})
		}
		if e = p.grow(f, v.size, page); e != nil {
			return e
		}
		v.size += int64(len(page))
		return nil
	}
	count := 0
	for rows.Next() {
		var l location
		if err = rows.Scan(&l.ID, &l.Proof, &l.Off, &l.Size); err != nil {
			return err
		}
		if len(locs) >= indexBatch && locs[len(locs)-1].Off != l.Off {
			if err = write(locs, false); err != nil {
				return err
			}
			locs = locs[:0]
		}
		locs = append(locs, l)
		count++
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if count != v.count || count == 0 {
		return ErrInvalid
	}
	if len(root.Pages) == 0 {
		// Small packs keep the original representation.
		if err = write(locs, true); err != nil {
			return err
		}
	} else {
		if err = write(locs, false); err != nil {
			return err
		}
		if err = write(root, true); err != nil {
			return err
		}
	}
	_, err = tx.Exec("UPDATE volumes SET bytes=?,items=?,sealed=? WHERE seq=?", v.size, v.count, now.Unix(), v.number)
	return err
}

func (p *packStore) sealDue(ctx context.Context, now time.Time) error {
	for {
		tx, err := p.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		var day string
		err = tx.QueryRow("SELECT day FROM volumes WHERE sealed=0 AND (created<=? OR day<? OR ?) ORDER BY day LIMIT 1", now.Add(-p.age).Unix(), now.UTC().Format(time.DateOnly), p.pressure.Load()).Scan(&day)
		if err != nil {
			tx.Rollback()
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		v, f, err := p.volume(tx, day)
		if err == nil {
			err = p.finish(tx, &v, f, now)
			err = errors.Join(err, f.Sync(), f.Close())
		}
		if err != nil {
			tx.Rollback()
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
}
