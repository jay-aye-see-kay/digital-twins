// Package world is the example world of npm's twin: a small organisation with a year of
// releases and of downloads, told with the story builder and committed as a seed,
// base.jsonl. It is in the container image, and the README's commands are run on it. Who is
// who, and what happened to each package, is in docs/npm.md, "The example world".
//
// The seed is generated from Base and never edited by hand: run `mise run gen`.
package world

import (
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
)

//go:generate go run ./gen base.jsonl

// The cast and the packages. The people and the organisation have the names that they have
// in the GitHub twin's base world.
const (
	Org = "acme"

	Owen  = "owen"  // owns acme, which pays
	Alice = "alice" // a developer, who may write each of acme's packages
	Bob   = "bob"   // in a team that reads two of them

	CIToken        = "fake-token-ci"        // alice's, for a job that publishes with no code
	DashboardToken = "fake-token-dashboard" //nolint:gosec // G101: a fixture; owen's, which only reads
	EndedToken     = "fake-token-ended"     // alice's, of a job that nobody looked after
	AliceToken     = "fake-token-alice"     // npm login's, as are the two below
	BobToken       = "fake-token-bob"
	OwenToken      = "fake-token-owen"

	Web     = "@acme/web"     // a year of releases, with a major one and one taken back
	Charts  = "@acme/charts"  // what became of OldName
	Billing = "@acme/billing" // restricted
	OldName = "acme-charts"   // deprecated whole
	CLI     = "acme-cli"      // alice's own, with no scope
)

const day = 24 * time.Hour

// Base tells the example world, the same each time.
//
// It is a list of chapters, in the order of time but for the tokens' and the downloads',
// which are told at the end. The world ends on the first morning of 2026, so that the year
// npm's downloads API calls the last one is 2025, whole.
func Base() *story.World {
	w := story.New(at(2024, time.December, 2, 9))
	for _, chapter := range []func(*story.World){people, year, lately, downloads} {
		chapter(w)
	}
	return w
}

func at(year int, month time.Month, day, hour int) time.Time {
	return time.Date(year, month, day, hour, 0, 0, 0, time.UTC)
}

func people(w *story.World) {
	for _, name := range []string{Owen, Alice, Bob} {
		w.Do(name, orgdomain.UserCreated{Name: name, Email: name + "@acme.test", TwoFactor: orgdomain.AuthAndWrites})
	}
	w.Do(Owen, orgdomain.OrgCreated{Name: Org, Paid: true})
	for _, name := range []string{Alice, Bob} {
		w.Do(Owen, orgdomain.OrgMemberSet{Org: Org, User: name, Role: orgdomain.Developer})
	}
	// bob reads: a member of developers could write every package of the scope.
	w.Do(Owen, orgdomain.TeamMemberRemoved{Org: Org, Team: orgdomain.Developers, User: Bob})
	w.Do(Owen, orgdomain.TeamCreated{Org: Org, Team: "readers"})
	w.Do(Owen, orgdomain.TeamMemberAdded{Org: Org, Team: "readers", User: Bob})
}

// release is one version being published.
type release struct {
	by, name, version string
	at                time.Time
	does              string   // the last line of its changelog
	tags              []string // none for latest
}

func (r release) tell(w *story.World) {
	how := []func(*pkgdomain.VersionPublished){func(p *pkgdomain.VersionPublished) { p.Tags = r.tags }}
	if strings.HasPrefix(r.name, "@") && r.name != Billing {
		how = append(how, story.Public) // said each time, as a job's npm publish --access=public does
	}
	w.At(r.at).Publish(r.by, pack(r), how...)
}

// about is what a package.json says beside the version.
type about struct {
	description, repository string
	keywords                []string
	needs                   map[string]string // each of them in this world, so that all of it can be installed
	command                 string
}

