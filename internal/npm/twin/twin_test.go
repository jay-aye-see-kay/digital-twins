package twin_test

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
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
	for _, m := range twin.Modules(nil) {
		for _, p := range m.Payloads {
			out[p.EventType()] = true
		}
	}
	return slices.Sorted(maps.Keys(out))
}

// everyEvent is a story with an event of every type, and with every option given. Two of them are in one second.
func everyEvent(t *testing.T) *story.World {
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
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
	told := map[eventlog.Type]bool{}
	for _, ev := range w.Events() {
		told[ev.Type()] = true
	}
	if got, want := slices.Sorted(maps.Keys(told)), known(); !slices.Equal(got, want) {
		t.Fatalf("the story tells %v, and there are %v", got, want)
	}
	return w
}

// TestOneWorldEachWay: a story's world is the same done again, as its image, and as that is once
// it is bytes, and it goes on alike from there.
func TestOneWorldEachWay(t *testing.T) {
	t.Parallel()
	w := everyEvent(t)
	img, err := w.Image()
	if err != nil {
		t.Fatal(err)
	}
	worlds := map[string]string{}
	for name, cfg := range map[string]twin.Config{"again": {}, "image": {From: img}, "bytes": {From: projection.ImageOf(img.Bytes())}} {
		if cfg.Clock, err = clock.NewManual(newYear()); err != nil {
			t.Fatal(err)
		}
		cfg.Rand = rng.New(1)
		tw, err := twin.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.From == nil {
			for _, ev := range w.Events() {
				if _, _, err := tw.Do(ev.Draft()); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := tw.Exclusive(func() error { return tw.Append("zed", orgdomain.UserCreated{Name: "zed", Email: "zed@acme.test"}) }); err != nil {
			t.Fatal(err)
		}
		world, err := tw.Image()
		if err != nil {
			t.Fatal(err)
		}
		_ = tw.Close()
		state, err := engine.NewState(world, twin.Modules(nil)...)
		if err != nil {
			t.Fatal(err)
		}
		if worlds[name], err = state.Dump(t.Context()); err != nil {
			t.Fatal(err)
		}
		_ = state.Close()
	}
	if worlds["again"] != worlds["image"] || worlds["again"] != worlds["bytes"] || !strings.Contains(worlds["again"], "zed@acme.test") {
		t.Errorf("done again:\n%s\nof an image:\n%s\nof its bytes:\n%s", worlds["again"], worlds["image"], worlds["bytes"])
	}
}
