package capture

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/fixtures"
	"github.com/lazu-ai/lazu/internal/storage"
	"github.com/tidwall/gjson"
)

type packRemote struct {
	*memoryArchive
	calls              sync.Mutex
	puts, gets, ranges int
	fail               bool
}

func newPackRemote() *packRemote {
	return &packRemote{memoryArchive: &memoryArchive{entries: map[string][]byte{}}}
}
func (m *packRemote) CreateArchive(ctx context.Context, key string, src io.ReadSeeker, size int64, sha, md string) error {
	m.calls.Lock()
	defer m.calls.Unlock()
	m.puts++
	if m.fail {
		return ErrUnavailable
	}
	data, err := io.ReadAll(src)
	if err != nil {
		return err
	}
	digest, checksum := sha256.Sum256(data), md5.Sum(data)
	if size != int64(len(data)) || sha != hex.EncodeToString(digest[:]) || md != base64.StdEncoding.EncodeToString(checksum[:]) {
		return ErrInvalid
	}
	m.Lock()
	defer m.Unlock()
	if old, exists := m.entries[key]; exists && !bytes.Equal(old, data) {
		return ErrInvalid
	}
	m.entries[key] = data
	return nil
}
func (m *packRemote) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	m.calls.Lock()
	m.gets++
	m.calls.Unlock()
	return m.memoryArchive.Get(ctx, key)
}
func (m *packRemote) GetRange(_ context.Context, key string, first, last int64) (io.ReadCloser, error) {
	m.calls.Lock()
	m.ranges++
	m.calls.Unlock()
	m.Lock()
	defer m.Unlock()
	data := m.entries[key]
	if first < 0 || last >= int64(len(data)) || first > last {
		return nil, ErrInvalid
	}
	return io.NopCloser(bytes.NewReader(data[first : last+1])), nil
}

func packedJournal(t *testing.T, cfg Config) *Journal {
	t.Helper()
	cfg.PackPercent = 100
	j := journal(t, cfg)
	t.Cleanup(func() { drain(t, j); _ = j.packs.db.Close() })
	return j
}

func packedFixture(t *testing.T, j *Journal, r Ref, body, reply []byte, reason string) {
	t.Helper()
	s, err := j.Start(r)
	if err != nil || !s.Packed() {
		t.Fatalf("missing session: %v", err)
	}
	defer s.End()
	for _, side := range []string{ClientRequest, UpstreamRequest, UpstreamResponse, ClientResponse} {
		data := body
		status, send := 0, 0
		if side == UpstreamRequest || side == UpstreamResponse {
			send = 1
		}
		stop := ""
		if side == UpstreamResponse || side == ClientResponse {
			data = reply
			status = 200
			stop = reason
		}
		b := s.Begin(side, send, status)
		for len(data) > 0 {
			n := min(len(data), 353)
			if err = b.Observe(data[:n]); err != nil {
				t.Fatal(err)
			}
			data = data[n:]
		}
		b.Finish(status, stop)
	}
}

func exportPacked(t *testing.T, j *Journal, r Ref, index int) []byte {
	t.Helper()
	m, err := j.Inspect(t.Context(), r)
	if err != nil || len(m.Bodies) <= index || m.Version != 2 || m.Missing {
		t.Fatalf("inspect: %v %+v", err, m)
	}
	var out bytes.Buffer
	if err = j.ExportManifest(t.Context(), m, index, &out); err != nil {
		t.Fatal(err)
	}
	d := sha256.Sum256(out.Bytes())
	if hex.EncodeToString(d[:]) != m.Bodies[index].Digest || int64(out.Len()) != m.Bodies[index].Bytes {
		t.Fatal("wrong representation digest")
	}
	return out.Bytes()
}

func TestPackedRoundTripAndErasure(t *testing.T) {
	remote := newPackRemote()
	cfg := testConfig(t)
	cfg.Remote = remote
	j := packedJournal(t, cfg)
	image := []byte("\x89PNG\x00a synthetic private binary")
	encoded := base64.StdEncoding.EncodeToString(image)
	data := []byte(fmt.Sprintf(`{ "model":"test","messages":[{"role":"system","content":"secret private text"},{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,%s","detail":"low"}},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"%s"}},{"type":"image_url","image_url":{"url":"data:image/png;base64,%s","detail":"high"}}]}], "tools":[{"function":{"name":"call"}}], "x":9007199254740993 }`, encoded, encoded, encoded))
	reply := []byte(fixtures.Raw(t, "deepseek/chat_tool_call.sse"))
	r, r2 := testRef(), testRef()
	packedFixture(t, j, r, data, reply, "closed_early")
	packedFixture(t, j, r2, data, reply, "")
	drain(t, j)
	if remote.puts != 0 || remote.gets != 0 {
		t.Fatal("request reached remote")
	}
	for _, i := range []int{0, 1} {
		if !bytes.Equal(exportPacked(t, j, r, i), data) {
			t.Fatal("input changed")
		}
	}
	m, err := j.Inspect(t.Context(), r)
	if err != nil || m.State != "local" || len(m.Bodies) != 4 || !m.Bodies[2].Complete || m.Bodies[2].Representation != "folded_json" {
		t.Fatalf("manifest: %+v %v", m, err)
	}
	rd := m.packed
	binary := contentBlock(j.packs.scope(r), r.name()[:10], image)
	var count int
	for _, v := range rd.rec.Content[0].Refs {
		if v == "b"+binary.id[13:] {
			count++
		}
	}
	if count != 3 || rd.rec.Content[1].Alias == nil || rd.rec.Content[3].Alias == nil {
		t.Fatalf("lost asset positions or aliases: %+v", rd.rec.Content)
	}
	block, err := rd.block(t.Context(), binary.id)
	if err != nil || !bytes.Equal(block.data, image) {
		t.Fatal("original image missing")
	}
	if err = j.packs.db.QueryRow("SELECT count(*) FROM entries WHERE id=?", binary.id).Scan(&count); err != nil || count != 1 {
		t.Fatal("asset was duplicated")
	}
	result := exportPacked(t, j, r, 3)
	if bytes.Contains(result, []byte("data: ")) || !gjson.GetBytes(result, "choices.0.message.tool_calls.0.function.arguments").Exists() {
		t.Fatal("lost folded call")
	}
	var buf bytes.Buffer
	if err = j.Export(t.Context(), r, 0, &buf); err != nil || !bytes.Equal(data, buf.Bytes()) {
		t.Fatal("direct export", err)
	}
	another := r
	another.Project++
	if m, err := j.Inspect(t.Context(), another); err != nil || len(m.Bodies) != 0 {
		t.Fatal("scope leak", err)
	}
	inspectCiphertext := func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		p, e := os.ReadFile(path)
		if bytes.Contains(p, []byte("secret private text")) || bytes.Contains(p, image) || bytes.Contains(p, []byte(encoded)) {
			t.Fatal("plaintext persisted")
		}
		return e
	}
	if err = filepath.WalkDir(cfg.Dir, inspectCiphertext); err != nil {
		t.Fatal(err)
	}
	// An independent worker seals the shared volume across process restarts.
	worker := packedJournal(t, cfg)
	if err = worker.Recover(t.Context(), time.Now()); err != nil || remote.puts != 0 {
		t.Fatal("early publish", err)
	}
	if err = worker.Recover(t.Context(), time.Now().Add(16*time.Minute)); err != nil || remote.puts != 1 || remote.gets != 1 {
		t.Fatalf("publish %v puts=%d gets=%d", err, remote.puts, remote.gets)
	}
	if !bytes.Equal(exportPacked(t, j, r2, 0), data) || remote.ranges == 0 {
		t.Fatal("remote restore failed")
	}
	if err = j.Delete(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if m, err = j.Inspect(t.Context(), r); err != nil || len(m.Bodies) != 0 || m.State != "deleted" {
		t.Fatal("resurrected", err)
	}
	if !bytes.Equal(exportPacked(t, j, r2, 0), data) {
		t.Fatal("erased shared asset")
	}
	// Simulate a new volume. Only the encrypted remote index is available.
	cfg.Dir = testConfig(t).Dir
	restored := packedJournal(t, cfg)
	if err = restored.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(exportPacked(t, restored, r2, 0), data) {
		t.Fatal("index rebuild failed")
	}
	if m, err = restored.Inspect(t.Context(), r); err != nil || len(m.Bodies) != 0 {
		t.Fatal("remote erasure ignored")
	}
	if err = restored.DeleteUnindexed(t.Context(), r2.ID); err != nil {
		t.Fatal(err)
	}
	if m, err = restored.Inspect(t.Context(), r2); err != nil || m.State != "deleted" {
		t.Fatal("unindexed erasure")
	}
}

