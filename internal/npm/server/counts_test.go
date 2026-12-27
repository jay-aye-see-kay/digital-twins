package server_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/route"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/seen"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

const (
	harness = eventlog.HarnessActor

	invalidDate = `{"error":"invalid date"}`
	reversed    = `{"error":"end date > start date"}`
	scoped      = `{"error":"scoped packages are not currently supported in bulk lookups"}`
	tooMany     = `{"error":"exceeded max bulk size of 128"}`
	tooLong     = `{"error":"exceeded max days of 365 for bulk query"}`
)

// count asks the downloads API, as nobody. What it answers has to be described.
func (f *fixture) count(path string) answer {
	f.t.Helper()
	got := f.via(http.DefaultClient, http.MethodGet, f.downloads+path, "", "")
	if op, ok := route.New(route.Downloads).Match(http.MethodGet, path); ok && got.status < http.StatusInternalServerError {
		got.header.Set("Content-Type", strings.TrimSuffix(got.header.Get("Content-Type"), "; charset=utf-8"))
		f.described(op.ID, got)
	}
	return got
}

// counts is count of what has to be answered so.
func (f *fixture) counts(path string, status int, raw string) {
	f.t.Helper()
	f.want(path, f.count(path), status, raw)
}

func point(n int64, start, end, name string) string {
	return fmt.Sprintf(`{"downloads":%d,"start":"%s","end":"%s","package":"%s"}`, n, start, end, name)
}

// byDay is a range's body, read.
type byDay struct {
	Start     string     `json:"start"`
	End       string     `json:"end"`
	Downloads []dayCount `json:"downloads"`
}

type dayCount struct {
	Downloads int64  `json:"downloads"`
	Day       string `json:"day"`
}

func (d byDay) sum() (all int64) {
	for _, one := range d.Downloads {
		all += one.Downloads
	}
	return all
}

func (f *fixture) byDay(period, name string) byDay {
	f.t.Helper()
	got := f.count("/downloads/range/" + period + "/" + name)
	var out byDay
	if err := json.Unmarshal([]byte(got.raw), &out); err != nil || got.status != http.StatusOK {
		f.t.Fatalf("%s of %s: %d %s, %v", period, name, got.status, got.raw, err)
	}
	return out
}

func on(tb testing.TB, at string) *clock.Clock {
	tb.Helper()
	moment, err := time.Parse(time.RFC3339, at)
	if err != nil {
		tb.Fatal(err)
	}
	clk, err := clock.NewManual(moment)
	if err != nil {
		tb.Fatal(err)
	}
	return clk
}

func (f *fixture) setClock(at string) {
	f.t.Helper()
	moment, err := time.Parse(time.RFC3339, at)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, _, err := f.twin.SetClock(moment); err != nil {
		f.t.Fatal(err)
	}
}

func told(name, from string, versions countdomain.Shares, days ...int64) countdomain.DownloadsCounted {
	return countdomain.DownloadsCounted{Package: name, From: from, Days: days, Versions: versions}
}

// old is a world that began before npm counted, with ann, who has web, and acme, which
// pays, and has a package that anybody reads and one that not.
func old() *story.World {
	w := story.New(time.Date(2014, 1, 1, 0, 0, 0, 0, time.UTC)).User("ann", "ann@acme.test").Do("ann", orgdomain.OrgCreated{Name: "acme", Paid: true})
	return w.Publish("ann", pack("web", "1.0.0")).Publish("ann", pack("@acme/web", "1.0.0"), story.Public).Publish("ann", pack("@acme/closed", "1.0.0"))
}

