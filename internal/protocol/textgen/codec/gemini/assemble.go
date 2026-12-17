package gemini

import (
	"encoding/json"

	"github.com/lazu-ai/lazu/internal/protocol/textgen/codec/assembly"
)

// Assembler keeps part boundaries and signatures. In particular a thought
// signature on a function call must travel with that call on the next turn.
type Assembler struct {
	envelope    assembly.Object
	candidates  map[int]*assembledCandidate
	blocked     bool
	WantChoices int
}
type assembledCandidate struct {
	meta, content assembly.Object
	parts         []json.RawMessage
}

func (a *Assembler) Push(data []byte) (bool, error) {
	e, err := assembly.Decode(data)
	if err != nil {
		return false, err
	}
	if a.envelope == nil {
		a.envelope = assembly.Object{}
		a.candidates = map[int]*assembledCandidate{}
	}
	if id := e.Text("responseId"); id != "" && a.envelope.Has("responseId") && id != a.envelope.Text("responseId") {
		return false, assembly.ErrInvalid
	}
	a.envelope.Merge(e, "candidates")
	if e.Has("promptFeedback") {
		fb, err := assembly.Decode(e["promptFeedback"])
		if err != nil {
			return false, err
		}
		a.blocked = fb.Text("blockReason") != ""
	}
	var list []assembly.Object
	if e.Has("candidates") && json.Unmarshal(e["candidates"], &list) != nil {
		return false, assembly.ErrInvalid
	}
	for pos, frag := range list {
		n, err := frag.Index("index", pos, 128)
		if err != nil || n >= 128 || frag == nil {
			return false, assembly.ErrInvalid
		}
		c := a.candidates[n]
		if c == nil {
			c = &assembledCandidate{meta: assembly.Object{}, content: assembly.Object{}}
			a.candidates[n] = c
		}
		if c.meta.Has("finishReason") {
			return false, assembly.ErrInvalid
		}
		c.meta.Merge(frag, "content")
		if frag.Has("content") {
			content, err := assembly.Decode(frag["content"])
			if err != nil {
				return false, err
			}
			c.content.Merge(content, "parts")
			var parts []json.RawMessage
			if content.Has("parts") && json.Unmarshal(content["parts"], &parts) != nil {
				return false, assembly.ErrInvalid
			}
			if len(c.parts)+len(parts) > 65536 {
				return false, assembly.ErrInvalid
			}
			c.parts = append(c.parts, parts...)
		}
	}
	// generateContent may send a final metadata-only frame.
	return false, nil
}
func (a *Assembler) Result() ([]byte, error) {
	return a.render(false)
}

// Partial preserves the received candidate parts without inventing a stop.
func (a *Assembler) Partial() ([]byte, error) { return a.render(true) }

func (a *Assembler) render(partial bool) ([]byte, error) {
	if a.envelope == nil {
		return nil, assembly.ErrIncomplete
	}
	if (a.blocked || partial) && len(a.candidates) == 0 {
		return json.Marshal(a.envelope)
	}
	if len(a.candidates) == 0 || !partial && a.WantChoices > 0 && len(a.candidates) != a.WantChoices {
		return nil, assembly.ErrIncomplete
	}
	ordered, err := assembly.Ordered(a.candidates)
	if partial {
		ordered, err = assembly.Observed(a.candidates), nil
	}
	if err != nil {
		return nil, err
	}
	list := make([]assembly.Object, len(ordered))
	for i, c := range ordered {
		reason := c.meta.Text("finishReason")
		if !partial && (reason == "" || reason == "FINISH_REASON_UNSPECIFIED" || reason == "STOP" && len(c.parts) == 0) {
			return nil, assembly.ErrIncomplete
		}
		if len(c.parts) > 0 {
			c.content["parts"] = assembly.Raw(c.parts)
		}
		if len(c.content) > 0 {
			c.meta["content"] = assembly.Raw(c.content)
		}
		list[i] = c.meta
	}
	a.envelope["candidates"] = assembly.Raw(list)
	return json.Marshal(a.envelope)
}