func TestPackedPartialAndCancel(t *testing.T) {
	j := packedJournal(t, testConfig(t))
	before := common.SnapshotHotPathMetrics().Counters
	r, r2 := testRef(), testRef()
	stream := []byte("data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\n")
	packedFixture(t, j, r, []byte("{}"), append(bytes.Clone(stream), []byte("data: BAD!\n\n")...), "read_error")
	packedFixture(t, j, r2, []byte("{}"), stream, "client_canceled")
	drain(t, j)
	for _, ref := range []Ref{r, r2} {
		m, err := j.Inspect(t.Context(), ref)
		if err != nil || len(m.Bodies) < 4 || m.Bodies[2].Complete || gjson.GetBytes(exportPacked(t, j, ref, 2), "choices.0.message.content").String() != "hello" {
			t.Fatal("lost partial", err, m)
		}
		if ref == r {
			if len(m.Bodies) != 5 || m.Bodies[4].Side != faultSide || !bytes.Contains(exportPacked(t, j, r, 4), []byte("BAD!")) || m.Bodies[4].Bytes > maxFaultBytes {
				t.Fatal("fault fragment missing", m)
			}
		} else if len(m.Bodies) != 4 {
			t.Fatal("unnecessary client fault fragment")
		}
	}
	after := common.SnapshotHotPathMetrics().Counters
	var size int64
	for _, ref := range []Ref{r, r2} {
		m, err := j.Inspect(t.Context(), ref)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range m.Bodies[:4] {
			size += b.Bytes
		}
	}
	for name, want := range map[string]int64{
		"observed_bytes": int64(8 + 4*len(stream) + 2*len("data: BAD!\n\n")),
		"logical_bytes":  size, "committed": 2, "folded_bodies": 4, "partial_bodies": 4,
		"fault": 1, "fault.invalid_event": 1,
	} {
		k := "capture.pack." + name
		if got := after[k] - before[k]; got != want {
			t.Errorf("%s: got %d, want %d", name, got, want)
		}
	}
}

func TestPackedOrderedRetryAndRestartDedup(t *testing.T) {
	cfg := testConfig(t)
	remote := newPackRemote()
	cfg.Remote = remote
	r, r2 := testRef(), testRef()
	first := packedJournal(t, cfg)
	first.packs.target = 1
	body := []byte(`{"messages":[{"role":"user","content":"original message"}],"tools":[{"name":"T"}]}`)
	response := []byte(`{"answer":"A"}`)
	packedFixture(t, first, r, body, response, "")
	drain(t, first)
	other := packedJournal(t, cfg)
	other.packs.target = 1
	packedFixture(t, other, r2, body, response, "")
	drain(t, other)
	var volumeCount, secondItems int
	if err := other.packs.db.QueryRow("SELECT COUNT(*),MIN(items) FROM volumes").Scan(&volumeCount, &secondItems); err != nil || volumeCount != 2 || secondItems != 1 {
		t.Fatalf("not deduplicated %v %d %d", err, volumeCount, secondItems)
	}
	remote.fail = true
	if err := first.Recover(t.Context(), time.Now()); err == nil || remote.puts != 1 {
		t.Fatal("published beyond failed dependency")
	}
	remote.fail = false
	remote.corrupt = true
	if err := first.Recover(t.Context(), time.Now()); !errors.Is(err, ErrInvalid) || remote.puts != 2 {
		t.Fatalf("corrupt sample: %v", err)
	}
	if !bytes.Equal(exportPacked(t, other, r2, 0), body) {
		t.Fatal("local copy lost")
	}
	remote.corrupt = false
	if err := other.Recover(t.Context(), time.Now()); err != nil || remote.puts != 4 || remote.gets != 2 {
		t.Fatalf("retry %v %d %d", err, remote.puts, remote.gets)
	}
	if !bytes.Equal(exportPacked(t, other, r2, 0), body) {
		t.Fatal("cross-pack reference lost")
	}
	if _, err := SweepRemote(t.Context(), remote, 180, time.Now().AddDate(0, 0, 30)); err != nil || len(remote.entries) != 0 {
		t.Fatal("remote expiry failed", err)
	}
	if err := other.Recover(t.Context(), time.Now().AddDate(0, 0, 30)); err != nil {
		t.Fatal("local expiry failed", err)
	}
	if err := other.packs.db.QueryRow("SELECT count(*) FROM entries").Scan(&volumeCount); err != nil || volumeCount != 0 {
		t.Fatal("expired index remains")
	}
}