// TestPeriods: which days each is of, at its edges. web has 1 on every day that npm has
// counted, so a point is as many days as have landed.
func TestPeriods(t *testing.T) {
	t.Parallel()
	w := old()
	for _, from := range []string{"2015-01-10", "2018-01-14", "2021-01-18", "2024-01-23"} { // each 1,100 days on
		ones := slices.Repeat([]int64{1}, countdomain.MaxDays)
		w.Do(harness, told("web", from, countdomain.All("1.0.0"), ones...))
	}
	f := serve(t, w, on(t, "2026-12-25T23:59:59Z"))
	type c struct {
		period     string
		n          int64
		start, end string
	}
	hold := func(all ...c) {
		t.Helper()
		for _, c := range all {
			f.counts("/downloads/point/"+c.period+"/web", http.StatusOK, point(c.n, c.start, c.end, "web"))
			got := f.byDay(c.period, "web")
			first, last := got.Downloads[0].Day, got.Downloads[len(got.Downloads)-1].Day
			if got.sum() != c.n || got.Start != c.start || got.End != c.end || first != c.start || last != c.end {
				t.Errorf("%s: %d from %s (%s) to %s (%s)", c.period, got.sum(), got.Start, first, got.End, last)
			}
		}
	}
	hold(c{"last-day", 1, "2026-12-24", "2026-12-24"}, c{"2026-12-25", 0, "2026-12-25", "2026-12-25"}, c{"2026-12-24:2027-01-09", 1, "2026-12-24", "2026-12-26"})
	f.setClock("2026-12-26T00:00:00Z")
	hold(
		c{"last-day", 1, "2026-12-25", "2026-12-25"}, c{"last-week", 7, "2026-12-19", "2026-12-25"}, c{"last-month", 30, "2026-11-26", "2026-12-25"}, c{"last-year", 365, "2025-12-26", "2026-12-25"},
		c{"2026-12-25", 1, "2026-12-25", "2026-12-25"}, c{"2026-12-25:2026-12-25", 1, "2026-12-25", "2026-12-25"},
		// Today and tomorrow are 0, and there is no day after.
		c{"2026-12-26", 0, "2026-12-26", "2026-12-26"}, c{"2026-12-27", 0, "2026-12-27", "2026-12-27"}, c{"2026-12-20:2026-12-31", 6, "2026-12-20", "2026-12-27"},
		// Nor one before 2015-01-10.
		c{"2014-12-01:2015-02-01", 23, "2015-01-10", "2015-02-01"}, c{"2015-01-09:2015-01-10", 1, "2015-01-10", "2015-01-10"}, c{"2015-01-10", 1, "2015-01-10", "2015-01-10"},
		// 18 months, and the days they have: an end that is cut is what they are counted from.
		c{"2024-01-01:2026-12-01", 549, "2025-06-01", "2026-12-01"}, c{"2025-06-01:2026-12-01", 549, "2025-06-01", "2026-12-01"}, c{"2025-06-02:2026-12-01", 548, "2025-06-02", "2026-12-01"},
		c{"2020-01-01:2025-08-31", 550, "2024-02-29", "2025-08-31"}, c{"2020-01-01:2024-08-31", 551, "2023-02-28", "2024-08-31"}, c{"2020-01-01:2024-02-29", 550, "2022-08-29", "2024-02-29"},
		c{"2020-01-01:2030-01-01", 547, "2025-06-27", "2026-12-27"},
	)
	for _, period := range []string{"2015-01-09", "2014-01-01:2015-01-09", "2026-12-28", "2026-12-28:2027-01-01"} {
		for _, path := range []string{"/downloads/point/", "/downloads/range/"} {
			if got := f.count(path + period + "/web"); got.status != http.StatusNotImplemented || !strings.Contains(got.raw, "before 2015-01-10, or all after tomorrow") {
				t.Errorf("%s%s: %d %s", path, period, got.status, got.raw)
			}
		}
	}
	for _, path := range []string{"/downloads/point/%s/web", "/downloads/range/%s/web", "/downloads/point/%s", "/downloads/range/%s", "/downloads/point/%s/web,x", "/downloads/point/%s/nothing"} {
		for period, want := range map[string]string{
			"2026-13-45": invalidDate, "yesterday": invalidDate, "2026-02-29": invalidDate, "2026-1-5": invalidDate, "2026-12-01:": invalidDate, ":2026-12-01": invalidDate,
			"2026-12-01:x": invalidDate, "2026-12-01:2026-12-02:2026-12-03": invalidDate, "Last-Day": invalidDate, "all-time": invalidDate, "last-day:last-week": invalidDate,
			"2026-12-10:2026-12-01": reversed, "2027-02-02:2027-02-01": reversed,
		} {
			f.counts(fmt.Sprintf(path, period), http.StatusBadRequest, want)
		}
	}
}

// TestADayLandsLate: npm's counts "land" some time after midnight, and until then the last
// day there is, for every period, is the one before.
func TestADayLandsLate(t *testing.T) {
	t.Parallel()
	w := old().Do(harness, told("web", "2026-12-20", countdomain.All("1.0.0"), 1, 2, 4, 8, 16, 32)).Do(harness, countdomain.ConsistencySet{DownloadsDelay: new(int64(6 * 3600))})
	f := serve(t, w, on(t, "2026-12-25T05:59:59Z"))
	f.counts("/downloads/point/last-day/web", http.StatusOK, point(8, "2026-12-23", "2026-12-23", "web"))
	f.counts("/downloads/point/last-week/web", http.StatusOK, point(15, "2026-12-17", "2026-12-23", "web"))
	f.counts("/versions/web/last-week", http.StatusOK, `{"package":"web","downloads":{"1.0.0":15}}`)
	f.counts("/downloads/point/2026-12-24/web", http.StatusOK, point(0, "2026-12-24", "2026-12-24", "web"))
	f.counts("/downloads/point/2026-12-20:2026-12-30/web", http.StatusOK, point(15, "2026-12-20", "2026-12-26", "web"))
	f.setClock("2026-12-25T06:00:00Z")
	f.counts("/downloads/point/last-day/web", http.StatusOK, point(16, "2026-12-24", "2026-12-24", "web"))
	// As npm runs late, a harness may say so as it goes; and that it has caught up.
	for delay, want := range map[int64]string{2 * 86400: point(4, "2026-12-22", "2026-12-22", "web"), 0: point(16, "2026-12-24", "2026-12-24", "web")} {
		if got := f.send(http.MethodPost, "/_twin/events", "", fmt.Sprintf(`{"actor":"twin","type":"consistency_set","payload":{"downloads_delay":%d}}`, delay)); got.status != http.StatusOK {
			t.Fatal(got)
		}
		f.counts("/downloads/point/last-day/web", http.StatusOK, want)
	}
}

