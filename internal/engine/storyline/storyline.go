// Package storyline is what the story builders of every twin have under them: the log
// that a story's events are appended to, and the cursor that says when the next one
// happens. Who does what, and in which words, is the twin's own builder's.
package storyline

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrStory means the story can't be told: a step was refused by the log's
// validation (the error also wraps the log's own sentinel), or the builder
// was used wrongly. The message names the step.
var ErrStory = errors.New("invalid story")

// DefaultStep is how far the cursor moves after each event, as the default
// fixed-step clock does.
const DefaultStep = time.Second

// Line is a story as it is told. Create one with New. Its first failure is kept, and
// every later step then does nothing: Err, and what reads the story out, report it. It
// isn't safe for concurrent use.
type Line struct {
	log    *eventlog.Log
	cursor time.Time
	step   time.Duration
	stands *time.Time // where a twin of the story begins, nil for its end
	err    error
}

// New starts a story whose first event is at start: whole seconds in UTC, or the story
// fails. The domains are the twin's, so what it would refuse, the story does.
func New(start time.Time, domains eventlog.Factory) *Line {
	l := &Line{cursor: start, step: DefaultStep}
	if start.IsZero() {
		l.Failf("no start time")
		return l
	}
	log, err := eventlog.New(nil, domains)
	if err != nil {
		l.Fail(fmt.Errorf("%w: %w", ErrStory, err))
		return l
	}
	l.log = log
	return l
}

// Err is the first failure, or nil.
func (l *Line) Err() error { return l.err }

// Fail ends the story with an error, unless it has failed already.
func (l *Line) Fail(err error) {
	if l.err == nil {
		l.err = err
	}
}

// Failf ends the story for a misuse of its builder.
func (l *Line) Failf(format string, args ...any) {
	l.Fail(fmt.Errorf("%w: %s", ErrStory, fmt.Sprintf(format, args...)))
}

// Append appends an event at the cursor, moves the cursor on, and is the event as the
// log recorded it. Once the story has failed it is the zero event.
func (l *Line) Append(actor string, p eventlog.Payload) eventlog.Event {
	return l.AppendDraft(eventlog.Draft{Actor: actor, Payload: p})
}

// AppendDraft is Append, of a draft that says more than who and what. Its time is the
// cursor's.
func (l *Line) AppendDraft(d eventlog.Draft) eventlog.Event {
	if l.err != nil {
		return eventlog.Event{}
	}
	d.At = l.cursor
	ev, err := l.log.Append(d)
	if err != nil {
		l.Fail(fmt.Errorf("%w: %s by %q at %s: %w", ErrStory, d.Payload.EventType(), d.Actor, l.cursor.Format(time.RFC3339), err))
		return eventlog.Event{}
	}
	l.cursor = l.cursor.Add(l.step)
	return ev
}

// Now is the time of the next event.
func (l *Line) Now() time.Time { return l.cursor }

// At sets the time of the next event. The log refuses that event if it is before one
// already recorded.
func (l *Line) At(t time.Time) {
	if t.IsZero() {
		l.Failf("At: no time")
		return
	}
	l.cursor = t
}

// Wait moves the time of the next event on.
func (l *Line) Wait(d time.Duration) {
	if d < 0 {
		l.Failf("Wait(%s): the story can't go back in time", d)
		return
	}
	l.At(l.cursor.Add(d))
}

// Step sets how far time moves after each event: 0 puts later ones in the same second.
func (l *Line) Step(d time.Duration) {
	if d < 0 {
		l.Failf("Step(%s): a negative step", d)
		return
	}
	l.step = d
}

// Stand has a twin of the story begin at its last event so far. What is told after it is
// still to come there, and has happened for a twin whose clock is later.
func (l *Line) Stand() {
	events := l.Events()
	if len(events) == 0 {
		l.Failf("Stand: nothing has happened")
		return
	}
	l.stands = &events[len(events)-1].At
}

// Events are those told so far, in a story that has failed too.
func (l *Line) Events() []eventlog.Event {
	if l.log == nil {
		return nil
	}
	return l.log.Events()
}

// Log is the log the story has built, or the error if the story failed.
func (l *Line) Log() (*eventlog.Log, error) {
	if l.err != nil {
		return nil, l.err
	}
	return l.log, nil
}

// Save writes the story as a seed, one event a line. The same story always gives the
// same bytes.
func (l *Line) Save(out io.Writer) error {
	if l.err != nil {
		return l.err
	}
	save := l.log.Save
	if l.stands != nil {
		save = func(w io.Writer) error { return l.log.SaveStanding(w, *l.stands) }
	}
	if err := save(out); err != nil {
		return fmt.Errorf("save story: %w", err)
	}
	return nil
}

// JSONL is the story as a seed.
func (l *Line) JSONL() ([]byte, error) {
	var b bytes.Buffer
	if err := l.Save(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
