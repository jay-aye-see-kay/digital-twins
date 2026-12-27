package workflowfile

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// TestScheduleIsDue: the page's examples of cron, and its sentences on time zones and on the
// shortest interval, and POSIX's on two fields that name days.
// https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#schedule
func TestScheduleIsDue(t *testing.T) {
	t.Parallel()
	const layout = "Mon 2006-01-02 15:04"
	for _, c := range []struct {
		name, cron, zone, after string
		want                    []string
	}{
		{"two hours", "15 4,5 * * *", "", "Thu 2026-01-01 04:15", []string{"Thu 2026-01-01 05:15", "Fri 2026-01-02 04:15"}},
		{"every hour of every day", "15 * * * *", "", "Thu 2026-01-01 23:20", []string{"Fri 2026-01-02 00:15", "Fri 2026-01-02 01:15"}},
		{"two minutes of two hours", "2,10 4,5 * * *", "", "Thu 2026-01-01 04:03", []string{"Thu 2026-01-01 04:10", "Thu 2026-01-01 05:02"}},
		{"a range", "30 4-6 * * *", "", "Thu 2026-01-01 05:00", []string{"Thu 2026-01-01 05:30", "Thu 2026-01-01 06:30", "Fri 2026-01-02 04:30"}},
		{"a step from a minute", "20/15 * * * *", "", "Thu 2026-01-01 00:00", []string{"Thu 2026-01-01 00:20", "Thu 2026-01-01 00:35", "Thu 2026-01-01 00:50", "Thu 2026-01-01 01:20"}},
		{"Monday to Thursday in one of two", "30 5 * * 1,3", "", "Thu 2026-01-01 00:00", []string{"Mon 2026-01-05 05:30", "Wed 2026-01-07 05:30"}},
		{"weekdays in New York", "30 5 * * 1-5", "America/New_York", "Fri 2026-01-02 10:30", []string{"Mon 2026-01-05 10:30"}},
		{"by words", "0 0 1 jan,JUL *", "", "Thu 2026-01-01 00:00", []string{"Wed 2026-07-01 00:00", "Fri 2027-01-01 00:00"}},
		{"either of two fields that name days", "0 0 13 * FRI", "", "Fri 2026-01-02 00:00", []string{"Fri 2026-01-09 00:00", "Tue 2026-01-13 00:00", "Fri 2026-01-16 00:00"}},
		{"a leap day", "0 0 29 2 *", "", "Thu 2026-01-01 00:00", []string{"Tue 2028-02-29 00:00", "Sun 2032-02-29 00:00"}},
		{"never", "0 0 30 2 *", "", "Thu 2026-01-01 00:00", nil},
		{"every minute, which is every fifth", "* * * * *", "", "Thu 2026-01-01 23:51", []string{"Thu 2026-01-01 23:55", "Fri 2026-01-02 00:00", "Fri 2026-01-02 00:05"}},
		{"in the skipped hour, once for both", "0,30 2 * * *", "America/New_York", "Sat 2026-03-07 07:30", []string{"Sun 2026-03-08 07:00", "Mon 2026-03-09 06:00"}},
		{"in the hour that comes twice", "30 1 * * *", "America/New_York", "Sat 2026-10-31 05:30", []string{"Sun 2026-11-01 05:30", "Mon 2026-11-02 06:30"}},
	} {
		times, err := Schedule{Cron: c.cron, Timezone: c.zone}.Timetable()
		if err != nil {
			t.Fatal(err)
		}
		after, err := time.Parse(layout, c.after)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		at := after
		for range max(len(c.want), 1) {
			next, ok := times.Next(at)
			if !ok {
				break
			}
			at, got = next, append(got, next.Format(layout))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
			continue
		}
		// Backwards it is the same.
		var back []string
		for _, at := range slices.Backward(times.Last(after, at.Add(time.Minute), len(c.want)+1)) {
			back = append(back, at.Format(layout))
		}
		if len(c.want) > 0 && !slices.Equal(back, c.want) {
			t.Errorf("%s, backwards: %q, want %q", c.name, back, c.want)
		}
		if n := len(c.want); n > 1 {
			if last := times.Last(after, at, 1); len(last) != 1 || last[0].Format(layout) != c.want[n-2] {
				t.Errorf("%s: the one before the last is %v", c.name, last)
			}
		}
	}
	for _, zone := range []string{"Mars/Olympus", "Local", "../UTC"} {
		if _, err := (Schedule{Cron: "0 0 * * *", Timezone: zone}).Timetable(); !errors.Is(err, ErrSchedule) {
			t.Errorf("%s: %v", zone, err)
		}
	}
}
