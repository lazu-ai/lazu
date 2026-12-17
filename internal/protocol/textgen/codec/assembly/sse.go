package assembly

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

const MaxEventBytes = 10 << 20

// SSELines accepts CRLF, multiline data and providers that omit the empty
// separator between already complete JSON objects. Feed it complete lines
// from a bounded scanner. It never joins two separate events.
type SSELines struct{ pending []byte }

func (s *SSELines) Feed(line []byte) (string, error) {
	line = bytes.TrimSuffix(line, []byte("\r"))
	if len(line) == 0 && len(s.pending) > 0 {
		value := string(s.pending)
		s.pending = nil
		if !utf8.ValidString(value) {
			return "", errors.New("invalid multiline SSE event")
		}
		return value, nil
	}
	if bytes.Equal(line, []byte("[DONE]")) && len(s.pending) == 0 {
		return "[DONE]", nil
	}
	line = bytes.TrimPrefix(line, []byte("\xef\xbb\xbf"))
	value, ok := bytes.CutPrefix(line, []byte("data:"))
	if !ok {
		return "", nil
	}
	value = bytes.TrimSpace(value)
	if len(s.pending) > 0 {
		if len(value)+len(s.pending)+1 > MaxEventBytes {
			return "", errors.New("oversized SSE event")
		}
		s.pending = append(s.pending, '\n')
		s.pending = append(s.pending, value...)
		return "", nil
	}
	if !utf8.Valid(value) {
		return "", errors.New("invalid SSE encoding")
	}
	if len(value) > 0 && (value[0] == '{' || value[0] == '[') && !bytes.Equal(value, []byte("[DONE]")) &&
		(value[len(value)-1] != '}' && value[len(value)-1] != ']' || !json.Valid(value)) {
		var raw json.RawMessage
		if err := json.NewDecoder(bytes.NewReader(value)).Decode(&raw); errors.Is(err, io.ErrUnexpectedEOF) {
			s.pending = append(s.pending, value...)
			return "", nil
		}
	}
	return string(value), nil
}

func (s *SSELines) Incomplete() bool { return len(s.pending) > 0 }
