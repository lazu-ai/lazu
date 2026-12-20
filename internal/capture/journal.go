// Package capture journals HTTP entity bodies independently of billing and
// diagnostic logs. The archive contains no authorization headers or URLs
// from the transport. Only explicitly enabled installations open a journal.
package capture

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/storage"
	"github.com/oklog/ulid/v2"
)

const (
	ClientRequest    = "client_request"
	UpstreamRequest  = "upstream_request"
	UpstreamResponse = "upstream_response"
	ClientResponse   = "client_response"
	Artifact         = "artifact"
	chunkSize        = 256 << 10
	maxManifest      = 64 << 10
	maxStreams       = 128
	Directory        = ".exchange-v1"
	DiskPausePercent = 85.0
)

var (
	ErrFull        = errors.New("capture capacity exhausted")
	ErrInvalid     = errors.New("invalid capture")
	ErrGone        = errors.New("capture deleted")
	ErrUnavailable = errors.New("capture unavailable")
)

// Ref is derived entirely from the authenticated request. Part zero is the
// gateway call. Recovery workers use their fenced claim as a separate part.
type Ref struct {
	ID      string `json:"request_id"`
	Project int    `json:"project_id"`
	Actor   int    `json:"actor_id"`
	Token   int    `json:"token_id"`
	Part    int    `json:"part,omitempty"`
	Started int64  `json:"started"`
}

// The request prefix is only an erasure locator. Reads also need the
// independently derived principal suffix from the usage log.
func (r Ref) locator() string {
	started := time.Unix(r.Started, 0)
	if id, err := ulid.ParseStrict(strings.TrimPrefix(r.ID, common.RequestIDPrefix)); err == nil {
		started = ulid.Time(id.Time())
	}
	idHash := sha256.Sum256([]byte("erase/v1/" + r.ID))
	return started.UTC().Format(time.DateOnly) + "/" + hex.EncodeToString(idHash[:16]) + "-"
}
func (r Ref) key() string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("exchange/v1/%d/%d/%d/%s", r.Project, r.Actor, r.Token, r.ID)))
	return r.locator() + hex.EncodeToString(sum[:])
}
func (r Ref) name() string { return fmt.Sprintf("%s.%06d", r.key(), r.Part) }

