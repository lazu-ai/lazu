package capture

import (
	"bufio"
	"bytes"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"os"
	"sync"
)

// Every frame is independently readable after interruption. Its scope,
// position and body identity are authenticated. No plaintext temp files.
const manifestTag uint32 = 0xffffffff

var sides = []string{"", ClientRequest, UpstreamRequest, UpstreamResponse, ClientResponse, Artifact}

func bodyTag(index int, side string, send int) uint32 {
	for i, v := range sides {
		if v == side && i > 0 && send >= 0 && send <= 65535 {
			return uint32(index)<<24 | uint32(i)<<16 | uint32(send)
		}
	}
	return 0
}
func bodyIdentity(tag uint32) (Body, int, error) {
	index := int(tag >> 24)
	side := int(tag >> 16 & 255)
	if index < 1 || index > maxStreams || side < 1 || side >= len(sides) {
		return Body{}, 0, ErrInvalid
	}
	return Body{Side: sides[side], Send: int(tag & 65535)}, index, nil
}

var compressors = sync.Pool{New: func() any {
	w, _ := flate.NewWriter(io.Discard, flate.BestSpeed)
	return w
}}

func compress(p []byte) []byte {
	var dst bytes.Buffer
	w := compressors.Get().(*flate.Writer)
	w.Reset(&dst)
	_, _ = w.Write(p)
	_ = w.Close()
	w.Reset(io.Discard)
	compressors.Put(w)
	return dst.Bytes()
}

func aad(name string, seq uint64, tag uint32) []byte {
	a := binary.BigEndian.AppendUint64([]byte("LX1/"+name), seq)
	return binary.BigEndian.AppendUint32(a, tag)
}

func (s *Session) frame(tag uint32, p []byte) error {
	data := compress(p)
	encrypted := s.j.cipher.Seal(nil, nil, data, aad(s.ref.name(), s.sequence, tag))
	size := int64(8 + len(encrypted))
	reserve := int64(maxManifest + 1024)
	if tag == manifestTag {
		reserve = 0
		size += 4
	}
	if s.written+size+reserve > s.j.cfg.MaxBytes {
		return ErrFull
	}
	if !s.reserved {
		if err := s.j.resize(s.file, s.written+size); err != nil {
			return err
		}
	}
	var head [8]byte
	binary.BigEndian.PutUint32(head[:4], uint32(len(encrypted)))
	binary.BigEndian.PutUint32(head[4:], tag)
	if _, err := s.file.Write(head[:]); err != nil {
		return err
	}
	if _, err := s.file.Write(encrypted); err != nil {
		return err
	}
	if tag == manifestTag {
		// Tail points directly at the authenticated index for range reads.
		if _, err := s.file.Write(head[:4]); err != nil {
			return err
		}
	}
	s.written += size
	s.sequence++
	if s.j.cfg.Durable {
		return s.file.Sync()
	}
	return nil
}

func (j *Journal) decode(name string, seq uint64, tag uint32, sealed []byte) ([]byte, error) {
	payload, err := j.cipher.Open(nil, nil, sealed, aad(name, seq, tag))
	if err != nil {
		return nil, ErrInvalid
	}
	r := flate.NewReader(bytes.NewReader(payload))
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, chunkSize+1))
	if err != nil || len(data) > chunkSize {
		return nil, ErrInvalid
	}
	return data, nil
}

type receiver func(index int, data []byte) error

// scan reconstructs exact per-body order and validates the sealed index,
// including the ranges, before a full export is authorized. A killed writer
// has a verifiable prefix but no complete stream or success indication.
type verifiedPrefix struct {
	recoverOpen bool
	offset      int64
	frames      uint64
	sealed      bool
}

func (j *Journal) scan(ctx context.Context, name string, reader io.Reader, receive receiver) (Manifest, error) {
	var prefix verifiedPrefix
	m, err := j.verify(ctx, name, reader, receive, &prefix)
	if err == nil && !prefix.sealed {
		return m, ErrInvalid
	}
	return m, err
}

