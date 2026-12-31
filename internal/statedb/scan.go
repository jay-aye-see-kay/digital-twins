package statedb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// Column scans a row that has one column, for All and QueryAll.
func Column[T any](row *sql.Rows) (v T, err error) { return v, row.Scan(&v) }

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

// ScanTimeOrNil is ScanTime for a column that may be null, which is nil.
func ScanTimeOrNil(t **time.Time) sql.Scanner { return storedOrNil{t} }

type storedOrNil struct{ t **time.Time }

// Scan implements sql.Scanner.
func (s storedOrNil) Scan(v any) error {
	*s.t = nil
	if v == nil {
		return nil
	}
	var at time.Time
	if err := ScanTime(&at).Scan(v); err != nil {
		return err
	}
	*s.t = &at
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
