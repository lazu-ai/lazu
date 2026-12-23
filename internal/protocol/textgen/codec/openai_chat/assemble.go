package openai_chat

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/lazu-ai/lazu/internal/dto"
	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/assembly"
)

// Keep the original error text and sentinel. Only fixed codec labels may
// reach operational counters, never provider fields or response content.
type assemblyRejection struct {
	error
	reason string
}

func (e *assemblyRejection) Unwrap() error { return e.error }

func AssemblyRejectionReason(err error) string {
	var rejection *assemblyRejection
	if errors.As(err, &rejection) {
		return rejection.reason
	}
	return ""
}

// Assembler reconstructs a Chat response, including private wire extensions,
// from a single invocation. A stop for one choice does not end the stream.
type Assembler struct {
	envelope    assembly.Object
	choices     map[int]*assembledChoice
	done        bool
	WantChoices int
}

type assembledChoice struct {
	meta, message, logprobs assembly.Object
	text                    assembly.Fragments
	tools                   map[int]*assembledTool
	toolIDs                 map[string]int
	legacy                  *assembledTool
	logs                    map[string][]json.RawMessage
	annotations             []json.RawMessage
}

type assembledTool struct {
	meta, function assembly.Object
	fragments      assembly.Fragments
}

func newToolFragments() *assembledTool {
	return &assembledTool{assembly.Object{}, assembly.Object{}, assembly.Fragments{}}
}

func (t *assembledTool) addFunction(fn assembly.Object) error {
	for _, f := range []string{"name", "arguments"} {
		if err := t.fragments.Add(fn, f); err != nil {
			return &assemblyRejection{err, "invalid_fragment_type"}
		}
	}
	t.function.Merge(fn)
	return nil
}

// Some streams send a complete call per delta without a numeric index.
// Preserve first appearance order for those IDs. Never guess the target of
// an anonymous fragment when multiple calls are open.
func (c *assembledChoice) toolIndex(call assembly.Object) (int, error) {
	const limit = 128
	id := call.Text("id")
	i, err := call.Index("index", -1, limit)
	if err != nil || call == nil {
		return 0, assembly.ErrInvalid
	}
	if prior, ok := c.toolIDs[id]; ok {
		if i >= 0 && i != prior {
			return 0, assembly.ErrInvalid
		}
		return prior, nil
	}
	if i < 0 {
		if id == "" {
			if len(c.tools) > 1 {
				return 0, assembly.ErrInvalid
			}
			for existing := range c.tools {
				return existing, nil
			}
			return 0, nil
		}
		i = len(c.tools)
		if i >= limit || c.tools[i] != nil {
			return 0, assembly.ErrInvalid
		}
	}
	if id != "" {
		if c.toolIDs == nil {
			c.toolIDs = make(map[string]int)
		}
		c.toolIDs[id] = i
	}
	return i, nil
}

func (c *assembledChoice) addDelta(d assembly.Object) error {
	for _, key := range []string{"content", "reasoning_content", "reasoning", "refusal"} {
		if err := c.text.Add(d, key); err != nil {
			return &assemblyRejection{err, "invalid_fragment_type"}
		}
	}
	if d.Has("function_call") {
		fn, err := assembly.Decode(d["function_call"])
		if err != nil {
			return &assemblyRejection{err, "invalid_function"}
		}
		if c.legacy == nil {
			c.legacy = newToolFragments()
		}
		if err = c.legacy.addFunction(fn); err != nil {
			return err
		}
	}
	if d.Has("annotations") {
		var list []json.RawMessage
		if json.Unmarshal(d["annotations"], &list) != nil {
			return &assemblyRejection{assembly.ErrInvalid, "invalid_annotations"}
		}
		c.annotations = append(c.annotations, list...)
	}
	if d.Has("tool_calls") {
		var calls []assembly.Object
		if json.Unmarshal(d["tool_calls"], &calls) != nil {
			return &assemblyRejection{assembly.ErrInvalid, "invalid_tool_calls"}
		}
		for _, call := range calls {
			i, err := c.toolIndex(call)
			if err != nil {
				return &assemblyRejection{err, "invalid_tool_index"}
			}
			t := c.tools[i]
			if t == nil {
				t = newToolFragments()
				c.tools[i] = t
			}
			if id := call.Text("id"); id != "" && t.meta.Has("id") && id != t.meta.Text("id") {
				return &assemblyRejection{assembly.ErrInvalid, "tool_id_changed"}
			}
			t.meta.Merge(call, "index", "function")
			if call.Has("function") {
				fn, err := assembly.Decode(call["function"])
				if err != nil {
					return &assemblyRejection{err, "invalid_function"}
				}
				if err = t.addFunction(fn); err != nil {
					return err
				}
			}
		}
	}
	c.message.Merge(d)
	return nil
}

