package statedb

import (
	"fmt"
	"time"
)

// TimeFormat is how the state stores timestamps: ISO 8601, UTC, whole
// seconds, with a Z. It is also GitHub's format, so a stored value can be
// served as it is, and sorts as text.
const TimeFormat = "2006-01-02T15:04:05Z"

// FormatTime formats t for storage.
func FormatTime(t time.Time) string { return t.UTC().Format(TimeFormat) }

// ParseTime parses a stored timestamp.
func ParseTime(s string) (time.Time, error) {
	t, err := time.Parse(TimeFormat, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse stored time %q: %w", s, err)
	}
	return t, nil
}
