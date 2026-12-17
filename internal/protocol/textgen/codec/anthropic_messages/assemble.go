package anthropic_messages

import (
	"encoding/json"

	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/assembly"
)

type Assembler struct {
	message, usage assembly.Object
	blocks         []assembly.Object
	current        assembly.Object
	fragments      assembly.Fragments
	citations      []json.RawMessage
	done           bool
}

func (a *Assembler) Push(data []byte) (bool, error) {
	if a.done {
		return false, assembly.ErrInvalid
	}
	e, err := assembly.Decode(data)
	if err != nil {
		return false, err
	}
	kind := e.Text("type")
	if kind == "ping" {
		return false, nil
	}
	if kind == "message_start" {
		if a.message != nil {
			return false, assembly.ErrInvalid
		}
		a.message, err = assembly.Decode(e["message"])
		if err != nil {
			return false, err
		}
		a.usage = assembly.Object{}
		if a.message.Has("usage") {
			a.usage, err = assembly.Decode(a.message["usage"])
			if err != nil {
				return false, err
			}
		}
		if a.message.Has("content") && json.Unmarshal(a.message["content"], &a.blocks) != nil {
			return false, assembly.ErrInvalid
		}
		return false, nil
	}
	if a.message == nil {
		return false, assembly.ErrInvalid
	}
	switch kind {
	case "message_delta":
		if a.current != nil {
			return false, assembly.ErrIncomplete
		}
		d, err := assembly.Decode(e["delta"])
		if err != nil {
			return false, err
		}
		a.message.Merge(d)
		if e.Has("usage") {
			u, err := assembly.Decode(e["usage"])
			if err != nil {
				return false, err
			}
			// message_delta output_tokens is cumulative, including message_start.
			a.usage.Merge(u)
		}
	case "message_stop":
		if a.current != nil || a.message.Text("stop_reason") == "" {
			return false, assembly.ErrIncomplete
		}
		a.done = true
	case "content_block_start", "content_block_delta", "content_block_stop":
		i, err := e.Index("index", -1, 4096)
		if err != nil || i != len(a.blocks) {
			return false, assembly.ErrInvalid
		}
		if kind == "content_block_start" {
			if a.current != nil {
				return false, assembly.ErrInvalid
			}
			a.current, err = assembly.Decode(e["content_block"])
			if err != nil {
				return false, err
			}
			a.fragments = assembly.Fragments{}
			for _, k := range []string{"text", "thinking", "signature"} {
				if err := a.fragments.Add(a.current, k); err != nil {
					return false, err
				}
			}
			a.citations = nil
			if a.current.Has("citations") && json.Unmarshal(a.current["citations"], &a.citations) != nil {
				return false, assembly.ErrInvalid
			}
			return false, nil
		}
		if a.current == nil {
			return false, assembly.ErrInvalid
		}
		if kind == "content_block_stop" {
			if b := a.fragments["partial_json"]; b != nil {
				// Tool inputs are caller-defined JSON. A property named "error"
				// has no protocol meaning inside this object.
				var input assembly.Object
				if err := json.Unmarshal([]byte(b.String()), &input); err != nil || input == nil {
					return false, assembly.ErrInvalid
				}
				a.current["input"] = assembly.Raw(input)
				delete(a.fragments, "partial_json")
			}
			a.fragments.Apply(a.current)
			if len(a.citations) > 0 {
				a.current["citations"] = assembly.Raw(a.citations)
			}
			a.blocks = append(a.blocks, a.current)
			a.current = nil
			return false, nil
		}
		d, err := assembly.Decode(e["delta"])
		if err != nil {
			return false, err
		}
		var key string
		switch d.Text("type") {
		case "text_delta":
			key = "text"
		case "thinking_delta":
			key = "thinking"
		case "signature_delta":
			key = "signature"
		case "input_json_delta":
			key = "partial_json"
		case "citations_delta":
			if !d.Has("citation") {
				return false, assembly.ErrInvalid
			}
			a.citations = append(a.citations, d["citation"])
			return false, nil
		default:
			return false, assembly.ErrInvalid
		}
		if !d.Has(key) {
			return false, assembly.ErrInvalid
		}
		return false, a.fragments.Add(d, key)
	default:
		return false, assembly.ErrInvalid
	}
	return a.done, nil
}
func (a *Assembler) Result() ([]byte, error) {
	if !a.done {
		return nil, assembly.ErrIncomplete
	}
	return a.Partial()
}

// Partial includes unfinished tool JSON as a fragment, never as valid input.
func (a *Assembler) Partial() ([]byte, error) {
	if a.message == nil {
		return nil, assembly.ErrIncomplete
	}
	blocks := a.blocks
	if blocks == nil {
		blocks = []assembly.Object{}
	}
	if a.current != nil {
		a.fragments.Apply(a.current)
		if len(a.citations) > 0 {
			a.current["citations"] = assembly.Raw(a.citations)
		}
		blocks = append(blocks, a.current)
	}
	a.message["content"] = assembly.Raw(blocks)
	if len(a.usage) > 0 {
		a.message["usage"] = assembly.Raw(a.usage)
	}
	return json.Marshal(a.message)
}

func FrameCompletion(raw []byte, out *assembly.Frames) ([]byte, error) {
	message, err := assembly.Decode(raw)
	if err != nil {
		return nil, err
	}
	var blocks []assembly.Object
	if json.Unmarshal(message["content"], &blocks) != nil || message.Text("stop_reason") == "" || len(blocks) > 4096 {
		return nil, assembly.ErrIncomplete
	}
	final := assembly.Object{}
	for _, k := range []string{"stop_reason", "stop_sequence"} {
		if v, ok := message[k]; ok {
			final[k] = v
			message[k] = json.RawMessage("null")
		}
	}
	message["content"] = json.RawMessage("[]")
	out.Event("message_start", assembly.Object{"message": assembly.Raw(message)}, false)
	for i, block := range blocks {
		if block.Text("type") == "" {
			return nil, assembly.ErrInvalid
		}
		var deltas []assembly.Object
		fields := func(k, kind string) {
			if block.Has(k) {
				deltas = append(deltas, assembly.Object{"type": assembly.Raw(kind), k: block[k]})
				block[k] = assembly.Raw("")
			}
		}
		switch block.Text("type") {
		case "text":
			fields("text", "text_delta")
		case "thinking":
			fields("thinking", "thinking_delta")
			fields("signature", "signature_delta")
		case "tool_use", "server_tool_use":
			if !block.Has("input") {
				return nil, assembly.ErrIncomplete
			}
			deltas = append(deltas, assembly.Object{"type": assembly.Raw("input_json_delta"), "partial_json": assembly.Raw(string(block["input"]))})
			block["input"] = json.RawMessage("{}")
		}
		index := assembly.Raw(i)
		out.Event("content_block_start", assembly.Object{"index": index, "content_block": assembly.Raw(block)}, false)
		for _, d := range deltas {
			out.Event("content_block_delta", assembly.Object{"index": index, "delta": assembly.Raw(d)}, false)
		}
		out.Event("content_block_stop", assembly.Object{"index": index}, false)
	}
	delta := assembly.Object{"delta": assembly.Raw(final)}
	if message.Has("usage") {
		delta["usage"] = message["usage"]
	}
	out.Event("message_delta", delta, false)
	out.Event("message_stop", nil, false)
	return out.Bytes(false)
}
