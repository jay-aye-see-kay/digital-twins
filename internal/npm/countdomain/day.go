package countdomain

import (
	"errors"
	"fmt"
	"time"
)

// ErrDay means a text is no day of the calendar, as 2026-12-25 is.
var ErrDay = errors.New("no day of the calendar")

// Day is a day of UTC, which is what npm counts by: how many there were from the first of
// 1970 to it.
type Day int

const secondsADay = 24 * 60 * 60

// First is the first day that npm has counts of [R1].
const First Day = 16445 // 2015-01-10

// DayOf is the day that a time is in.
func DayOf(t time.Time) Day {
	s := t.Unix()
	if s < 0 {
		s -= secondsADay - 1
	}
	return Day(s / secondsADay)
}

// ParseDay reads a day as npm writes it, and no other way.
func ParseDay(text string) (Day, error) {
	t, err := time.Parse(time.DateOnly, text)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", ErrDay, text)
	}
	return DayOf(t), nil
}

// Time is its midnight.
func (d Day) Time() time.Time { return time.Unix(int64(d)*secondsADay, 0).UTC() }

func (d Day) String() string { return d.Time().Format(time.DateOnly) }

// MonthsBefore is the same day of a month that many months earlier, or that month's last
// if it is shorter.
func (d Day) MonthsBefore(months int) Day {
	y, m, day := d.Time().Date()
	last := time.Date(y, m-time.Month(months)+1, 0, 0, 0, 0, 0, time.UTC)
	return DayOf(last) - Day(last.Day()-min(day, last.Day()))
}
