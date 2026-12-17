package capture

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/anthropic_messages"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/assembly"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/gemini"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/openai_chat"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/openai_responses"
	"github.com/tidwall/gjson"
)

const maxFaultBytes = 16 << 10
const faultSide = "fault_fragment"

type snapshotter interface {
	assembly.Assembler
	Partial() ([]byte, error)
}

// streamFold runs on copied observations only. It has no emitter, transport,
// settlement or retry hook. Partial snapshots never enter the delivery path.
type streamFold struct {
	lines   assembly.SSELines
	pending []byte
	tail    []byte
	cursor  int
	decoder snapshotter
	done    bool
	reason  string
	count   int
}

// A fixed ring avoids copying 16 KiB for every tiny token.
func (f *streamFold) remember(p []byte) {
	if f.tail == nil {
		f.tail = make([]byte, 0, maxFaultBytes)
	}
	if len(p) >= maxFaultBytes {
		f.tail = append(f.tail[:0], p[len(p)-maxFaultBytes:]...)
		f.cursor = 0
		return
	}
	if len(f.tail) < maxFaultBytes {
		n := min(maxFaultBytes-len(f.tail), len(p))
		f.tail = append(f.tail, p[:n]...)
		p = p[n:]
	}
	if len(p) > 0 {
		n := copy(f.tail[f.cursor:], p)
		copy(f.tail, p[n:])
		f.cursor = (f.cursor + len(p)) % maxFaultBytes
	}
}
func (f *streamFold) fault() []byte {
	if f.cursor == 0 {
		return f.tail
	}
	return append(bytes.Clone(f.tail[f.cursor:]), f.tail[:f.cursor]...)
}

func (f *streamFold) push(p []byte) {
	for len(p) > 0 && f.reason == "" {
		i := bytes.IndexByte(p, '\n')
		n := i + 1
		if i < 0 {
			n = len(p)
		}
		f.remember(p[:n])
		if len(f.pending)+n > assembly.MaxEventBytes+1 {
			f.reason = "oversized_event"
			return
		}
		f.pending = append(f.pending, p[:n]...)
		p = p[n:]
		if i >= 0 {
			f.line(f.pending[:len(f.pending)-1])
			f.pending = f.pending[:0]
		}
	}
}

func (f *streamFold) line(line []byte) {
	data, err := f.lines.Feed(line)
	if err != nil {
		f.reason = "malformed_sse"
		return
	}
	if data == "" {
		trim := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("\xef\xbb\xbf")))
		if len(trim) > 0 && !bytes.Contains(trim, []byte(":")) && !bytes.Equal(trim, []byte("data")) {
			f.reason = "malformed_sse"
		}
		return
	}
	if f.done && data == "[DONE]" {
		return
	}
	f.count++
	if f.count > 65536 {
		f.reason = "event_limit"
		return
	}
	if f.done {
		f.reason = "after_terminal"
		return
	}
	if f.decoder == nil {
		e := gjson.Parse(data)
		kind := e.Get("type").String()
		switch {
		case kind == "ping":
			return
		case strings.HasPrefix(kind, "response."):
			f.decoder = &responsePrefix{}
		case strings.HasPrefix(kind, "message_") || strings.HasPrefix(kind, "content_block_"):
			f.decoder = &anthropic_messages.Assembler{}
		case e.Get("candidates").Exists() || e.Get("usageMetadata").Exists() || e.Get("promptFeedback").Exists():
			f.decoder = &gemini.Assembler{}
		case e.Get("choices").Exists() || e.Get("object").String() == "chat.completion.chunk":
			f.decoder = &openai_chat.Assembler{}
		default:
			f.reason = "unrecognized_event"
			return
		}
	}
	if _, ok := f.decoder.(*gemini.Assembler); ok && data == "[DONE]" {
		f.done = true
		return
	}
	f.done, err = f.decoder.Push([]byte(data))
	if err != nil {
		f.reason = "invalid_event"
	}
}

func (f *streamFold) result() ([]byte, string) {
	if len(f.pending) > 0 && f.reason == "" {
		f.line(f.pending)
	}
	if f.lines.Incomplete() && f.reason == "" {
		f.reason = "malformed_sse"
	}
	if f.decoder != nil {
		if f.reason == "" {
			if p, err := f.decoder.Result(); err == nil {
				return p, ""
			}
		}
		if f.reason == "" {
			f.reason = "incomplete_stream"
		}
		if p, err := f.decoder.Partial(); err == nil {
			return p, f.reason
		}
	}
	if f.reason == "" {
		f.reason = "incomplete_stream"
	}
	return []byte("null"), f.reason
}