func abouts() map[string]about {
	return map[string]about{
		Web:     {description: "Acme's buttons, forms and dialogs", repository: "web", keywords: []string{Org, "components", "ui"}},
		Charts:  {description: "Charts in Acme's colours", repository: "charts", keywords: []string{Org, "charts"}, needs: map[string]string{Web: "^2.0.0"}},
		OldName: {description: "Charts in Acme's colours", repository: "charts", keywords: []string{Org, "charts"}},
		Billing: {description: "What Acme charges, and whom", repository: "billing", needs: map[string]string{Web: ">=1.2.0"}},
		CLI:     {description: "Acme from the command line", repository: "cli", keywords: []string{Org, "cli"}, command: "acme"},
	}
}

func pack(r release) npmpack.Package {
	a := abouts()[r.name]
	home := "https://acme.test/" + a.repository // no host of anybody's, unlike the repository's
	fields := npmdoc.Object{{Key: "description", Value: a.description}}
	if len(a.keywords) > 0 {
		fields = append(fields, npmdoc.Member{Key: "keywords", Value: a.keywords})
	}
	license := "MIT"
	if r.name == Billing {
		license = "UNLICENSED"
	}
	fields = append(
		fields,
		npmdoc.Member{Key: "homepage", Value: home},
		npmdoc.Member{Key: "bugs", Value: map[string]string{"url": home + "/issues"}},
		npmdoc.Member{Key: "repository", Value: map[string]string{"type": "git", "url": "git+https://github.com/acme/" + a.repository + ".git"}},
		npmdoc.Member{Key: "license", Value: license},
		npmdoc.Member{Key: "main", Value: "index.js"},
	)
	if a.command != "" {
		fields = append(fields, npmdoc.Member{Key: "bin", Value: map[string]string{a.command: "index.js"}})
	}
	if len(a.needs) > 0 {
		fields = append(fields, npmdoc.Member{Key: "dependencies", Value: a.needs})
	}
	readme := fmt.Sprintf("# %s\n\n%s.\n\n## %s\n\n%s.\n", r.name, a.description, r.version, r.does)
	return npmpack.Package{
		Name: r.name, Version: r.version, Fields: fields, Readme: readme,
		Files: []npmpack.File{
			{Path: "index.js", Content: fmt.Sprintf("#!/usr/bin/env node\nconsole.log(%q)\n", r.name+" "+r.version)},
		},
	}
}

