package countdomain_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func day(t *testing.T, text string) countdomain.Day {
	t.Helper()
	d, err := countdomain.ParseDay(text)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDays(t *testing.T) {
	t.Parallel()
	if got := countdomain.First.String(); got != "2015-01-10" {
		t.Errorf("the first day is %s", got)
	}
	for at, want := range map[string]string{
		"2026-12-25T23:59:59Z": "2026-12-25", "2026-12-26T00:00:00Z": "2026-12-26", "2026-12-25T23:00:00-02:00": "2026-12-26",
		"1969-12-31T23:59:59Z": "1969-12-31", "1969-12-31T00:00:00Z": "1969-12-31", "1970-01-01T00:00:00Z": "1970-01-01",
	} {
		moment, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		if got := countdomain.DayOf(moment).String(); got != want {
			t.Errorf("%s is on %s, want %s", at, got, want)
		}
	}
	for _, text := range []string{"", "yesterday", "2026-13-45", "2026-02-29", "2026-1-5", "2026-01-05T00:00:00Z", " 2026-01-05", "20260105"} {
		if d, err := countdomain.ParseDay(text); !errors.Is(err, countdomain.ErrDay) {
			t.Errorf("%q is %s, %v", text, d, err)
		}
	}
}

// TestMonthsBefore: O068's, and months that are too short, February of a leap year among
// them.
func TestMonthsBefore(t *testing.T) {
	t.Parallel()
	for of, want := range map[string]string{
		"2026-12-01": "2025-06-01", "2025-08-31": "2024-02-29", "2024-08-31": "2023-02-28", "2025-08-29": "2024-02-29", "2025-08-28": "2024-02-28",
		"2024-02-29": "2022-08-29", "2026-05-31": "2024-11-30", "2026-06-30": "2024-12-30", "2026-07-01": "2025-01-01",
	} {
		if got := day(t, of).MonthsBefore(18).String(); got != want {
			t.Errorf("18 months before %s: %s, want %s", of, got, want)
		}
	}
}

func TestLanded(t *testing.T) {
	t.Parallel()
	midnight := day(t, "2026-01-02").Time()
	for _, c := range []struct {
		after time.Duration
		delay int64
		want  string
	}{
		{0, 0, "2026-01-01"},
		{-time.Second, 0, "2025-12-31"},
		{time.Hour, 7200, "2025-12-31"},
		{2*time.Hour - time.Second, 7200, "2025-12-31"},
		{2 * time.Hour, 7200, "2026-01-01"},
		{0, 2 * 86400, "2025-12-30"},
	} {
		if got := countdomain.Landed(midnight.Add(c.after), c.delay).String(); got != c.want {
			t.Errorf("%s past midnight, of %d s: %s, want %s", c.after, c.delay, got, c.want)
		}
	}
}

func TestSplit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		n             int64
		weights, want []int64
	}{
		{10, []int64{1, 9}, []int64{1, 9}},
		{10, []int64{1, 1, 1}, []int64{3, 3, 4}}, // equal remainders: the later
		{11, []int64{1, 1, 1}, []int64{3, 4, 4}},
		{1, []int64{2, 1}, []int64{1, 0}}, // the larger
		{0, []int64{1, 1}, []int64{0, 0}},
		{countdomain.MaxDownloads, []int64{countdomain.MaxWeight, countdomain.MaxWeight}, []int64{countdomain.MaxDownloads / 2, countdomain.MaxDownloads / 2}},
	} {
		if got := countdomain.Split(c.n, c.weights); !slices.Equal(got, c.want) {
			t.Errorf("%d by %v: %v, want %v", c.n, c.weights, got, c.want)
		}
	}
	// They add up, each within one of its due.
	r := rng.New(1)
	for range 2000 {
		weights := make([]int64, 1+r.IntN(12))
		var all int64
		for i := range weights {
			weights[i] = 1 + int64(r.IntN([]int{3, countdomain.MaxWeight}[r.IntN(2)]))
			all += weights[i]
		}
		n := int64(r.IntN([]int{5, 1000, countdomain.MaxDownloads}[r.IntN(3)]))
		var sum int64
		for i, share := range countdomain.Split(n, weights) {
			sum += share
			if due := n * weights[i] / all; share < due || share > due+1 {
				t.Fatalf("%d by %v: %d has %d", n, weights, i, share)
			}
		}
		if sum != n {
			t.Fatalf("%d by %v adds up to %d", n, weights, sum)
		}
	}
}