func TestPackedScopeAndCollisionGuard(t *testing.T) {
	cfg := testConfig(t)
	j := packedJournal(t, cfg)
	r := testRef()
	day := r.name()[:10]
	item := contentBlock(j.packs.scope(r), day, []byte("same"))
	if err := j.packs.append(day, []block{item}); err != nil {
		t.Fatal(err)
	}
	item.proof[0] ^= 1
	if err := j.packs.append(day, []block{item}); !errors.Is(err, ErrInvalid) {
		t.Fatal("short ID collision accepted")
	}
	r.Project++
	if other := contentBlock(j.packs.scope(r), day, item.data); other.id == item.id {
		t.Fatal("cross-project dedup")
	}
	r.Project--
	r.ID = "not-ulid"
	r.Started = time.Now().AddDate(0, 0, -1).Unix()
	if other := contentBlock(j.packs.scope(r), day, item.data); other.id == item.id {
		t.Fatal("cross-day dedup")
	}
	cfg.Key = bytes.Repeat([]byte{7}, 32)
	if wrong, err := New(cfg); err == nil {
		drain(t, wrong)
		t.Fatal("opened volume with wrong key")
	}
}

func TestPackedLargeBinaryAndParts(t *testing.T) {
	j := packedJournal(t, testConfig(t))
	r := testRef()
	data := bytes.Repeat([]byte{0xff, 0x00, 0x01, 0x02}, (parseWindow>>2)+25)
	r.Part = 2
	s, err := j.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	b := s.Begin(Artifact, 0, 0)
	if err = b.Observe(data); err != nil {
		t.Fatal(err)
	}
	b.Finish(0, "")
	s.End()
	drain(t, j)
	parts, err := j.Parts(t.Context(), r)
	if err != nil || len(parts) != 1 || parts[0] != 2 {
		t.Fatal("wrong parts", parts, err)
	}
	if !bytes.Equal(exportPacked(t, j, r, 0), data) {
		t.Fatal("binary content changed")
	}
}

func TestPackedConversationGrowth(t *testing.T) {
	cfg := testConfig(t)
	remote := newPackRemote()
	cfg.Remote = remote
	j := packedJournal(t, cfg)
	var messages []string
	for i := 0; i < 701; i++ {
		if i < 90 {
			raw := make([]byte, 20<<10)
			rand.Read(raw)
			messages = append(messages, fmt.Sprintf(`{"role":"user","content":[{"image_url":{"url":"data:image/png;base64,%s","detail":"auto"}}]}`, base64.StdEncoding.EncodeToString(raw)))
		} else {
			messages = append(messages, fmt.Sprintf(`{"role":"assistant","content":"%06d%s"}`, i, strings.Repeat("x", 750)))
		}
	}
	tools := strings.Repeat("T", 46<<10)
	var ids []Ref
	var inputs [][]byte
	total := 0
	for _, n := range []int{693, 696, 698, 701} {
		body := []byte(fmt.Sprintf(`{"messages":[%s],"tools":[{"name":"test","description":"%s"}],"stream":true}`, strings.Join(messages[:n], ","), tools))
		ref := testRef()
		ids = append(ids, ref)
		inputs = append(inputs, body)
		total += len(body)
		packedFixture(t, j, ref, body, []byte(fixtures.Raw(t, "deepseek/chat_text.sse")), "")
	}
	drain(t, j)
	if err := j.Recover(t.Context(), time.Now().Add(16*time.Minute)); err != nil {
		t.Fatal(err)
	}
	var stored, items int
	if err := j.packs.db.QueryRow("SELECT SUM(bytes),SUM(items) FROM volumes").Scan(&stored, &items); err != nil {
		t.Fatal(err)
	}
	for i, ref := range ids {
		if !bytes.Equal(exportPacked(t, j, ref, 0), inputs[i]) {
			t.Fatal("history changed")
		}
	}
	t.Logf("%d input bytes, %d packed bytes, %d unique entries, %d PUTs", total, stored, items, remote.puts)
	if remote.puts != 1 || stored > total/3 || items > 850 {
		t.Fatal("unbounded duplicate history")
	}
	// Request order and multiplicity survive edits and branches.
	m, err := j.Inspect(t.Context(), ids[3])
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, ref := range m.packed.rec.Content[0].Refs {
		if ref[0] == 'b' {
			count++
		}
	}
	if count != 90 {
		t.Fatal("expected 90 binary positions", count)
	}
}

func TestPackedLargeInlineMedia(t *testing.T) {
	j := packedJournal(t, testConfig(t))
	ref := testRef()
	png := make([]byte, 9<<20+71)
	rand.Read(png)
	wire := base64.StdEncoding.EncodeToString(png)
	data := []byte(fmt.Sprintf(`{"messages":[{"text":"escaped \"quote\"","image":"data:image/png;base64,%s"},{"inlineData":{"mimeType":"image/png","data":"%s"}}]}`, wire, wire))
	s, err := j.Start(ref)
	if err != nil {
		t.Fatal(err)
	}
	b := s.Begin(ClientRequest, 0, 0)
	if err = b.Observe(data); err != nil {
		t.Fatal(err)
	}
	b.Finish(0, "")
	s.End()
	drain(t, j)
	m, err := j.Inspect(t.Context(), ref)
	if err != nil || m.packed == nil {
		t.Fatal(err, m.State)
	}
	count := 0
	unique := map[string]bool{}
	for _, part := range m.packed.rec.Content[0].Refs {
		if part[0] == 'b' {
			count++
			unique[part] = true
		}
	}
	if count != 2*len(unique) || len(unique) != (len(png)+dataBlock-1)/dataBlock {
		t.Fatalf("binary refs: %d positions, %d unique", count, len(unique))
	}
	if !bytes.Equal(exportPacked(t, j, ref, 0), data) {
		t.Fatal("large image changed")
	}
}

