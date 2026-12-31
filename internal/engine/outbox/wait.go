package outbox

import (
	"context"
	"errors"
	"fmt"
	"time"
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

// Wait returns once every webhook delivery is settled, and says how things stand. It holds the twin only to look, at each
// change, and moves and sends nothing: unless the clock runs, someone else
// must. If the timeout, in real time whatever the clock, passes first it fails with ErrWaitTimeout, and Standing is
// how things stood then.
func (o *Outbox) Wait(ctx context.Context, timeout time.Duration) (Standing, error) {
	limited, cancel := o.timers.Limit(ctx, timeout, ErrWaitTimeout)
	defer cancel()
	for {
		// Before the look, so that the last look is after the end.
		ended := limited.Err() != nil
		got, changed, err := o.look()
		if err != nil || got.Settled {
			return got, err
		}
		if ended {
			if cause := context.Cause(limited); !errors.Is(cause, ErrWaitTimeout) {
				return Standing{}, fmt.Errorf("%w: %w", ErrWaitStopped, cause)
			}
			return got, fmt.Errorf("%w: webhook deliveries weren't settled in %s; unless the clock runs, only POST /__control/webhooks/deliver sends them", ErrWaitTimeout, timeout)
		}
		select {
		case <-changed:
		case <-limited.Done():
		}
	}
}

// look is how things stand, and what is closed at the next change.
func (o *Outbox) look() (got Standing, changed <-chan struct{}, err error) {
	o.held.Lock()
	defer o.held.Unlock()
	if err := o.catchUp(); err != nil {
		return Standing{}, nil, err
	}
	if got, err = o.standing(); err != nil {
		return Standing{}, nil, err
	}
	if len(got.Blocked) > 0 {
		return Standing{}, nil, fmt.Errorf("%w: %d blocked, the first (%d) because of this: %s. DELETE /__control/webhooks lets them go", ErrNeverSettles, len(got.Blocked), got.Blocked[0].ID, got.Blocked[0].Reason)
	}
	return got, o.held.Changes(), nil
}