// TestWhatIsAskedOf: one package, several, one that isn't there, and all of npm.
func TestWhatIsAskedOf(t *testing.T) {
	t.Parallel()
	w := old().
		Do(harness, told("web", "2026-12-24", countdomain.All("1.0.0"), 3, 4)).
		Do(harness, told("@acme/web", "2026-12-25", countdomain.All("1.0.0"), 10)).
		Do(harness, told("@acme/closed", "2026-12-25", countdomain.All("1.0.0"), 100)).
		At(time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)).Publish("ann", pack("new", "1.0.0")).Session("ann", "ann-session")
	f := serve(t, w, on(t, "2026-12-26T01:00:00Z"))
	const day, days = "2026-12-25", `{"downloads":3,"day":"2026-12-24"},{"downloads":4,"day":"2026-12-25"}`
	missing := func(name string) string { return `{"error":"package ` + name + ` not found"}` }
	for path, want := range map[string]string{
		"/downloads/point/last-day/@acme/web":           point(10, day, day, "@acme/web"),
		"/downloads/point/last-day/@acme%2fweb":         point(10, day, day, "@acme/web"),
		"/downloads/point/last-day/web/":                point(4, day, day, "web"),
		"/downloads/range/2026-12-24:2026-12-25/web":    `{"start":"2026-12-24","end":"2026-12-25","package":"web","downloads":[` + days + `]}`,
		"/downloads/point/last-day":                     `{"downloads":114,"start":"2026-12-25","end":"2026-12-25"}`,
		"/downloads/range/2026-12-24:2026-12-25":        `{"start":"2026-12-24","end":"2026-12-25","downloads":[{"downloads":3,"day":"2026-12-24"},{"downloads":114,"day":"2026-12-25"}]}`,
		"/downloads/point/last-week/new":                point(0, "2026-12-19", day, "new"), // days before it was
		"/downloads/point/last-day/web,nothing,web,Web": `{"web":{"downloads":4,"package":"web","start":"2026-12-25","end":"2026-12-25"},"nothing":null,"Web":null}`,
		"/downloads/range/2026-12-24:2026-12-25/no,web": `{"no":null,"web":{"downloads":[` + days + `],"package":"web","start":"2026-12-24","end":"2026-12-25"}}`,
		"/versions/web/last-week":                       `{"package":"web","downloads":{"1.0.0":7}}`,
		"/versions/@acme%2fweb/last-week":               `{"package":"@acme/web","downloads":{"1.0.0":10}}`,
		"/versions/new/last-week":                       `{"package":"new","downloads":{}}`,
		"/versions/nothing/last-week":                   `{"package":"nothing","downloads":{}}`,
		"/versions/@acme%2fclosed/last-week":            `{"package":"@acme/closed","downloads":{}}`,
	} {
		f.counts(path, http.StatusOK, want)
	}
	for path, name := range map[string]string{
		"/downloads/point/last-day/nothing": "nothing", "/downloads/range/last-day/nothing": "nothing", "/downloads/point/last-day/@acme/nothing": "@acme/nothing",
		"/downloads/point/last-day/Web": "Web", "/downloads/range/last-year/@acme/closed": "@acme/closed", "/downloads/point/last-day/@acme%2fclosed": "@acme/closed",
	} {
		f.counts(path, http.StatusNotFound, missing(name))
	}
	for _, names := range []string{"web,", ",web", "web,,new", ","} { // a comma too many
		for _, path := range []string{"/downloads/point/last-day/", "/downloads/range/last-day/"} {
			if got := f.count(path + names); got.status != http.StatusNotImplemented || !strings.Contains(got.raw, "an empty name") {
				t.Errorf("%s%s: %d %s", path, names, got.status, got.raw)
			}
		}
	}
	// It asks nobody who they are: not even who may read a package sees its counts.
	f.want("by its owner", f.via(http.DefaultClient, http.MethodGet, f.downloads+"/downloads/point/last-day/@acme%2fclosed", "Bearer ann-session", ""), http.StatusNotFound, missing("@acme/closed"))
	for _, period := range []string{"last-day", "last-month", "last-year", day, "x"} {
		f.counts("/versions/web/"+period, http.StatusNotFound, `{"error":"Not Found","statusCode":404}`)
	}
	if got := f.count("/versions/@acme/web/last-week"); got.status != http.StatusNotImplemented {
		t.Errorf("a slash as it is: %d %s", got.status, got.raw)
	}
	head := f.via(http.DefaultClient, http.MethodHead, f.downloads+"/downloads/point/last-day/web", "", "")
	if want := strconv.Itoa(len(point(4, day, day, "web"))); head.status != http.StatusOK || head.raw != "" || head.header.Get("Content-Length") != want {
		t.Errorf("a HEAD: %d %q %v", head.status, head.raw, head.header)
	}
}

