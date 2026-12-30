package engine

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Writes as lines of JSON: a seed, and what is posted to /__control/events, for as long as there
// are those (tasks/ready/413-no-more-events.md).

// ErrRecordedOnly means a write was posted that only the twin makes (eventlog.SelfRecorded).
var ErrRecordedOnly = errors.New("only the twin records this event, as it does what the event says")

// Append does writes given as JSONL, one per line (blank lines are
// skipped), all of them or none: Do, but that the clock steps for each. "at" is optional,
// and "seq" must be absent. If a line is refused the result is its number (1-based, counting
// blank lines) and the error.
func (s *Shell) Append(r io.Reader) (done []eventlog.Event, failedLine int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, lines, line, err := s.decode(r)
	if err != nil {
		return nil, line, err
	}
	for i, ev := range all {
		if _, own := ev.Payload.(eventlog.SelfRecorded); own {
			return nil, lines[i], fmt.Errorf("%w: %w: %s", eventlog.ErrNotAllowed, ErrRecordedOnly, ev.Type())
		}
		if ev.Seq != 0 {
			return nil, lines[i], fmt.Errorf("%w: seq %d given; the twin numbers its events", eventlog.ErrDecode, ev.Seq)
		}
	}
	done, failed, err := s.do(drafts(all), false)
	if failed >= 0 {
		failedLine = lines[failed]
	}
	return done, failedLine, err
}

// load does a seed on a clock of its own, which starts at from, or if that is zero at its first
// line's time, and moves with the others'. A line that has a "seq" has to get that number.
func (s *Shell) load(seed io.Reader, from time.Time) error {
	all, lines, line, err := s.decode(seed)
	if err != nil {
		return fmt.Errorf("line %d: %w", line, err)
	}
	if len(all) == 0 {
		return nil
	}
	for i, ev := range all {
		if ev.At.IsZero() {
			return fmt.Errorf("line %d: %w: no time", lines[i], eventlog.ErrTimestamp)
		}
	}
	if from.IsZero() {
		from = all[0].At
	}
	told, err := clock.NewManual(from)
	if err != nil {
		return fmt.Errorf("line %d: %w", lines[0], err)
	}
	twins := s.clock
	s.clock = told
	defer func() { s.clock = twins }()
	done, failed, err := s.do(drafts(all), false)
	if err != nil {
		return fmt.Errorf("line %d: %w", lines[failed], err)
	}
	for i, ev := range all {
		if ev.Seq != 0 && ev.Seq != done[i].Seq {
			return fmt.Errorf("line %d: %w: it says seq %d, and is event %d", lines[i], eventlog.ErrDecode, ev.Seq, done[i].Seq)
		}
	}
	return nil
}

// decode reads lines, each with its number. On an error, line is that of the one it is of.
func (s *Shell) decode(r io.Reader) (all []eventlog.Event, lines []int, line int, err error) {
	br := bufio.NewReader(r)
	for line = 1; ; line++ {
		raw, err := br.ReadBytes('\n')
		last := errors.Is(err, io.EOF)
		if err != nil && !last {
			return nil, nil, line, fmt.Errorf("read: %w", err)
		}
		if len(bytes.TrimSpace(raw)) > 0 {
			ev, err := s.state.Types().Decode(raw)
			if err != nil {
				return nil, nil, line, err //nolint:wrapcheck // it says what it is
			}
			all, lines = append(all, ev), append(lines, line)
		}
		if last {
			return all, lines, 0, nil
		}
	}
}

func drafts(all []eventlog.Event) []eventlog.Draft {
	out := make([]eventlog.Draft, len(all))
	for i, ev := range all {
		out[i] = eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload}
	}
	return out
}
