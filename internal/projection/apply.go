package projection

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrPayload means an event's payload isn't the type registered for its type, which the
// log prevents.
var ErrPayload = errors.New("unexpected payload type")

// On is a handler of one payload type.
func On[P eventlog.Payload](apply func(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p P) error) Handler {
	return func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		p, ok := ev.Payload.(P)
		if !ok {
			return fmt.Errorf("%w: %T for %s", ErrPayload, ev.Payload, ev.Type())
		}
		return apply(ctx, tx, ev, p)
	}
}

// ExecOne runs a statement that has to change one row: an event names what there is, so
// anything else is the twin's fault.
func ExecOne(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrDatabase, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrDatabase, err)
	}
	if n != 1 {
		return fmt.Errorf("%w: %d rows changed, not 1", ErrApply, n)
	}
	return nil
}

// ScanTime scans a column that FormatTime wrote.
func ScanTime(t *time.Time) sql.Scanner { return stored{t} }

type stored struct{ t *time.Time }

// Scan implements sql.Scanner.
func (s stored) Scan(v any) error {
	text, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: a time stored as %T", ErrDatabase, v)
	}
	at, err := ParseTime(text)
	if err != nil {
		return err
	}
	*s.t = at
	return nil
}
