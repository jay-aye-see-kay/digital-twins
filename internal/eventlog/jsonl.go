package eventlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"time"
)

// ErrDecode is wrapped by every error from reading a JSONL event.
var ErrDecode = errors.New("cannot decode event")

// wire is the JSONL shape of an event, one per line:
//
//	{"seq":1,"at":"2026-01-01T00:00:00Z","actor":"alice","type":"user_created","payload":{...}}
type wire struct {
	Seq   int64  `json:"seq"`
	At    string `json:"at"`
	Actor string `json:"actor"`
	// Installation is Event.Installation, left out when 0.
	Installation int64           `json:"installation,omitempty"`
	Type         Type            `json:"type"`
	Payload      json.RawMessage `json:"payload"`
}

// Save writes every event as JSONL, one event per line: the recorded events,
// then the scheduled ones, each with the sequence number it has or will have
// if nothing else is recorded first. The output is deterministic: the same log
// always gives the same bytes.
func (l *Log) Save(w io.Writer) error {
	for i, ev := range slices.Concat(l.events, l.scheduled) {
		ev.Seq = int64(i) + 1
		line, err := encodeEvent(ev)
		if err != nil {
			return err
		}
		if _, err := w.Write(append(line, '\n')); err != nil {
			return fmt.Errorf("write event %d: %w", ev.Seq, err)
		}
	}
	return nil
}

// Load builds a log from JSONL events, admitting each through the same
// validation as Append, so a bad reference, a decreasing timestamp or an
// unknown field fails loudly with the line number. Timestamps must never go
// back across the file.
//
// The "seq" of a line is optional. If it is there it must equal the line's
// position (1 for the first event, and so on), which catches a deleted or
// repeated line; either way the log assigns sequence numbers itself, on
// admission. A seed therefore doesn't depend on the clock it is loaded under.
//
// What an event brings on by itself (Follower) needn't be in the file: if the
// next line isn't it, the log records it there, and the events after it are
// numbered one higher than their lines. A saved log has it, so its numbers stay.
// The same goes for a deadline (Waker) before the next line's time. One after the
// last line waits for the clock.
//
// An event dated after the clock's now (read once, at the start) is scheduled,
// not admitted; see Log.Release. The file is time ordered, so the events
// admitted are a prefix of it. Once everything is read the schedule is dry-run
// (see Log.Append), so a seed whose future events can't be admitted fails here,
// on the line of the first one that can't. Without a clock nothing is scheduled.
//
// If the refused event names something kept beside the log that isn't there, the
// error lists all such things of the whole file (Completer).
//
// On error no log is returned, so a half-loaded log can't be used. The
// factory builds the log's domains, and may be called again for the dry run.
//
// The returned log has no observers; subscribe, then feed them Events.
func Load(r io.Reader, clock Clock, build Factory) (*Log, error) {
	l, err := New(clock, build)
	if err != nil {
		return nil, err
	}
	now, hasClock := l.now()
	var pendingLines []int // the line of each scheduled event
	var position int64     // the events read
	br := bufio.NewReader(r)
	for line := 1; ; line++ {
		raw, err := br.ReadBytes('\n')
		atEOF := errors.Is(err, io.EOF)
		if err != nil && !atEOF {
			return nil, fmt.Errorf("read line %d: %w", line, err)
		}
		if len(raw) == 0 {
			break // a clean end: the last line had its newline
		}
		if len(bytes.TrimSpace(raw)) == 0 {
			// A blank line, as editors and tools leave at the end of a file
			// or between sections. It holds no event, so the "seq" position
			// check, which counts events, is unaffected.
			if atEOF {
				break
			}
			continue
		}
		ev, derr := l.decode(raw)
		if derr != nil {
			return nil, fmt.Errorf("line %d: %w", line, derr)
		}
		position++
		scheduled, aerr := l.admitOrSchedule(ev, position, now, hasClock)
		if aerr != nil {
			return nil, fmt.Errorf("line %d: %w", line, l.listMissing(aerr, append([]Event{ev}, l.decodeRest(br)...)))
		}
		if scheduled {
			pendingLines = append(pendingLines, line)
		}
		if atEOF {
			break // the last line had no newline
		}
	}
	if err := l.settle(first(l.scheduled)); err != nil {
		return nil, err
	}
	if len(l.scheduled) > 0 {
		if i, err := l.dryRun(l.scheduled); err != nil {
			if i < 0 {
				return nil, err
			}
			return nil, fmt.Errorf("line %d: %w: it would be refused when due: %w", pendingLines[i], ErrScheduled, l.listMissing(err, l.scheduled[i:]))
		}
	}
	return l, nil
}

// decodeRest is the events of the lines not read yet, without those that can't
// be decoded: Load has an error to report already.
func (l *Log) decodeRest(br *bufio.Reader) []Event {
	var out []Event
	for {
		raw, err := br.ReadBytes('\n')
		if ev, derr := l.decode(raw); derr == nil {
			out = append(out, ev)
		}
		if err != nil {
			return out
		}
	}
}

// listMissing adds to why an event was refused what it and the events after it
// name and isn't there, each once, if the refused event, the first, lacks any.
func (l *Log) listMissing(cause error, events []Event) error {
	var all []string
	seen := map[string]bool{}
	for _, ev := range events {
		if c, ok := l.types[ev.Type()].domain.(Completer); ok {
			for _, m := range c.Missing(ev.Payload) {
				if !seen[m] {
					seen[m] = true
					all = append(all, m)
				}
			}
		}
		if len(all) == 0 {
			return cause
		}
	}
	return fmt.Errorf("%w. The whole log lacks %d: %s", cause, len(all), strings.Join(all, ", "))
}

