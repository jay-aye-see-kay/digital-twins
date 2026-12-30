// Package seedfile reads a seed that extends another: a delta, which is a
// header line naming the seed it is layered on and then its own events.
//
//	{"extends":"../base.jsonl"}
//	{"at":"2025-09-01T07:00:00Z","actor":"owen","type":"repo_created","payload":{...}}
//
// Join puts the two together as one flat seed, the base's lines and then the
// delta's, each numbered ("seq") on from the base's last (Last), which is what a story
// told in one piece saves. So a change to the base rewrites the base's file
// and no delta, and every reader still loads the same log. A seed with no
// header is flat already, and is returned as it is.
//
// The header pins as little of the base as keeps the delta right:
//
//   - "extends" is the base's file, relative to the delta's own. A delta read
//     without it isn't a seed: the header is no event, so the log refuses it.
//   - "after", when there, is how many events the base had when the delta was
//     written, those that the twin made of it by itself counted. IDs are made from sequence numbers, so a delta whose events
//     name something by ID (a reply's "reply_to") is right only after exactly
//     that many events: on a base of another length it is refused, ErrStale,
//     where it would otherwise load and reply to the wrong comment. A delta
//     that names things only by name has no "after", and follows its base
//     whatever is added to it.
//
// Nothing else of the base is pinned, on purpose: what a delta needs of its
// base it names (a login, a repository), and the log's own validation refuses
// an event whose reference is gone or whose time is before the base's last.
package seedfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// ErrHeader means a delta's header line can't be understood.
var ErrHeader = errors.New("bad seed header")

// ErrBase means the seed a delta extends can't be read, or is a delta too.
var ErrBase = errors.New("cannot read the seed this one extends")

// ErrStale means a delta was written after another number of events than its
// base has now, and its events hold IDs made from that number.
var ErrStale = errors.New("stale seed")

// ErrNotDelta means a seed doesn't begin with the lines of the base it would
// be a delta of, or its lines aren't numbered as a saved log's are.
var ErrNotDelta = errors.New("seed isn't its base and then more")

// A Header is the first line of a delta.
type Header struct {
	// Extends is the base seed's file, relative to the delta's.
	Extends string `json:"extends"`
	// After is how many events the base must have, or 0 for any number.
	After int `json:"after,omitempty"`
}

// Split takes a seed apart: the header, if its first line is one, and the
// lines after it. A flat seed comes back whole, with ok false.
func Split(seed []byte) (h Header, events []byte, ok bool, err error) {
	first, rest, _ := bytes.Cut(seed, []byte("\n"))
	var probe map[string]json.RawMessage
	_ = json.Unmarshal(first, &probe) // a line that is no object has no "extends", and is the log's to refuse
	if probe["extends"] == nil {
		return Header{}, seed, false, nil
	}
	dec := json.NewDecoder(bytes.NewReader(first))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&h); err != nil {
		return Header{}, nil, false, fmt.Errorf("%w: %w", ErrHeader, err)
	}
	if h.Extends == "" || h.After < 0 {
		return Header{}, nil, false, fmt.Errorf("%w: it needs \"extends\", and \"after\" can't be negative", ErrHeader)
	}
	return h, rest, true, nil
}

// Join is the flat seed of a seed called name: itself if it has no header,
// or the base that open finds for its header's "extends" and then its own
// events, numbered on from the base's.
func Join(name string, seed []byte, open func(extends string) ([]byte, error)) ([]byte, error) {
	h, events, ok, err := Split(seed)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if !ok {
		return seed, nil
	}
	base, err := open(h.Extends)
	if err != nil {
		return nil, fmt.Errorf("%s extends %s: %w: %w", name, h.Extends, ErrBase, err)
	}
	if _, _, nested, err := Split(base); nested || err != nil {
		return nil, fmt.Errorf("%s extends %s: %w: it has a header of its own", name, h.Extends, ErrBase)
	}
	out := make([]byte, 0, len(base)+len(events)+len(events)/8)
	n := Last(base)
	out = append(out, base...)
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	if h.After != 0 && h.After != n {
		return nil, fmt.Errorf("%w: %s was written after the %d events %s had, and it has %d now: its events hold IDs made from that number, so write it again (`mise run gen` for a story)",
			ErrStale, name, h.After, h.Extends, n)
	}
	for line := range bytes.Lines(events) {
		if len(bytes.TrimSpace(line)) == 0 {
			out = append(out, line...)
			continue
		}
		n++
		// A line that has a "seq" already, or isn't an object, is left for
		// the log to judge, with its line number.
		if bytes.HasPrefix(line, []byte(`{"`)) && !bytes.HasPrefix(line, []byte(seqKey)) {
			out = append(out, seqKey...)
			out = strconv.AppendInt(out, int64(n), 10)
			out = append(out, ',')
			line = line[1:]
		}
		out = append(out, line...)
	}
	return out, nil
}

const seqKey = `{"seq":`

// Last is the number of a flat seed's last line, which has it as "seq" or else is one more
// than the line before. It is more than there are lines if the twin made events of its own
// between them, which a seed doesn't have.
func Last(seed []byte) (n int) {
	for line := range bytes.Lines(seed) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		n++
		if said, ok := bytes.CutPrefix(line, []byte(seqKey)); ok {
			digits, _, _ := bytes.Cut(said, []byte(","))
			if seq, err := strconv.Atoi(string(digits)); err == nil {
				n = seq
			}
		}
	}
	return n
}

// Read is the flat seed of the file at path: Join, with a delta's base found
// beside it.
func Read(path string) ([]byte, error) {
	seed, err := os.ReadFile(path) //nolint:gosec // G304: the seed is the caller's own file
	if err != nil {
		return nil, fmt.Errorf("seed file: %w", err)
	}
	return Join(path, seed, func(extends string) ([]byte, error) {
		return os.ReadFile(filepath.Join(filepath.Dir(path), filepath.FromSlash(extends)))
	})
}

// Delta is the delta of whole, a flat seed as a log saves it, over base, the
// seed it begins with: a header that extends the file given, with "after" if
// it isn't 0, and whole's lines after the base's without their "seq". Join
// gives whole back.
func Delta(extends string, after int, base, whole []byte) ([]byte, error) {
	rest, ok := bytes.CutPrefix(whole, base)
	if !ok || (len(base) > 0 && base[len(base)-1] != '\n') {
		return nil, fmt.Errorf("%w: it doesn't begin with %s", ErrNotDelta, extends)
	}
	out, err := json.Marshal(Header{Extends: extends, After: after})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHeader, err)
	}
	out = append(out, '\n')
	n := Last(base)
	for line := range bytes.Lines(rest) {
		n++
		body, ok := bytes.CutPrefix(line, append(strconv.AppendInt([]byte(seqKey), int64(n), 10), ','))
		if !ok {
			return nil, fmt.Errorf("%w: a line isn't numbered %d, one after the last: %.80s", ErrNotDelta, n, line)
		}
		out = append(append(out, '{'), body...)
	}
	return out, nil
}
