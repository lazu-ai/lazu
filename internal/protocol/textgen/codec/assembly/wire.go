// Package assembly holds the wire-level primitives shared by native stream
// assemblers. A native reply never travels through another protocol or loses
// unknown fields, explicit nulls or large integers to an intermediate DTO.
package assembly

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Assembler interface {
	// Push consumes a JSON SSE payload or [DONE]. A true return means that the
	// protocol is complete without waiting for the server to close the socket.
	Push([]byte) (bool, error)
	Result() ([]byte, error)
}

var ErrInvalid = errors.New("invalid upstream stream event")
var ErrIncomplete = errors.New("upstream stream ended without a complete result")

type Object map[string]json.RawMessage

func Decode(data []byte) (Object, error) {
	var o Object
	if !utf8.Valid(data) || json.Unmarshal(data, &o) != nil || o == nil || o.Has("error") {
		return nil, ErrInvalid
	}
	return o, nil
}

func (o Object) Has(key string) bool { return len(o[key]) > 0 && !bytes.Equal(o[key], []byte("null")) }
func (o Object) Text(key string) string {
	var s string
	_ = json.Unmarshal(o[key], &s)
	return s
}

func (o Object) Index(key string, fallback, max int) (int, error) {
	raw, present := o[key]
	if !present {
		return fallback, nil
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil || n < 0 || n >= max {
		return 0, ErrInvalid
	}
	return n, nil
}

// Merge retains cumulative metadata. A subsequent null must not erase a
// previous non-null value (in particular the final usage trailer).
func (o Object) Merge(next Object, except ...string) {
outer:
	for key, value := range next {
		for _, k := range except {
			if key == k {
				continue outer
			}
		}
		if !o.Has(key) || next.Has(key) {
			o[key] = value
		}
	}
}

// Raw serializes previously validated wire values or strings only.
func Raw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

type Fragments map[string]*strings.Builder

func (f Fragments) Add(obj Object, key string) error {
	if !obj.Has(key) {
		return nil
	}
	var text string
	if json.Unmarshal(obj[key], &text) != nil {
		return ErrInvalid
	}
	if f[key] == nil {
		f[key] = new(strings.Builder)
	}
	f[key].WriteString(text)
	return nil
}
func (f Fragments) Apply(obj Object) {
	for k, v := range f {
		obj[k] = Raw(v.String())
	}
}

func Ordered[T any](indexed map[int]T) ([]T, error) {
	result := make([]T, len(indexed))
	for i, v := range indexed {
		if i < 0 || i >= len(result) {
			return nil, ErrIncomplete
		}
		result[i] = v
	}
	return result, nil
}

// Observed returns a sparse prefix in index order for diagnostics only.
// Completion validators must use Ordered to reject missing elements.
func Observed[T any](indexed map[int]T) []T {
	result := make([]T, 0, len(indexed))
	for _, i := range slices.Sorted(maps.Keys(indexed)) {
		result = append(result, indexed[i])
	}
	return result
}

// Frames serializes a completed native reply to the SSE representation a
// client requested. Callers must keep this distinct from live generation
// for timing and accounting. No clock, model ID or stop reason is invented.
type Frames struct {
	out               bytes.Buffer
	MaxLine, MaxBytes int
	seq               int
	err               error
}

func (f *Frames) Data(v any) {
	if f.err != nil {
		return
	}
	b, err := json.Marshal(v)
	if err != nil || len(b)+8 > f.MaxLine || f.out.Len()+len(b)+8 > f.MaxBytes {
		f.err = ErrInvalid
		return
	}
	f.out.WriteString("data: ")
	f.out.Write(b)
	f.out.WriteString("\n\n")
	f.seq++
}
func (f *Frames) Event(kind string, o Object, numbered bool) {
	if f.err != nil {
		return
	}
	if o == nil {
		o = Object{}
	}
	o["type"] = Raw(kind)
	if numbered {
		o["sequence_number"] = Raw(f.seq)
	}
	f.out.WriteString("event: ")
	f.out.WriteString(kind)
	f.out.WriteByte('\n')
	f.Data(o)
}
func (f *Frames) Bytes(done bool) ([]byte, error) {
	if done {
		f.out.WriteString("data: [DONE]\n\n")
	}
	if f.err != nil || f.out.Len() > f.MaxBytes {
		return nil, ErrInvalid
	}
	return f.out.Bytes(), nil
}
