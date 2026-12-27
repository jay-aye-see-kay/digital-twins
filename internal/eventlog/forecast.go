package eventlog

import (
	"fmt"
	"slices"
	"time"
)

// forecast is a log that is ahead of the one it belongs to: it has domains of its own,
// the same recorded events, and then what comes of the first of those scheduled, if
// nothing else is recorded before them. It answers which will be refused, for who
// schedules one and for Save, and it is kept, as building it replays the whole log.
//
// It isn't the rehearsal of a batch (batch.go), which has to be at the log's last event:
// a domain can't undo what it applied. A write that comes before what is scheduled makes
// another world of it, so the next question builds a new one.
type forecast struct {
	log *Log
	// agreed are how many of its first events the log is known to have too.
	agreed int
	// ran is what came of the first of those scheduled, nil for one that is taken.
	ran []error
	// from is the first time that something could still be scheduled for: anything before
	// it goes before what this has made already.
	from time.Time
}

// released says that the first of what is scheduled no longer is: recorded or dropped.
func (f *forecast) released() {
	if f != nil && len(f.ran) > 0 {
		f.ran = f.ran[1:]
	}
}

// dryRun says why each of a schedule's events that will be refused is, by its index, if
// nothing else is recorded before they are released: one that is refused is passed over, as a drop is, and
// those after it are judged without it. What they bring on (Follower) and the deadlines
// before each (Waker) are made too. The first known of the schedule are the first of the
// log's own. The error is a fault of the twin's.
func (l *Log) dryRun(schedule []Event, known int) (map[int]error, error) {
	refused := map[int]error{}
	if len(schedule) == 1 {
		if why, sure, err := l.judgeNext(schedule[0], known); sure || err != nil {
			if why != nil {
				refused[0] = why
			}
			return refused, err
		}
	}
	f, err := l.forecastTo(known, schedule)
	if err != nil {
		return nil, err
	}
	for i := len(f.ran); i < len(schedule); i++ {
		if err := f.run(schedule[i]); err != nil {
			l.forecast = nil
			return nil, err
		}
	}
	for i, err := range f.ran {
		if err != nil {
			refused[i] = err
		}
	}
	if n := len(schedule); n > known && f.ran[n-1] != nil {
		f.ran = f.ran[:n-1] // refused, so it won't be scheduled
	}
	return refused, nil
}

// judgeNext is why the log refuses the first event that is scheduled, nil if it doesn't. It is sure
// if nothing comes before that one: the log's own domains then say, with no forecast.
func (l *Log) judgeNext(ev Event, known int) (why error, sure bool, err error) {
	sound := l.fatal == nil // Save asks of a broken log too
	deadline, before := l.deadline(&ev)
	if sound && l.fatal != nil {
		return nil, false, l.broken()
	}
	if before && deadline.At.Before(ev.At) {
		return nil, false, nil
	}
	if ev.Refused == "" {
		ev.Seq = int64(len(l.events)) + 1
		why = l.check(ev)
	}
	if why == nil && l.forecast != nil && len(l.forecast.ran) > known {
		l.forecast = nil // it goes before what that has released
	}
	return why, true, nil
}

// run releases the next event that is scheduled, as Log.release will. What the last one
// brings on is made first and not after it, as this one may be that very event.
func (f *forecast) run(ev Event) error {
	if err := f.log.settle(&ev); err != nil {
		return err
	}
	events, refused := len(f.log.events), len(f.log.refused)
	if err := f.log.wake(ev.At, &ev); err != nil {
		return err
	}
	if len(f.log.events) > events || len(f.log.refused) > refused {
		f.from = ev.At
	}
	if ev.Refused != "" {
		f.ran, f.from = append(f.ran, nil), ev.At
		return f.log.record(ev)
	}
	ev.Seq = int64(len(f.log.events)) + 1
	err := f.log.admit(ev)
	if f.log.fatal != nil {
		return f.log.fatal // a fault of the twin's, and no refusal
	}
	if err == nil {
		f.from = ev.At
	}
	f.ran = append(f.ran, err)
	return nil
}

// forecastTo is the log's forecast, if it still is one and has gone no further than the
// known first events of the schedule, or a new one, which has released none of it.
func (l *Log) forecastTo(known int, schedule []Event) (*forecast, error) {
	if f := l.forecast; l.forecastFits(known) && (len(f.ran) >= len(schedule) || !schedule[len(f.ran)].At.Before(f.from)) {
		return f, nil
	}
	l.forecast = nil
	scratch, err := New(nil, l.build, WithRefusals(l.refusals))
	if err != nil {
		return nil, err
	}
	f := &forecast{log: scratch}
	if err := f.catchUp(l); err != nil {
		return nil, err
	}
	l.forecast = f
	return f, nil
}

// forecastFits brings the log's forecast up to the log, and says whether that was
// possible.
func (l *Log) forecastFits(known int) bool {
	f := l.forecast
	if f == nil || len(f.ran) > known {
		return false
	}
	n := min(len(f.log.events), len(l.events))
	if !sameEvents(f.log.events[f.agreed:n], l.events[f.agreed:n]) {
		return false
	}
	f.agreed = n
	if len(f.ran) == 0 && len(f.log.events) <= len(l.events) {
		return f.catchUp(l) == nil
	}
	// It is ahead: nothing it didn't foresee has happened.
	return len(f.log.events) >= len(l.events) && len(f.log.refused) >= len(l.refused) &&
		slices.EqualFunc(f.log.refused[:len(l.refused)], l.refused, func(a, b Refusal) bool {
			return a.After == b.After && a.Event.Refused == b.Event.Refused && sameEvent(a.Event, b.Event)
		})
}

// catchUp applies the log's events that the forecast hasn't. It has released nothing.
func (f *forecast) catchUp(l *Log) error {
	for _, ev := range l.events[len(f.log.events):] {
		if err := f.log.admit(ev); err != nil {
			return fmt.Errorf("replay recorded events: %w", err)
		}
	}
	f.agreed = len(l.events)
	f.log.refusedAs(l)
	return nil
}