func TestShares(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`"1.0.0"`: `"1.0.0"`, `{"1.0.0":1}`: `"1.0.0"`, `{"1.0.0":2}`: `{"1.0.0":2}`, `{"b":2,"a":1}`: `{"a":1,"b":2}`,
	} {
		var s countdomain.Shares
		if err := json.Unmarshal([]byte(in), &s); err != nil {
			t.Errorf("%s: %v", in, err)
		}
		if got, err := json.Marshal(s); err != nil || string(got) != want {
			t.Errorf("%s: %s, %v, want %s", in, got, err, want)
		}
	}
	for _, in := range []string{`1`, `["1.0.0"]`, `{"1.0.0":0.5}`, `{"1.0.0":"1"}`} {
		var s countdomain.Shares
		if err := json.Unmarshal([]byte(in), &s); err == nil {
			t.Errorf("%s: %v", in, s)
		}
	}
}

// world has web: 1.0.0 of noon on 2026-01-01, and 1.1.0 of the 5th.
func world(t *testing.T) *countdomain.Domain {
	t.Helper()
	who := orgdomain.New()
	packages := pkgdomain.New(who, pkgdomain.NewTarballs(blob.InlineOnly{}))
	apply := func(d eventlog.Domain, at time.Time, p eventlog.Payload) {
		t.Helper()
		ev := eventlog.Event{Seq: 1, At: at, Actor: "ann", Payload: p}
		if err := d.Check(ev); err != nil {
			t.Fatal(err)
		}
		d.Apply(ev)
	}
	noon := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	apply(who, noon, orgdomain.UserCreated{Name: "ann", Email: "ann@acme.test"})
	for version, at := range map[string]time.Time{"1.0.0": noon, "1.1.0": noon.AddDate(0, 0, 4)} {
		packed, err := npmpack.Package{Name: "web", Version: version}.Pack("")
		if err != nil {
			t.Fatal(err)
		}
		apply(packages, at, pkgdomain.VersionPublished{Package: "web", Version: version, Manifest: packed.Manifest, Tarball: blob.NewRef(packed.Tarball)})
	}
	return countdomain.New(who, packages)
}

