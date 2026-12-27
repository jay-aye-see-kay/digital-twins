package story

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Shape makes the downloads of a run of days. It is changed step by step, each of which
// gives another:
//
//	story.Daily(1200).Weekends(0.3).Growing(1.5).Noise(7).Spike("2025-06-03", 8).Flood("2025-09-01", 3, 40000)
//
// The numbers it makes are what the seed has: nothing is drawn as one is loaded.
type Shape struct {
	daily, weekend, grows float64
	noise                 *uint64
	spikes, floods        []burst
}

type burst struct {
	from string
	days int
	size float64
}

// Daily is as many downloads on every day.
func Daily(downloads int) Shape { return Shape{daily: float64(downloads), weekend: 1, grows: 1} }

// Weekends has a Saturday and a Sunday be this part of another day: about a half, of what
// people and their CI install.
func (s Shape) Weekends(part float64) Shape {
	s.weekend = part
	return s
}

// Growing has the last day be so many times the first, by as much each day. Below 1 it
// falls.
func (s Shape) Growing(times float64) Shape {
	s.grows = times
	return s
}

// Noise moves each day by up to a tenth, either way, as a seed has it.
func (s Shape) Noise(seed uint64) Shape {
	s.noise = &seed
	return s
}

// Spike has a day be so many times what it was, as a mention somewhere does, and each of
// the six after it half as much more than usual as the one before.
func (s Shape) Spike(day string, times float64) Shape {
	s.spikes = append(slices.Clone(s.spikes), burst{day, 7, times})
	return s
}

// Flood adds the same to each of some days, weekend or not: a bot, or a CI job gone wrong.
func (s Shape) Flood(from string, days, downloads int) Shape {
	s.floods = append(slices.Clone(s.floods), burst{from, days, float64(downloads)})
	return s
}

// Days are the numbers for as many days, the first of them from.
func (s Shape) Days(from string, days int) ([]int64, error) {
	first, err := countdomain.ParseDay(from)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrStory, err)
	}
	if days < 1 {
		return nil, fmt.Errorf("%w: %d days", ErrStory, days)
	}
	made := make([]float64, days)
	var noise *rng.Source
	if s.noise != nil {
		noise = rng.New(*s.noise)
	}
	for i := range made {
		n := s.daily
		if d := (first + countdomain.Day(i)).Time().Weekday(); d == time.Saturday || d == time.Sunday {
			n = float64(n * s.weekend)
		}
		if days > 1 {
			// float64 has each product rounded by itself, so every machine makes the same.
			n = float64(n * (1 + float64((s.grows-1)*float64(i))/float64(days-1)))
		}
		if noise != nil {
			n = float64(n * (float64(900+noise.IntN(201)) / 1000))
		}
		made[i] = n
	}
	each := func(bursts []burst, do func(i, since int, size float64)) error {
		for _, b := range bursts {
			day, err := countdomain.ParseDay(b.from)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrStory, err)
			}
			for since := range b.days {
				if i := int(day-first) + since; i >= 0 && i < days {
					do(i, since, b.size)
				}
			}
		}
		return nil
	}
	if err := each(s.spikes, func(i, since int, times float64) {
		made[i] = float64(made[i] * (1 + (times-1)/float64(int(1)<<since)))
	}); err != nil {
		return nil, err
	}
	if err := each(s.floods, func(i, _ int, downloads float64) { made[i] += downloads }); err != nil {
		return nil, err
	}
	out := make([]int64, days)
	for i, n := range made {
		out[i] = int64(math.Round(max(0, n)))
	}
	return out, nil
}

// Downloads tells how often a package was downloaded on each of some days, the first of
// them from. Each day is of the version that latest was on at its end, by what the story
// has told so far, and those on end that are of one version are one event, or more if there
// are over countdomain.MaxDays. So a package's year is an event for each release in it, and
// one more. The days may be ahead of the event, and none before the package is.
//
// Downloads of several versions at once are told with Adopted, which has the weight of each.
func (w *World) Downloads(name, from string, days int, shape Shape) *World {
	if w.Err() != nil {
		return w
	}
	made, err := shape.Days(from, days)
	if err != nil {
		w.line.Fail(fmt.Errorf("downloads of %s: %w", name, err))
		return w
	}
	first, _ := countdomain.ParseDay(from) // which Shape.Days has read
	latest := latestOn(w.line.Events(), name)
	var run countdomain.DownloadsCounted
	tell := func() {
		if len(run.Days) > 0 {
			w.Do(eventlog.HarnessActor, run)
		}
	}
	for i, n := range made {
		day := first + countdomain.Day(i)
		version := latest(day)
		if version == "" {
			w.line.Failf("downloads of %s on %s: latest is on no version of it then", name, day)
			return w
		}
		if run.Versions[version] == 0 || len(run.Days) == countdomain.MaxDays {
			tell()
			run = countdomain.DownloadsCounted{Package: name, From: day.String(), Versions: countdomain.All(version)}
		}
		run.Days = append(run.Days, n)
	}
	tell()
	return w
}

// Stretch is whose downloads those of some days were, by weight: from one day until the next
// stretch begins.
type Stretch struct {
	From string
	Of   countdomain.Shares
}

// Adopted tells how often a package was downloaded on each of some days, the first being
// that of the first stretch, when people take new versions up slowly: an event for each
// stretch.
func (w *World) Adopted(name string, days int, shape Shape, stretches ...Stretch) *World {
	if w.Err() != nil {
		return w
	}
	if len(stretches) == 0 {
		w.line.Failf("downloads of %s: no stretch says whose they are", name)
		return w
	}
	made, err := shape.Days(stretches[0].From, days)
	if err != nil {
		w.line.Fail(fmt.Errorf("downloads of %s: %w", name, err))
		return w
	}
	first, _ := countdomain.ParseDay(stretches[0].From) // which Shape.Days has read
	begins := make([]int, len(stretches), len(stretches)+1)
	for i, s := range stretches {
		day, err := countdomain.ParseDay(s.From)
		if err != nil {
			w.line.Fail(fmt.Errorf("%w: downloads of %s: %w", ErrStory, name, err))
			return w
		}
		begins[i] = int(day - first)
		if begins[i] >= days || i > 0 && begins[i] <= begins[i-1] {
			w.line.Failf("downloads of %s: the stretch from %s isn't after the one before it, or is after the last day", name, s.From)
			return w
		}
	}
	begins = append(begins, days)
	for i, s := range stretches {
		w.Do(eventlog.HarnessActor, countdomain.DownloadsCounted{Package: name, From: s.From, Days: made[begins[i]:begins[i+1]], Versions: s.Of})
	}
	return w
}

// latestOn is the version of a package that latest is on at the end of a day, or "".
func latestOn(told []eventlog.Event, name string) func(countdomain.Day) string {
	type moved struct {
		day     countdomain.Day
		version string
	}
	var moves []moved
	first := true
	for _, ev := range told {
		switch p := ev.Payload.(type) {
		case pkgdomain.VersionPublished:
			if p.Package != name {
				continue
			}
			if slices.Contains(p.Under(first), npmdoc.LatestTag) {
				moves = append(moves, moved{countdomain.DayOf(ev.At), p.Version})
			}
			first = false
		case pkgdomain.DistTagSet:
			if p.Package == name && p.Tag == npmdoc.LatestTag {
				moves = append(moves, moved{countdomain.DayOf(ev.At), p.Version})
			}
		}
	}
	return func(day countdomain.Day) string {
		on := ""
		for _, m := range moves {
			if m.day <= day {
				on = m.version
			}
		}
		return on
	}
}