// Only a crashed writer's locked .open can be salvaged. A sealed local
// or remote shard missing even one byte of its index is corrupt.
func (j *Journal) verify(ctx context.Context, name string, reader io.Reader, receive receiver, prefix *verifiedPrefix) (Manifest, error) {
	var m Manifest
	r := bufio.NewReaderSize(io.LimitReader(reader, j.cfg.MaxBytes+1), 32<<10)
	var sums [maxStreams]hash.Hash
	var seen [maxStreams]Body
	var decoded int64
	var tail = make([]byte, 8)
	for seq := uint64(0); ; seq++ {
		if err := ctx.Err(); err != nil {
			return m, err
		}
		if _, err := io.ReadFull(r, tail); err != nil {
			if seq > 0 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
				break
			}
			return m, ErrInvalid
		}
		size := binary.BigEndian.Uint32(tail[:4])
		tag := binary.BigEndian.Uint32(tail[4:])
		// An interrupted portable pre-allocation leaves a zero-filled tail.
		if size == 0 && tag == 0 && seq > 0 {
			break
		}
		// On filesystems without KEEP_SIZE, the unused reservation
		// reads as zeros. A killed write can leave a short header that
		// io.ReadFull sees as eight bytes. Salvage only a signed prefix.
		if prefix.recoverOpen && seq > 0 && (size < uint32(j.cipher.Overhead()) || tag == 0) {
			break
		}
		if size == 0 || size > chunkSize+8192 || (seq == 0) != (tag == 0) {
			return m, ErrInvalid
		}
		frame := make([]byte, size)
		if _, err := io.ReadFull(r, frame); err != nil {
			if seq > 0 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
				break
			}
			return m, ErrInvalid
		}
		data, err := j.decode(name, seq, tag, frame)
		if err != nil && prefix.recoverOpen && seq > 0 && len(frame) >= 8 && binary.BigEndian.Uint64(frame[len(frame)-8:]) == 0 {
			break
		}
		if err != nil {
			return m, err
		}
		switch tag {
		case 0:
			if json.Unmarshal(data, &m.Ref) != nil || m.Ref.name() != name {
				return m, ErrInvalid
			}
			m.Version = 1
		case manifestTag:
			if _, err := io.ReadFull(r, tail[:4]); err != nil {
				break
			}
			if binary.BigEndian.Uint32(tail[:4]) != size {
				return m, ErrInvalid
			}
			if _, err := r.ReadByte(); !prefix.recoverOpen && err != io.EOF {
				return m, ErrInvalid
			}
			expected := m.Ref
			if len(data) > maxManifest || json.Unmarshal(data, &m) != nil || m.Version != 1 || m.Ref != expected || len(m.Bodies) > maxStreams {
				return m, ErrInvalid
			}
			for i, h := range sums {
				if h == nil {
					if i >= len(m.Bodies) {
						continue
					}
					h = sha256.New()
				}
				if i >= len(m.Bodies) {
					return m, ErrInvalid
				}
				body := m.Bodies[i]
				if body.Bytes != seen[i].Bytes || body.Bytes > body.Received || body.Digest != hex.EncodeToString(h.Sum(nil)) || (body.Bytes > 0 && (body.Side != seen[i].Side || body.Send != seen[i].Send)) {
					return m, ErrInvalid
				}
			}
			prefix.offset += int64(size) + 12
			prefix.sealed = true
			return m, nil
		default:
			decoded += int64(len(data))
			if decoded > j.cfg.MaxBytes {
				return m, ErrInvalid
			}
			part, index, err := bodyIdentity(tag)
			if err != nil {
				return m, err
			}
			index--
			if sums[index] == nil {
				seen[index] = part
				sums[index] = sha256.New()
			} else if part.Side != seen[index].Side || part.Send != seen[index].Send {
				return m, ErrInvalid
			}
			_, _ = sums[index].Write(data)
			seen[index].Bytes += int64(len(data))
			if receive != nil {
				if err := receive(index, data); err != nil {
					return m, err
				}
			}
		}
		if tag == manifestTag {
			break
		}
		prefix.offset += int64(size) + 8
		prefix.frames++
	}
	m.Missing = true
	m.Reason = "interrupted"
	for i, h := range sums {
		if h == nil {
			continue
		}
		for len(m.Bodies) <= i {
			m.Bodies = append(m.Bodies, Body{Reason: "interrupted", Digest: hex.EncodeToString(sha256.New().Sum(nil))})
		}
		b := seen[i]
		b.Received = b.Bytes
		b.Digest = hex.EncodeToString(h.Sum(nil))
		b.Reason = m.Reason
		m.Bodies[i] = b
	}
	return m, nil
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