func TestRefusals(t *testing.T) {
	t.Parallel()
	d := world(t)
	type change = func(*countdomain.DownloadsCounted)
	run := func(do ...change) countdomain.DownloadsCounted {
		p := countdomain.DownloadsCounted{Package: "web", From: "2026-01-01", Days: []int64{5, 0, 7}, Versions: countdomain.All("1.0.0")}
		for _, f := range do {
			f(&p)
		}
		return p
	}
	delay := func(n int64) countdomain.ConsistencySet { return countdomain.ConsistencySet{DownloadsDelay: &n} }
	const twin = eventlog.HarnessActor
	for name, c := range map[string]struct {
		by   string
		p    eventlog.Payload
		want error
	}{
		"a run": {twin, run(), nil},
		"on the day of the publish": {twin, run(func(p *countdomain.DownloadsCounted) {
			p.From, p.Versions = "2026-01-05", countdomain.Shares{"1.0.0": 9, "1.1.0": 1}
		}), nil},
		"none until it was published": {twin, run(func(p *countdomain.DownloadsCounted) { p.From, p.Days = "2025-12-30", []int64{0, 0, 3} }), nil},
		"none at all, before it was":  {twin, run(func(p *countdomain.DownloadsCounted) { p.From, p.Days = "2025-12-01", []int64{0, 0} }), nil},
		"years ahead":                 {twin, run(func(p *countdomain.DownloadsCounted) { p.From = "2030-01-01" }), nil},
		"the most days":               {twin, run(func(p *countdomain.DownloadsCounted) { p.Days = make([]int64, countdomain.MaxDays) }), nil},
		"by its owner":                {"ann", run(), eventlog.ErrNotAllowed},
		"too many days":               {twin, run(func(p *countdomain.DownloadsCounted) { p.Days = make([]int64, countdomain.MaxDays+1) }), eventlog.ErrInvalid},
		"no days":                     {twin, run(func(p *countdomain.DownloadsCounted) { p.Days = nil }), eventlog.ErrInvalid},
		"no such day":                 {twin, run(func(p *countdomain.DownloadsCounted) { p.From = "2026-02-29" }), countdomain.ErrDay},
		"before npm counted":          {twin, run(func(p *countdomain.DownloadsCounted) { p.From = "2015-01-09" }), eventlog.ErrInvalid},
		"below none":                  {twin, run(func(p *countdomain.DownloadsCounted) { p.Days = []int64{-1} }), eventlog.ErrInvalid},
		"too many on a day":           {twin, run(func(p *countdomain.DownloadsCounted) { p.Days = []int64{countdomain.MaxDownloads + 1} }), eventlog.ErrInvalid},
		"of no version":               {twin, run(func(p *countdomain.DownloadsCounted) { p.Versions = nil }), eventlog.ErrInvalid},
		"no weight":                   {twin, run(func(p *countdomain.DownloadsCounted) { p.Versions = countdomain.Shares{"1.0.0": 0} }), eventlog.ErrInvalid},
		"too much weight": {twin, run(func(p *countdomain.DownloadsCounted) {
			p.Versions = countdomain.Shares{"1.0.0": countdomain.MaxWeight + 1}
		}), eventlog.ErrInvalid},
		"no such package":          {twin, run(func(p *countdomain.DownloadsCounted) { p.Package = "nothing" }), eventlog.ErrReference},
		"no such version":          {twin, run(func(p *countdomain.DownloadsCounted) { p.Versions["2.0.0"] = 1 }), eventlog.ErrReference},
		"before it was published":  {twin, run(func(p *countdomain.DownloadsCounted) { p.From = "2025-12-31" }), eventlog.ErrInvalid},
		"before one of two was":    {twin, run(func(p *countdomain.DownloadsCounted) { p.Versions["1.1.0"] = 1 }), eventlog.ErrInvalid},
		"a download by nobody":     {orgdomain.Anonymous, countdomain.TarballDownloaded{Package: "web", Version: "1.0.0"}, nil},
		"a download by ann":        {"ann", countdomain.TarballDownloaded{Package: "web", Version: "1.0.0"}, nil},
		"a download that is told":  {twin, countdomain.TarballDownloaded{Package: "web", Version: "1.0.0"}, nil},
		"by who isn't there":       {"zed", countdomain.TarballDownloaded{Package: "web", Version: "1.0.0"}, eventlog.ErrReference},
		"a download of nothing":    {twin, countdomain.TarballDownloaded{Package: "web", Version: "latest"}, eventlog.ErrReference},
		"a week's delay":           {twin, delay(countdomain.MaxDelay), nil},
		"a longer one":             {twin, delay(countdomain.MaxDelay + 1), eventlog.ErrInvalid},
		"a delay below none":       {twin, delay(-1), eventlog.ErrInvalid},
		"a delay by ann":           {"ann", delay(1), eventlog.ErrNotAllowed},
		"no setting":               {twin, countdomain.ConsistencySet{}, eventlog.ErrInvalid},
		"what is another domain's": {"ann", orgdomain.UserCreated{Name: "bob"}, eventlog.ErrUnknownType},
	} {
		if err := d.Check(eventlog.Event{Actor: c.by, Payload: c.p}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}
