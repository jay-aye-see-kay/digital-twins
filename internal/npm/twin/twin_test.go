package twin_test

import (
	"bytes"
	"context"
	"io"
	"maps"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/command"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

func newYear() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// known are the events that the twin's domains have.
func known() []eventlog.Type {
	out := map[eventlog.Type]bool{}
	for _, d := range twin.Domains() {
		for _, p := range d.Payloads() {
			out[p.EventType()] = true
		}
	}
	return slices.Sorted(maps.Keys(out))
}

// TestEveryEventTypeIsApplied: each domain's events have a module that applies them, and no
// module waits for one that no domain has.
func TestEveryEventTypeIsApplied(t *testing.T) {
	t.Parallel()
	var got []eventlog.Type
	for _, m := range twin.Modules(nil) {
		got = append(got, m.Types()...)
	}
	slices.Sort(got)
	if want := known(); !slices.Equal(got, want) {
		t.Errorf("the projection applies %v, and the domains have %v", got, want)
	}
}

// everyEvent is a story with an event of every type, and with every option given. Two of them are in one second.
func everyEvent(t *testing.T) []byte {
	t.Helper()
	w := story.New(newYear()).Step(0).User("alice", "alice+<&>@acme.test").User("npm-cli_ops.2", "O'Åke@acme.test").Step(time.Second)
	acme := w.User("bob", "bob@acme.test").Org("acme", "alice").Member("bob", orgdomain.Developer).Member("bob", orgdomain.Admin).Team("web", "bob")
	acme.Team("docs").Member("npm-cli_ops.2", orgdomain.Developer)
	w.Do("bob", orgdomain.TeamMemberRemoved{Org: "acme", Team: "web", User: "bob"}).
		Do("bob", orgdomain.TeamDeleted{Org: "acme", Team: "docs"}).
		Do("alice", orgdomain.OrgMemberRemoved{Org: "acme", User: "npm-cli_ops.2"}).
		Do(eventlog.HarnessActor, orgdomain.OrgCreated{Name: "empty"}).
		Session("alice", "alice-session").Session("bob", "gone").Do("bob", orgdomain.TokenRevoked{Token: "gone"}).
		Granular("bob", "bob-ci", orgdomain.ReadWrite, "@acme", "@bob/x", "y")
	w.Do("bob", orgdomain.TokenIssued{
		Token: "all", User: "bob", Kind: orgdomain.Granular, Name: "All <&>", Description: "why", Packages: []string{"*"}, Scopes: []string{"acme"},
		Access: orgdomain.StageOnly, Orgs: []string{"acme"}, OrgAccess: orgdomain.ReadWrite, Bypass2FA: true, CIDR: []string{"10.0.0.0/8", "127.0.0.1/32"},
		ExpiresAt: new(newYear().AddDate(0, 0, 60)),
	})
	w.Do("dan", orgdomain.UserCreated{Name: "dan", Email: "dan@acme.test", TwoFactor: orgdomain.AuthOnly, Paid: true}).
		Do("dan", orgdomain.OrgCreated{Name: "dans", Paid: true}).
		Publish("dan", npmpack.Package{Name: "@dans/web", Version: "1.0.0-rc.1", Fields: []npmdoc.Member{{Key: "description", Value: "<&> é"}}}, story.Restricted, story.Tagged("next")).
		Publish("dan", npmpack.Package{Name: "@dans/web", Version: "1.0.0"}).
		Publish("bob", npmpack.Package{Name: "@acme/web", Version: "1.0.0"}, story.Public)
	acme.Team("last", "bob").Access("last", "@acme/web", orgdomain.ReadOnly)
	w.Do("alice", orgdomain.TeamAccessRemoved{Org: "acme", Team: "last", Package: "@acme/web"}).
		Do(eventlog.HarnessActor, countdomain.ConsistencySet{DownloadsDelay: new(int64(3600))}).
		Do(eventlog.HarnessActor, countdomain.DownloadsCounted{
			Package: "@dans/web", From: "2026-01-01", Days: []int64{0, 12, 7}, Versions: countdomain.Shares{"1.0.0": 9, "1.0.0-rc.1": 1},
		}).
		Downloads("@acme/web", "2026-01-01", 400, story.Daily(1200).Weekends(0.3).Growing(1.5).Noise(1)).
		Do(orgdomain.Anonymous, countdomain.TarballDownloaded{Package: "@acme/web", Version: "1.0.0"}).
		Do("dan", countdomain.TarballDownloaded{Package: "@acme/web", Version: "1.0.0"})
	w.Tag("dan", "@dans/web", "old", "1.0.0-rc.1").Tag("dan", "@dans/web", "old", "1.0.0").Untag("dan", "@dans/web", "next").
		Deprecate("dan", "@dans/web", "<&> é", "1.0.0", "1.0.0-rc.1").Deprecate("dan", "@dans/web", "", "1.0.0")
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	l, err := eventlog.Load(bytes.NewReader(seed), nil, twin.Domains)
	if err != nil {
		t.Fatal(err)
	}
	told := map[eventlog.Type]bool{}
	for _, ev := range l.Events() {
		told[ev.Type()] = true
	}
	if got, want := slices.Sorted(maps.Keys(told)), known(); !slices.Equal(got, want) {
		t.Fatalf("the story tells %v, and there are %v", got, want)
	}
	return seed
}

// TestSeedSavesToTheSameBytes: whether all of it is past or most is scheduled, and again
// once the clock has released that.
func TestSeedSavesToTheSameBytes(t *testing.T) {
	t.Parallel()
	seed := everyEvent(t)
	end := newYear().Add(time.Hour)
	for _, start := range []time.Time{end, newYear().Add(time.Second)} {
		clk, err := clock.NewManual(start)
		if err != nil {
			t.Fatal(err)
		}
		tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: bytes.NewReader(seed)})
		if err != nil {
			t.Fatal(err)
		}
		defer tw.Close() //nolint:errcheck // a test's
		saves := func() {
			t.Helper()
			var saved bytes.Buffer
			if err := tw.Save(&saved); err != nil {
				t.Fatal(err)
			}
			if now, err := command.SeedEnd(saved.Bytes()); err != nil || !now.Equal(tw.ReadClock().Now) {
				t.Errorf("from %s: it would go on at %s, %v", start, now, err)
			}
			if controltest.Events(saved.String()) != string(seed) {
				t.Errorf("from %s: saved\n%s\nwant\n%s", start, saved.Bytes(), seed)
			}
		}
		saves()
		if _, dropped, err := tw.SetClock(end); err != nil || len(dropped) > 0 {
			t.Fatal(dropped, err)
		}
		saves()
	}
}

