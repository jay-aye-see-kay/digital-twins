package server

import (
	"encoding/json"
	"maps"
	"net/http"
	"strconv"
)

// buffer is an http.ResponseWriter that holds a response in memory, so a
// handler can run inside the twin's lock and the (possibly slow) write to the
// client happens after it.
type buffer struct {
	header http.Header
	status int
	body   []byte
}

func newBuffer() *buffer { return &buffer{header: http.Header{}} }

func (b *buffer) Header() http.Header { return b.header }

func (b *buffer) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *buffer) Write(p []byte) (int, error) {
	b.WriteHeader(http.StatusOK)
	b.body = append(b.body, p...)
	return len(p), nil
}

// dropBody makes the answer to a GET the answer to its HEAD: no body, and a
// Content-Length that says how long it would be (captured: root 007, 014, 021
// and 028). Left alone, net/http says it only of a body that fits its buffer.
// A 204 and a 304 have none to measure (captured of a GET's 304: root 013).
func (b *buffer) dropBody() {
	if b.status != http.StatusNoContent && b.status != http.StatusNotModified {
		b.header.Set("Content-Length", strconv.Itoa(len(b.body)))
	}
	b.body = nil
}

// writeTo sends the buffered response.
func (b *buffer) writeTo(w http.ResponseWriter) {
	maps.Copy(w.Header(), b.header)
	if b.status == 0 {
		b.status = http.StatusOK
	}
	w.WriteHeader(b.status)
	_, _ = w.Write(b.body)
}

// errorBody is the shape of the twin's own error responses.
type errorBody struct {
	Message string `json:"message"`
	Status  string `json:"status,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
