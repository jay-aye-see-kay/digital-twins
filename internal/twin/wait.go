package twin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

var (
	// ErrWaitTimeout means Wait's timeout passed first.
	ErrWaitTimeout = errors.New("the wait timed out")
	// ErrWaitStopped means the context Wait was given ended. It wraps the cause.
	ErrWaitStopped = errors.New("the wait was stopped")
	// ErrNeverSettles means Wait was asked for what can't come: a delivery is
	// blocked, and stays so.
	ErrNeverSettles = errors.New("webhook deliveries can't settle")
)

// WaitOptions say what Wait waits for: until an event, or, if Until is empty,
// until every webhook delivery is settled.
type WaitOptions struct {
	// Until is the event's type, and After the sequence it comes after. One that
	// is recorded already will do.
	Until eventlog.Type
	After int64
	// Timeout is in real time, whatever the clock.
	Timeout time.Duration
}

// Waited is how things stood as Wait ended.
type Waited struct {
	// Event is the first there was of the type, nil if there was none or none
	// was asked for.
	Event *eventlog.Event
	Standing
}

// Wait returns once a condition holds. It holds the twin only to look, at each
// change, and moves and sends nothing: on a manual or step clock someone else
// must. If its timeout passes first it fails with ErrWaitTimeout, and Waited is
// how things stood then. A twin that breaks ends it, with the cause.
func (t *Twin) Wait(ctx context.Context, opts WaitOptions) (Waited, error) {
	if opts.Until != "" && !slices.Contains(t.proj.EventTypes(), opts.Until) { // they are fixed as the twin is made
		return Waited{}, fmt.Errorf("wait for %q: %w", opts.Until, eventlog.ErrUnknownType)
	}
	asked := opts
	limited, cancel := t.timers.Limit(ctx, opts.Timeout, ErrWaitTimeout)
	defer cancel()
	for {
		// Before the look, so that the last look is after the end.
		ended := limited.Err() != nil
		got, holds, changed, err := t.look(&opts)
		if err != nil || holds {
			return got, err
		}
		if ended {
			if cause := context.Cause(limited); !errors.Is(cause, ErrWaitTimeout) {
				return Waited{}, fmt.Errorf("%w: %w", ErrWaitStopped, cause)
			}
			return got, asked.missed()
		}
		select {
		case <-changed:
		case <-limited.Done():
		}
	}
}

// missed is ErrWaitTimeout, with what didn't come.
func (o WaitOptions) missed() error {
	if o.Until != "" {
		return fmt.Errorf("%w: no %s after event %d in %s", ErrWaitTimeout, o.Until, o.After, o.Timeout)
	}
	return fmt.Errorf("%w: webhook deliveries weren't settled in %s; on a manual or step clock only POST /_twin/webhooks/deliver sends them", ErrWaitTimeout, o.Timeout)
}

// look says whether what is waited for holds, how things stand if they are asked
// for, and what is closed at the next change. It moves After past what it looked
// at.
func (t *Twin) look(opts *WaitOptions) (got Waited, holds bool, changed <-chan struct{}, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.outbox == nil {
		return Waited{}, false, nil, ErrNoWebhooks
	}
	if err := t.healthy(); err != nil {
		return Waited{}, false, nil, err
	}
	got.Standing = t.standing()
	if opts.Until == "" {
		if len(got.Blocked) > 0 {
			return Waited{}, false, nil, fmt.Errorf("%w: %d blocked, the first (%d) because of this: %s", ErrNeverSettles, len(got.Blocked), got.Blocked[0].ID, got.Blocked[0].Reason)
		}
		return got, got.Settled, t.changes(), nil
	}
	for _, ev := range t.log.After(opts.After) {
		if ev.Type() == opts.Until {
			got.Event = &ev
			return got, true, nil, nil
		}
	}
	opts.After = max(opts.After, got.Seq)
	return got, false, t.changes(), nil
}

// changes is closed at the next change that something may be waiting for: an
// event recorded or scheduled, a delivery blocked, or the twin broken. Ask for it
// in the same hold of the twin as what was looked at. The caller holds the twin.
func (t *Twin) changes() <-chan struct{} {
	if t.changed == nil {
		t.changed = make(chan struct{})
	}
	return t.changed
}

// wake says there was a change. The caller holds the twin.
func (t *Twin) wake() {
	if t.changed != nil {
		close(t.changed)
		t.changed = nil
	}
}

// waker wakes who waits at every event, and is the last of the log's observers.
type waker struct{ t *Twin }

// Observe implements eventlog.Observer.
func (w waker) Observe(eventlog.Event) error {
	w.t.wake()
	return nil
}