// TestSeveralPackages: 128 of them, for 365 days, and none of them scoped.
func TestSeveralPackages(t *testing.T) {
	t.Parallel()
	w := old()
	names := make([]string, 129)
	for i := range names {
		names[i] = "p" + strconv.Itoa(i)
		w.Publish("ann", pack(names[i], "1.0.0")).Do(harness, told(names[i], "2026-12-25", countdomain.All("1.0.0"), int64(i)))
	}
	f := serve(t, w, on(t, "2026-12-26T01:00:00Z"))
	for _, path := range []string{"/downloads/point/", "/downloads/range/"} {
		of := func(period string, names ...string) string { return path + period + "/" + strings.Join(names, ",") }
		got := f.count(of("last-year", names[:128]...))
		var all map[string]struct {
			Downloads json.RawMessage `json:"downloads"`
		}
		if err := json.Unmarshal([]byte(got.raw), &all); err != nil || got.status != http.StatusOK || len(all) != 128 || !strings.Contains(string(all["p127"].Downloads), "127") {
			t.Errorf("128: %d, %d, %v", got.status, len(all), err)
		}
		if asked, err := npmdoc.ReadObject(json.RawMessage(got.raw)); err != nil || asked[2].Key != "p2" || asked[10].Key != "p10" {
			t.Errorf("not in the order they were asked for: %v", err)
		}
		f.counts(of("last-day", names...), http.StatusBadRequest, tooMany)
		f.counts(of("last-day", "web", "@acme/web"), http.StatusBadRequest, scoped)
		f.counts(of("last-day", "@acme/web", "@acme/web"), http.StatusBadRequest, scoped)
		f.counts(of("2025-12-25:2026-12-25", "p1", "p2"), http.StatusBadRequest, tooLong) // 366
		// What is asked of is what npm keeps: here 365 days, of 2025-12-28 to tomorrow.
		for _, period := range []string{"2025-12-26:2026-12-25", "2025-12-28:2030-01-01"} {
			if got := f.count(of(period, "p1", "p2")); got.status != http.StatusOK {
				t.Errorf("%s: %d %s", period, got.status, got.raw)
			}
		}
	}
}

// TestATarballIsADownload: one that the twin served whole, of the version and the day, and
// in no answer until that day is over.
func TestATarballIsADownload(t *testing.T) { //nolint:funlen // two days, step by step
	t.Parallel()
	w := old().Publish("ann", pack("web", "1.1.0")).Session("ann", "ann-session").Do(harness, told("web", "2026-12-25", countdomain.All("1.0.0"), 20))
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	f := load(t, seed, on(t, "2026-12-25T23:59:58Z"))
	const tarball, closed = "/web/-/web-1.1.0.tgz", "/@acme%2fclosed/-/closed-1.0.0.tgz"
	before := f.twin.Status().Seq
	packument := f.ask(http.MethodGet, "/web")
	whole := f.ask(http.MethodGet, tarball)
	if whole.status != http.StatusOK || f.twin.Status().Seq != before+1 {
		t.Fatalf("%d, and %d events", whole.status, f.twin.Status().Seq-before)
	}
	for what, got := range map[string]answer{
		"a HEAD":               f.ask(http.MethodHead, tarball),
		"a part":               f.ask(http.MethodGet, tarball, "Range", "bytes=0-9"),
		"what it has":          f.ask(http.MethodGet, tarball, "If-None-Match", whole.header.Get("ETag")),
		"a part it hasn't":     f.ask(http.MethodGet, tarball, "Range", "bytes=99999999-"),
		"none":                 f.ask(http.MethodGet, "/web/-/web-9.9.9.tgz"),
		"what isn't to be had": f.ask(http.MethodGet, closed),
	} {
		if f.twin.Status().Seq != before+1 {
			t.Fatalf("%s is counted: %d", what, got.status)
		}
	}
	f.ask(http.MethodGet, tarball, "Authorization", "Bearer nobodys")
	f.ask(http.MethodGet, closed, "Authorization", "Bearer ann-session")
	want := `{"seq":` + strconv.FormatInt(before+3, 10) + `,"at":"2026-12-25T23:59:58Z","actor":"ann","type":"tarball_downloaded","payload":{"package":"@acme/closed","version":"1.0.0"}}`
	if saved := f.send(http.MethodGet, "/_twin/events", "", "").raw; strings.Count(saved, `"actor":"anonymous","type":"tarball_downloaded","payload":{"package":"web","version":"1.1.0"}`) != 2 || !strings.Contains(saved, want) {
		t.Errorf("no %s in %s", want, saved[max(0, len(saved)-900):])
	}
	if again := f.ask(http.MethodGet, "/web"); again.raw != packument.raw {
		t.Error("a download changed the packument")
	}

	const none = `{"package":"web","downloads":{}}`
	f.counts("/downloads/point/last-day/web", http.StatusOK, point(0, "2026-12-24", "2026-12-24", "web"))
	f.counts("/downloads/point/2026-12-25/web", http.StatusOK, point(0, "2026-12-25", "2026-12-25", "web"))
	f.counts("/versions/web/last-week", http.StatusOK, none)
	f.setClock("2026-12-26T00:00:00Z")
	f.ask(http.MethodGet, tarball) // of another day
	hold := func(f *fixture) {
		t.Helper()
		f.counts("/downloads/point/last-day/web", http.StatusOK, point(22, "2026-12-25", "2026-12-25", "web"))
		f.counts("/downloads/point/last-day", http.StatusOK, `{"downloads":23,"start":"2026-12-25","end":"2026-12-25"}`)
		f.counts("/versions/web/last-week", http.StatusOK, `{"package":"web","downloads":{"1.0.0":20,"1.1.0":2}}`)
	}
	hold(f)
	saved := f.send(http.MethodGet, "/_twin/events", "", "").raw
	g := load(t, []byte(saved), on(t, "2026-12-26T00:00:00Z"))
	hold(g)
	if again := g.send(http.MethodGet, "/_twin/events", "", "").raw; again != saved {
		t.Error("a saved log saves otherwise")
	}
	g.setClock("2026-12-27T00:00:00Z")
	g.counts("/versions/web/last-week", http.StatusOK, `{"package":"web","downloads":{"1.0.0":20,"1.1.0":3}}`)
}

