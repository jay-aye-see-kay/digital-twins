package downloads

import (
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
)

// span is the days from one to another, both included.
type span struct{ from, to countdomain.Day }

func (s span) days() int { return int(s.to-s.from) + 1 }

// moment is what a period is read against: the clock's day, and the last whose counts have
// landed.
type moment struct{ today, landed countdomain.Day }

func momentOf(now time.Time, delay int64) moment {
	return moment{countdomain.DayOf(now), countdomain.Landed(now, delay)}
}

// The words of a period that isn't taken (O069 to O071).
const (
	invalidDate = "invalid date"
	reversed    = "end date > start date"
)

// lastYear is the longest of the named periods.
const lastYear = 365

// named is how many days a period with a name has, which end with the last that has landed.
func named(period string) (days int, ok bool) {
	switch period {
	case "last-day":
		return 1, true
	case "last-week":
		return 7, true
	case "last-month":
		return 30, true
	case "last-year":
		return lastYear, true
	}
	return 0, false
}

// asked is the days that a period is of, or the words of npm's refusal.
func (m moment) asked(period string) (span, string) {
	if days, ok := named(period); ok {
		return span{m.landed - countdomain.Day(days) + 1, m.landed}, ""
	}
	first, last, two := strings.Cut(period, ":")
	if !two {
		last = first
	}
	from, err := countdomain.ParseDay(first)
	if err != nil {
		return span{}, invalidDate
	}
	to, err := countdomain.ParseDay(last)
	if err != nil {
		return span{}, invalidDate
	}
	if from > to {
		return span{}, reversed
	}
	return span{from, to}, ""
}

// kept is what npm keeps of the days that are asked for: none after tomorrow (O065), nor
// before the first that it counted (O067). It is false if that leaves none, of which it
// isn't known what npm answers.
func (m moment) kept(s span) (span, bool) {
	s = span{max(s.from, countdomain.First), min(s.to, m.today+1)}
	return s, s.from <= s.to
}

// mostMonths is how far before its end a period may begin, but one of several packages,
// which has mostDays.
const (
	mostMonths = 18
	mostDays   = 365
)

// cut begins a period that is too long later, with no word of it (O068).
func (s span) cut() span { return span{max(s.from, s.to.MonthsBefore(mostMonths)), s.to} }
