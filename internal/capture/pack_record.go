package capture

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"time"
	"unicode/utf8"

	"github.com/lazu-ai/lazu/internal/common"
	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/tidwall/gjson"
)

const (
	// Aligned for lossless base64 re-encoding across block boundaries.
	dataBlock   = 768 << 10
	parseWindow = 8 << 20
	maxRefs     = 65536
)

// Ordered, flat references. A repeated message contributes another position,
// never a link to a previous request. Literal spans preserve punctuation,
// whitespace, media type, encoding and all fields surrounding binary values.
// m = message, t = tool, r = other bytes, b = binary encoded as base64.
type recipe struct {
	Refs  []string `json:"msg_refs,omitempty"`
	Alias *int     `json:"same_as,omitempty"`
}

type packedRecord struct {
	Manifest
	Content []recipe `json:"content"`
}

func (p *packStore) scope(r Ref) []byte {
	tenant := fmt.Sprintf("project/%d", r.Project)
	if r.Project <= 0 {
		tenant = fmt.Sprintf("actor/%d", r.Actor)
	}
	return derive(p.secret, r.name()[:10]+"/"+tenant)
}
func contentBlock(scope []byte, day string, data []byte) block {
	mac := hmac.New(sha256.New, scope)
	_, _ = mac.Write(data)
	digest := mac.Sum(nil)
	return block{id: day + "/b/" + base64.RawURLEncoding.EncodeToString(digest[:16]), proof: [16]byte(digest[16:]), data: data}
}
func recordBlock(r Ref, raw []byte) block {
	sum := sha256.Sum256(raw)
	return block{id: r.name(), proof: [16]byte(sum[:16]), data: raw}
}

type recordBuilder struct {
	p            *packStore
	day          string
	scope        []byte
	streams      map[int]*bodyBuilder
	recipes      map[[sha256.Size]byte]recipe
	pending      []block
	pendingBytes int
	charged      int64
	err          error
}
type bodyBuilder struct {
	media                *inputWriter
	wire                 hash.Hash
	output               bool
	lookback             []byte
	external             bool
	raw                  []byte
	input                [][]byte
	buffered             int
	response, fragmented bool
	fold                 *streamFold
	recipe               recipe
	digest               hash.Hash
	size                 int64
	reason               string
	finished             bool
	hint                 bool
	streamed             int64
	artifact, inBinary   bool
}

var errPackBuffer = fmt.Errorf("pack buffer: %w", ErrFull)

func (r *recordBuilder) charge(n int) bool {
	if r.err != nil {
		return false
	}
	if r.p.resident.Add(int64(n)) > r.p.j.cfg.QueueBytes {
		r.p.resident.Add(-int64(n))
		r.err = errPackBuffer
		return false
	}
	r.charged += int64(n)
	return true
}
func (r *recordBuilder) uncharge(n int64) {
	n = min(n, r.charged)
	r.charged -= n
	r.p.resident.Add(-n)
}

func (r *recordBuilder) flush() {
	if r.err != nil || len(r.pending) == 0 {
		return
	}
	r.err = <-r.p.enqueue(r.day, r.pending)
	r.uncharge(int64(r.pendingBytes))
	r.pending = nil
	r.pendingBytes = 0
}

func (r *recordBuilder) add(b *bodyBuilder, tag byte, data []byte) {
	for len(data) > 0 && r.err == nil {
		if len(b.recipe.Refs) >= maxRefs {
			r.err = ErrFull
			return
		}
		if tag == '=' && len(data) <= 96 && utf8.Valid(data) {
			if !r.charge(32 + len(data)) {
				return
			}
			b.recipe.Refs = append(b.recipe.Refs, "="+string(data))
			return
		}
		if tag == '=' {
			tag = 'r'
		}
		n := min(dataBlock, len(data))
		if !r.charge(n + 64) {
			return
		}
		item := contentBlock(r.scope, r.day, bytes.Clone(data[:n]))
		b.recipe.Refs = append(b.recipe.Refs, string(tag)+item.id[13:])
		r.pending = append(r.pending, item)
		r.pendingBytes += n
		if r.pendingBytes >= 2<<20 || len(r.pending) >= 4096 {
			r.flush()
		}
		data = data[n:]
	}
}

