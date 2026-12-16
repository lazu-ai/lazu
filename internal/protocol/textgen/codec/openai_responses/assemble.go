package openai_responses

import (
	"encoding/json"

	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/assembly"
)

// Assembler trusts only a protocol terminal and its complete native items.
// Deltas are never guessed into items, especially encrypted reasoning and
// function call arguments. Some endpoints omit output from the final frame.
type Assembler struct {
	id       string
	items    map[int]assembly.Object
	terminal assembly.Object
}

func (a *Assembler) Push(data []byte) (bool, error) {
	if a.terminal != nil {
		return false, assembly.ErrInvalid
	}
	e, err := assembly.Decode(data)
	if err != nil {
		return false, err
	}
	kind := e.Text("type")
	switch kind {
	case "", "error", "response.failed", "response.cancelled", "response.canceled":
		return false, assembly.ErrInvalid
	case "response.output_item.done":
		i, err := e.Index("output_index", len(a.items), 4096)
		if err != nil || a.items[i] != nil {
			return false, assembly.ErrInvalid
		}
		item, err := assembly.Decode(e["item"])
		if err != nil {
			return false, err
		}
		if a.items == nil {
			a.items = make(map[int]assembly.Object)
		}
		a.items[i] = item
	case "response.created", "response.in_progress", "response.completed", "response.incomplete":
		r, err := assembly.Decode(e["response"])
		if err != nil {
			return false, err
		}
		if id := r.Text("id"); id != "" {
			if a.id != "" && id != a.id {
				return false, assembly.ErrInvalid
			}
			a.id = id
		}
		if kind != "response.completed" && kind != "response.incomplete" {
			return false, nil
		}
		if status := r.Text("status"); status != "" && kind != "response."+status {
			return false, assembly.ErrInvalid
		}
		var list []assembly.Object
		if r.Has("output") && json.Unmarshal(r["output"], &list) != nil {
			return false, assembly.ErrInvalid
		}
		if len(list) == 0 && len(a.items) > 0 {
			list, err = assembly.Ordered(a.items)
			if err != nil {
				return false, err
			}
			r["output"] = assembly.Raw(list)
		}
		for i, item := range a.items {
			if i >= len(list) || item.Has("id") && item.Text("id") != list[i].Text("id") {
				return false, assembly.ErrInvalid
			}
		}
		if err := validateItems(list, kind == "response.incomplete"); err != nil {
			return false, err
		}
		a.terminal = r
		return true, nil
	}
	return false, nil
}
func (a *Assembler) Result() ([]byte, error) {
	if a.terminal == nil {
		return nil, assembly.ErrIncomplete
	}
	return json.Marshal(a.terminal)
}

// A native terminal and an assembled one must meet the same contract.
// Preserve opaque items and a genuine incomplete result (including no
// visible output). A missing function identity cannot be reconstructed.
func validateItems(items []assembly.Object, incomplete bool) error {
	if len(items) > 4096 || len(items) == 0 && !incomplete {
		return assembly.ErrIncomplete
	}
	for _, item := range items {
		switch item.Text("type") {
		case "":
			return assembly.ErrInvalid
		case "function_call":
			if item.Text("call_id") == "" || item.Text("name") == "" || !stringField(item, "arguments") {
				return assembly.ErrIncomplete
			}
		case "message":
			var parts []assembly.Object
			if json.Unmarshal(item["content"], &parts) != nil || parts == nil || len(parts) > 4096 || len(parts) == 0 && !incomplete {
				return assembly.ErrIncomplete
			}
			for _, p := range parts {
				kind := p.Text("type")
				if kind == "" || kind == "output_text" && !stringField(p, "text") || kind == "refusal" && !stringField(p, "refusal") {
					return assembly.ErrIncomplete
				}
			}
		}
	}
	return nil
}

func stringField(o assembly.Object, name string) bool {
	raw := o[name]
	return len(raw) >= 2 && raw[0] == '"'
}

// DecodeCompletion validates a buffered reply even when no framing is needed.
func DecodeCompletion(raw []byte) (assembly.Object, []assembly.Object, error) {
	response, err := assembly.Decode(raw)
	if err != nil {
		return nil, nil, err
	}
	terminal := response.Text("status")
	if terminal != "completed" && terminal != "incomplete" {
		return nil, nil, assembly.ErrIncomplete
	}
	var items []assembly.Object
	if json.Unmarshal(response["output"], &items) != nil || items == nil {
		return nil, nil, assembly.ErrInvalid
	}
	return response, items, validateItems(items, terminal == "incomplete")
}

func FrameCompletion(raw []byte, out *assembly.Frames) ([]byte, error) {
	response, items, err := DecodeCompletion(raw)
	if err != nil {
		return nil, err
	}
	terminal := response.Text("status")
	start := assembly.Object{}
	start.Merge(response, "usage", "completed_at", "incomplete_details")
	start["output"] = json.RawMessage("[]")
	start["status"] = assembly.Raw("in_progress")
	event := func(kind string, o assembly.Object) { out.Event("response."+kind, o, true) }
	event("created", assembly.Object{"response": assembly.Raw(start)})
	for i, item := range items {
		index := assembly.Raw(i)
		initial := assembly.Object{}
		initial.Merge(item)
		if initial.Has("status") {
			initial["status"] = assembly.Raw("in_progress")
		}
		if item.Text("type") == "message" {
			initial["content"] = json.RawMessage("[]")
		}
		if item.Text("type") == "function_call" {
			initial["arguments"] = assembly.Raw("")
		}
		event("output_item.added", assembly.Object{"output_index": index, "item": assembly.Raw(initial)})
		fields := func() assembly.Object {
			o := assembly.Object{"output_index": index}
			if item.Has("id") {
				o["item_id"] = item["id"]
			}
			return o
		}
		switch item.Text("type") {
		case "message":
			var content []assembly.Object
			if json.Unmarshal(item["content"], &content) != nil || len(content) > 4096 {
				return nil, assembly.ErrInvalid
			}
			for n, part := range content {
				contentFields := func() assembly.Object { o := fields(); o["content_index"] = assembly.Raw(n); return o }
				name, key := part.Text("type"), "text"
				if name == "refusal" {
					key = "refusal"
				} else if name != "output_text" {
					return nil, assembly.ErrInvalid
				}
				if !part.Has(key) {
					return nil, assembly.ErrIncomplete
				}
				empty := assembly.Object{}
				empty.Merge(part)
				empty[key] = assembly.Raw("")
				added := contentFields()
				added["part"] = assembly.Raw(empty)
				event("content_part.added", added)
				delta := contentFields()
				delta["delta"] = part[key]
				event(name+".delta", delta)
				final := contentFields()
				final[key] = part[key]
				event(name+".done", final)
				done := contentFields()
				done["part"] = assembly.Raw(part)
				event("content_part.done", done)
			}
		case "function_call":
			delta := fields()
			delta["delta"] = item["arguments"]
			event("function_call_arguments.delta", delta)
			done := fields()
			done["arguments"] = item["arguments"]
			done["name"] = item["name"]
			event("function_call_arguments.done", done)
		}
		event("output_item.done", assembly.Object{"output_index": index, "item": assembly.Raw(item)})
	}
	event(terminal, assembly.Object{"response": raw})
	return out.Bytes(false)
}
