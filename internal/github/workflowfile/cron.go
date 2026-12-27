package workflowfile

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the zones of `timezone`, for a machine that has none
)

// When a schedule is due (docs/actions.md#schedules), by the page's "Use POSIX cron syntax
// to schedule workflows to run at specific times".

// ErrSchedule is a schedule that can't be read: its cron, which a file that was read whole
// doesn't have, or its time zone.
var ErrSchedule = errors.New("schedule-unclear")

// MinScheduled is how near two times of a schedule can be: "The shortest interval you can run scheduled workflows is once every 5
// minutes". What a shorter one does isn't said: the times too near the last are passed over
// (believed).
const MinScheduled = 5 * time.Minute

// yearsAhead is how far a day is looked for that a schedule names: 29 February can be eight
// years away.
const yearsAhead = 9

// Timetable is when a schedule is due.
type Timetable struct {
	minutes, hours, days, months, weekdays []int
	// anyDay and anyWeekday are of a field that is `*`: where neither is, a day that either
	// names counts, as POSIX has it.
	anyDay, anyWeekday bool
	zone               *time.Location
}

// Timetable reads the schedule's cron and time zone.
func (s Schedule) Timetable() (Timetable, error) {
	var t Timetable
	fields := strings.Fields(s.Cron)
	if len(fields) != len(cronFields()) {
		return t, fmt.Errorf("%w: cron %q", ErrSchedule, s.Cron)
	}
	into := [...]*[]int{&t.minutes, &t.hours, &t.days, &t.months, &t.weekdays}
	for i, f := range cronFields() {
		if !cronField(fields[i], f.from, f.to, f.words) {
			return t, fmt.Errorf("%w: cron %q", ErrSchedule, s.Cron)
		}
		*into[i] = cronValues(fields[i], f.from, f.to, f.words)
	}
	t.anyDay, t.anyWeekday = fields[2] == "*", fields[4] == "*"
	t.zone = time.UTC
	if s.Timezone == "" {
		return t, nil
	}
	zone, err := time.LoadLocation(s.Timezone)
	if err != nil || s.Timezone == "Local" {
		return t, fmt.Errorf("%w: %q is no time zone the twin knows", ErrSchedule, s.Timezone)
	}
	t.zone = zone
	return t, nil
}

// cronValues are the values of a field that cronField took, in order.
func cronValues(text string, from, to int, words []string) []int {
	number := func(s string) int {
		if i := slices.Index(words, strings.ToUpper(s)); i >= 0 {
			return from + i
		}
		n, _ := strconv.Atoi(s) // checked
		return n
	}
	var out []int
	for part := range strings.SplitSeq(text, ",") {
		values, stepText, stepped := strings.Cut(part, "/")
		a, b, step := from, to, 1
		if values != "*" {
			first, last, ranged := strings.Cut(values, "-")
			a = number(first)
			switch {
			case ranged:
				b = number(last)
			case !stepped: // "20/15 … every 15 minutes starting from minute 20 through 59"
				b = a
			}
		}
		if stepped {
			step = number(stepText)
		}
		for n := a; n <= b; n += step {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Next is the first time after a moment that the schedule is due; ok is false for one that
// never is, as on 30 February.
func (t Timetable) Next(after time.Time) (at time.Time, ok bool) {
	local := after.In(t.zone)
	year, month, day := local.Date()
	last := year + yearsAhead
	for year <= last {
		if !slices.Contains(t.months, int(month)) {
			year, month, day = time.Date(year, month+1, 1, 0, 0, 0, 0, time.UTC).Date()
			continue
		}
		for _, at := range t.on(year, month, day) {
			if at.After(after) {
				return at, true
			}
		}
		year, month, day = time.Date(year, month, day+1, 0, 0, 0, 0, time.UTC).Date()
	}
	return time.Time{}, false
}

// Last are the times between two moments that the schedule is due, neither among them, the
// latest first and at most so many.
func (t Timetable) Last(after, before time.Time, most int) []time.Time {
	var out []time.Time
	year, month, day := before.In(t.zone).Date()
	first := after.In(t.zone).AddDate(0, 0, -1)
	for len(out) < most && !time.Date(year, month, day, 23, 59, 0, 0, t.zone).Before(first) {
		if !slices.Contains(t.months, int(month)) {
			year, month, day = time.Date(year, month, 0, 0, 0, 0, 0, time.UTC).Date()
			continue
		}
		for _, at := range slices.Backward(t.on(year, month, day)) {
			if at.Before(before) && at.After(after) && len(out) < most {
				out = append(out, at)
			}
		}
		year, month, day = time.Date(year, month, day-1, 0, 0, 0, 0, time.UTC).Date()
	}
	return out
}

// on are the times of a day of the schedule's zone, in order.
func (t Timetable) on(year int, month time.Month, day int) []time.Time {
	inDays := slices.Contains(t.days, day)
	inWeek := slices.Contains(t.weekdays, int(time.Date(year, month, day, 0, 0, 0, 0, time.UTC).Weekday()))
	if t.anyDay || t.anyWeekday {
		if !inDays || !inWeek {
			return nil
		}
	} else if !inDays && !inWeek {
		return nil
	}
	var out []time.Time
	for _, hour := range t.hours {
		for _, minute := range t.minutes {
			at := t.at(year, month, day, hour, minute)
			if n := len(out); n == 0 || at.Sub(out[n-1]) >= MinScheduled {
				out = append(out, at)
			}
		}
	}
	return out
}

// at is a time of a day. "During DST spring-forward transitions, scheduled workflows in
// skipped hours advance to the next valid time." In an hour that comes twice it is the first
// of the two (believed).
func (t Timetable) at(year int, month time.Month, day, hour, minute int) time.Time {
	at := time.Date(year, month, day, hour, minute, 0, 0, t.zone)
	if at.Hour() != hour || at.Minute() != minute {
		_, at = time.Date(year, month, day-1, 12, 0, 0, 0, t.zone).ZoneBounds()
	}
	return at.UTC()
}