type span struct {
	start, end int
	tag        byte
}

// Parse only off the request path. Offsets address original bytes, so even
// unknown fields, duplicate keys, explicit nulls and large integers survive.
func spans(raw []byte) []span {
	if !json.Valid(raw) {
		return nil
	}
	var found []span
	root := gjson.ParseBytes(raw)
	if !root.IsObject() {
		return nil
	}
	root.ForEach(func(key, v gjson.Result) bool {
		tag := byte('m')
		switch key.String() {
		case "messages", "contents", "input", "output", "choices", "candidates", "content":
		case "tools", "functions":
			tag = 't'
		case "system", "instructions", "system_instruction", "systemInstruction", "response_format":
			tag = 'r'
		default:
			return true
		}
		put := func(value gjson.Result) bool {
			found = append(found, span{value.Index, value.Index + len(value.Raw), tag})
			return len(found) < maxRefs/2
		}
		if v.IsArray() {
			v.ForEach(func(_, item gjson.Result) bool { return put(item) })
		} else {
			put(v)
		}
		return len(found) < maxRefs/2
	})
	return found
}

// Recognize inline URLs and native binary JSON fields without parsing a
// whole image into a Go string. Delimiters remain in the surrounding spans.
func mediaStart(data []byte) int {
	for at := 0; at < len(data); {
		q := bytes.IndexByte(data[at:], '"')
		if q < 0 {
			return -1
		}
		at += q + 1
		rest := data[at:]
		if bytes.HasPrefix(rest, []byte("data:")) {
			header := rest[:min(512, len(rest))]
			if i := bytes.Index(header, []byte(";base64,")); i >= 0 && !bytes.ContainsAny(header[:i], "\"\\") {
				return at + i + len(";base64,")
			}
		}
		for _, key := range []string{`data"`, `b64_json"`, `base64"`, `bytesBase64Encoded"`} {
			if !bytes.HasPrefix(rest, []byte(key)) {
				continue
			}
			next := bytes.TrimLeft(rest[len(key):], " \t\r\n")
			if len(next) == 0 || next[0] != ':' {
				continue
			}
			next = bytes.TrimLeft(next[1:], " \t\r\n")
			if len(next) > 0 && next[0] == '"' {
				return len(data) - len(next) + 1
			}
		}
	}
	return -1
}

// Decode only canonical runs. The original bytes of non-canonical data
// (including escaped strings) remain recoverable without normalization.
func (r *recordBuilder) media(b *bodyBuilder, tag byte, data []byte) {
	r.splitMedia(b, tag, data, true)
}