type Body struct {
	InputFiles     int    `json:"input_files,omitempty"`
	ExpiresAt      *int64 `json:"expires_at,omitempty"`
	ObservedDigest string `json:"observed_sha256,omitempty"`
	FileID         string `json:"file_id,omitempty"`
	MIME           string `json:"mime,omitempty"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
	Representation string `json:"representation,omitempty"`
	Side           string `json:"side"`
	Send           int    `json:"send"`
	Status         int    `json:"status,omitempty"`
	Bytes          int64  `json:"bytes"`
	Received       int64  `json:"observed_bytes"`
	Digest         string `json:"sha256"`
	Complete       bool   `json:"complete"`
	Reason         string `json:"reason,omitempty"`
}

// DispatchEvidence is the observation at response time. The usage log
// owns channel identities, prices and any later accounting corrections.
type DispatchEvidence struct {
	Sequence      int                   `json:"sequence"`
	PlannedStream bool                  `json:"planned_stream"`
	Aggregation   string                `json:"aggregation,omitempty"`
	HTTPStatus    int                   `json:"http_status,omitempty"`
	ClientStatus  int                   `json:"client_status,omitempty"`
	Generated     bool                  `json:"generated"`
	Complete      bool                  `json:"complete"`
	Canceled      bool                  `json:"canceled,omitempty"`
	HasUsage      bool                  `json:"has_usage"`
	Input         int                   `json:"input_tokens,omitempty"`
	Output        int                   `json:"output_tokens,omitempty"`
	UsageSource   *dto.UsageMeasurement `json:"usage_source,omitempty"`
}

type Manifest struct {
	packed     *packedRead
	Dispatches []DispatchEvidence `json:"dispatches,omitempty"`
	Version    int                `json:"version"`
	Ref        Ref                `json:"ref"`
	State      string             `json:"state"`
	Missing    bool               `json:"missing"`
	Reason     string             `json:"reason,omitempty"`
	Bodies     []Body             `json:"bodies"`
}

type Config struct {
	ExternalInputs bool
	PackAge        time.Duration
	PackTarget     int64
	// A positive percent selects version 2 for new parts by request ID.
	// Unselected requests retain the existing availability policy.
	PackPercent                     int
	ShortFrom                       string // first UTC day covered by the shorter policy on legacy parts
	ReserveBytes, MinFreeBytes      int64
	ReadOnly                        bool
	Dir                             string
	Key                             []byte
	MaxBytes, DiskBytes, QueueBytes int64
	Slots, KeepDays                 int
	Durable                         bool
	Remote                          storage.ObjectStorage
	Allowed                         func(Ref) bool
	DiskPaused                      func() bool
}

type Journal struct {
	readerOnly      atomic.Bool
	packs           *packStore
	cfg             Config
	cipher          cipher.AEAD
	mu, quotaMu     sync.Mutex
	closing         bool
	active          sync.WaitGroup
	slots           chan struct{}
	queued, used    atomic.Int64
	oldest, backlog atomic.Int64
	uploads         chan string
	reads           chan struct{}
}

func (cfg Config) maxSlots() int {
	if cfg.PackPercent == 100 {
		return 1024
	}
	return 512
}

func New(cfg Config) (*Journal, error) {
	if cfg.Dir == "" || len(cfg.Key) != 32 || cfg.KeepDays < 1 || cfg.KeepDays > 36500 {
		return nil, ErrInvalid
	}
	if cfg.ShortFrom != "" {
		if _, err := time.Parse(time.DateOnly, cfg.ShortFrom); err != nil {
			return nil, ErrInvalid
		}
	}
	if cfg.MaxBytes == 0 {
		cfg.MaxBytes = 512 << 20
	}
	if cfg.QueueBytes == 0 {
		cfg.QueueBytes = 64 << 20
	}
	if cfg.DiskBytes == 0 {
		cfg.DiskBytes = 8 << 30
	}
	if cfg.Slots == 0 {
		cfg.Slots = 64
	}
	if cfg.DiskBytes < cfg.MaxBytes || cfg.MaxBytes < 2*chunkSize || cfg.MaxBytes > 4<<30 || cfg.Slots < 1 || cfg.Slots > cfg.maxSlots() || cfg.QueueBytes < 1 {
		return nil, ErrInvalid
	}
	block, err := aes.NewCipher(cfg.Key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	if cfg.PackPercent < 0 || cfg.PackPercent > 100 || cfg.PackPercent > 0 && cfg.Durable || cfg.ReserveBytes < 0 || cfg.ReserveBytes >= cfg.DiskBytes || cfg.MinFreeBytes < 0 {
		return nil, ErrInvalid
	}
	key := cfg.Key
	cfg.Key = nil
	if err := os.MkdirAll(cfg.Dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(cfg.Dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, ErrInvalid
	}
	j := &Journal{cfg: cfg, cipher: aead, slots: make(chan struct{}, cfg.Slots), uploads: make(chan string, 512), reads: make(chan struct{}, 4)}
	if err := j.withQuota(true, nil); err != nil {
		return nil, err
	}
	if cfg.PackPercent > 0 || j.exists(packDir) || cfg.ReadOnly && cfg.Remote != nil {
		j.packs, err = newPackStore(j, key)
		if err != nil {
			return nil, err
		}
	}
	return j, nil
}

func (j *Journal) Allows(r Ref) bool { return j != nil && (j.cfg.Allowed == nil || j.cfg.Allowed(r)) }
func (j *Journal) Durable() bool     { return j != nil && j.cfg.Durable }

type piece struct {
	finish, sse bool
	tag         uint32
	data        []byte
}

type Session struct {
	media      bool
	packed     bool
	dispatches []DispatchEvidence
	j          *Journal
	ref        Ref
	file       *os.File
	// A session may outlive a 202 response while a detached submission
	// finishes. Request, transport and delivery own independent references.
	mu          sync.Mutex
	refs        int
	sends       int
	bodies      []*Stream
	queue       chan piece
	lost        string
	sequence    uint64
	written     int64
	observed    int64
	reserved    bool
	writeErr    error
	frameFailed atomic.Bool
}

type Stream struct {
	observedHash hash.Hash
	sse          bool
	s            *Session
	tag          uint32
	pending      []byte
	meta         Body
	hash         hash.Hash
	closed       bool
}

func (j *Journal) acquire() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closing {
		return "closing"
	}
	select {
	case j.slots <- struct{}{}:
		j.active.Add(1)
		return ""
	default:
		return "slots"
	}
}
func (j *Journal) release() { <-j.slots; j.active.Done() }

// SelectPacked keeps all parts of an operation in the same sample.
func (j *Journal) SelectPacked(r Ref) bool {
	return r.ID != "" && common.RolloutBucket(r.ID) < j.cfg.PackPercent
}

func (j *Journal) Start(r Ref) (session *Session, failure error) {
	reason := "storage"
	defer func() {
		if failure != nil {
			if errors.Is(failure, ErrGone) {
				reason = "gone"
			}
			common.IncrementOperationalCounter("capture.admission." + reason)
		}
	}()
	if !j.Allows(r) || j.cfg.ReadOnly {
		return nil, nil
	}
	if r.Started == 0 {
		r.Started = time.Now().Unix()
	}
	if r.ID == "" || len(r.ID) > 128 || r.Part < 0 || r.Part > 999999 || r.Actor <= 0 {
		reason = "invalid"
		return nil, ErrInvalid
	}
	if j.cfg.DiskPaused != nil && j.cfg.DiskPaused() || j.packs != nil && j.packs.pressure.Load() {
		reason = "disk"
		common.IncrementOperationalCounter("capture.disk_paused")
		return nil, ErrFull
	}
	if refusal := j.acquire(); refusal != "" {
		reason = refusal
		return nil, ErrFull
	}
	ok := false
	defer func() {
		if !ok {
			j.release()
		}
	}()
	if j.cfg.PackPercent > 0 && j.SelectPacked(r) {
		if j.packs.expired(r.name(), time.Now()) {
			return nil, ErrGone
		}
		s := &Session{j: j, ref: r, refs: 1, packed: true, queue: make(chan piece, 256)}
		go s.runPacked()
		ok = true
		common.IncrementOperationalCounter("capture.queued")
		common.IncrementOperationalCounter("capture.pack.selected")
		return s, nil
	}
	if j.deleted(r.key()) || j.expired(r.key(), time.Now()) {
		return nil, ErrGone
	}
	path := j.path(r.name() + ".open")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	// Publish the claim only after the kernel lock is held. A concurrent
	// scanner never sees an unlocked empty .open between create and flock.
	f, err := os.CreateTemp(filepath.Dir(path), ".claim-")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	linked := false
	defer func() {
		if !ok {
			if linked {
				_ = j.remove(path)
			}
			f.Close()
		}
	}()
	locked, err := common.LockCapture(f)
	if err != nil || !locked {
		return nil, ErrUnavailable
	}
	if err := os.Link(f.Name(), path); err != nil {
		return nil, err
	}
	linked = true
	if j.exists(r.name()+".ready") || j.deleted(r.key()) {
		return nil, ErrGone
	}
	s := &Session{j: j, file: f, ref: r, refs: 1}
	if j.cfg.Durable {
		if err := j.resize(f, j.cfg.MaxBytes); err != nil {
			return nil, err
		}
		s.reserved = true
		if err := reserveFile(f, j.cfg.MaxBytes); err != nil {
			return nil, err
		}
	}
	preamble, err := common.Marshal(r)
	if err != nil {
		return nil, err
	}
	if err := s.frame(0, preamble); err != nil {
		return nil, err
	}
	if j.cfg.Durable {
		if err := syncDir(filepath.Dir(path)); err != nil {
			return nil, err
		}
	} else {
		s.queue = make(chan piece, int(min(256, max(1, j.cfg.QueueBytes/chunkSize))))
		go s.run()
	}
	ok = true
	common.IncrementOperationalCounter("capture.queued")
	return s, nil
}

func (s *Session) Packed() bool { return s != nil && s.packed }
func (s *Session) Hold() func() {
	if s == nil {
		return func() {}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs <= 0 {
		return func() {}
	}
	s.refs++
	return sync.OnceFunc(s.End)
}
func (s *Session) NextSend() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sends++
	return s.sends
}

// MediaResults marks this exchange before the first response bytes arrive.
// Never queue response bytes, including malformed output and signed URLs.
func (s *Session) MediaResults() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.media = true
	// Responses can select a media tool after the client observer was opened.
	for _, b := range s.bodies {
		if b.meta.Side == ClientResponse && b.meta.Received == 0 && !b.closed {
			b.meta.Representation = "media_metadata"
			b.observedHash = sha256.New()
		}
	}
}

func (s *Session) Begin(side string, send, status int) *Stream {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs <= 0 {
		return nil
	}
	if len(s.bodies) >= maxStreams || bodyTag(len(s.bodies)+1, side, send) == 0 {
		s.miss("stream_limit")
		return nil
	}
	b := &Stream{s: s, tag: bodyTag(len(s.bodies)+1, side, send), meta: Body{Side: side, Send: send, Status: status}}
	if !s.packed {
		b.hash = sha256.New()
	}
	if s.media && (side == Artifact || side == ClientResponse || side == UpstreamResponse) {
		b.meta.Representation = "media_metadata"
		b.observedHash = sha256.New()
	}
	s.bodies = append(s.bodies, b)
	return b
}

func (s *Session) miss(reason string) {
	if s.lost == "" {
		s.lost = reason
		common.IncrementOperationalCounter("capture.missing")
	}
}
func (s *Session) Missing() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lost != "" || s.frameFailed.Load()
}

func (b *Stream) flush() {
	s := b.s
	p := piece{tag: b.tag, data: b.pending, sse: b.sse}
	if len(p.data) == 0 {
		return
	}
	b.pending = nil
	if s.lost != "" || s.frameFailed.Load() {
		s.miss("storage")
		return
	}
	if s.j.cfg.Durable {
		if err := s.frame(p.tag, p.data); err != nil {
			s.writeErr = err
			s.miss("storage")
			return
		}
	} else {
		n := int64(cap(p.data))
		if s.j.queued.Add(n) > s.j.cfg.QueueBytes {
			s.j.queued.Add(-n)
			s.miss("queue_bytes")
			return
		}
		select {
		case s.queue <- p:
		default:
			s.j.queued.Add(-n)
			s.miss("queue_full")
			return
		}
	}
	if !s.packed {
		_, _ = b.hash.Write(p.data)
	}
	b.meta.Bytes += int64(len(p.data))
}

func (b *Stream) Observe(data []byte) error {
	if b == nil || len(data) == 0 {
		return nil
	}
	s := b.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.closed || s.refs <= 0 {
		return io.ErrClosedPipe
	}
	b.meta.Received += int64(len(data))
	if b.observedHash != nil {
		_, _ = b.observedHash.Write(data)
		return nil
	}
	s.observed += int64(len(data))
	if s.observed > s.j.cfg.MaxBytes {
		s.miss("body_limit")
	}
	for len(data) > 0 && s.lost == "" && !s.frameFailed.Load() {
		n := min(chunkSize-len(b.pending), len(data))
		if !s.j.cfg.Durable && cap(b.pending) < chunkSize && len(b.pending)+n >= 32<<10 && (!s.packed || len(b.pending)+n > 64<<10) {
			// Bound growth to exactly one frame. Geometric slice growth
			// otherwise spends the byte budget on unused capacity.
			next := make([]byte, len(b.pending), chunkSize)
			copy(next, b.pending)
			b.pending = next
		}
		b.pending = append(b.pending, data[:n]...)
		data = data[n:]
		if len(b.pending) == chunkSize || s.j.cfg.Durable || s.packed && (b.meta.Side == UpstreamResponse || b.meta.Side == ClientResponse) && len(b.pending) >= 32<<10 {
			b.flush()
		}
	}
	if s.j.cfg.Durable && s.lost != "" {
		return ErrFull
	}
	return nil
}

func (b *Stream) Finish(status int, reason string) {
	if b == nil {
		return
	}
	s := b.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if b.closed || s.refs <= 0 {
		return
	}
	if b.observedHash != nil {
		b.meta.ObservedDigest = hex.EncodeToString(b.observedHash.Sum(nil))
		b.sse = false
	}
	b.flush()
	if status != 0 {
		b.meta.Status = status
	}
	if s.packed {
		// A saturated queue can defer finalization until End. The consumer
		// processes the accepted prefix even when no finish marker fits.
		select {
		case s.queue <- piece{tag: b.tag, finish: true, sse: b.sse}:
		default:
		}
	}
	b.closed = true
	b.meta.Complete = reason == "" && (b.observedHash != nil || b.meta.Bytes == b.meta.Received)
	b.meta.Reason = reason
}
func (s *Session) End() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.refs <= 0 {
		s.mu.Unlock()
		return
	}
	s.refs--
	if s.refs != 0 {
		s.mu.Unlock()
		return
	}
	for _, b := range s.bodies {
		b.flush()
	}
	if s.queue != nil {
		close(s.queue)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	s.seal()
}
func (s *Session) run() {
	for p := range s.queue {
		if s.writeErr == nil {
			if s.writeErr = s.frame(p.tag, p.data); s.writeErr != nil {
				s.frameFailed.Store(true)
			}
		}
		s.j.queued.Add(-int64(cap(p.data)))
	}
	s.seal()
}

func (s *Session) seal() {
	defer s.j.release()
	publish := false
	defer func() {
		if s.file.Close() != nil {
			common.IncrementOperationalCounter("capture.storage_failed")
			return
		}
		if publish && s.j.cfg.Remote != nil && !s.j.readerOnly.Load() {
			select {
			case s.j.uploads <- s.ref.name() + ".ready":
			default:
			}
		}
	}()
	m := Manifest{Version: 1, Ref: s.ref, Missing: s.lost != "", Reason: s.lost}
	for _, b := range s.bodies {
		v := b.meta
		if !b.closed {
			v.Complete = false
			v.Reason = "interrupted"
		}
		v.Digest = hex.EncodeToString(b.hash.Sum(nil))
		m.Bodies = append(m.Bodies, v)
	}
	if s.writeErr == nil {
		raw, err := common.Marshal(m)
		if err == nil && len(raw) <= maxManifest {
			s.writeErr = s.frame(manifestTag, raw)
		} else {
			s.writeErr = ErrInvalid
		}
	}
	if s.j.cfg.Durable {
		if err := s.j.resize(s.file, s.written); err != nil {
			s.writeErr = err
		}
	}
	path := s.j.path(s.ref.name() + ".open")
	name := s.ref.name()
	if s.j.deleted(s.ref.key()) {
		s.j.remove(path)
		return
	}
	if s.writeErr != nil || s.file.Sync() != nil || s.j.markReady(path, s.j.path(name+".ready")) != nil || syncDir(filepath.Dir(path)) != nil {
		common.IncrementOperationalCounter("capture.storage_failed")
		return
	}
	common.IncrementOperationalCounter("capture.local")
	publish = true
}

func (j *Journal) Drain(ctx context.Context) error {
	j.mu.Lock()
	j.closing = true
	j.mu.Unlock()
	done := make(chan struct{})
	go func() {
		j.active.Wait()
		if j.packs != nil {
			j.packs.drain()
		}
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Gauges uses the queues' own counters. Scrapes never enumerate archives
// or touch the object store, and carry no tenant or request labels.
func (j *Journal) Gauges() map[string]int64 {
	var age int64
	if epoch := j.oldest.Load(); epoch > 0 {
		age = max(0, time.Now().Unix()-epoch)
	}
	g := map[string]int64{
		"backlog_files": j.backlog.Load(), "oldest_ready_seconds": age,
		"bytes": max(0, j.used.Load()), "limit_bytes": j.cfg.DiskBytes,
		"queued_bytes": j.queued.Load(), "queue_limit_bytes": j.cfg.QueueBytes,
		"active": int64(len(j.slots)), "slots": int64(cap(j.slots)), "pending_uploads": int64(len(j.uploads)),
	}
	if p := j.packs; p != nil {
		g["bytes"] += p.indexBytes.Load()
		g["pack_buffer_bytes"] = p.resident.Load()
		g["pack_committing"] = p.committing.Load()
		g["pack_index_bytes"] = p.indexBytes.Load()
		g["backlog_files"] += p.backlog.Load()
		if stamp := p.since.Load(); stamp > 0 {
			g["oldest_ready_seconds"] = max(g["oldest_ready_seconds"], time.Now().Unix()-stamp)
		}
		g["reserve_bytes"] = j.cfg.ReserveBytes
		g["free_bytes"] = p.free.Load()
		g["growth_bytes_per_second"] = p.growth.Load()
		if p.pressure.Load() {
			g["pressure"] = 1
		}
	}
	return g
}