// TestADownloadMovesNoOtherAnswer: what is published after one is as it would have been,
// its revision too.
func TestADownloadMovesNoOtherAnswer(t *testing.T) {
	t.Parallel()
	var got [2]answer
	for i := range got {
		f := serve(t, base().Publish("alice", pack("@acme/web", "1.0.0"), story.Public), manual(t))
		if i == 1 {
			f.ask(http.MethodGet, "/@acme%2fweb/-/web-1.0.0.tgz")
		}
		if a, _ := f.publish("bob-ci", "@acme/web", document(t, pack("@acme/web", "1.0.1"), "public")); a.status != http.StatusOK {
			t.Fatal(a)
		}
		got[i] = f.ask(http.MethodGet, "/@acme%2fweb", "Host", "x.test")
		got[i].raw = strings.ReplaceAll(got[i].raw, f.url, "")
	}
	if got[0].raw != got[1].raw || !strings.Contains(got[0].raw, `"_rev":"2-`) {
		t.Errorf("%s\n%s", got[0].raw, got[1].raw)
	}
}

// TestAPackageRenamedOrDeprecated: npm has no renaming, but a new package and a word in the
// old one's versions, so each has counts of its own.
func TestAPackageRenamedOrDeprecated(t *testing.T) {
	t.Parallel()
	last := pack("web", "1.0.1")
	last.Fields = append(last.Fields, npmdoc.Member{Key: "deprecated", Value: "it is webby now"})
	w := old().Publish("ann", last).
		Do(harness, told("web", "2026-12-24", countdomain.All("1.0.0"), 50, 40)).
		At(time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)).Publish("ann", pack("webby", "2.0.0")).Do(harness, told("webby", "2026-12-25", countdomain.All("2.0.0"), 5)).Do("ann", ci("ann", "*"))
	f := serve(t, w, on(t, "2026-12-26T01:00:00Z"))
	f.counts("/downloads/point/last-week/web", http.StatusOK, point(90, "2026-12-19", "2026-12-25", "web"))
	f.counts("/downloads/range/2026-12-24:2026-12-25/webby", http.StatusOK, `{"start":"2026-12-24","end":"2026-12-25","package":"webby","downloads":[{"downloads":0,"day":"2026-12-24"},{"downloads":5,"day":"2026-12-25"}]}`)
	// Nor does deprecating one that was there, or moving latest, change what was counted.
	was := f.count("/versions/web/last-week").raw
	f.want("deprecated", f.deprecate("ann-ci", "web", "use webby", "1.0.0"), http.StatusOK, success)
	f.want("latest moved", f.send(http.MethodPut, tagsOf("web")+"/latest", "Bearer ann-ci", `"1.0.0"`), http.StatusCreated, tagged)
	f.counts("/versions/web/last-week", http.StatusOK, was)
	f.counts("/downloads/point/last-week/web", http.StatusOK, point(90, "2026-12-19", "2026-12-25", "web"))
}