// A large value may span multiple bounded windows. Retain less than one
// encoded block between windows, aligned on complete base64 quanta.
func (r *recordBuilder) splitMedia(b *bodyBuilder, tag byte, data []byte, final bool) []byte {
	const encodedBlock = dataBlock / 3 * 4
	for len(data) > 0 && r.err == nil {
		if !b.inBinary {
			pos := mediaStart(data)
			if pos < 0 {
				n := len(data)
				if !final {
					n = max(0, n-1024)
				}
				r.add(b, tag, data[:n])
				return data[n:]
			}
			r.add(b, tag, data[:pos])
			data = data[pos:]
			b.inBinary = true
		}
		end := bytes.IndexByte(data, '"')
		more := end < 0 && !final
		if end < 0 {
			end = len(data)
		}
		if more {
			end = end / encodedBlock * encodedBlock
		}
		for end > 0 && r.err == nil {
			n := min(encodedBlock, end)
			encoded := data[:n]
			if n%4 == 0 && !bytes.ContainsAny(encoded, "\r\n") {
				binary, err := base64.StdEncoding.Strict().AppendDecode(nil, encoded)
				if err == nil {
					if b.media == nil && b.external && !more && n == end && inputMedia(binary) {
						if r.err = r.singleInput(b, binary); r.err != nil {
							return nil
						}
					} else if b.media != nil || b.external && inputMedia(binary) {
						if r.err = r.stageInput(b, binary); r.err != nil {
							return nil
						}
					} else {
						r.add(b, 'b', binary)
					}
				} else {
					if b.media != nil {
						r.err = r.finishInput(b)
					}
					r.add(b, tag, encoded)
				}
			} else {
				if b.media != nil {
					r.err = r.finishInput(b)
				}
				r.add(b, tag, encoded)
			}
			data = data[n:]
			end -= n
		}
		if more {
			return data
		}
		if b.media != nil && r.err == nil {
			r.err = r.finishInput(b)
		}
		b.inBinary = false
	}
	if final {
		b.inBinary = false
	}
	return nil
}

func (r *recordBuilder) structure(b *bodyBuilder, data []byte) {
	last := 0
	for _, v := range spans(data) {
		if v.start < last || v.end < v.start || v.end > len(data) || r.err != nil {
			break
		}
		r.media(b, '=', data[last:v.start])
		r.media(b, v.tag, data[v.start:v.end])
		last = v.end
	}
	r.media(b, '=', data[last:])
}