// Responses terminals contain the authoritative output. Track partial
// item/part deltas only for interrupted captures, never for generation.
type responsePrefix struct {
	openai_responses.Assembler
	state assembly.Object
	items map[int]*prefixItem
}
type prefixItem struct {
	item           assembly.Object
	parts, summary map[int]*prefixPart
	arguments      strings.Builder
}
type prefixPart struct {
	obj  assembly.Object
	text strings.Builder
	key  string
}

func (r *responsePrefix) Push(p []byte) (bool, error) {
	done, err := r.Assembler.Push(p)
	if err != nil || done {
		return done, err
	}
	e, err := assembly.Decode(p)
	if err != nil {
		return false, err
	}
	kind := e.Text("type")
	if kind == "response.created" || kind == "response.in_progress" {
		r.state, _ = assembly.Decode(e["response"])
		return false, nil
	}
	if !e.Has("output_index") {
		return false, nil
	}
	i, err := e.Index("output_index", 0, 4096)
	if err != nil {
		return false, err
	}
	if r.items == nil {
		r.items = map[int]*prefixItem{}
	}
	it := r.items[i]
	if it == nil {
		it = &prefixItem{item: assembly.Object{}, parts: map[int]*prefixPart{}, summary: map[int]*prefixPart{}}
		r.items[i] = it
	}
	switch kind {
	case "response.output_item.added", "response.output_item.done":
		obj, err := assembly.Decode(e["item"])
		if err != nil {
			return false, err
		}
		it.item = obj
		if kind == "response.output_item.done" {
			it.arguments.Reset()
			clear(it.parts)
			clear(it.summary)
		}
	case "response.function_call_arguments.delta":
		it.arguments.WriteString(e.Text("delta"))
	case "response.function_call_arguments.done":
		if e.Has("arguments") {
			it.item["arguments"] = e["arguments"]
			it.arguments.Reset()
		}
	case "response.content_part.added", "response.content_part.done", "response.output_text.delta", "response.refusal.delta", "response.output_text.done", "response.refusal.done",
		"response.reasoning_summary_part.added", "response.reasoning_summary_part.done", "response.reasoning_summary_text.delta", "response.reasoning_summary_text.done", "response.reasoning_text.delta", "response.reasoning_text.done":
		list, idx := it.parts, "content_index"
		if strings.Contains(kind, "summary") {
			list, idx = it.summary, "summary_index"
		}
		j, err := e.Index(idx, 0, 4096)
		if err != nil {
			return false, err
		}
		part := list[j]
		if part == nil {
			part = &prefixPart{obj: assembly.Object{}, key: "text"}
			list[j] = part
		}
		if strings.Contains(kind, "refusal") {
			part.key = "refusal"
		}
		if e.Has("part") {
			part.obj, err = assembly.Decode(e["part"])
			if err != nil {
				delete(list, j)
				return false, err
			}
			part.text.Reset()
		} else if strings.HasSuffix(kind, ".delta") {
			part.text.WriteString(e.Text("delta"))
		} else if e.Has(part.key) {
			part.obj[part.key] = e[part.key]
			part.text.Reset()
		}
	}
	return false, nil
}

func (r *responsePrefix) Partial() ([]byte, error) {
	if p, err := r.Assembler.Result(); err == nil {
		return p, nil
	}
	if r.state == nil {
		r.state = assembly.Object{}
	}
	var out []assembly.Object
	for _, it := range assembly.Observed(r.items) {
		if it.arguments.Len() > 0 {
			it.item["arguments"] = assembly.Raw(it.arguments.String())
		}
		for key, parts := range map[string]map[int]*prefixPart{"content": it.parts, "summary": it.summary} {
			if len(parts) == 0 {
				continue
			}
			entries := make([]assembly.Object, 0, len(parts))
			for _, part := range assembly.Observed(parts) {
				if part.text.Len() > 0 {
					part.obj[part.key] = assembly.Raw(part.obj.Text(part.key) + part.text.String())
				}
				entries = append(entries, part.obj)
			}
			it.item[key] = assembly.Raw(entries)
		}
		out = append(out, it.item)
	}
	if len(out) > 0 {
		r.state["output"] = assembly.Raw(out)
	}
	return json.Marshal(r.state)
}