func (c *assembledChoice) add(choice assembly.Object) error {
	if choice.Has("delta") {
		d, err := assembly.Decode(choice["delta"])
		if err != nil {
			return &assemblyRejection{err, "invalid_delta"}
		}
		if err = c.addDelta(d); err != nil {
			return err
		}
	}
	if choice.Has("logprobs") {
		lp, err := assembly.Decode(choice["logprobs"])
		if err != nil {
			return &assemblyRejection{err, "invalid_logprobs"}
		}
		for _, k := range []string{"content", "refusal"} {
			if !lp.Has(k) {
				continue
			}
			var items []json.RawMessage
			if json.Unmarshal(lp[k], &items) != nil {
				return &assemblyRejection{assembly.ErrInvalid, "invalid_logprobs"}
			}
			c.logs[k] = append(c.logs[k], items...)
		}
		c.logprobs.Merge(lp)
	}
	c.meta.Merge(choice, "delta")
	return nil
}

// IsUsageTrailer recognizes a final metering frame that repeats the single
// finished choice with an empty delta. Reject unknown choice fields: dropping
// one could conceal late output, a tool call or changed completion metadata.
func IsUsageTrailer(data []byte, responseID, finish, nativeFinish string) bool {
	if responseID == "" || finish == "" {
		return false
	}
	chunk, err := assembly.Decode(data)
	if err != nil || chunk.Text("id") != responseID {
		return false
	}
	var usage dto.Usage
	if json.Unmarshal(chunk["usage"], &usage) != nil || usage.PromptTokens < 0 || usage.CompletionTokens < 0 || usage.InputTokens < 0 || usage.OutputTokens < 0 ||
		(usage.PromptTokens == 0 && usage.CompletionTokens == 0 && usage.InputTokens == 0 && usage.OutputTokens == 0) {
		return false
	}
	var choices []assembly.Object
	if json.Unmarshal(chunk["choices"], &choices) != nil || len(choices) != 1 {
		return false
	}
	c := choices[0]
	if string(c["index"]) != "0" || c.Text("finish_reason") != finish {
		return false
	}
	for k := range c {
		switch k {
		case "index", "finish_reason", "delta":
		case "native_finish_reason":
			if c.Has(k) && (c.Text(k) == "" || c.Text(k) != nativeFinish) {
				return false
			}
		case "logprobs":
			if c.Has(k) {
				return false
			}
		default:
			return false
		}
	}
	delta, err := assembly.Decode(c["delta"])
	if err != nil {
		return false
	}
	for k, v := range delta {
		switch k {
		case "role":
			if delta.Text(k) != "assistant" {
				return false
			}
		case "content", "reasoning", "reasoning_content", "refusal":
			if delta.Has(k) && string(v) != `""` {
				return false
			}
		case "reasoning_details":
			// Decode already validated the raw value. Only null and an
			// empty array are inert, even when the array contains whitespace.
			if delta.Has(k) && (v[0] != '[' || len(bytes.TrimSpace(v[1:len(v)-1])) != 0) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (a *Assembler) Push(data []byte) (bool, error) {
	if a.done {
		return false, &assemblyRejection{assembly.ErrInvalid, "after_done"}
	}
	if bytes.Equal(data, []byte("[DONE]")) {
		a.done = true
		return true, nil
	}
	chunk, err := assembly.Decode(data)
	if err != nil {
		return false, &assemblyRejection{err, "invalid_event"}
	}
	if a.envelope == nil {
		a.envelope = assembly.Object{}
		a.choices = make(map[int]*assembledChoice)
	}
	if id := chunk.Text("id"); id != "" && a.envelope.Has("id") && id != a.envelope.Text("id") {
		return false, &assemblyRejection{assembly.ErrInvalid, "response_id_changed"}
	}
	if c := a.choices[0]; c != nil && len(a.choices) == 1 && c.meta.Has("finish_reason") &&
		!a.envelope.Has("usage") && chunk.Has("usage") &&
		IsUsageTrailer(data, a.envelope.Text("id"), c.meta.Text("finish_reason"), c.meta.Text("native_finish_reason")) {
		a.envelope.Merge(chunk, "choices", "object")
		return false, nil
	}
	a.envelope.Merge(chunk, "choices", "object")
	var list []assembly.Object
	if chunk.Has("choices") && json.Unmarshal(chunk["choices"], &list) != nil {
		return false, &assemblyRejection{assembly.ErrInvalid, "invalid_choices"}
	}
	for _, o := range list {
		n, err := o.Index("index", 0, 128)
		if err != nil || o == nil {
			return false, &assemblyRejection{assembly.ErrInvalid, "invalid_choice_index"}
		}
		c := a.choices[n]
		if c == nil {
			c = &assembledChoice{meta: assembly.Object{}, message: assembly.Object{}, logprobs: assembly.Object{}, text: assembly.Fragments{}, tools: map[int]*assembledTool{}, logs: map[string][]json.RawMessage{}}
			a.choices[n] = c
		} else if c.meta.Has("finish_reason") {
			if chunk.Has("usage") {
				return false, &assemblyRejection{assembly.ErrInvalid, "invalid_usage_trailer"}
			}
			return false, &assemblyRejection{assembly.ErrInvalid, "choice_after_finish"}
		}
		if err = c.add(o); err != nil {
			return false, err
		}
	}
	return false, nil
}

func (c *assembledChoice) result(partial bool) (assembly.Object, error) {
	reason := c.meta.Text("finish_reason")
	if !partial && reason == "" {
		return nil, &assemblyRejection{assembly.ErrIncomplete, "missing_finish"}
	}
	m := c.message
	c.text.Apply(m)
	if len(c.tools) > 0 {
		ordered, err := assembly.Ordered(c.tools)
		if partial {
			ordered, err = assembly.Observed(c.tools), nil
		}
		if err != nil {
			return nil, &assemblyRejection{err, "missing_tool_index"}
		}
		result := make([]assembly.Object, len(ordered))
		for i, t := range ordered {
			t.fragments.Apply(t.function)
			if !partial && (t.meta.Text("id") == "" || t.function.Text("name") == "") {
				return nil, &assemblyRejection{assembly.ErrIncomplete, "incomplete_tool"}
			}
			t.meta["function"] = assembly.Raw(t.function)
			result[i] = t.meta
		}
		m["tool_calls"] = assembly.Raw(result)
	}
	if c.legacy != nil {
		c.legacy.fragments.Apply(c.legacy.function)
		m["function_call"] = assembly.Raw(c.legacy.function)
	}
	if len(c.annotations) > 0 {
		m["annotations"] = assembly.Raw(c.annotations)
	}
	if len(c.logprobs) > 0 {
		for k, v := range c.logs {
			if len(v) > 0 {
				c.logprobs[k] = assembly.Raw(v)
			}
		}
		c.meta["logprobs"] = assembly.Raw(c.logprobs)
	}
	if !partial && (reason == "tool_calls" && len(c.tools) == 0 || reason == "function_call" && c.legacy == nil) {
		return nil, &assemblyRejection{assembly.ErrIncomplete, "missing_tool"}
	}
	if !partial && reason == "stop" && m.Text("content") == "" && m.Text("refusal") == "" && m.Text("reasoning_content") == "" && m.Text("reasoning") == "" && len(c.tools) == 0 && c.legacy == nil {
		return nil, &assemblyRejection{assembly.ErrIncomplete, "empty_stop"}
	}
	if !partial && !m.Has("role") {
		m["role"] = assembly.Raw("assistant")
	}
	c.meta["message"] = assembly.Raw(m)
	return c.meta, nil
}

func (a *Assembler) Result() ([]byte, error) {
	return a.render(false)
}

// Partial is a diagnostic snapshot. It cannot establish a successful result.
func (a *Assembler) Partial() ([]byte, error) { return a.render(true) }

func (a *Assembler) render(partial bool) ([]byte, error) {
	if !partial && !a.done {
		return nil, &assemblyRejection{assembly.ErrIncomplete, "missing_done"}
	}
	if a.envelope == nil || !partial && (len(a.choices) == 0 || a.WantChoices > 0 && len(a.choices) != a.WantChoices) {
		return nil, &assemblyRejection{assembly.ErrIncomplete, "choice_count"}
	}
	choices, err := assembly.Ordered(a.choices)
	if partial {
		choices, err = assembly.Observed(a.choices), nil
	}
	if err != nil {
		return nil, &assemblyRejection{err, "missing_choice_index"}
	}
	list := make([]assembly.Object, len(choices))
	for i, c := range choices {
		list[i], err = c.result(partial)
		if err != nil {
			return nil, err
		}
	}
	a.envelope["choices"] = assembly.Raw(list)
	a.envelope["object"] = assembly.Raw("chat.completion")
	return json.Marshal(a.envelope)
}

func FrameCompletion(raw []byte, out *assembly.Frames) ([]byte, error) {
	reply, err := assembly.Decode(raw)
	if err != nil {
		return nil, err
	}
	var choices []assembly.Object
	if json.Unmarshal(reply["choices"], &choices) != nil || len(choices) == 0 || len(choices) > 128 {
		return nil, assembly.ErrIncomplete
	}
	seen := make(map[int]bool)
	for i, c := range choices {
		index, err := c.Index("index", i, len(choices))
		if err != nil || seen[index] || c.Text("finish_reason") == "" {
			return nil, assembly.ErrIncomplete
		}
		seen[index] = true
		msg, err := assembly.Decode(c["message"])
		if err != nil {
			if c.Text("finish_reason") != "content_filter" {
				return nil, err
			}
			msg = assembly.Object{}
		}
		if msg.Has("tool_calls") {
			var calls []assembly.Object
			if json.Unmarshal(msg["tool_calls"], &calls) != nil || len(calls) > 128 {
				return nil, assembly.ErrInvalid
			}
			for k, call := range calls {
				if call == nil {
					return nil, assembly.ErrInvalid
				}
				call["index"] = assembly.Raw(k)
			}
			msg["tool_calls"] = assembly.Raw(calls)
		}
		c["delta"] = assembly.Raw(msg)
		c["index"] = assembly.Raw(index)
		delete(c, "message")
	}
	reply["object"] = assembly.Raw("chat.completion.chunk")
	reply["choices"] = assembly.Raw(choices)
	usage := reply["usage"]
	delete(reply, "usage")
	out.Data(reply)
	if len(usage) > 0 {
		reply["choices"] = json.RawMessage("[]")
		reply["usage"] = usage
		out.Data(reply)
	}
	return out.Bytes(true)
}