func nonJSONPrefix(data []byte) bool {
	p := bytes.TrimSpace(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")))
	return len(p) > 0 && p[0] != '{' && p[0] != '['
}
func looksStream(p []byte) bool {
	p = bytes.TrimSpace(bytes.TrimPrefix(p, []byte("\xef\xbb\xbf")))
	if len(p) > 0 && p[0] == ':' {
		i := bytes.IndexByte(p, '\n')
		return i >= 0 && utf8.Valid(p[:i])
	}
	for _, prefix := range []string{"data:", "event:", "id:", "retry:"} {
		if bytes.HasPrefix(p, []byte(prefix)) {
			return true
		}
	}
	return false
}

func generatedPayload(raw []byte) bool {
	for _, marker := range []string{`"inlineData"`, `"inline_data"`, `"b64_json"`, `"bytesBase64Encoded"`, `"image_generation_call"`, `"response.image_generation_call.partial_image"`, `"response.audio.delta"`, `"response.output_audio.delta"`, `"data:image/`, `"data:video/`, `"data:audio/`, `"partial_image_b64"`, `"audioContent"`} {
		if bytes.Contains(raw, []byte(marker)) {
			return true
		}
	}
	return bytes.Contains(raw, []byte(`"audio"`)) && bytes.Contains(raw, []byte(`"data"`))
}
func (r *recordBuilder) ingest(piece piece) {
	if r.err != nil {
		return
	}
	meta, i, err := bodyIdentity(piece.tag)
	if err != nil {
		r.err = err
		return
	}
	b := r.streams[i-1]
	if b == nil {
		b = &bodyBuilder{external: r.p.j.cfg.ExternalInputs && (meta.Side == ClientRequest || meta.Side == UpstreamRequest), artifact: meta.Side == Artifact, response: meta.Side == UpstreamResponse || meta.Side == ClientResponse, digest: sha256.New()}
		r.streams[i-1] = b
	}
	if b.finished {
		r.err = ErrInvalid
		return
	}
	// Detect embedded generated assets before the fold can retain a
	// malformed tail or a large response can spill to a pack.
	if b.response && len(piece.data) > 0 {
		if b.wire == nil {
			b.wire = sha256.New()
		}
		b.wire.Write(piece.data)
		if b.output {
			return
		}
		prefix := piece.data[:min(len(piece.data), 128)]
		b.output = generatedPayload(piece.data) || generatedPayload(append(b.lookback, prefix...))
		if b.output {
			r.uncharge(int64(len(b.raw)) + b.streamed)
			b.raw = nil
			b.fold = nil
			b.recipe = recipe{}
			b.digest = sha256.New()
			b.size = 0
			return
		}
		b.lookback = append(b.lookback, piece.data[max(0, len(piece.data)-128):]...)
		b.lookback = append(b.lookback[:0], b.lookback[max(0, len(b.lookback)-128):]...)
	}
	b.hint = b.hint || piece.sse
	if !r.charge(len(piece.data)) {
		return
	}
	if !b.response && !b.artifact && !b.fragmented {
		// Own the copied pieces individually until we actually need to parse
		// the request. Growing a large contiguous slice during the send copies
		// most of both the client and upstream bodies several times.
		if len(piece.data) > 0 {
			switch {
			case b.buffered == 0:
				b.raw = piece.data
			case b.input == nil:
				b.input = [][]byte{b.raw, piece.data}
				b.raw = nil
			default:
				b.input = append(b.input, piece.data)
			}
			b.buffered += len(piece.data)
		}
		if b.buffered > parseWindow {
			b.joinInput()
			b.fragmented = true
			r.fragment(b)
		}
	} else if b.fold != nil {
		b.streamed += int64(len(piece.data))
		b.fold.push(piece.data)
	} else {
		if len(b.raw) == 0 {
			// Ownership of a queued slice passes to this consumer.
			b.raw = piece.data
		} else {
			b.raw = append(b.raw, piece.data...)
		}
		if b.response && !b.fragmented && (looksStream(b.raw) || b.hint && nonJSONPrefix(b.raw)) {
			b.fold = &streamFold{}
			b.streamed = int64(len(b.raw))
			b.fold.push(b.raw)
			b.raw = nil
		} else if len(b.raw) > parseWindow {
			// Bulk binary and oversized JSON use independently recoverable
			// blocks, never a body-sized allocation in every live session.
			b.fragmented = true
			r.fragment(b)
		}
	}
	// Release completed media inputs while a long response is still
	// streaming. Small ordinary bodies can wait until the session ends.
	if piece.finish && (b.response || b.artifact || b.fragmented || b.buffered > 2<<20 ||
		b.external && b.buffered >= chunkSize || r.p.resident.Load() >= r.p.j.cfg.QueueBytes/2) {
		r.finishBody(b)
		if r.p.resident.Load() >= r.p.j.cfg.QueueBytes/2 && r.pendingBytes >= chunkSize {
			r.flush()
		}
	}
}

func (r *recordBuilder) fragment(b *bodyBuilder) {
	raw := b.raw
	r.uncharge(int64(len(raw)))
	var carry []byte
	if b.artifact {
		r.add(b, 'r', raw)
	} else {
		carry = r.splitMedia(b, 'r', raw, b.finished)
	}
	consumed := len(raw) - len(carry)
	_, _ = b.digest.Write(raw[:consumed])
	b.size += int64(consumed)
	if r.charge(len(carry)) {
		b.raw = bytes.Clone(carry)
	} else {
		b.raw = nil
	}
}

func (b *bodyBuilder) joinInput() {
	if len(b.input) > 0 {
		b.raw = bytes.Join(b.input, nil)
		b.input = nil
	}
	b.buffered = 0
}

func (r *recordBuilder) finishBody(b *bodyBuilder) {
	if b.finished {
		return
	}
	b.finished = true
	if b.output {
		return
	}
	b.joinInput()
	if b.fragmented {
		r.fragment(b)
		return
	}
	if b.fold == nil && b.hint && !json.Valid(b.raw) {
		b.fold = &streamFold{}
		b.streamed = int64(len(b.raw))
		b.fold.push(b.raw)
		b.raw = nil
	}
	if b.fold != nil {
		b.raw, b.reason = b.fold.result()
		r.uncharge(b.streamed)
		if b.reason == "" {
			b.fold = &streamFold{}
		} else {
			b.fold = &streamFold{tail: b.fold.fault()}
		}
	} else {
		r.uncharge(int64(len(b.raw)))
	}
	_, _ = b.digest.Write(b.raw)
	b.size = int64(len(b.raw))
	sum := [sha256.Size]byte(b.digest.Sum(nil))
	if cached, ok := r.recipes[sum]; ok {
		b.recipe = cached
	} else {
		if b.artifact {
			r.add(b, 'r', b.raw)
		} else {
			r.structure(b, b.raw)
		}
		if r.recipes == nil {
			r.recipes = make(map[[sha256.Size]byte]recipe)
		}
		r.recipes[sum] = b.recipe
	}
	b.raw = nil
}

func (s *Session) runPacked() {
	p := s.j.packs
	handedOff := false
	defer func() {
		if handedOff {
			p.committing.Add(-1)
			s.j.active.Done()
		} else {
			s.j.release()
		}
	}()
	r := &recordBuilder{p: p, day: s.ref.name()[:10], scope: p.scope(s.ref), streams: map[int]*bodyBuilder{}}
	var consuming int64
	defer func() {
		if recover() != nil {
			// A malformed capture must never take down the relay or leave
			// producers accounting bytes against a dead consumer.
			s.frameFailed.Store(true)
			r.err = ErrInvalid
			s.j.queued.Add(-consuming)
			for piece := range s.queue {
				s.j.queued.Add(-int64(cap(piece.data)))
			}
		}
		for _, b := range r.streams {
			if b.media != nil {
				b.media.f.Close()
				_ = p.j.remove(b.media.f.Name())
			}
		}
		r.uncharge(r.charged)
		if r.err != nil {
			common.IncrementOperationalCounter("capture.storage_failed")
			reportPackFailure("write", r.err, s.ref.locator())
			if errors.Is(r.err, ErrFull) {
				common.IncrementOperationalCounter("capture.pack.pressure")
			}
		}
	}()
	for piece := range s.queue {
		consuming = int64(cap(piece.data))
		r.ingest(piece)
		s.j.queued.Add(-consuming)
		consuming = 0
	}
	if r.err != nil || s.j.deleted(s.ref.key()) || p.expired(s.ref.name(), time.Now()) {
		return
	}
	rec := packedRecord{Manifest: Manifest{Version: 2, Ref: s.ref, Missing: s.lost != "", Reason: s.lost, Dispatches: s.dispatches}}
	canceled := false
	for _, b := range s.bodies {
		canceled = canceled || b.meta.Reason == "client_canceled"
	}
	var fault []byte
	var faultBody Body
	seen := map[string]int{}
	for i, stream := range s.bodies {
		meta := stream.meta
		b := r.streams[i]
		if b == nil {
			b = &bodyBuilder{digest: sha256.New(), hint: stream.sse}
		}
		r.finishBody(b)
		if b.output {
			meta.Representation = "media_metadata"
			meta.ObservedDigest = hex.EncodeToString(b.wire.Sum(nil))
		}
		meta.Bytes = b.size
		meta.Digest = hex.EncodeToString(b.digest.Sum(nil))
		if !stream.closed {
			meta.Complete = false
			meta.Reason = "interrupted"
		}
		if b.fold != nil {
			meta.Representation = "folded_json"
			if b.reason != "" {
				meta.Complete = false
				if meta.Reason == "" || meta.Reason == "closed_early" {
					meta.Reason = b.reason
				}
				if !(canceled && b.reason == "incomplete_stream") && (fault == nil || meta.Side == UpstreamResponse) {
					fault = b.fold.fault()
					faultBody = Body{Side: faultSide, Send: meta.Send, Reason: b.reason, Representation: "raw_fragment"}
				}
			} else if meta.Reason == "closed_early" && stream.closed {
				meta.Complete = true
				meta.Reason = ""
			}
		}
		for _, ref := range b.recipe.Refs {
			if len(ref) > 0 && ref[0] == 'a' {
				meta.InputFiles++
			}
		}
		if alias, ok := seen[meta.Digest]; ok {
			b.recipe = recipe{Alias: &alias}
			meta.InputFiles = rec.Bodies[alias].InputFiles
		} else {
			seen[meta.Digest] = i
		}
		rec.Bodies = append(rec.Bodies, meta)
		rec.Content = append(rec.Content, b.recipe)
	}
	if len(fault) > 0 && len(rec.Bodies) < maxStreams {
		b := &bodyBuilder{}
		r.add(b, 'r', fault)
		digest := sha256.Sum256(fault)
		faultBody.Digest = hex.EncodeToString(digest[:])
		faultBody.Bytes = int64(len(fault))
		faultBody.Received = faultBody.Bytes
		rec.Bodies = append(rec.Bodies, faultBody)
		rec.Content = append(rec.Content, b.recipe)
	}
	if r.err != nil {
		return
	}
	raw, err := json.Marshal(rec)
	if err != nil || len(raw) > maxFrame-512 {
		r.err = ErrFull
		return
	}
	if !r.charge(len(raw)) {
		return
	}
	r.pending = append(r.pending, recordBlock(s.ref, raw))
	// A finished stream no longer occupies a live capture slot once the
	// bounded writer queue owns its data. Drain still waits for the sync
	// and the memory charge remains until the catalog is committed.
	ack := p.enqueue(r.day, r.pending)
	p.committing.Add(1)
	<-s.j.slots
	handedOff = true
	r.err = <-ack
	if r.err == nil {
		common.IncrementOperationalCounter("capture.local")
		common.IncrementOperationalCounter("capture.pack.committed")
		if !rec.Missing {
			recordSize(rec.Bodies)
		}
	}
}

// Compare the same observations before and after folding. Include both
// sides even for aliases, but never count a diagnostic twice as wire input.
// Only fixed internal classifications can become counter names.
func recordSize(bodies []Body) {
	var wire, logical, folded, partial uint64
	for _, b := range bodies {
		if b.Side == faultSide {
			common.IncrementOperationalCounter("capture.pack.fault")
			switch b.Reason {
			case "malformed_sse", "oversized_event", "event_limit", "after_terminal",
				"unrecognized_event", "invalid_event", "incomplete_stream":
				common.IncrementOperationalCounter("capture.pack.fault." + b.Reason)
			}
			continue
		}
		wire += uint64(b.Received)
		logical += uint64(b.Bytes)
		if b.Representation == "folded_json" {
			folded++
			if !b.Complete {
				partial++
			}
		}
	}
	common.AddOperationalCounter("capture.pack.observed_bytes", wire)
	common.AddOperationalCounter("capture.pack.logical_bytes", logical)
	common.AddOperationalCounter("capture.pack.folded_bodies", folded)
	common.AddOperationalCounter("capture.pack.partial_bodies", partial)
}

func (s *Session) RecordDispatch(d dto.Dispatch) {
	if s == nil || !s.packed {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs <= 0 || len(s.dispatches) >= maxStreams {
		return
	}
	v := DispatchEvidence{
		Sequence: d.Sequence, PlannedStream: d.PlannedStream, Aggregation: d.Aggregation,
		HTTPStatus: d.HTTPStatus, ClientStatus: d.ClientStatus,
		Generated: d.Generated, Complete: d.Complete, Canceled: d.Canceled,
		HasUsage: d.HasUsage, Input: d.Input, Output: d.Output,
	}
	if d.UsageSource != nil {
		usage := *d.UsageSource
		v.UsageSource = &usage
	}
	s.dispatches = append(s.dispatches, v)
}

func (b *Stream) EventStream() {
	if b == nil {
		return
	}
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	if !b.closed && b.s.refs > 0 {
		b.sse = true
	}
}