func TestPackedSharedWritersAndExclusions(t *testing.T) {
	cfg := testConfig(t)
	cfg.Allowed = func(r Ref) bool { return r.Project == 9 }
	one, two := packedJournal(t, cfg), packedJournal(t, cfg)
	var ids []Ref
	var writes sync.WaitGroup
	for i := 0; i < 40; i++ {
		ref := testRef()
		ids = append(ids, ref)
		j := one
		if i%2 == 0 {
			j = two
		}
		writes.Go(func() {
			s, err := j.Start(ref)
			if err != nil {
				t.Error(err)
				return
			}
			b := s.Begin(ClientRequest, 0, 0)
			_ = b.Observe([]byte(`{"messages":[{"role":"user","content":"shared"}]}`))
			b.Finish(0, "")
			s.End()
		})
	}
	writes.Wait()
	excluded := testRef()
	excluded.Project = 7
	if s, err := two.Start(excluded); s != nil || err != nil {
		t.Fatal("exclusion bypassed")
	}
	drain(t, one)
	drain(t, two)
	var size int
	if err := one.packs.db.QueryRow("SELECT count(*) FROM entries").Scan(&size); err != nil || size != 41 {
		t.Fatalf("dedup or concurrent commit failure %d %v", size, err)
	}
	for _, ref := range ids {
		if len(exportPacked(t, two, ref, 0)) == 0 {
			t.Fatal("shared read lost")
		}
	}
	if one.packs.resident.Load() != 0 || two.packs.resident.Load() != 0 || one.queued.Load() != 0 || two.queued.Load() != 0 {
		t.Fatal("memory budget leak")
	}
}

func TestPackedBeforePublishIntegrityAndPressure(t *testing.T) {
	remote := newPackRemote()
	cfg := testConfig(t)
	cfg.Remote = remote
	j := packedJournal(t, cfg)
	j.packs.target = 1
	ref := testRef()
	packedFixture(t, j, ref, []byte(`{"messages":["one"]}`), []byte("{}"), "")
	drain(t, j)
	var name string
	if err := j.packs.db.QueryRow("SELECT name FROM volumes").Scan(&name); err != nil {
		t.Fatal(err)
	}
	path := j.packs.path(name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[0] ^= 1
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = j.Recover(t.Context(), time.Now()); err == nil || remote.puts != 0 {
		t.Fatalf("accepted corrupt pack %v %d", err, remote.puts)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal("corrupt local pack discarded")
	}
	cfg.MinFreeBytes = 1 << 61
	j2 := packedJournal(t, cfg)
	if _, err = j2.Start(testRef()); !errors.Is(err, ErrFull) {
		t.Fatal("free space reserve ignored")
	}
}

func TestPackedTornTailAndClientOriginal(t *testing.T) {
	cfg := testConfig(t)
	j := packedJournal(t, cfg)
	ref := testRef()
	packedFixture(t, j, ref, []byte(`{"messages":["one","one","two"]}`), []byte("{}"), "")
	drain(t, j)
	var name string
	if err := j.packs.db.QueryRow("SELECT name FROM volumes").Scan(&name); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(j.packs.path(name), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("torn append never committed"))
	f.Close()
	j2 := packedJournal(t, cfg)
	ref2 := testRef()
	data := []byte(`{"messages":["two","one","new","one"]}`)
	packedFixture(t, j2, ref2, data, []byte("{}"), "")
	drain(t, j2)
	if !bytes.Equal(exportPacked(t, j2, ref, 0), []byte(`{"messages":["one","one","two"]}`)) || !bytes.Equal(exportPacked(t, j2, ref2, 0), data) {
		t.Fatal("history edit changed a sibling")
	}
}

func TestPackedRelativeDataDirectory(t *testing.T) {
	cfg := testConfig(t)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Dir, err = filepath.Rel(cwd, cfg.Dir)
	if err != nil {
		t.Fatal(err)
	}
	j := packedJournal(t, cfg)
	ref := testRef()
	packedFixture(t, j, ref, []byte("{}"), []byte("{}"), "")
	drain(t, j)
	if string(exportPacked(t, j, ref, 0)) != "{}" {
		t.Fatal("relative data volume unreadable")
	}
}

func TestPackedSampleAndCompatibility(t *testing.T) {
	cfg := testConfig(t)
	cfg.PackPercent = 5
	j := journal(t, cfg)
	defer j.packs.db.Close()
	var selected, old Ref
	n := 0
	for i := 0; i < 10000; i++ {
		ref := testRef()
		ref.ID = fmt.Sprintf("req_%d", i)
		ok := j.SelectPacked(ref)
		if ok != (common.RolloutBucket(ref.ID) < cfg.PackPercent) {
			t.Fatal("mismatched rollout")
		}
		if ok {
			n++
			selected = ref
		} else {
			old = ref
		}
		ref.Part = 55
		if j.SelectPacked(ref) != ok {
			t.Fatal("different part sample")
		}
	}
	if n < 425 || n > 575 {
		t.Fatal(n)
	}
	packedFixture(t, j, selected, []byte("{}"), []byte("{}"), "")
	s, err := j.Start(old)
	if err != nil || s.Packed() {
		t.Fatal("wrong legacy plan")
	}
	b := s.Begin(ClientRequest, 0, 0)
	_ = b.Observe([]byte("legacy"))
	b.Finish(0, "")
	s.End()
	drain(t, j)
	m, err := j.Inspect(t.Context(), old)
	if err != nil || m.Version != 1 {
		t.Fatal("legacy unreadable", err)
	}
	if err := j.Delete(t.Context(), selected); err != nil {
		t.Fatal(err)
	}
	if m, err := j.Inspect(t.Context(), selected); err != nil || m.State != "deleted" {
		t.Fatal(err, m.State)
	}
}

func TestPackedConfigRejectsUnsafeDefaults(t *testing.T) {
	old := common.ModelLogEnabled
	common.ModelLogEnabled = true
	t.Cleanup(func() { common.ModelLogEnabled = old })
	t.Setenv("LAZU_CAPTURE_MODE", "packed")
	t.Setenv("LAZU_CAPTURE_PACK_PERCENT", "5")
	t.Setenv("LAZU_CAPTURE_KEY", strings.Repeat("A", 43)+"=")
	t.Setenv("LAZU_CAPTURE_PROJECTS", "*")
	for key, bad := range map[string]string{
		"LAZU_CAPTURE_PACK_PERCENT": "five",
		"LAZU_CAPTURE_PACK_MINUTES": "1441",
		"LAZU_CAPTURE_PACK_MIB":     "513",
		"LAZU_CAPTURE_QUEUE_MIB":    "-1",
		"LAZU_CAPTURE_30D_FROM":     "2025-02-29",
		"LAZU_CAPTURE_RESERVE_MIB":  "20g",
		"LAZU_CAPTURE_SLOTS":        "0",
		"LAZU_CAPTURE_FREE_MIB":     "4398046511104",
	} {
		t.Run(key, func(t *testing.T) {
			t.Setenv(key, bad)
			if _, err := FromEnvironment(); err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("accepted %s or wrong error: %v", key, err)
			}
		})
	}
}