// TestVersionsAddUp, over random runs, weights and downloads: on each day the versions' are
// the package's, and the days' are the point's.
func TestVersionsAddUp(t *testing.T) {
	t.Parallel()
	const days = 20
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	names, versions := []string{"web", "api"}, []string{"1.0.0", "1.0.1", "1.0.2", "1.0.10", "2.0.0-rc.1"}
	for seed := range uint64(12) {
		r := rng.New(seed)
		w := story.New(start).Step(0).User("ann", "ann@acme.test")
		truth := map[string][]int64{}
		for _, name := range names {
			truth[name] = make([]int64, days)
			for _, version := range versions {
				w.Publish("ann", pack(name, version))
			}
		}
		for range 1 + r.IntN(12) {
			name, from := names[r.IntN(2)], r.IntN(days)
			run := told(name, start.AddDate(0, 0, from).Format(time.DateOnly), countdomain.Shares{})
			for range 1 + r.IntN(days-from) {
				n := int64(r.IntN([]int{1, 7, 100_000}[r.IntN(3)]))
				truth[name][from+len(run.Days)] += n
				run.Days = append(run.Days, n)
			}
			for range 1 + r.IntN(4) {
				run.Versions[versions[r.IntN(len(versions))]] = int64(1 + r.IntN(1000))
			}
			w.Do(harness, run)
		}
		f := serve(t, w, on(t, "2026-01-01T12:00:00Z"))
		for d := range days {
			for range r.IntN(3) {
				name := names[r.IntN(2)]
				truth[name][d]++
				f.ask(http.MethodGet, "/"+name+"/-/"+name+"-"+versions[r.IntN(len(versions))]+".tgz")
			}
			f.setClock(start.AddDate(0, 0, d+1).Format(time.RFC3339))
			all := f.addsUp("web", truth["web"][:d+1]) + f.addsUp("api", truth["api"][:d+1])
			if got := f.count("/downloads/point/last-week").raw; !strings.HasPrefix(got, fmt.Sprintf(`{"downloads":%d,`, all)) {
				t.Errorf("seed %d, day %d: %s, want %d", seed, d, got, all)
			}
		}
	}
}

// addsUp holds a package's last week, by version, by day and as a point, to what it had on
// each day so far, and is its sum.
func (f *fixture) addsUp(name string, truth []int64) (sum int64) {
	f.t.Helper()
	for _, n := range truth[max(0, len(truth)-7):] {
		sum += n
	}
	var of struct {
		Downloads map[string]int64 `json:"downloads"`
	}
	if err := json.Unmarshal([]byte(f.count("/versions/"+name+"/last-week").raw), &of); err != nil {
		f.t.Fatal(err)
	}
	var versions int64
	for n := range maps.Values(of.Downloads) {
		versions += n
	}
	days, today := f.byDay("last-week", name), truth[len(truth)-1]
	point := f.count("/downloads/point/last-week/" + name).raw
	if versions != sum || days.sum() != sum || days.Downloads[6].Downloads != today || !strings.HasPrefix(point, fmt.Sprintf(`{"downloads":%d,`, sum)) {
		f.t.Errorf("%s on day %d: versions %d, days %d, the last %d, %s; want %d, and %d on the last", name, len(truth), versions, days.sum(), days.Downloads[6].Downloads, point, sum, today)
	}
	return sum
}