// year is all that was published, tagged and deprecated.
func year(w *story.World) {
	next, legacy := []string{"next"}, []string{"legacy"}
	publish := func(rs ...release) {
		for _, r := range rs {
			r.tell(w)
		}
	}
	publish(
		release{Alice, Web, "1.0.0", at(2024, time.December, 10, 10), "The first release", nil},
		release{Bob, OldName, "0.9.0", at(2024, time.December, 12, 15), "Lines and bars", nil},
		release{Alice, CLI, "0.1.0", at(2024, time.December, 17, 11), "acme login", nil},
		release{Alice, Web, "1.1.0", at(2025, time.January, 21, 10), "Dialogs", nil},
		release{Alice, Web, "1.1.1", at(2025, time.January, 23, 16), "Dialogs open in Safari", nil},
	)
	w.Wait(5*time.Minute).Deprecate(Alice, Web, "Dialogs don't open in Safari: use 1.1.1", "1.1.0")
	publish(
		release{Bob, OldName, "1.0.0", at(2025, time.February, 11, 9), "Pies", nil},
		release{Owen, Billing, "1.0.0", at(2025, time.March, 4, 9), "Prices", nil},
		release{Alice, Web, "1.2.0", at(2025, time.March, 18, 10), "Forms", nil},
		release{Alice, CLI, "0.2.0", at(2025, time.April, 8, 14), "acme deploy", nil},
		release{Alice, Web, "2.0.0-rc.1", at(2025, time.May, 13, 10), "Every component is an element of its own", next},
		release{Alice, Web, "2.0.0-rc.2", at(2025, time.May, 27, 10), "Forms send themselves again", next},
		release{Alice, Web, "2.0.0", at(2025, time.June, 10, 10), "Every component is an element of its own", nil},
	)
	// acme-charts goes on as @acme/charts. npm renames nothing: the old one says where to go.
	publish(release{Alice, Charts, "2.0.0", at(2025, time.June, 24, 10), "acme-charts, under its new name, on @acme/web 2", nil})
	w.Wait(time.Hour).Deprecate(Bob, OldName, "Moved to @acme/charts", "0.9.0", "1.0.0")
	w.Do(Alice, orgdomain.TokenIssued{
		Token: EndedToken, User: Alice, Kind: orgdomain.Granular, Name: "Old CI", Scopes: []string{"@" + Org},
		Access: orgdomain.ReadWrite, Bypass2FA: true, ExpiresAt: new(at(2025, time.September, 20, 0)),
	})
	publish(
		release{Alice, Web, "1.2.1", at(2025, time.July, 8, 13), "Text in a form can't run as a script", legacy},
		release{Owen, Billing, "1.1.0", at(2025, time.August, 5, 9), "Discounts", nil},
		release{Alice, Web, "2.1.0", at(2025, time.September, 2, 10), "Tables", nil},
		release{Alice, Charts, "2.1.0", at(2025, time.September, 16, 10), "Charts next to tables", nil},
		release{Alice, CLI, "1.0.0", at(2025, time.September, 30, 14), "acme deploy asks first", nil},
		release{Alice, Web, "2.1.1", at(2025, time.October, 7, 10), "Tables sort faster", nil},
	)
	// 2.1.1 has no tables at all. latest goes back until there is a 2.1.2, a day later.
	w.Wait(40*time.Minute).Tag(Alice, Web, npmdoc.LatestTag, "2.1.0").Deprecate(Alice, Web, "Published without its tables: use 2.1.2", "2.1.1")
	publish(
		release{Alice, Web, "2.1.2", at(2025, time.October, 8, 11), "Tables sort faster, and are there", nil},
		release{Alice, Web, "2.2.0", at(2025, time.November, 18, 10), "Dark colours", nil},
		release{Alice, Web, "3.0.0-beta.1", at(2025, time.December, 9, 10), "No more support for old browsers", next},
	)
	w.At(at(2025, time.December, 16, 10)).Deprecate(Alice, Web, "1.x gets no more fixes: use 2.x", "1.0.0", "1.1.1", "1.2.0", "1.2.1")
}

// lately is as the world ends: who has which token, and who may read what.
func lately(w *story.World) {
	begin := at(2026, time.January, 1, 8)
	w.At(begin)
	for _, name := range []string{Web, Billing} {
		w.Do(Owen, orgdomain.TeamAccessSet{Org: Org, Team: "readers", Package: name, Permission: orgdomain.ReadOnly})
	}
	w.Session(Owen, OwenToken).Session(Alice, AliceToken).Session(Bob, BobToken)
	w.Do(Alice, orgdomain.TokenIssued{
		Token: CIToken, User: Alice, Kind: orgdomain.Granular, Name: "CI", Scopes: []string{"@" + Org}, Packages: []string{CLI},
		Access: orgdomain.ReadWrite, Bypass2FA: true, ExpiresAt: new(begin.Add(90 * day)), // the most there is
	})
	w.Do(Owen, orgdomain.TokenIssued{
		Token: DashboardToken, User: Owen, Kind: orgdomain.Granular, Name: "Dashboard", Scopes: []string{"@" + Org},
		Access: orgdomain.ReadOnly, ExpiresAt: new(begin.Add(365 * day)),
	})
}