type pagedArchive struct {
	*memoryArchive
	batches []int
	cursor  string
}

func (a *pagedArchive) VisitPrefix(ctx context.Context, prefix string, visit func(storage.ObjectInfo) error) error {
	keys, err := a.ListByPrefix(ctx, prefix)
	if err != nil {
		return err
	}
	slices.SortFunc(keys, func(x, y storage.ObjectInfo) int { return strings.Compare(x.Key, y.Key) })
	for _, k := range keys {
		if err = visit(k); err != nil {
			return err
		}
	}
	return nil
}
func (a *pagedArchive) VisitPrefixAfter(ctx context.Context, prefix, after string, visit func(storage.ObjectInfo) error) error {
	a.cursor = after
	// Deliberately ignore the seek. The client must still enforce the date.
	return a.VisitPrefix(ctx, prefix, visit)
}
func (a *pagedArchive) DeleteBatch(ctx context.Context, keys []string) error {
	a.batches = append(a.batches, len(keys))
	for _, k := range keys {
		if err := a.Delete(ctx, k); err != nil {
			return err
		}
	}
	return nil
}

func TestPackedCutoverPreservesHistory(t *testing.T) {
	t.Setenv("LAZU_CAPTURE_30D_FROM", "2026-03-02")
	now := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	a := &pagedArchive{memoryArchive: &memoryArchive{entries: map[string][]byte{}}}
	c := testConfig(t)
	c.ShortFrom = "2026-03-02"
	c.KeepDays = 180
	j := journal(t, c)
	dates := map[string]bool{"2025-09-02": true, "2026-03-01": false, "2026-03-02": true, "2026-03-03": false}
	for day, want := range dates {
		name := day + "/opaque.000000.ready"
		if j.expired(name, now) != want {
			t.Fatalf("wrong local policy for %s", day)
		}
		a.entries[prefix+name] = nil
	}
	for i := 0; i < 503; i++ {
		a.entries[fmt.Sprintf("%s2026-03-02/%d.deleted", prefix, i)] = nil
	}
	keep := []string{prefix + "2026-03-01/opaque.000000.ready", prefix + "2026-03-03/opaque.000000.ready", prefix + "0000-xx-xx/skip", packPrefix + "2026-03-01/unrelated", "outside/2026-03-01/x"}
	for _, k := range keep {
		a.entries[k] = nil
	}
	a.entries[packPrefix+"2026-03-02/"+strings.Repeat("a", 32)+".pack"] = nil
	if n, err := SweepRemote(t.Context(), a, 180, now); err != nil || n != 506 || a.cursor != prefix+"2026-03-02/" || !slices.Equal(a.batches, []int{1, 500, 4, 1}) {
		t.Fatal(n, err, a.cursor, a.batches)
	}
	if len(a.entries) != len(keep) {
		t.Fatal("wrong survivors", len(a.entries))
	}
	for _, k := range keep {
		if _, ok := a.entries[k]; !ok {
			t.Fatal("lost protected partition", k)
		}
	}
	if n, err := SweepRemote(t.Context(), a, 180, now); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	t.Setenv("LAZU_CAPTURE_30D_FROM", "bad")
	if _, err := SweepRemote(t.Context(), a, 180, now.AddDate(1, 0, 0)); err == nil || len(a.entries) != len(keep) {
		t.Fatal("unsafe cleanup")
	}
}

func TestPackedReconcileAfterPublish(t *testing.T) {
	cfg := testConfig(t)
	remote := newPackRemote()
	cfg.Remote = remote
	j := packedJournal(t, cfg)
	j.packs.target = 1
	ref := testRef()
	packedFixture(t, j, ref, []byte("{}"), []byte("{}"), "")
	drain(t, j)
	var name string
	if err := j.packs.db.QueryRow("SELECT name FROM volumes").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if err := j.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	path := j.packs.path(name)
	if err := os.WriteFile(path, remote.entries[packPrefix+name], 0600); err != nil {
		t.Fatal(err)
	}
	other := j.packs.path(name[:11] + strings.Repeat("0", 32) + ".pack")
	if err := os.WriteFile(other, []byte("unconfirmed"), 0600); err != nil {
		t.Fatal(err)
	}
	restored := packedJournal(t, cfg)
	if err := restored.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("published copy still on disk", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("unknown pack discarded", err)
	}
	if !bytes.Equal(exportPacked(t, restored, ref, 0), []byte("{}")) || remote.puts != 1 {
		t.Fatal("publication retried or lost")
	}
	if err := restored.Recover(t.Context(), time.Now().AddDate(0, 0, cfg.KeepDays)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired orphan retained", err)
	}
}

