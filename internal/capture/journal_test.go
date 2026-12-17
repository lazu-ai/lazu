package capture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/storage"
)

func testConfig(t *testing.T) Config {
	t.Helper()
	return Config{Key: bytes.Repeat([]byte("x"), 32), Dir: t.TempDir() + "/" + Directory, KeepDays: 7}
}
func testRef() Ref {
	return Ref{ID: common.GenerateRequestID(), Project: 9, Actor: 19, Token: 21, Started: time.Now().Unix()}
}
func journal(t *testing.T, cfg Config) *Journal {
	t.Helper()
	j, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return j
}
func drain(t *testing.T, j *Journal) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := j.Drain(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureByteBoundariesAndDigest(t *testing.T) {
	cfg := testConfig(t)
	block := bytes.Repeat([]byte{0xff, 0x00, 0xe2, 0x82, 0xac, 0x1f, 0x00}, 8192)
	sizes := []int{8<<20 - 1, 8 << 20, 8<<20 + 1, 64<<20 - 1, 64 << 20, 64<<20 + 1}
	for i, n := range sizes {
		// Each request gets the normal queue limit. Overload is exercised
		// separately and must never make this a partial success.
		j := journal(t, cfg)
		r := testRef()
		s, err := j.Start(r)
		if err != nil {
			t.Fatal(err)
		}
		b := s.Begin(UpstreamResponse, i+1, 200)
		digest := sha256.New()
		for n > 0 {
			data := block[:min(len(block), n)]
			digest.Write(data)
			if err := b.Observe(data); err != nil {
				t.Fatal(err)
			}
			n -= len(data)
		}
		b.Finish(0, "")
		s.End()
		drain(t, j)
		m, err := j.Inspect(t.Context(), r)
		if err != nil || m.State != "local" || m.Missing || len(m.Bodies) != 1 {
			t.Fatalf("size %d: %v %+v", sizes[i], err, m)
		}
		data := m.Bodies[0]
		if data.Bytes != int64(sizes[i]) || data.Digest != hex.EncodeToString(digest.Sum(nil)) || !data.Complete || data.Send != i+1 {
			t.Fatalf("body %d %+v", i, data)
		}
	}
}

func TestRefusalIsVisibleAndScopeIsolated(t *testing.T) {
	cfg := testConfig(t)
	cfg.QueueBytes = 8
	cfg.Slots = 1
	cfg.Allowed = func(r Ref) bool { return r.Project != 20 }
	j := journal(t, cfg)
	ref := testRef()
	s, err := j.Start(ref)
	if err != nil {
		t.Fatal(err)
	}
	before := common.SnapshotHotPathMetrics().Counters["capture.admission.slots"]
	if _, err := j.Start(testRef()); !errors.Is(err, ErrFull) {
		t.Fatalf("no slot error: %v", err)
	}
	if common.SnapshotHotPathMetrics().Counters["capture.admission.slots"] != before+1 {
		t.Fatal("missing slot refusal")
	}
	b := s.Begin(ClientRequest, 0, 0)
	b.Observe([]byte("raw secret\nnever log this string"))
	b.Finish(0, "")
	s.End()
	drain(t, j)
	m, err := j.Inspect(t.Context(), ref)
	if err != nil || !m.Missing || m.Bodies[0].Complete || m.Bodies[0].Received <= 0 || m.Bodies[0].Bytes != 0 || m.Reason != "queue_bytes" {
		t.Fatalf("incorrect refusal %v %+v", err, m)
	}
	for _, n := range []int{10, 20} {
		other := ref
		other.Project = n
		m, err := j.Inspect(t.Context(), other)
		if err != nil || len(m.Bodies) != 0 || (m.State != "missing" && m.State != "excluded") {
			t.Fatalf("scope leakage: %v %+v", err, m)
		}
		if err := j.Export(t.Context(), other, 0, io.Discard); err == nil {
			t.Fatal("cross-project export succeeded")
		}
	}
}

func TestDurableInterruptedClaimAndCapacity(t *testing.T) {
	cfg := testConfig(t)
	cfg.Durable = true
	cfg.DiskBytes = 1 << 20
	cfg.MaxBytes = 1 << 20
	j := journal(t, cfg)
	ref := testRef()
	s, err := j.Start(ref)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := j.Start(testRef()); !errors.Is(err, ErrFull) {
		t.Fatal("disk not reserved before dispatch")
	}
	b := s.Begin(UpstreamResponse, 1, 200)
	payload := []byte("data: {\"choices\":[]}\r\n\r\n")
	if err = b.Observe(payload); err != nil {
		t.Fatal(err)
	}
	if err = j.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if !j.exists(ref.name() + ".open") {
		t.Fatal("live claim was taken over")
	}
	// Simulate SIGKILL before the tail or terminal manifest was persisted.
	if err = s.file.Close(); err != nil {
		t.Fatal(err)
	}
	restarted := journal(t, cfg)
	if err = restarted.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	m, err := restarted.Inspect(t.Context(), ref)
	if err != nil || !m.Missing || m.Reason != "interrupted" || len(m.Bodies) != 1 || m.Bodies[0].Complete {
		t.Fatalf("false terminal %v %+v", err, m)
	}
	var b2 bytes.Buffer
	if err := restarted.Export(t.Context(), ref, 0, &b2); err != nil || !bytes.Equal(payload, b2.Bytes()) {
		t.Fatalf("prefix recovery failed: %v", err)
	}
	if err = restarted.Recover(t.Context(), time.Now().AddDate(0, 0, 8)); err != nil || restarted.exists(ref.name()+".ready") {
		t.Fatalf("unexpired local %v", err)
	}
}

type memoryArchive struct {
	storage.ObjectStorage
	sync.Mutex
	entries  map[string][]byte
	corrupt  bool
	failList bool
}

func (m *memoryArchive) Head(_ context.Context, key string) (storage.ObjectMeta, error) {
	m.Lock()
	defer m.Unlock()
	data, ok := m.entries[key]
	return storage.ObjectMeta{Exists: ok, ContentLength: int64(len(data))}, nil
}
func (m *memoryArchive) Get(_ context.Context, key string) (io.ReadCloser, error) {
	m.Lock()
	defer m.Unlock()
	value, ok := m.entries[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	if m.corrupt {
		value = append([]byte(nil), value...)
		value[0] ^= 1
	}
	return io.NopCloser(bytes.NewReader(value)), nil
}
func (m *memoryArchive) Put(_ context.Context, key string, b io.Reader, _ string) error {
	m.Lock()
	defer m.Unlock()
	data, err := io.ReadAll(b)
	m.entries[key] = data
	return err
}
func (m *memoryArchive) Delete(_ context.Context, key string) error {
	m.Lock()
	defer m.Unlock()
	delete(m.entries, key)
	return nil
}
func (m *memoryArchive) ListByPrefix(_ context.Context, key string) ([]storage.ObjectInfo, error) {
	m.Lock()
	defer m.Unlock()
	if m.failList {
		return nil, ErrUnavailable
	}
	var result []storage.ObjectInfo
	for k := range m.entries {
		if strings.HasPrefix(k, key) {
			result = append(result, storage.ObjectInfo{Key: k})
		}
	}
	return result, nil
}
func (m *memoryArchive) CreateArchive(ctx context.Context, key string, b io.ReadSeeker, _ int64, _, _ string) error {
	return m.Put(ctx, key, b, "")
}

func TestVerifyUploadBeforeReleaseAndNeverResurrect(t *testing.T) {
	remote := &memoryArchive{entries: make(map[string][]byte), corrupt: true}
	cfg := testConfig(t)
	cfg.Remote = remote
	j := journal(t, cfg)
	ref := testRef()
	s, err := j.Start(ref)
	if err != nil {
		t.Fatal(err)
	}
	secret := []byte("do not return this as clear text in metadata")
	for send := 1; send <= 2; send++ {
		b := s.Begin(UpstreamRequest, send, 0)
		b.Observe(secret)
		b.Finish(0, "")
		b = s.Begin(UpstreamResponse, send, 0)
		b.Observe([]byte("part"))
		b.Finish(200, "read_error")
	}
	s.End()
	drain(t, j)
	ctx := t.Context()
	if err = j.Recover(ctx, time.Now()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("corrupt acknowledgement: %v", err)
	}
	path := j.path(ref.name() + ".ready")
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, secret) || bytes.Contains(raw, []byte(ref.ID)) {
		t.Fatalf("unencrypted or lost %v", err)
	}
	wrong := cfg
	wrong.Key = bytes.Repeat([]byte("b"), 32)
	if _, err := journal(t, wrong).Inspect(ctx, ref); !errors.Is(err, ErrInvalid) {
		t.Fatal("wrong key accepted")
	}
	remote.corrupt = false
	if err := j.Recover(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("verified spool not released")
	}
	m, err := j.Inspect(ctx, ref)
	if err != nil || m.State != "verified" || len(m.Bodies) != 4 || m.Bodies[3].Complete || m.Bodies[3].Reason != "read_error" {
		t.Fatalf("wrong manifest: %v %+v", err, m)
	}
	if err := j.Delete(ctx, ref); err != nil {
		t.Fatal(err)
	}
	// Recovering an offline replica with a stale spool cannot recreate it.
	other := cfg
	other.Dir = t.TempDir() + "/" + Directory
	replica := journal(t, other)
	if err := os.MkdirAll(replica.path(ref.key()[:10]), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(replica.path(ref.name()+".ready"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := replica.Recover(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	m, err = replica.Inspect(ctx, ref)
	if err != nil || m.State != "deleted" || len(remote.entries) != 1 {
		t.Fatalf("resurrected: %v %s %d", err, m.State, len(remote.entries))
	}
	if n, err := SweepRemote(ctx, remote, 7, time.Now().AddDate(0, 0, 8)); err != nil || n != 1 {
		t.Fatalf("expired %d %v", n, err)
	}
}

func TestInterruptedErasureIsRetried(t *testing.T) {
	remote := &memoryArchive{entries: make(map[string][]byte), failList: true}
	cfg := testConfig(t)
	cfg.Remote = remote
	j := journal(t, cfg)
	ref := testRef()
	remote.entries[prefix+ref.name()+".ready"] = []byte("old")
	if err := j.Delete(t.Context(), ref); err == nil {
		t.Fatal("reported incomplete deletion as complete")
	}
	remote.failList = false
	if err := journal(t, cfg).Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(remote.entries) != 1 || !j.deleted(ref.key()) {
		t.Fatal("remaining copy or missing tombstone")
	}
}

func TestRecoveryAfterProcessKill(t *testing.T) {
	if dir := os.Getenv("LAZU_TEST_CAPTURE_CRASH_DIR"); dir != "" {
		cfg := testConfig(t)
		cfg.Dir = dir
		cfg.Durable = true
		cfg.MaxBytes = 1 << 20
		j := journal(t, cfg)
		r := testRef()
		s, err := j.Start(r)
		if err != nil {
			t.Fatal(err)
		}
		s.Begin(ClientRequest, 0, 0)
		b := s.Begin(UpstreamResponse, 2, 200)
		if err = b.Observe([]byte("and then the process stopped")); err != nil {
			t.Fatal(err)
		}
		// State a power loss could leave, including a torn next header.
		if _, err = s.file.Write([]byte{0, 0, 0, 5, 2}); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(filepath.Dir(dir), "ref"), []byte(r.ID), 0600); err != nil {
			t.Fatal(err)
		}
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		if err = self.Kill(); err != nil {
			t.Fatal(err)
		}
		return
	}
	cfg := testConfig(t)
	cfg.Durable = true
	cfg.MaxBytes = 1 << 20
	proc := exec.Command(os.Args[0], "-test.run=^TestRecoveryAfterProcessKill$")
	proc.Env = append(os.Environ(), "LAZU_TEST_CAPTURE_CRASH_DIR="+cfg.Dir)
	if out, err := proc.CombinedOutput(); err == nil {
		t.Fatalf("child survived: %s", out)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(cfg.Dir), "ref"))
	if err != nil {
		t.Fatal(err)
	}
	r := testRef()
	r.ID = string(data)
	j := journal(t, cfg)
	if err = j.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	m, err := j.Inspect(t.Context(), r)
	if err != nil || !m.Missing || len(m.Bodies) != 2 || m.Bodies[1].Complete {
		t.Fatalf("%+v %v", m, err)
	}
	var out bytes.Buffer
	if err = j.Export(t.Context(), r, 1, &out); err != nil || out.String() != "and then the process stopped" {
		t.Fatalf("prefix %q %v", out.String(), err)
	}
	if s, err := os.Stat(j.path(r.name() + ".ready")); err != nil || s.Size() >= cfg.MaxBytes/2 {
		t.Fatalf("reservation not released: %v", err)
	}
}

func TestCorruptLocalIndexNeverPublished(t *testing.T) {
	cfg := testConfig(t)
	remote := &memoryArchive{entries: make(map[string][]byte)}
	cfg.Remote = remote
	j := journal(t, cfg)
	ref := testRef()
	s, err := j.Start(ref)
	if err != nil {
		t.Fatal(err)
	}
	s.End()
	drain(t, j)
	file := j.path(ref.name() + ".ready")
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Truncate(file, st.Size()-1); err != nil {
		t.Fatal(err)
	}
	if err = j.Recover(t.Context(), time.Now()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("truncated file accepted: %v", err)
	}
	if len(remote.entries) != 0 || !j.exists(ref.name()+".ready") {
		t.Fatal("bad copy published or local evidence removed")
	}
}

func TestCapturePausesAndBoundsPlaintext(t *testing.T) {
	cfg := testConfig(t)
	paused := true
	cfg.DiskPaused = func() bool { return paused }
	cfg.MaxBytes = 1 << 20
	j := journal(t, cfg)
	if _, err := j.Start(testRef()); !errors.Is(err, ErrFull) {
		t.Fatal("ignored disk pause")
	}
	paused = false
	r := testRef()
	s, err := j.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	b := s.Begin(ClientResponse, 0, 200)
	b.Observe(make([]byte, cfg.MaxBytes+1))
	b.Finish(0, "")
	s.End()
	drain(t, j)
	m, err := j.Inspect(t.Context(), r)
	if err != nil || !m.Missing || m.Reason != "body_limit" || m.Bodies[0].Complete {
		t.Fatalf("unbounded plaintext %+v %v", m, err)
	}
}

func TestSharedSpoolPartsReservationAndErasure(t *testing.T) {
	cfg := testConfig(t)
	cfg.Durable = true
	cfg.DiskBytes = 1 << 20
	cfg.MaxBytes = 1 << 20
	cfg.Remote = &memoryArchive{entries: make(map[string][]byte)}
	api, worker := journal(t, cfg), journal(t, cfg)
	r := testRef()
	start := func(j *Journal, part int) *Session {
		t.Helper()
		ref := r
		ref.Part = part
		s, err := j.Start(ref)
		if err != nil {
			t.Fatal(err)
		}
		b := s.Begin(UpstreamResponse, 1, 200)
		if err = b.Observe([]byte("receipt")); err != nil {
			t.Fatal(err)
		}
		b.Finish(200, "")
		return s
	}
	s := start(api, 0)
	reject := func(j *Journal) {
		t.Helper()
		if _, err := j.Start(testRef()); !errors.Is(err, ErrFull) {
			t.Fatalf("shared budget admitted second writer: %v", err)
		}
	}
	reject(worker)
	reject(journal(t, cfg))
	s.End()
	reject(worker)
	if err := worker.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	// API sees the space reclaimed by a different process.
	start(api, 7).End()
	if parts, err := worker.Parts(t.Context(), r); err != nil || !slices.Equal(parts, []int{0, 7}) {
		t.Fatalf("%v %v", parts, err)
	}
	if err := worker.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	s = start(worker, 9)
	if err := api.Delete(t.Context(), r); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("declared deletion complete under active lease: %v", err)
	}
	reject(api)
	s.End()
	if err := api.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if parts, err := worker.Parts(t.Context(), r); err != nil || len(parts) != 0 {
		t.Fatalf("resurrected %v %v", parts, err)
	}
	fresh, err := api.Start(testRef())
	if err != nil {
		t.Fatal(err)
	}
	fresh.End()
	drain(t, api)
	drain(t, worker)
}

func TestWriteModeCannotSilentlyLoseAllCaptures(t *testing.T) {
	old := common.ModelLogEnabled
	common.ModelLogEnabled = false
	t.Cleanup(func() { common.ModelLogEnabled = old })
	t.Setenv("LAZU_CAPTURE_MODE", "durable")
	t.Setenv("LAZU_CAPTURE_KEY", strings.Repeat("A", 43)+"=")
	if _, err := FromEnvironment(); err == nil || !strings.Contains(err.Error(), "model logging") {
		t.Fatalf("misconfiguration accepted: %v", err)
	}
	common.ModelLogEnabled = true
	t.Setenv("LAZU_CAPTURE_PROJECTS", "  ")
	if _, err := FromEnvironment(); err == nil || !strings.Contains(err.Error(), "LAZU_CAPTURE_PROJECTS") {
		t.Fatalf("empty project scope accepted: %v", err)
	}
}

func TestErasureOutlivesUsageLog(t *testing.T) {
	cfg := testConfig(t)
	remote := &memoryArchive{entries: map[string][]byte{}}
	cfg.Remote = remote
	j := journal(t, cfg)
	ref, other := testRef(), testRef()
	for _, r := range []Ref{ref, other} {
		s, err := j.Start(r)
		if err != nil {
			t.Fatal(err)
		}
		s.End()
	}
	if err := j.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := j.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	wrong := ref
	wrong.Project++
	if m, err := j.Inspect(t.Context(), wrong); err != nil || m.State != "missing" {
		t.Fatalf("wrong principal: %v %+v", err, m)
	}
	if err := j.DeleteUnindexed(t.Context(), ref.ID[:20]+"*"); !errors.Is(err, ErrInvalid) {
		t.Fatal("unsafe locator")
	}
	remote.entries[prefix+wrong.name()+".ready"] = []byte("collision")
	if err := j.DeleteUnindexed(t.Context(), ref.ID); !errors.Is(err, ErrInvalid) {
		t.Fatal("ambiguous locator")
	}
	delete(remote.entries, prefix+wrong.name()+".ready")
	for range 2 {
		if err := j.DeleteUnindexed(t.Context(), ref.ID); err != nil {
			t.Fatal(err)
		}
	}
	if m, err := j.Inspect(t.Context(), ref); err != nil || m.State != "deleted" {
		t.Fatalf("not deleted: %v %+v", err, m)
	}
	if m, err := j.Inspect(t.Context(), other); err != nil || m.State != "verified" {
		t.Fatalf("neighbor affected: %v %+v", err, m)
	}
}
