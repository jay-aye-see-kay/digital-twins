package origin

import (
	"maps"
	"net/http"
	"strconv"
)

// Buffer is an http.ResponseWriter that holds an answer in memory, so that a handler
// can run holding the twin, and the write to a client, which can be slow, comes after.
// Create one with NewBuffer.
type Buffer struct {
	Head   http.Header
	Status int // 0 until something is written, which is then sent as a 200
	Body   []byte

	later Answer
}

// NewBuffer is an answer that nothing is written to.
func NewBuffer() *Buffer { return &Buffer{Head: http.Header{}} }

// Header implements http.ResponseWriter.
func (b *Buffer) Header() http.Header { return b.Head }

// WriteHeader implements http.ResponseWriter: the first status holds.
func (b *Buffer) WriteHeader(status int) {
	if b.Status == 0 {
		b.Status = status
	}
}

// Write implements http.ResponseWriter.
func (b *Buffer) Write(p []byte) (int, error) {
	b.WriteHeader(http.StatusOK)
	b.Body = append(b.Body, p...)
	return len(p), nil
}

// DropBody makes the answer to a GET the answer to its HEAD: no body, and a
// Content-Length that says how long it would be. Left alone, net/http says it only of
// a body that fits its buffer. A 204 and a 304 have none to measure.
func (b *Buffer) DropBody() {
	if b.later != nil {
		return // which sees the request itself
	}
	if b.Status != http.StatusNoContent && b.Status != http.StatusNotModified {
		b.Head.Set("Content-Length", strconv.Itoa(len(b.Body)))
	}
	b.Body = nil
}

// Later answers a request that is being served holding the twin, once it is let go: what
// is long, such as a log, is then sent with nobody waiting. w is the Buffer that the
// handler was given, whose headers so far are the answer's. With any other writer nothing
// is held, and the answer is written at once.
func Later(w http.ResponseWriter, r *http.Request, answer Answer) {
	if b, ok := w.(*Buffer); ok {
		b.later = answer
		return
	}
	answer(w, r)
}

// Failed is ErrAnswered if the handler said that the twin failed (Fault), for whoever holds
// the twin to end the request with. It takes the mark away.
func (b *Buffer) Failed() error {
	if b.Head.Get(faultHeader) == "" {
		return nil
	}
	b.Head.Del(faultHeader)
	return ErrAnswered
}

// Send answers the request with what the Buffer has, or what it was told to have Later.
func (b *Buffer) Send(w http.ResponseWriter, r *http.Request) {
	maps.Copy(w.Header(), b.Head)
	if b.later != nil {
		b.later(w, r)
		return
	}
	b.WriteHeader(http.StatusOK)
	w.WriteHeader(b.Status)
	_, _ = w.Write(b.Body) // the client has gone
}
