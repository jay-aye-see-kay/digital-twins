package fidelity

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// ErrRecording means a recording file isn't what docs/fidelity.md describes.
var ErrRecording = errors.New("bad recording")

// RecordingVersion is the recording format's version. Bump it when the
// normaliser changes what it writes; `mise run gen` rewrites every recording.
const RecordingVersion = 14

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
	// Synthetic is a recording of the twin's own answers, which exercises the
	// replay and is evidence of nothing: loadRecording refuses it.
	Synthetic bool `json:"synthetic,omitempty"`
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
	At string `json:"at"`
	// Origin is what the request was sent to: nothing for the API, or the
	// registry's (OriginContainer, OriginNPM). A download that a registry
	// redirected to another host is that registry's.
	Origin   string       `json:"origin,omitempty"`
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
// twin's values in. The API's has no Authorization, as the persona says who sent
// it. A registry's has one if it sent one: {{credential}} is the persona's GitHub
// token, and {{token:12}} the registry token that step 12 gave.
type StepRequest struct {
	Method  string      `json:"method"`
	Path    string      `json:"path"` // path and query, without the origin; or {{location:12}} and more of a query, for the URL step 12 gave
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

// ErrSynthetic means a recording of the twin itself stands where one of GitHub
// belongs.
var ErrSynthetic = errors.New("a synthetic recording is not evidence")

// loadRecording reads a scenario's recording under root. Everything that scores
// or counts recordings reads them here, so none of them is of the twin itself.
func loadRecording(root string, s Scenario) (*Recording, error) {
	path := s.RecordingPath(root)
	f, err := os.Open(path) //nolint:gosec // G304: a repository file
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRecording, err)
	}
	defer func() { _ = f.Close() }()
	rec, err := ReadRecording(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if rec.Header.Synthetic {
		return nil, fmt.Errorf("%w: %s", ErrSynthetic, path)
	}
	return rec, nil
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