// downloads is 2025, and the month after it, which nobody sees before it is over: move the
// clock, and there is one day more.
func downloads(w *story.World) {
	const from = "2025-01-01"
	since := func(first time.Time) (string, int) {
		return first.Format(time.DateOnly), int(at(2026, time.February, 1, 0).Sub(first) / day)
	}
	_, days := since(at(2025, time.January, 1, 0))

	// web is taken up slowly: many are on what they once installed, 1.x among it, for long.
	w.Adopted(Web, days, story.Daily(1200).Weekends(0.3).Growing(1.9).Noise(1).Spike("2025-06-10", 4).Flood("2025-09-20", 3, 5_000),
		story.Stretch{From: from, Of: countdomain.All("1.0.0")},
		story.Stretch{From: "2025-01-21", Of: countdomain.Shares{"1.0.0": 7, "1.1.0": 3}},
		story.Stretch{From: "2025-01-23", Of: countdomain.Shares{"1.0.0": 40, "1.1.0": 3, "1.1.1": 57}},
		story.Stretch{From: "2025-03-18", Of: countdomain.Shares{"1.0.0": 12, "1.1.0": 1, "1.1.1": 30, "1.2.0": 57}},
		story.Stretch{From: "2025-05-13", Of: countdomain.Shares{"1.0.0": 7, "1.1.0": 1, "1.1.1": 14, "1.2.0": 76, "2.0.0-rc.1": 2}},
		story.Stretch{From: "2025-05-27", Of: countdomain.Shares{"1.0.0": 6, "1.1.0": 1, "1.1.1": 13, "1.2.0": 77, "2.0.0-rc.2": 3}},
		story.Stretch{From: "2025-06-10", Of: countdomain.Shares{"1.0.0": 5, "1.1.1": 9, "1.2.0": 51, "2.0.0": 35}},
		story.Stretch{From: "2025-07-08", Of: countdomain.Shares{"1.0.0": 4, "1.1.1": 6, "1.2.0": 24, "1.2.1": 18, "2.0.0": 48}},
		story.Stretch{From: "2025-09-02", Of: countdomain.Shares{"1.0.0": 4, "1.1.1": 4, "1.2.0": 14, "1.2.1": 19, "2.0.0": 15, "2.1.0": 44}},
		story.Stretch{From: "2025-10-07", Of: countdomain.Shares{"1.0.0": 3, "1.1.1": 3, "1.2.0": 11, "1.2.1": 18, "2.0.0": 8, "2.1.0": 50, "2.1.1": 7}},
		story.Stretch{From: "2025-10-08", Of: countdomain.Shares{"1.0.0": 3, "1.1.1": 3, "1.2.0": 10, "1.2.1": 17, "2.0.0": 6, "2.1.0": 12, "2.1.1": 1, "2.1.2": 48}},
		story.Stretch{From: "2025-11-18", Of: countdomain.Shares{"1.0.0": 3, "1.1.1": 2, "1.2.0": 8, "1.2.1": 15, "2.0.0": 4, "2.1.0": 6, "2.1.2": 14, "2.2.0": 48}},
		story.Stretch{From: "2025-12-09", Of: countdomain.Shares{"1.0.0": 3, "1.1.1": 1, "1.2.0": 7, "1.2.1": 13, "2.0.0": 3, "2.1.0": 4, "2.1.2": 9, "2.2.0": 59, "3.0.0-beta.1": 1}},
	)
	// The old name is still installed, half a year after it was deprecated, by whoever hasn't
	// read so.
	w.Adopted(OldName, days, story.Daily(420).Weekends(0.35).Growing(0.3).Noise(2),
		story.Stretch{From: from, Of: countdomain.All("0.9.0")},
		story.Stretch{From: "2025-02-11", Of: countdomain.Shares{"0.9.0": 1, "1.0.0": 4}},
	)
	first, left := since(at(2025, time.June, 24, 0))
	w.Downloads(Charts, first, left, story.Daily(60).Weekends(0.35).Growing(9).Noise(3))
	w.Downloads(CLI, from, days, story.Daily(35).Weekends(0.6).Growing(2.5).Noise(4))
	first, left = since(at(2025, time.March, 4, 0))
	w.Downloads(Billing, first, left, story.Daily(45).Weekends(0.1).Noise(5))
}