func TestPackedWALCrashRecovery(t *testing.T) {
	input := []byte(`{"messages":["a","a","after restart"],"image":"data:image/png;base64,AQIDBA=="}`)
	cfg := testConfig(t)
	r := testRef()
	if dir := os.Getenv("LAZU_TEST_PACKED_CRASH_DIR"); dir != "" {
		cfg.Dir = dir
		j := packedJournal(t, cfg)
		r.ID = os.Getenv("LAZU_TEST_PACKED_REF")
		packedFixture(t, j, r, input, []byte("{}"), "")
		// Simulate a kill after a synced commit, without Drain, seal or upload.
		deadline := time.Now().Add(10 * time.Second)
		for (len(j.slots) > 0 || j.packs.committing.Load() > 0) && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if len(j.slots) != 0 || j.packs.committing.Load() != 0 {
			t.Fatal("commit did not finish")
		}
		proc, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		if err = proc.Kill(); err != nil {
			t.Fatal(err)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestPackedWALCrashRecovery$")
	cmd.Env = append(os.Environ(), "LAZU_TEST_PACKED_CRASH_DIR="+cfg.Dir, "LAZU_TEST_PACKED_REF="+r.ID)
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("survived kill: %s", out)
	}
	remote := newPackRemote()
	cfg.Remote = remote
	j := packedJournal(t, cfg)
	if !bytes.Equal(exportPacked(t, j, r, 0), input) {
		t.Fatal("lost committed record")
	}
	if err := j.Recover(t.Context(), time.Now().Add(16*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(exportPacked(t, j, r, 0), input) || remote.puts != 1 {
		t.Fatal("remote restore after kill")
	}
}

func TestPackedFinishedSessionReleasesSlotBeforeSync(t *testing.T) {
	cfg := testConfig(t)
	cfg.Slots = 1
	j := packedJournal(t, cfg)
	tx, err := j.packs.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a, b := testRef(), testRef()
	packedFixture(t, j, a, []byte("{}"), []byte("{}"), "")
	limit := time.Now().Add(3 * time.Second)
	for len(j.slots) > 0 && time.Now().Before(limit) {
		time.Sleep(time.Millisecond)
	}
	if len(j.slots) != 0 || j.packs.committing.Load() != 1 || j.packs.resident.Load() == 0 {
		t.Fatal("live stream tied to blocked sync")
	}
	packedFixture(t, j, b, []byte("{}"), []byte("{}"), "")
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	drain(t, j)
	if j.packs.committing.Load() != 0 || j.packs.resident.Load() != 0 {
		t.Fatal("drain returned too early")
	}
	for _, r := range []Ref{a, b} {
		if !bytes.Equal(exportPacked(t, j, r, 0), []byte("{}")) {
			t.Fatal("commit lost")
		}
	}
}

func TestPackedDispatchSnapshot(t *testing.T) {
	j := packedJournal(t, testConfig(t))
	r := testRef()
	s, err := j.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	src := dto.UsageMeasurement{Input: dto.UsageSourceProvider}
	s.RecordDispatch(dto.Dispatch{Sequence: 1, ChannelID: 9, KeyIndex: 3, UpstreamRequestID: "hidden", Input: 7, UsageSource: &src, Aggregation: "sample_hit"})
	src.Input = dto.UsageSourceLocalEstimate
	s.End()
	drain(t, j)
	m, err := j.Inspect(t.Context(), r)
	if err != nil || len(m.Dispatches) != 1 || m.Dispatches[0].Input != 7 || m.Dispatches[0].UsageSource.Input != dto.UsageSourceProvider {
		t.Fatal("invalid dispatch snapshot", err)
	}
	body, err := json.Marshal(m.Dispatches)
	if err != nil || bytes.Contains(body, []byte("hidden")) || bytes.Contains(body, []byte("channel_id")) || bytes.Contains(body, []byte("key_index")) {
		t.Fatal("unnecessary identifiers retained")
	}
}

// A missing finish marker (for example, a saturated producer queue) must
// still commit the complete observed prefix in order on session shutdown.
func TestPackedRequestChunksStaySeparateUntilNeeded(t *testing.T) {
	p := &packStore{j: &Journal{cfg: Config{QueueBytes: 8 << 20}}}
	for _, side := range []string{ClientRequest, UpstreamRequest} {
		r := recordBuilder{p: p, day: time.Now().UTC().Format(time.DateOnly), streams: map[int]*bodyBuilder{}}
		var want []byte
		for i, n := range []int{chunkSize, chunkSize, 53} {
			segment := bytes.Repeat([]byte{byte('a' + i)}, n)
			r.ingest(piece{tag: bodyTag(1, side, 1), data: segment})
			want = append(want, segment...)
		}
		b := r.streams[0]
		if r.err != nil || b == nil || len(b.input) != 3 || len(b.raw) != 0 || b.buffered != len(want) {
			t.Fatal("input copied before finalization", side, r.err)
		}
		r.finishBody(b)
		hash := sha256.Sum256(want)
		if r.err != nil || len(b.input) > 0 || b.size != int64(len(want)) || !bytes.Equal(b.digest.Sum(nil), hash[:]) {
			t.Fatal("observed prefix was not reconstructed", side, r.err)
		}
		r.uncharge(r.charged)
	}
}

func TestMediaExchangeKeepsOnlyInputAndOutputEvidence(t *testing.T) {
	j := packedJournal(t, testConfig(t))
	r := testRef()
	s, err := j.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	input := []byte(`{"prompt":"draw a tree"}`)
	b := s.Begin(ClientRequest, 0, 0)
	if err = b.Observe(input); err != nil {
		t.Fatal(err)
	}
	b.Finish(0, "")
	output := bytes.Repeat([]byte("data: malformed secret signed link\n"), 8192)
	sum := sha256.Sum256(output)
	digest := hex.EncodeToString(sum[:])
	for _, side := range []string{ClientResponse, UpstreamResponse} {
		b = s.Begin(side, 1, 200)
		if side == ClientResponse {
			s.MediaResults()
		}
		b.EventStream()
		if err = b.Observe(output); err != nil {
			t.Fatal(err)
		}
		b.Finish(200, "closed_early")
	}
	RecordFile(WithSession(t.Context(), s), 0, "file-test", "image/png", digest, int64(len(output)), 8, 9, nil)
	s.End()
	drain(t, j)
	m, err := j.Inspect(t.Context(), r)
	if err != nil || len(m.Bodies) != 4 || m.Missing || !bytes.Equal(exportPacked(t, j, r, 0), input) {
		t.Fatal(err, m)
	}
	for i, b := range m.Bodies[1:] {
		if b.Representation != "media_metadata" || b.Bytes != 0 || b.ObservedDigest != digest || b.Received != int64(len(output)) || len(exportPacked(t, j, r, i+1)) != 0 {
			t.Fatal(b)
		}
	}
	if m.Bodies[3].FileID != "file-test" || m.Bodies[3].Width != 8 || m.Bodies[3].Height != 9 {
		t.Fatal(m.Bodies[3])
	}
}

func TestPagedIndexRecoveryAndUTCSeal(t *testing.T) {
	cfg := testConfig(t)
	remote := newPackRemote()
	cfg.Remote = remote
	cfg.PackAge = 24 * time.Hour
	cfg.PackTarget = 512 << 20
	j := packedJournal(t, cfg)
	p := j.packs
	r := testRef()
	day := r.name()[:10]
	var blocks []block
	for i := 0; i < indexBatch*3+11; i++ {
		blocks = append(blocks, contentBlock(p.scope(r), day, []byte(fmt.Sprint(i))))
	}
	if err := p.append(day, blocks); err != nil {
		t.Fatal(err)
	}
	input := []byte(`{"messages":[{"role":"user","content":"restore me"}]}`)
	packedFixture(t, j, r, input, []byte("ok"), "")
	drain(t, j)
	midnight, _ := time.Parse(time.DateOnly, day)
	midnight = midnight.Add(24 * time.Hour)
	if err := p.sealDue(t.Context(), midnight.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := p.publish(t.Context()); err != nil || remote.puts != 0 {
		t.Fatal("premature publication", err)
	}
	if !bytes.Equal(exportPacked(t, j, r, 0), input) {
		t.Fatal("local read")
	}
	if err := p.sealDue(t.Context(), midnight); err != nil {
		t.Fatal(err)
	}
	if err := p.publish(t.Context()); err != nil || remote.puts != 1 {
		t.Fatal("publication", err)
	}
	cfg.Dir = testConfig(t).Dir
	rebuilt := packedJournal(t, cfg)
	if err := rebuilt.packs.restore(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(exportPacked(t, rebuilt, r, 0), input) {
		t.Fatal("remote rebuild")
	}
	var n int
	if err := rebuilt.packs.db.QueryRow("SELECT count(*) FROM entries").Scan(&n); err != nil || n < len(blocks) {
		t.Fatal(n, err)
	}
	for key, data := range remote.entries {
		if !strings.HasSuffix(key, ".pack") {
			continue
		}
		data[len(data)-5] ^= 1
	}
	cfg.Dir = testConfig(t).Dir
	broken := packedJournal(t, cfg)
	if err := broken.packs.restore(t.Context()); err == nil {
		t.Fatal("accepted damaged root")
	}
	if err := broken.packs.db.QueryRow("SELECT count(*) FROM entries").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestExternalInputsAreScopedDurableAndPublishedFirst(t *testing.T) {
	cfg := testConfig(t)
	cfg.ExternalInputs = true
	dst := newPackRemote()
	cfg.Remote = dst
	j := packedJournal(t, cfg)
	r := testRef()
	image := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("private-photo"), 90000)...)
	data := []byte("data:image/png;base64," + base64.StdEncoding.EncodeToString(image))
	input := []byte(fmt.Sprintf(`{"images":["%s","%s"]}`, data, data))
	packedFixture(t, j, r, input, []byte("{}"), "")
	other := testRef()
	other.Project++
	packedFixture(t, j, other, input, []byte("{}"), "")
	drain(t, j)
	if !bytes.Equal(exportPacked(t, j, r, 0), input) {
		t.Fatal("local mismatch")
	}
	var n int
	if err := j.packs.db.QueryRow("SELECT count(*) FROM inputs").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	dst.fail = true
	if err := j.Recover(t.Context(), time.Now().Add(20*time.Minute)); err == nil || len(dst.entries) != 0 {
		t.Fatal("broken dependency was published", err)
	}
	dst.fail = false
	worker := packedJournal(t, cfg)
	if err := worker.Recover(t.Context(), time.Now().Add(20*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(dst.entries) != 3 {
		t.Fatal(len(dst.entries))
	}
	for _, raw := range dst.entries {
		if bytes.Contains(raw, []byte("private-photo")) {
			t.Fatal("unprotected media")
		}
	}
	cfg.Dir = testConfig(t).Dir
	rebuilt := packedJournal(t, cfg)
	if err := rebuilt.Recover(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(exportPacked(t, rebuilt, r, 0), input) {
		t.Fatal("restored mismatch")
	}
	if err := rebuilt.Delete(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(exportPacked(t, rebuilt, other, 0), input) {
		t.Fatal("scope leak")
	}
	if _, err := SweepRemote(t.Context(), dst, 180, time.Now().AddDate(0, 0, 30)); err != nil {
		t.Fatal(err)
	}
	for k := range dst.entries {
		if strings.HasPrefix(k, inputPrefix) {
			t.Fatal("expired input left behind")
		}
	}
}

func TestGeneratedPayloadCannotEnterFaultTail(t *testing.T) {
	for _, raw := range []string{`{"candidates":[{"inlineData":{"data":"abcdef"}}]}`, "data: {\"type\":\"response.image_generation_call.partial_image\",\"partial_image_b64\":\"secret", `{"data":[{"b64_json":"private"}]}`} {
		j := packedJournal(t, testConfig(t))
		ref := testRef()
		packedFixture(t, j, ref, []byte("{}"), []byte(raw), "read_error")
		drain(t, j)
		m, err := j.Inspect(t.Context(), ref)
		if err != nil || len(m.Bodies) != 4 {
			t.Fatal(err, len(m.Bodies))
		}
		for _, b := range m.Bodies[2:] {
			if b.Representation != "media_metadata" || b.Bytes != 0 || b.ObservedDigest != fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) {
				t.Fatal(b)
			}
		}
	}
}

func TestExternalInputCorruptionStopsPublication(t *testing.T) {
	cfg := testConfig(t)
	cfg.ExternalInputs = true
	dst := newPackRemote()
	cfg.Remote = dst
	j := packedJournal(t, cfg)
	ref := testRef()
	data := []byte(`{"images":["data:image/png;base64,iVBORw0KGgo=","data:image/png;base64,iVBORw0KGgo="]}`)
	packedFixture(t, j, ref, data, []byte("{}"), "")
	drain(t, j)
	m, err := j.Inspect(t.Context(), ref)
	if err != nil || len(m.Bodies) != 4 || m.Bodies[0].InputFiles != 2 || m.Bodies[1].InputFiles != 2 {
		t.Fatal(err, m.Bodies)
	}
	var name string
	if err := j.packs.db.QueryRow("SELECT name FROM inputs").Scan(&name); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(j.packs.path(name), 10); err != nil {
		t.Fatal(err)
	}
	if err := j.Recover(t.Context(), time.Now().Add(20*time.Minute)); err == nil || len(dst.entries) != 0 {
		t.Fatal(err, len(dst.entries))
	}
	if _, err := j.packs.db.Exec("DELETE FROM inputs"); err != nil {
		t.Fatal(err)
	}
	if _, err := j.Inspect(t.Context(), ref); err == nil {
		t.Fatal("dangling input accepted")
	}
}

func TestRepeatedInputDoesNotNeedCatalogWriter(t *testing.T) {
	cfg := testConfig(t)
	cfg.ExternalInputs = true
	j := packedJournal(t, cfg)
	ref := testRef()
	p := j.packs
	r := recordBuilder{p: p, day: ref.name()[:10], scope: p.scope(ref)}
	body := []byte(fmt.Sprintf("{\"image\":\"data:image/png;base64,%s\"}", base64.StdEncoding.EncodeToString(append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("x"), 16000)...))))
	build := func() recipe {
		b := &bodyBuilder{external: true}
		r.structure(b, body)
		if r.err != nil {
			t.Fatal(r.err)
		}
		if !strings.Contains(strings.Join(b.recipe.Refs, ","), ",a") {
			t.Fatal("missing external input")
		}
		return b.recipe
	}
	first := build()
	tx, err := p.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = p.db.Exec("PRAGMA busy_timeout=25"); err != nil {
		t.Fatal(err)
	}
	for range 64 {
		if !slices.Equal(build().Refs, first.Refs) {
			t.Fatal("changed recipe")
		}
	}
}

type delayedInputRemote struct {
	*packRemote
	mu           sync.Mutex
	active, peak int
	blocked      string
	blockPage    map[string]bool
}

func (d *delayedInputRemote) CreateArchive(ctx context.Context, key string, src io.ReadSeeker, size int64, sha, md string) error {
	d.mu.Lock()
	d.active++
	d.peak = max(d.peak, d.active)
	d.mu.Unlock()
	defer func() { d.mu.Lock(); d.active--; d.mu.Unlock() }()
	time.Sleep(10 * time.Millisecond)
	if key == d.blocked || d.blockPage[key] {
		return ErrUnavailable
	}
	return d.packRemote.CreateArchive(ctx, key, src, size, sha, md)
}

func TestInputFailureResumesPastFailedPage(t *testing.T) {
	cfg := testConfig(t)
	dst := &delayedInputRemote{packRemote: newPackRemote(), blockPage: make(map[string]bool)}
	cfg.Remote = dst
	p := packedJournal(t, cfg).packs
	ref := testRef()
	r := recordBuilder{p: p, day: ref.name()[:10], scope: p.scope(ref)}
	for i := range 65 {
		b := &bodyBuilder{}
		if err := r.singleInput(b, []byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
		if i < 64 {
			dst.blockPage[inputPrefix+inputName(r.day, b.recipe.Refs[0][1:])] = true
		}
	}
	for want := range 2 {
		if err := p.publishInputs(t.Context()); !errors.Is(err, ErrUnavailable) || len(dst.entries) != want {
			t.Fatalf("published=%d want=%d err=%v", len(dst.entries), want, err)
		}
	}
	dst.blockPage = nil
	if err := p.publishInputs(t.Context()); err != nil || dst.puts != 65 {
		t.Fatal("retry", err, dst.puts)
	}
}

func TestInputFailureDoesNotBlockOtherUploads(t *testing.T) {
	cfg := testConfig(t)
	dst := &delayedInputRemote{packRemote: newPackRemote()}
	cfg.Remote = dst
	j := packedJournal(t, cfg)
	p := j.packs
	ref := testRef()
	r := recordBuilder{p: p, day: ref.name()[:10], scope: p.scope(ref)}
	for i := range 70 {
		b := &bodyBuilder{}
		if err := r.stageInput(b, []byte{byte(i)}); err != nil {
			t.Fatal(err)
		}
		if err := r.finishInput(b); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			dst.blocked = inputPrefix + inputName(r.day, b.recipe.Refs[0][1:])
		}
	}
	start := time.Now()
	if err := p.publishInputs(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	t.Logf("published=%d peak=%d elapsed=%s", len(dst.entries), dst.peak, time.Since(start))
	if len(dst.entries) != 69 || dst.peak < 2 || dst.peak > 4 {
		t.Fatal("unrelated inputs stalled or concurrency unbounded")
	}
	if _, err := os.Stat(p.path(strings.TrimPrefix(dst.blocked, inputPrefix))); err != nil {
		t.Fatal(err)
	}
	dst.blocked = ""
	if err := p.publishInputs(t.Context()); err != nil || len(dst.entries) != 70 || dst.puts != 70 {
		t.Fatal("retry", err, len(dst.entries), dst.puts)
	}
}

func TestFinishedMediaRequestsReleaseBufferBeforeResponse(t *testing.T) {
	cfg := testConfig(t)
	cfg.QueueBytes = 1 << 20
	cfg.ExternalInputs = true
	j := packedJournal(t, cfg)
	p := j.packs
	raw := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("x"), 260000)...)
	data := []byte(fmt.Sprintf("{\"image\":\"data:image/png;base64,%s\"}", base64.StdEncoding.EncodeToString(raw)))
	for i := range 12 {
		ref := testRef()
		r := &recordBuilder{p: p, day: ref.name()[:10], scope: p.scope(ref), streams: map[int]*bodyBuilder{}}
		defer func() { r.uncharge(r.charged) }()
		tag := bodyTag(1, ClientRequest, 0)
		for off := 0; off < len(data); off += chunkSize {
			r.ingest(piece{tag: tag, data: data[off:min(len(data), off+chunkSize)]})
		}
		r.ingest(piece{tag: tag, finish: true})
		if r.err != nil {
			t.Fatalf("request %d while awaiting responses: %v", i, r.err)
		}
	}
	if n := p.resident.Load(); n >= cfg.QueueBytes/2 {
		t.Fatalf("held %d bytes", n)
	}
}

func TestPackBusyRetryOnlyBeforeMutation(t *testing.T) {
	p := packedJournal(t, testConfig(t)).packs
	tx, err := p.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = p.db.Exec("PRAGMA busy_timeout=1"); err != nil {
		t.Fatal(err)
	}
	before := common.SnapshotHotPathMetrics().Counters["capture.pack.busy_retry"]
	if _, err = p.beginWrite(); packFailure(err) != "sqlite_busy" {
		t.Fatal(err)
	}
	if n := common.SnapshotHotPathMetrics().Counters["capture.pack.busy_retry"] - before; n != 1 {
		t.Fatal(n)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	next, err := p.beginWrite()
	if err != nil {
		t.Fatal(err)
	}
	next.Rollback()
	if packFailure(errPackBuffer) != "buffer" || !errors.Is(errPackBuffer, ErrFull) || packFailure(ErrFull) != "capacity" {
		t.Fatal("buffer and disk failure classification")
	}
}

func TestConcurrentRepeatedInputsRoundTrip(t *testing.T) {
	cfg := testConfig(t)
	cfg.ExternalInputs = true
	dst := newPackRemote()
	cfg.Remote = dst
	j := packedJournal(t, cfg)
	raw := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("x"), 16000)...)
	url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	body, err := json.Marshal(map[string][]string{"images": slices.Repeat([]string{url}, 18)})
	if err != nil {
		t.Fatal(err)
	}
	refs := make([]Ref, 24)

	for i := range refs {
		refs[i] = testRef()

		packedFixture(t, j, refs[i], body, []byte("{}"), "")

	}

	drain(t, j)
	if err := j.packs.publishInputs(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := dst.puts; n != 1 {
		t.Fatal("unexpected uploads", n)
	}
	for _, ref := range refs {
		for _, idx := range []int{0, 1} {
			if !bytes.Equal(exportPacked(t, j, ref, idx), body) {
				t.Fatal("input changed")
			}
		}
	}
}