// admitOrSchedule is Load's path for one decoded event, the file's position-th.
// It reports whether the event was scheduled rather than admitted.
func (l *Log) admitOrSchedule(ev Event, position int64, now time.Time, hasClock bool) (bool, error) {
	if ev.Seq != 0 && ev.Seq != position {
		return false, fmt.Errorf("%w: got %d, want %d", ErrSequence, ev.Seq, position)
	}
	if t, ok := l.latest(); ok && ev.At.Before(t) {
		return false, fmt.Errorf("%w: event at %s is before the previous event at %s",
			ErrTimestamp, formatTime(ev.At), formatTime(t))
	}
	if !hasClock || !ev.At.After(now) {
		if err := l.settle(&ev); err != nil {
			return false, err
		}
		if err := l.wake(ev.At, &ev); err != nil {
			return false, err
		}
		ev.Seq = int64(len(l.events)) + 1
		return false, l.admit(ev)
	}
	ev.Seq = 0
	if err := l.precheck(ev); err != nil {
		return false, err
	}
	if err := checkSchedulable(ev, now); err != nil {
		return false, err
	}
	l.scheduled = append(l.scheduled, ev)
	return true, nil
}

// latest is the time of the last event recorded or scheduled.
func (l *Log) latest() (time.Time, bool) {
	if n := len(l.scheduled); n > 0 {
		return l.scheduled[n-1].At, true
	}
	if n := len(l.events); n > 0 {
		return l.events[n-1].At, true
	}
	return time.Time{}, false
}

func encodeEvent(ev Event) ([]byte, error) {
	if ev.Payload == nil {
		return nil, fmt.Errorf("%w: event %d has no payload", ErrInvalid, ev.Seq)
	}
	payload, err := json.Marshal(ev.Payload)
	if err != nil {
		return nil, fmt.Errorf("encode payload of event %d: %w", ev.Seq, err)
	}
	line, err := json.Marshal(wire{Seq: ev.Seq, At: formatTime(ev.At), Actor: ev.Actor, Installation: ev.Installation, Type: ev.Type(), Payload: payload})
	if err != nil {
		return nil, fmt.Errorf("encode event %d: %w", ev.Seq, err)
	}
	return line, nil
}

// MarshalJSON writes the event as its JSONL line (see wire), so an event can
// be served as it is saved. A scheduled event has "seq": 0. There is no
// UnmarshalJSON: decoding needs the log's registry of payload types, so use
// Load or Log.DecodeDraft.
func (e Event) MarshalJSON() ([]byte, error) { return encodeEvent(e) }

// DecodeDraft parses one JSONL line into a draft, for a source of events that
// isn't a seed file (the control plane, card 008). It applies the same strict
// decoding as Load: unknown fields, trailing data, an unregistered type and a
// payload of the wrong shape all fail. Differences from a line of a saved log:
// "at" is optional (left out, the log stamps the event from its clock, as for
// any live write), and "seq" must be absent or 0, because the log assigns
// sequence numbers itself and a caller's guess would silently be ignored.
func (l *Log) DecodeDraft(line []byte) (Draft, error) {
	ev, err := l.decodeLine(line, false)
	if err != nil {
		return Draft{}, err
	}
	if ev.Seq != 0 {
		return Draft{}, fmt.Errorf("%w: seq %d given; the log assigns sequence numbers", ErrDecode, ev.Seq)
	}
	return Draft{Actor: ev.Actor, Installation: ev.Installation, At: ev.At, Payload: ev.Payload}, nil
}

func (l *Log) decode(line []byte) (Event, error) { return l.decodeLine(line, true) }

// decodeLine decodes one line; atRequired says whether a missing "at" is an
// error, or leaves the time zero.
func (l *Log) decodeLine(line []byte, atRequired bool) (Event, error) {
	var w wire
	if err := strictUnmarshal(line, &w); err != nil {
		return Event{}, fmt.Errorf("%w: %w", ErrDecode, err)
	}
	reg, ok := l.types[w.Type]
	if !ok {
		return Event{}, fmt.Errorf("%w: %q", ErrUnknownType, w.Type)
	}
	if len(w.Payload) == 0 || string(w.Payload) == "null" {
		return Event{}, fmt.Errorf("%w: no payload", ErrDecode)
	}
	var at time.Time
	if w.At != "" || atRequired {
		var err error
		if at, err = time.Parse(timeFormat, w.At); err != nil {
			return Event{}, fmt.Errorf("%w: %w: %q", ErrTimestamp, err, w.At)
		}
	}
	ptr := reflect.New(reg.payload)
	if err := strictUnmarshal(w.Payload, ptr.Interface()); err != nil {
		return Event{}, fmt.Errorf("%w: payload of %s: %w", ErrDecode, w.Type, err)
	}
	payload, ok := reflect.TypeAssert[Payload](ptr.Elem())
	if !ok {
		return Event{}, fmt.Errorf("%w: %s is not a payload", ErrInvalid, reg.payload)
	}
	return Event{Seq: w.Seq, At: at, Actor: w.Actor, Installation: w.Installation, Payload: payload}, nil
}

// strictUnmarshal rejects unknown fields and trailing data, so a misspelt
// field in a fixture fails instead of silently becoming a default.
func strictUnmarshal(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	if dec.More() {
		return fmt.Errorf("%w: trailing data", ErrDecode)
	}
	return nil
}
