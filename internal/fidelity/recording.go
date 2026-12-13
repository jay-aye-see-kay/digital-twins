package fidelity

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// ErrRecording means a recording file isn't what docs/fidelity.md describes.
var ErrRecording = errors.New("bad recording")

// RecordingVersion is the recording format's version. Bump it when the
// normaliser changes what it writes; `mise run gen` rewrites every recording.
const RecordingVersion = 11

// A Recording is a capture normalised for replay: GitHub's exchanges in
// order, with the values GitHub chose replaced by placeholders, and the cause
// each step observes. It is written as JSONL: a RecordingHeader line, then one
// Step per line.
type Recording struct {
	Header RecordingHeader
	Steps  []Step
}

// RecordingHeader is a recording's first line.
type RecordingHeader struct {
	Recording string `json:"recording"` // the capture's name, "<run>-<scenario>"
	Capture   string `json:"capture"`   // the capture's directory, from the repository root
	Version   int    `json:"version"`
}

// Step is one exchange of a recording.
type Step struct {
	// N is the capture file's number, and File its name.
	N    int    `json:"n"`
	File string `json:"file"`
	// Cause is the text of the last note before this exchange: what it
	// observes, or what it does.
	Cause string `json:"cause"`
	// Persona is who sent it: a test-org persona, "anon" or "invalid".
	Persona string `json:"persona"`
	// Kind is "read" (replayed and compared) or "write" (a cause: the twin
	// is read-only, so the story holds it as an event instead).
	Kind string `json:"kind"`
	// At is when GitHub answered (its Date header), in RFC 3339. It is an
	// input, not a compared value: the replay sets the twin's clock to it.
	At       string       `json:"at"`
	Request  StepRequest  `json:"request"`
	Response StepResponse `json:"response"`
}

// Step kinds.
const (
	KindRead  = "read"
	KindWrite = "write"
)

// StepRequest is the request, with IDs, node IDs, SHAs and cursors that GitHub
// gave earlier replaced by their placeholders, so the replay can put the
// twin's values in. Authorization is left out: the persona says who sent it.
type StepRequest struct {
	Method  string      `json:"method"`
	Path    string      `json:"path"` // path and query, without the origin
	Headers [][2]string `json:"headers"`
	Body    any         `json:"body"`
}

// StepResponse is GitHub's response, normalised.
type StepResponse struct {
	Status  int         `json:"status"`
	Headers [][2]string `json:"headers"`
	Body    any         `json:"body"`
}

// WriteJSONL writes the recording as JSONL.
func (r *Recording) WriteJSONL(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(r.Header); err != nil {
		return fmt.Errorf("write recording header: %w", err)
	}
	for _, s := range r.Steps {
		if err := enc.Encode(s); err != nil {
			return fmt.Errorf("write step %d: %w", s.N, err)
		}
	}
	return nil
}

// JSONL is the recording as JSONL bytes.
func (r *Recording) JSONL() ([]byte, error) {
	var b bytes.Buffer
	if err := r.WriteJSONL(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// ReadRecording reads a recording written by WriteJSONL.
func ReadRecording(rd io.Reader) (*Recording, error) {
	sc := bufio.NewScanner(rd)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	r := &Recording{}
	line := 0
	for sc.Scan() {
		line++
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.UseNumber()
		dec.DisallowUnknownFields()
		var err error
		if line == 1 {
			err = dec.Decode(&r.Header)
		} else {
			var s Step
			err = dec.Decode(&s)
			r.Steps = append(r.Steps, s)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: line %d: %w", ErrRecording, line, err)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read recording: %w", err)
	}
	if r.Header.Version != RecordingVersion {
		return nil, fmt.Errorf("%w: version %d, want %d (run mise run gen)", ErrRecording, r.Header.Version, RecordingVersion)
	}
	return r, nil
}
