// Copyright 2014 Manu Martinez-Almeida.  All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package helper

import (
	"io"
	"net/http"
	"strings"
)

// Keep every data line in the same SSE event. A JSON string's escaped
// newlines stay untouched, while actual line breaks need a data prefix.
var fieldReplacer = strings.NewReplacer("\n", "\\n", "\r", "\\r")
var dataReplacer = strings.NewReplacer("\r\n", "\ndata: ", "\r", "\ndata: ", "\n", "\ndata: ")
var contentType = []string{"text/event-stream"}
var noCache = []string{"no-cache"}

type CustomEvent struct {
	Event string
	Data  string
}

func (r CustomEvent) Render(w http.ResponseWriter) error {
	r.WriteContentType(w)
	data := r.Data
	if strings.ContainsAny(data, "\r\n") {
		data = dataReplacer.Replace(data)
	}
	prefix := ""
	if r.Event != "" {
		prefix = "event: " + fieldReplacer.Replace(r.Event) + "\n"
	}
	frame := prefix + "data: " + data + "\n\n"
	n, err := io.WriteString(w, frame)
	if err == nil && n != len(frame) {
		return io.ErrShortWrite
	}
	return err
}

func (r CustomEvent) WriteContentType(w http.ResponseWriter) {
	header := w.Header()
	header["Content-Type"] = contentType

	if _, exist := header["Cache-Control"]; !exist {
		header["Cache-Control"] = noCache
	}
}
