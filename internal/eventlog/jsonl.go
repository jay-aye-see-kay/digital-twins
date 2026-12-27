package eventlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"
)

// ErrDecode is wrapped by every error from reading a JSONL event.
var ErrDecode = errors.New("cannot decode event")

// wire is the JSONL shape of an event, one per line:
//
//	{"seq":1,"at":"2026-01-01T00:00:00Z","actor":"alice","type":"user_created","payload":{...}}
//
// MayDrop is true, or isn't there: a scheduled event that is refused when due is
// dropped, and doesn't fail the load (Save, Load). Refused is why the log refused an event
// it made itself (Event.Refused): the line says that, and not that the event happened, and
// it has no number.
type wire struct {
	Seq int64  `json:"seq"`
	At  string `json:"at"`
	// MayDrop is raw, so that a false or a null is told from none.
	MayDrop json.RawMessage `json:"may_drop,omitempty"`
	Refused string          `json:"refused,omitempty"`
	Actor   string          `json:"actor"`
	// Installation is Event.Installation, left out when 0.
	Installation int64 `json:"installation,omitempty"`
	// Job is Event.Job, left out when 0.
	Job     int64           `json:"job,omitempty"`
	Type    Type            `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

// Save writes every event as JSONL, one event per line: the recorded events,
// then the scheduled ones, each with the sequence number it has or will have
// if nothing else is recorded first. The output is deterministic: the same log
// always gives the same bytes.
//
// A scheduled event that would be refused if nothing else were recorded first, as a
// live write has made it invalid, is marked "may_drop", so that Load doesn't take it
// for a mistake. What it needed may be gone from the log, dropped before it, so the
// log alone can't tell. That is found by a dry run, on domains of its own, when
// anything is scheduled (forecast.go).
//
// An event that the log made itself and refused (Refusal) has a line where it happened,
// with "refused" and "seq" 0.
//
// A broken log is saved too, as it was before what broke it: that is how somebody gets
// their world back. Any of its scheduled events may then be dropped, if that can't be
// told.
//
// Where the clock stood isn't in it: SaveWithClock has that too.
func (l *Log) Save(w io.Writer) error { return l.save(w, nil) }

// SaveWithClock is Save with a line that says where the clock stands (Stood), for a load
// to go on from there. It is where that time is among the others: behind the recorded
// events and before the scheduled ones. It is left out where it says nothing new, as the
// last line has that very time, and of a log without a clock. A broken log has none either:
// time may be what broke it, and would again.
func (l *Log) SaveWithClock(w io.Writer) error {
	if now, ok := l.now(); ok && l.fatal == nil {
		return l.save(w, &now)
	}
	return l.save(w, nil)
}

// SaveStanding is SaveWithClock for a story, which is told without a clock: whoever loads it
// begins at the time given, and what is told of later is still to come.
func (l *Log) SaveStanding(w io.Writer, at time.Time) error { return l.save(w, &at) }

// save is Save, with where the clock stands unless that is nil.
func (l *Log) save(w io.Writer, stands *time.Time) error {
	var refused []error
	unknown := false
	if n := len(l.scheduled); n > 0 {
		var err error
		if refused, err = l.foreseen(n); err != nil {
			if l.fatal == nil {
				return fmt.Errorf("the scheduled events: %w", err)
			}
			unknown = true
		}
	}
	if stands != nil && l.endsAt(*stands) {
		stands = nil
	}
	out := saver{w: w, stands: stands}
	own := l.refused
	for seq := range int64(len(l.events)) + 1 {
		if seq > 0 {
			if err := out.write(l.events[seq-1], false); err != nil {
				return err
			}
		}
		for ; len(own) > 0 && own[0].After == seq; own = own[1:] {
			if err := out.write(own[0].Event, false); err != nil {
				return err
			}
		}
	}
	seq := int64(len(l.events))
	for i, ev := range l.scheduled {
		if ev.Refused == "" {
			seq++
			ev.Seq = seq
		}
		if err := out.write(ev, ev.Refused == "" && (unknown || refused[i] != nil)); err != nil {
			return err
		}
	}
	return out.stood()
}

// saver writes the lines of a saved log, in order.
type saver struct {
	w      io.Writer
	stands *time.Time // where the clock stands, until that is written
}

// write writes an event, and before the first that is later than the clock where that stands.
func (s *saver) write(ev Event, mayDrop bool) error {
	if s.stands != nil && ev.At.After(*s.stands) {
		if err := s.stood(); err != nil {
			return err
		}
	}
	line, err := encodeEvent(ev, mayDrop)
	if err != nil {
		return err
	}
	if _, err := s.w.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write event %d: %w", ev.Seq, err)
	}
	return nil
}

// stood writes where the clock stands, if that is still to be written.
func (s *saver) stood() error {
	if s.stands == nil {
		return nil
	}
	at := *s.stands
	s.stands = nil
	return s.write(Event{At: at, Actor: HarnessActor, Payload: clockStood{}}, false)
}

// clockStood is the payload of the line that says where the clock stood. It is no event: no
// domain has it, Load reads it and keeps nothing of it, and nobody can append it.
type clockStood struct{}

const clockStoodType Type = "clock_stood"

// EventType implements Payload.
func (clockStood) EventType() Type { return clockStoodType }

// Stood is the time that a line of a saved log says the clock stood at (SaveWithClock), and
// whether it is that line, which an event's isn't. It is for who makes the clock that the
// log is loaded with: Load is given one, and only checks that the line is in its place.
func Stood(line []byte) (at time.Time, ok bool) {
	if !bytes.Contains(line, []byte(clockStoodType)) { // most lines, which are read once more as events
		return time.Time{}, false
	}
	var w struct {
		At   string `json:"at"`
		Type Type   `json:"type"`
	}
	if json.Unmarshal(line, &w) != nil || w.Type != clockStoodType {
		return time.Time{}, false
	}
	at, err := time.Parse(timeFormat, w.At)
	return at, err == nil
}

// foreseen is the dry run of all that is scheduled, n events, for who saves them.
func (l *Log) foreseen(n int) (refused []error, err error) {
	defer l.guard(&err)
	if l.halfDone() {
		return nil, l.fatal
	}
	return l.dryRun(l.scheduled, n)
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
// A line with "may_drop" (Save) is one that may be refused: it is dropped when due,
// here if the clock is past it (Dropped), and until then it is scheduled. One that is
// valid after all is taken as any other.
//
// A line with "refused" (Save) says that the log refused an event it made itself there.
// It stays refused, and what the log would make of it now isn't asked before the end of
// the file. A log that doesn't go on after such a refusal (Refusals) refuses the line.
//
// A line that says where the clock stood (SaveWithClock) is passed over, once: the clock
// that Load is given is where whoever calls it wants the log to go on from.
//
// If the refused event names something kept beside the log that isn't there, the
// error lists all such things of the whole file (Completer).
//
// On error no log is returned, so a half-loaded log can't be used. The
// factory builds the log's domains, and may be called again for the dry run.
//
// The returned log has no observers; subscribe, then feed them Events.
func Load(r io.Reader, clock Clock, build Factory, opts ...Option) (*Log, error) {
	l, err := New(clock, build, opts...)
	if err != nil {
		return nil, err
	}
	l.loading = true
	now, hasClock := l.now()
	var pendingLines []int    // the line of each scheduled event
	var pendingMayDrop []bool // and whether it is marked
	var position int64        // the events read
	br := bufio.NewReader(r)
	for line, atEOF := 1, false; !atEOF; line++ {
		raw, err := br.ReadBytes('\n')
		atEOF = errors.Is(err, io.EOF)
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
			continue
		}
		ev, mayDrop, derr := l.decodeLine(raw, true)
		if derr != nil {
			return nil, fmt.Errorf("line %d: %w", line, derr)
		}
		if ev.Type() == clockStoodType {
			if err := l.passClock(ev, mayDrop); err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			continue
		}
		if ev.Refused == "" {
			position++
		}
		scheduled, aerr := l.admitOrSchedule(ev, mayDrop, position, now, hasClock)
		if aerr != nil {
			return nil, fmt.Errorf("line %d: %w", line, l.listMissing(aerr, append([]Event{ev}, l.decodeRest(br)...)))
		}
		if scheduled {
			pendingLines, pendingMayDrop = append(pendingLines, line), append(pendingMayDrop, mayDrop)
		}
	}
	l.loading, l.stood = false, nil
	if err := l.settle(first(l.scheduled)); err != nil {
		return nil, err
	}
	if err := l.checkPending(pendingLines, pendingMayDrop); err != nil {
		return nil, err
	}
	return l, nil
}

// passClock checks the line that says where the clock stood, and keeps its time for the
// order of the lines after it.
func (l *Log) passClock(ev Event, mayDrop bool) error {
	if l.stood != nil {
		return fmt.Errorf("%w: a second line says where the clock stood: a log has one", ErrInvalid)
	}
	if ev.Seq != 0 || ev.Actor != HarnessActor || ev.Installation != 0 || ev.Job != 0 || ev.Refused != "" || mayDrop {
		return fmt.Errorf("%w: a line of %s has its time, the actor %q and an empty payload, and nothing else", ErrInvalid, clockStoodType, HarnessActor)
	}
	if err := l.inOrder(ev.At); err != nil {
		return err
	}
	l.stood = &ev.At
	return nil
}

// inOrder refuses the time of a line that is before that of the one before it.
func (l *Log) inOrder(at time.Time) error {
	if t, ok := l.latest(); ok && at.Before(t) {
		return fmt.Errorf("%w: event at %s is before the previous event at %s",
			ErrTimestamp, formatTime(at), formatTime(t))
	}
	return nil
}

// checkPending refuses a loaded file for the first of its scheduled events that would be
// refused when due and isn't marked. lines and mayDrop are of each.
func (l *Log) checkPending(lines []int, mayDrop []bool) error {
	if len(lines) == 0 {
		return nil
	}
	refused, err := l.dryRun(l.scheduled, len(l.scheduled))
	if err != nil {
		return err
	}
	for i := range l.scheduled {
		if err := refused[i]; err != nil && !mayDrop[i] {
			return fmt.Errorf("line %d: %w: it would be refused when due: %w", lines[i], ErrScheduled, l.listMissing(err, l.scheduled[i:]))
		}
	}
	return nil
}

// decodeRest is the events of the lines not read yet, without those that can't
// be decoded: Load has an error to report already.
func (l *Log) decodeRest(br *bufio.Reader) []Event {
	var out []Event
	for {
		raw, err := br.ReadBytes('\n')
		if ev, _, derr := l.decodeLine(raw, true); derr == nil {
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
// It reports whether the event was scheduled rather than admitted, or dropped if it
// may be.
func (l *Log) admitOrSchedule(ev Event, mayDrop bool, position int64, now time.Time, hasClock bool) (bool, error) {
	if ev.Seq != 0 && (ev.Seq != position || ev.Refused != "") {
		return false, fmt.Errorf("%w: got %d, want %d", ErrSequence, ev.Seq, position)
	}
	if err := l.inOrder(ev.At); err != nil {
		return false, err
	}
	if err := l.precheck(ev); err != nil {
		return false, err
	}
	if _, no := ev.Payload.(Unscheduled); no && mayDrop {
		return false, fmt.Errorf("%w: may_drop is for a scheduled event, and %s can't be one", ErrInvalid, ev.Type())
	}
	if mayDrop && ev.Refused != "" {
		return false, fmt.Errorf("%w: a line has may_drop or refused, not both", ErrInvalid)
	}
	if !hasClock || !ev.At.After(now) {
		if err := l.settle(&ev); err != nil {
			return false, err
		}
		if err := l.wake(ev.At, &ev); err != nil {
			return false, err
		}
		if ev.Refused != "" {
			return false, l.record(ev)
		}
		ev.Seq = int64(len(l.events)) + 1
		err := l.admit(ev)
		if err != nil && mayDrop {
			l.drop(ev, err)
			return false, nil
		}
		return false, err
	}
	ev.Seq = 0
	if err := checkSchedulable(ev, now); err != nil {
		return false, err
	}
	l.scheduled = append(l.scheduled, ev)
	return true, nil
}

// latest is the time of the last line loaded, which is recorded, scheduled, dropped, refused,
// or where the clock stood.
func (l *Log) latest() (at time.Time, ok bool) {
	see := func(t time.Time) {
		if !ok || t.After(at) {
			at, ok = t, true
		}
	}
	if n := len(l.scheduled); n > 0 {
		see(l.scheduled[n-1].At)
	}
	if n := len(l.events); n > 0 {
		see(l.events[n-1].At)
	}
	if n := len(l.dropped); n > 0 {
		see(l.dropped[n-1].Event.At)
	}
	if n := len(l.refused); n > 0 {
		see(l.refused[n-1].Event.At)
	}
	if l.stood != nil {
		see(*l.stood)
	}
	return at, ok
}

// endsAt says whether the last line that Save writes has that time.
func (l *Log) endsAt(now time.Time) bool {
	if len(l.scheduled) > 0 {
		return l.scheduled[len(l.scheduled)-1].At.Equal(now)
	}
	recorded, own := len(l.events), len(l.refused)
	return recorded > 0 && l.events[recorded-1].At.Equal(now) || own > 0 && l.refused[own-1].Event.At.Equal(now)
}

func encodeEvent(ev Event, mayDrop bool) ([]byte, error) {
	if ev.Payload == nil {
		return nil, fmt.Errorf("%w: event %d has no payload", ErrInvalid, ev.Seq)
	}
	payload, err := json.Marshal(ev.Payload)
	if err != nil {
		return nil, fmt.Errorf("encode payload of event %d: %w", ev.Seq, err)
	}
	var mark json.RawMessage
	if mayDrop {
		mark = json.RawMessage("true")
	}
	line, err := json.Marshal(wire{Seq: ev.Seq, At: formatTime(ev.At), MayDrop: mark, Refused: ev.Refused, Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, Type: ev.Type(), Payload: payload})
	if err != nil {
		return nil, fmt.Errorf("encode event %d: %w", ev.Seq, err)
	}
	return line, nil
}

// MarshalJSON writes the event as its JSONL line (see wire), so an event can
// be served as it is saved. A scheduled event has "seq": 0. There is no
// UnmarshalJSON: decoding needs the log's registry of payload types, so use
// Load or Log.DecodeDraft.
func (e Event) MarshalJSON() ([]byte, error) { return encodeEvent(e, false) }

// DecodeDraft parses one JSONL line into a draft, for a source of events that
// isn't a seed file (the control plane, card 008). It applies the same strict
// decoding as Load: unknown fields, trailing data, an unregistered type and a
// payload of the wrong shape all fail. Differences from a line of a saved log:
// "at" is optional (left out, the log stamps the event from its clock, as for
// any live write), and "seq" must be absent or 0, because the log assigns
// sequence numbers itself and a caller's guess would silently be ignored. So must
// "may_drop": what is appended is judged now, and dropped when due if it then has to
// be, marked or not. A line with "refused" is refused: it says what didn't happen.
func (l *Log) DecodeDraft(line []byte) (Draft, error) {
	ev, mayDrop, err := l.decodeLine(line, false)
	if err != nil {
		return Draft{}, err
	}
	if ev.Seq != 0 {
		return Draft{}, fmt.Errorf("%w: seq %d given; the log assigns sequence numbers", ErrDecode, ev.Seq)
	}
	if ev.Type() == clockStoodType {
		return Draft{}, fmt.Errorf("%w: %s is for a line of a saved log, and says where its clock stood: leave the line out, and move this clock at /_twin/clock", ErrDecode, clockStoodType)
	}
	if ev.Refused != "" {
		return Draft{}, fmt.Errorf("%w: refused is for a line of a saved log, and says that nothing happened: leave the line out", ErrDecode)
	}
	if mayDrop {
		return Draft{}, fmt.Errorf("%w: may_drop is for a line of a seed", ErrDecode)
	}
	return Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload}, nil
}

// decodeLine decodes one line; atRequired says whether a missing "at" is an
// error, or leaves the time zero. mayDrop is whether the line has "may_drop".
func (l *Log) decodeLine(line []byte, atRequired bool) (ev Event, mayDrop bool, err error) {
	var w wire
	if err := strictUnmarshal(line, &w); err != nil {
		return Event{}, false, fmt.Errorf("%w: %w", ErrDecode, err)
	}
	if w.MayDrop != nil && string(w.MayDrop) != "true" {
		return Event{}, false, fmt.Errorf("%w: may_drop is %s: it is true, or left out", ErrDecode, w.MayDrop)
	}
	reg, ok := l.types[w.Type]
	if w.Type == clockStoodType {
		reg, ok = registration{payload: reflect.TypeFor[clockStood]()}, true
	}
	if !ok {
		return Event{}, false, fmt.Errorf("%w: %q", ErrUnknownType, w.Type)
	}
	if len(w.Payload) == 0 || string(w.Payload) == "null" {
		return Event{}, false, fmt.Errorf("%w: no payload", ErrDecode)
	}
	var at time.Time
	if w.At != "" || atRequired {
		var err error
		if at, err = time.Parse(timeFormat, w.At); err != nil {
			return Event{}, false, fmt.Errorf("%w: %w: %q", ErrTimestamp, err, w.At)
		}
	}
	ptr := reflect.New(reg.payload)
	if err := strictUnmarshal(w.Payload, ptr.Interface()); err != nil {
		return Event{}, false, fmt.Errorf("%w: payload of %s: %w", ErrDecode, w.Type, err)
	}
	payload, ok := reflect.TypeAssert[Payload](ptr.Elem())
	if !ok {
		return Event{}, false, fmt.Errorf("%w: %s is not a payload", ErrInvalid, reg.payload)
	}
	return Event{Seq: w.Seq, At: at, Actor: w.Actor, Installation: w.Installation, Job: w.Job, Refused: w.Refused, Payload: payload}, w.MayDrop != nil, nil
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
