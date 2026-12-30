package projection

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// On is a handler of one payload type.
func On[P eventlog.Payload](apply func(ctx context.Context, tx Tx, ev eventlog.Event, p P) error) Handler {
	return func(ctx context.Context, tx Tx, ev eventlog.Event) error {
		p, ok := ev.Payload.(P)
		if !ok {
			return fmt.Errorf("%w: a %T for %s", ErrFault, ev.Payload, ev.Type())
		}
		return apply(ctx, tx, ev, p)
	}
}

// ExecOne runs a statement that has to change one row: an event names what there is, so
// anything else is the twin's fault.
func ExecOne(ctx context.Context, tx Tx, query string, args ...any) error {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrDatabase, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrDatabase, err)
	}
	if n != 1 {
		return fmt.Errorf("%w: %d rows changed, not 1", ErrFault, n)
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

// ScanJSON scans a column of JSON into what it is of, and leaves that as it is for null.
func ScanJSON(into any) sql.Scanner { return document{into} }

type document struct{ into any }

// Scan implements sql.Scanner.
func (d document) Scan(v any) error {
	if v == nil {
		return nil
	}
	text, ok := v.(string)
	if !ok {
		return fmt.Errorf("%w: JSON stored as %T", ErrDatabase, v)
	}
	if err := json.Unmarshal([]byte(text), d.into); err != nil {
		return fmt.Errorf("%w: %w", ErrDatabase, err)
	}
	return nil
}