// TestCountsAsNpmWasSeenToHaveThem tells the twin the counts of the evidence, and asks what
// the evidence asked npm, at the times it did. Each answer is npm's to the byte, but for an
// ID of the request's own; of one that the evidence has cut down, the twin's cut likewise.
func TestCountsAsNpmWasSeenToHaveThem(t *testing.T) {
	t.Parallel()
	f := serve(t, seenCounts(), on(t, "2026-12-26T16:20:00Z"))
	answers := slices.DeleteFunc(seen.Read(t, root), func(a seen.Answer) bool { return a.URL.Host != "api.npmjs.org" })
	when := func(a seen.Answer) time.Time {
		at, err := http.ParseTime(a.Header.Get("Date"))
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	slices.SortStableFunc(answers, func(a, b seen.Answer) int { return when(a).Compare(when(b)) })
	ids := map[string]bool{}
	for _, a := range answers {
		f.setClock(when(a).UTC().Format(time.RFC3339))
		got := f.via(http.DefaultClient, a.Method, f.downloads+a.URL.RequestURI(), "", "")
		want, cut := body(t, a.Number), got.raw
		if strings.Contains(want, `"count":`) {
			cut = ends(t, got.raw)
		}
		if got.status != a.Status || cut != want {
			t.Errorf("O%03d, %s: %d\n%s\nwant %d\n%s", a.Number, a.URL, got.status, cut, a.Status, want)
		}
		if id := got.header.Get("Request-Id"); !regexp.MustCompile(`^[0-9a-f]{16}_[0-9a-f]{4}$`).MatchString(id) || ids[id] {
			t.Errorf("O%03d: the request's ID is %q", a.Number, id)
		} else {
			ids[id] = true
		}
		for name := range a.Header {
			theirs := name == "Accept-Ranges" || name == "Request-Id" || itsOwn(name) && name != "Date"
			if name == "Content-Length" && slices.Contains([]int{68, 86}, a.Number) { // of what was cut out, the twin was told a sum
				continue
			}
			if want := a.Header.Get(name); !theirs && got.header.Get(name) != want {
				t.Errorf("O%03d: %s is %q, want %q", a.Number, name, got.header.Get(name), want)
			}
		}
		for name := range got.header {
			if a.Header[name] == nil {
				t.Errorf("O%03d: npm sends no %s", a.Number, name)
			}
		}
	}
	if len(answers) != 24 {
		t.Errorf("%d answers", len(answers))
	}
}

// seenCounts is a story with the numbers that the evidence has, and of those it left out
// the sums.
func seenCounts() *story.World {
	w := story.New(time.Date(2014, 1, 1, 0, 0, 0, 0, time.UTC)).User("npm-cli-ops", "ops@acme.test")
	w.Org("npm", "npm-cli-ops")
	publish := func(name string, versions ...string) {
		for _, v := range versions {
			w.Publish("npm-cli-ops", pack(name, v), story.Public)
		}
	}
	one := func(name, version, from string, days ...int64) {
		w.Do(harness, told(name, from, countdomain.All(version), days...))
	}

	const between = "5.0.0" // for the 116 versions of semver that O086 leaves out
	publish("semver", "7.8.6", "7.8.5", "1.0.10", "1.0.1", "1.0.0", "7.8.4", between)
	week := []int64{110799893, 107945589, 199320053, 0, 219256874, 176898297, 135077014} // O063
	week[3] = 1178531071
	for i, n := range week {
		if i != 3 {
			week[3] -= n
		}
	}
	by := []struct {
		version string
		n       int64
	}{{"1.0.0", 167}, {"1.0.1", 51}, {"1.0.10", 97}, {"7.8.4", 10782820}, {"7.8.5", 163353619}, {"7.8.6", 280097817}, {between, 1178531071}} // O086
	for _, v := range by[:6] {
		by[6].n -= v.n
	}
	left := slices.Clone(week)
	for _, v := range by { // each takes what is left of the first days
		days := make([]int64, 7)
		for i := range days {
			days[i] = min(v.n, left[i])
			v.n, left[i] = v.n-days[i], left[i]-days[i]
		}
		one("semver", v.version, "2026-12-19", days...)
	}
	const month, year, longest = 5331247617, 42328924148, 51220123950 // O061, O062, O068
	ends := [3]int64{97532879, 198447132, 225690032}
	atEnds := ends[0] + ends[1] + ends[2]
	first := [3]int64{26440227, 79982822, 80961170}
	one("semver", between, "2025-06-01", first[:]...)
	one("semver", between, "2026-11-29", ends[:]...)
	one("semver", between, "2026-12-10", month-1178531071-atEnds)
	one("semver", between, "2026-03-01", year-month)
	one("semver", between, "2025-08-01", longest-(year-month)-atEnds-first[0]-first[1]-first[2])

	publish("tiny-tarball", "1.0.0")
	one("tiny-tarball", "1.0.0", "2026-12-19", 150, 41, 12, 25, 126, 53, 158, 9) // the last isn't over
	publish("@npm/types", "2.1.0", "2.0.0", "1.0.2", "1.0.1", "1.0.0")
	w.Do(harness, told("@npm/types", "2026-12-20", countdomain.Shares{"1.0.0": 9, "1.0.1": 131, "1.0.2": 441989, "2.0.0": 387, "2.1.0": 27970}, 470486))
	publish("the-rest", "1.0.0")
	one("the-rest", "1.0.0", "2026-12-19", 308915457820-1178531071-565-470486)
	return w
}

// ends cuts an answer as scripts/capture/public-npm.jq does: of a list its first and last
// three, with how many there are and their sum.
func ends(t *testing.T, raw string) string {
	t.Helper()
	o, err := npmdoc.ReadObject(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(o, func(m npmdoc.Member) bool { return m.Key == "downloads" })
	if at >= 0 {
		list, _ := o[at].Value.(json.RawMessage)
		var count int
		var sum any
		o[at].Value, count, sum = endsOf(t, list)
		o = append(o, npmdoc.Member{Key: "count", Value: count}, npmdoc.Member{Key: "sum", Value: sum})
	}
	for i := range o {
		if inside, ok := o[i].Value.(json.RawMessage); at < 0 && ok { // of several packages
			o[i].Value = json.RawMessage(ends(t, string(inside)))
		}
	}
	out, err := npmdoc.Encode(o)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func endsOf(t *testing.T, list json.RawMessage) (cut any, count int, sum any) {
	t.Helper()
	var all int64
	if list[0] == '[' {
		var days []dayCount
		if err := json.Unmarshal(list, &days); err != nil {
			t.Fatal(err)
		}
		for _, d := range days {
			all += d.Downloads
		}
		return threes(days), len(days), all
	}
	versions, err := npmdoc.ReadObject(list)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range versions {
		n, _ := m.Value.(json.RawMessage)
		one, err := strconv.ParseInt(string(n), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		all += one
	}
	switch count = len(versions); count {
	case 0:
		return versions, 0, nil
	case 7: // which the twin was told for the 122 that npm had
		count = 122
	}
	return threes(versions), count, all
}

func threes[S ~[]T, T any](all S) S {
	if len(all) <= 6 {
		return all
	}
	return slices.Concat(all[:3], all[len(all)-3:])
}

// years is a story of packages, each with a year of downloads to the end of 2025.
func years(packages int) *story.World {
	w := story.New(time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)).User("ann", "ann@acme.test")
	for i := range packages {
		w.Publish("ann", pack("p"+strconv.Itoa(i), "1.0.0"))
	}
	for i := range packages {
		w.Downloads("p"+strconv.Itoa(i), "2025-01-01", 365, story.Daily(100*(i+1)).Weekends(0.3).Growing(1.5).Noise(uint64(i)).Spike("2025-06-03", 8).Flood("2025-09-01", 3, 40_000))
	}
	return w
}

// TestAYearIsAnEvent for each package.
func TestAYearIsAnEvent(t *testing.T) {
	t.Parallel()
	seed, err := years(100).JSONL()
	if err != nil {
		t.Fatal(err)
	}
	if lines, runs := strings.Count(string(seed), "\n"), strings.Count(string(seed), `"type":"downloads_counted"`); lines != 201 || runs != 100 {
		t.Errorf("%d lines, %d of them runs", lines, runs)
	}
}

// BenchmarkCounts is how long a seed with a year of a hundred packages takes to load, and
// each way that a dashboard has to ask for it over HTTP.
func BenchmarkCounts(b *testing.B) {
	const packages = 100
	seed, err := years(packages).JSONL()
	if err != nil {
		b.Fatal(err)
	}
	size, without := 0, []string{}
	for line := range strings.Lines(string(seed)) {
		if strings.Contains(line, `"downloads_counted"`) {
			size += len(line)
		} else {
			without = append(without, line)
		}
	}
	b.Logf("a log of %d bytes, %d of them downloads", len(seed), size)
	at := func() *clock.Clock { return on(b, "2026-01-01T00:00:00Z") }
	b.Run("load", func(b *testing.B) {
		for b.Loop() {
			load(b, seed, at())
		}
	})
	b.Run("load without the downloads", func(b *testing.B) {
		for b.Loop() {
			load(b, []byte(strings.Join(without, "")), at())
		}
	})
	f := load(b, seed, at())
	names := make([]string, packages)
	for i := range names {
		names[i] = "p" + strconv.Itoa(i)
	}
	all := strings.Join(names, ",")
	for name, path := range map[string]string{
		"point of a year":              "/downloads/point/last-year/p50",
		"range of a year":              "/downloads/range/last-year/p50",
		"range of a year of a hundred": "/downloads/range/last-year/" + all,
		"point of a week of a hundred": "/downloads/point/last-week/" + all,
		"range of a year of npm":       "/downloads/range/last-year",
		"by version":                   "/versions/p50/last-week",
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				if got := f.via(http.DefaultClient, http.MethodGet, f.downloads+path, "", ""); got.status != http.StatusOK {
					b.Fatal(got.status)
				}
			}
		})
	}
	b.Run("a hundred ranges, one by one", func(b *testing.B) {
		for b.Loop() {
			for _, name := range names {
				f.via(http.DefaultClient, http.MethodGet, f.downloads+"/downloads/range/last-year/"+name, "", "")
			}
		}
	})
	b.Run("a tarball, counted", func(b *testing.B) {
		for b.Loop() {
			f.ask(http.MethodGet, "/p1/-/p1-1.0.0.tgz")
		}
	})
}