// TestRebuildIsTheSame: a projection fed one event at a time and one rebuilt from the log
// have the same rows.
func TestRebuildIsTheSame(t *testing.T) {
	t.Parallel()
	l, err := eventlog.Load(bytes.NewReader(everyEvent(t)), nil, twin.Domains)
	if err != nil {
		t.Fatal(err)
	}
	dump := func(rebuild bool) string {
		t.Helper()
		p, err := projection.New(twin.Modules(pkgdomain.NewTarballs(blob.InlineOnly{}))...)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close() //nolint:errcheck // a test's
		if rebuild {
			err = p.Rebuild(l.Events())
		} else {
			for _, ev := range l.Events() {
				if err = p.Observe(ev); err != nil {
					break
				}
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		out, err := p.Dump(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if one, all := dump(false), dump(true); one != all {
		t.Errorf("fed:\n%s\nrebuilt:\n%s", one, all)
	}
}

// mintRevision is the _rev of a new package. The twin draws nothing: that is made of the
// event, and a token's string is told.
func mintRevision(ctx context.Context, tw *twin.Twin) ([]string, error) {
	pack := npmpack.Package{Name: "@alice/mint-" + strconv.Itoa(len(tw.EventsAfter(0))), Version: "1.0.0"}
	packed, err := pack.Pack("http://x.test")
	if err != nil {
		return nil, err //nolint:wrapcheck // for the test to see
	}
	var made pkgproj.Package
	err = tw.Exclusive(func() error {
		if err := tw.Append("alice", pkgdomain.VersionPublished{
			Package: pack.Name, Version: pack.Version, Manifest: packed.Manifest, Tarball: blob.NewRef(packed.Tarball), Access: pkgdomain.Public,
		}); err != nil {
			return err //nolint:wrapcheck // as above
		}
		made, err = tw.Packages().Package(ctx, pack.Name, "alice")
		return err //nolint:wrapcheck // as above
	})
	return []string{made.Hash}, err //nolint:wrapcheck // as above
}

// TestASavedLogLoads is the property over npm's people, teams, tokens, packages and downloads.
func TestASavedLogLoads(t *testing.T) { //nolint:funlen // a case for each event
	t.Parallel()
	w := story.New(newYear()).User("alice", "alice@acme.test").User("bob", "bob@acme.test")
	w.Org("acme", "alice")
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	tokens := 0
	controltest.SavedLogs{
		Runs: 30, Start: newYear().Add(time.Hour), Seed: seed,
		New: func(clk *clock.Clock, seed io.Reader, _ eventlog.Refusals) (controltest.Running, error) {
			tw, err := twin.New(twin.Config{Clock: clk, Rand: rng.New(1), Seed: seed})
			if err != nil {
				return controltest.Running{}, err //nolint:wrapcheck // for the test to see
			}
			return controltest.Running{Shell: tw.Shell, Mint: func() ([]string, error) { return mintRevision(t.Context(), tw) }}, nil
		},
		Next: func(r *rng.Source, _ []eventlog.Event) (string, eventlog.Payload) {
			who, other := []string{"alice", "bob"}[r.IntN(2)], []string{"bob", "carol"}[r.IntN(2)]
			team := []string{"web", "docs"}[r.IntN(2)]
			role := []orgdomain.Role{orgdomain.Owner, orgdomain.Admin, orgdomain.Developer}[r.IntN(3)]
			name := []string{"@acme/web", "web"}[r.IntN(2)]
			version := "1.0." + strconv.Itoa(r.IntN(3))
			switch r.IntN(23) {
			case 16:
				return who, pkgdomain.DistTagSet{Package: name, Tag: []string{"next", "latest"}[r.IntN(2)], Version: version}
			case 17:
				return who, pkgdomain.DistTagRemoved{Package: name, Tag: "next"}
			case 18:
				return who, pkgdomain.VersionsDeprecated{Package: name, Versions: map[string]string{version: []string{"", "old", "<&>"}[r.IntN(3)]}}
			case 19, 20:
				return []string{who, orgdomain.Anonymous, "carol"}[r.IntN(3)], countdomain.TarballDownloaded{Package: "@acme/web", Version: "1.0." + strconv.Itoa(r.IntN(3))}
			case 21:
				return eventlog.HarnessActor, countdomain.DownloadsCounted{
					Package: "@acme/web", From: "2026-01-01", Days: []int64{int64(r.IntN(9)), 5}, Versions: countdomain.Shares{"1.0.0": 2, "1.0." + strconv.Itoa(r.IntN(3)): 1},
				}
			case 22:
				return eventlog.HarnessActor, countdomain.ConsistencySet{DownloadsDelay: new(int64(r.IntN(3) * 3600))}
			case 12, 13, 14:
				p := npmpack.Package{Name: []string{"@acme/web", "@carol/web", "web", "w-e-b"}[r.IntN(4)], Version: "1.0." + strconv.Itoa(r.IntN(3))}
				packed, err := p.Pack("http://x.test")
				if err != nil {
					t.Fatal(err)
				}
				return []string{who, "carol"}[r.IntN(2)], pkgdomain.VersionPublished{
					Package: p.Name, Version: p.Version, Manifest: packed.Manifest, Tarball: blob.NewRef(packed.Tarball), Access: pkgdomain.Public,
				}
			case 15:
				return who, orgdomain.TeamAccessSet{Org: "acme", Team: team, Package: "@acme/web", Permission: orgdomain.ReadOnly}
			case 0:
				return "carol", orgdomain.UserCreated{Name: "carol", Email: "carol@acme.test"}
			case 1:
				return who, orgdomain.OrgCreated{Name: []string{"carol", "zoo"}[r.IntN(2)]}
			case 2, 3:
				return who, orgdomain.OrgMemberSet{Org: "acme", User: other, Role: role}
			case 4:
				return who, orgdomain.OrgMemberRemoved{Org: "acme", User: other}
			case 5:
				return who, orgdomain.TeamCreated{Org: "acme", Team: team}
			case 6:
				return who, orgdomain.TeamDeleted{Org: "acme", Team: team}
			case 7:
				return who, orgdomain.TeamMemberAdded{Org: "acme", Team: team, User: other}
			case 8:
				return who, orgdomain.TeamMemberRemoved{Org: "acme", Team: orgdomain.Developers, User: other}
			case 9, 10:
				tokens++
				return who, orgdomain.TokenIssued{
					Token: "t" + strconv.Itoa(tokens-r.IntN(2)), User: who, Kind: orgdomain.Granular, Name: "n",
					Scopes: []string{"@" + other}, Orgs: []string{"acme"},
				}
			default:
				return eventlog.HarnessActor, orgdomain.TokenRevoked{Token: "t" + strconv.Itoa(max(1, tokens-r.IntN(2)))}
			}
		},
	}.Test(t)
}
