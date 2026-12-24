package fidelity

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ErrCapture means a capture directory or one of its files isn't what
// docs/raw-captures.md describes.
var ErrCapture = errors.New("bad capture")

// A Capture is one run of a capture script, as scripts/capture/lib.sh saved it:
// notes and exchanges in the order they happened. It is read, never written.
type Capture struct {
	// Name is the directory's name, "<run>-<scenario>".
	Name  string
	Files []CaptureFile
	// Synthetic is a capture of the twin itself, made by a test and never read
	// from a directory: it is no evidence, and its recording says so.
	Synthetic bool
}

// CaptureFile is one numbered file of a capture: a note or an exchange.
type CaptureFile struct {
	// N is the file's number, and Base its name.
	N    int    `json:"-"`
	Base string `json:"-"`

	Kind       string          `json:"kind"` // "note" or "exchange"
	Text       string          `json:"text,omitempty"`
	CapturedAt string          `json:"captured_at"`
	Persona    string          `json:"persona,omitempty"`
	Request    CaptureRequest  `json:"request"`
	Response   CaptureResponse `json:"response"`
}

// CaptureRequest is what the capture script sent.
type CaptureRequest struct {
	Method  string          `json:"method"`
	URL     string          `json:"url"`
	Headers [][2]string     `json:"headers"`
	Body    json.RawMessage `json:"body"`
}

// CaptureResponse is what GitHub answered, headers in its order with
// lower-cased names.
type CaptureResponse struct {
	Status  int             `json:"status"`
	Headers [][2]string     `json:"headers"`
	Body    json.RawMessage `json:"body"`
}

// Header is the first value of a header, or "".
func (r CaptureResponse) Header(name string) string { return header(r.Headers, name) }

func header(hs [][2]string, name string) string {
	for _, h := range hs {
		if strings.EqualFold(h[0], name) {
			return h[1]
		}
	}
	return ""
}

// LoadCapture reads a capture directory: every NNN-*.json file, in order.
func LoadCapture(dir string) (*Capture, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read capture %s: %w", dir, err)
	}
	c := &Capture{Name: filepath.Base(dir)}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		f, err := loadCaptureFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		c.Files = append(c.Files, f)
	}
	slices.SortFunc(c.Files, func(a, b CaptureFile) int { return a.N - b.N })
	if len(c.Files) == 0 {
		return nil, fmt.Errorf("%w: %s has no files", ErrCapture, dir)
	}
	return c, nil
}

func loadCaptureFile(path string) (CaptureFile, error) {
	var f CaptureFile
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the path is a capture file the caller named
	if err != nil {
		return f, fmt.Errorf("read %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return f, fmt.Errorf("%w: %s: %w", ErrCapture, path, err)
	}
	f.Base = filepath.Base(path)
	num, _, ok := strings.Cut(f.Base, "-")
	if f.N, err = strconv.Atoi(num); !ok || err != nil {
		return f, fmt.Errorf("%w: %s isn't numbered", ErrCapture, path)
	}
	if f.Kind != "note" && f.Kind != "exchange" {
		return f, fmt.Errorf("%w: %s: kind %q", ErrCapture, path, f.Kind)
	}
	return f, nil
}