// TestConsumerChartsDownloads is a dashboard: a year of several packages at once, one's days
// and versions; and once npm's own client has fetched a new version, one more, a day later.
func TestConsumerChartsDownloads(t *testing.T) {
	t.Parallel()
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	w := story.New(start).User("alice", "alice@acme.test").Publish("alice", pack("web", "1.0.0")).Publish("alice", pack("api", "1.0.0"))
	w.At(start.AddDate(0, 0, 200)).Publish("alice", pack("web", "1.1.0"))
	w.Downloads("web", "2025-01-01", 365, story.Daily(100).Weekends(0.5)).Downloads("api", "2025-01-01", 365, story.Daily(10)) // to New Year's Eve
	w.At(start.AddDate(1, 0, 0)).Do("alice", ci("alice", "web"))
	f := serve(t, w, on(t, "2026-01-01T08:00:00Z"))

	var year map[string]byDay
	if err := json.Unmarshal([]byte(f.count("/downloads/range/last-year/web,api,gone").raw), &year); err != nil {
		t.Fatal(err)
	}
	web, none := year["web"], year["gone"]
	if web.Start != "2025-01-01" || web.End != "2025-12-31" || len(web.Downloads) != 365 || web.sum() != 261*100+104*50 || len(none.Downloads) != 0 {
		t.Errorf("%s to %s, %d days with %d", web.Start, web.End, len(web.Downloads), web.sum())
	}
	f.counts("/downloads/point/last-year/web", http.StatusOK, point(web.sum(), web.Start, web.End, "web"))
	f.counts("/versions/web/last-week", http.StatusOK, `{"package":"web","downloads":{"1.1.0":600}}`)

	if got, _ := f.publish("alice-ci", "web", document(t, pack("web", "2.0.0"), nil)); got.status != http.StatusOK {
		t.Fatal(got)
	}
	npmtest.New(t, f.url, "").Must("npm", "pack", "web@latest")
	f.counts("/downloads/point/last-day/web", http.StatusOK, point(100, "2025-12-31", "2025-12-31", "web"))
	f.setClock("2026-01-02T00:00:00Z")
	f.counts("/downloads/point/last-day/web", http.StatusOK, point(1, "2026-01-01", "2026-01-01", "web"))
	f.counts("/versions/web/last-week", http.StatusOK, `{"package":"web","downloads":{"1.1.0":500,"2.0.0":1}}`)
}
