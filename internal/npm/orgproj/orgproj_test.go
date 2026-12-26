package orgproj_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

func at() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

// follow is a projection that is fed events one by one, and its error at the last.
func follow(t *testing.T, events ...eventlog.Event) (*projection.Projection, error) {
	t.Helper()
	p, err := projection.New(orgproj.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	for i, ev := range events {
		ev.Seq, ev.At = int64(i+1), at()
		if ev.Actor == "" {
			ev.Actor = eventlog.HarnessActor
		}
		if err := p.Observe(ev); err != nil {
			return p, err //nolint:wrapcheck // for the test to see
		}
	}
	return p, nil
}

func by(actor string, p eventlog.Payload) eventlog.Event {
	return eventlog.Event{Actor: actor, Payload: p}
}

// TestAnEventOfWhatIsNotThere: the domain refuses one, so one that reaches the projection
// is a fault of the twin's, and isn't passed over.
func TestAnEventOfWhatIsNotThere(t *testing.T) {
	t.Parallel()
	for _, p := range []eventlog.Payload{
		orgdomain.OrgMemberSet{Org: "acme", User: "ann", Role: orgdomain.Admin},
		orgdomain.OrgMemberRemoved{Org: "acme", User: "ann"},
		orgdomain.TeamCreated{Org: "acme", Team: "web"},
		orgdomain.TeamDeleted{Org: "acme", Team: "web"},
		orgdomain.TeamMemberAdded{Org: "acme", Team: "web", User: "ann"},
		orgdomain.TeamMemberRemoved{Org: "acme", Team: "web", User: "ann"},
		orgdomain.TeamAccessSet{Org: "acme", Team: "web", Package: "@acme/web", Permission: orgdomain.ReadOnly},
		orgdomain.TeamAccessRemoved{Org: "acme", Team: "web", Package: "@acme/web"},
		orgdomain.TokenIssued{Token: "t", User: "ann", Kind: orgdomain.Session},
		orgdomain.TokenRevoked{Token: "t"},
	} {
		if _, err := follow(t, eventlog.Event{Payload: p}); !errors.Is(err, projection.ErrApply) {
			t.Errorf("%s: %v", p.EventType(), err)
		}
	}
	revoked := by("bob", orgdomain.TokenRevoked{Token: "t"})
	if _, err := follow(t, people(by("bob", orgdomain.TokenIssued{Token: "t", User: "bob", Kind: orgdomain.Session}), revoked, revoked)...); !errors.Is(err, projection.ErrApply) {
		t.Errorf("a token revoked twice: %v", err)
	}
}

// people are ann and bob, and two organisations with a team of one name.
func people(more ...eventlog.Event) []eventlog.Event {
	return append([]eventlog.Event{
		by("ann", orgdomain.UserCreated{Name: "ann", Email: "ann@acme.test"}),
		by("bob", orgdomain.UserCreated{Name: "bob", Email: "bob@acme.test"}),
		by("ann", orgdomain.OrgCreated{Name: "acme"}),
		by("ann", orgdomain.TeamCreated{Org: "acme", Team: "web"}),
		by("ann", orgdomain.OrgCreated{Name: "other"}),
		by("ann", orgdomain.TeamCreated{Org: "other", Team: "web"}),
		by("ann", orgdomain.OrgMemberSet{Org: "acme", User: "bob", Role: orgdomain.Developer}),
		by("ann", orgdomain.OrgMemberSet{Org: "other", User: "bob", Role: orgdomain.Admin}),
		by("ann", orgdomain.TeamMemberAdded{Org: "acme", Team: "web", User: "bob"}),
		by("ann", orgdomain.TeamMemberAdded{Org: "other", Team: "web", User: "bob"}),
		by("ann", orgdomain.TeamAccessSet{Org: "acme", Team: "web", Package: "@acme/web", Permission: orgdomain.ReadOnly}),
		by("ann", orgdomain.TeamAccessSet{Org: "other", Team: "web", Package: "@other/web", Permission: orgdomain.ReadOnly}),
	}, more...)
}

// TestTeamsAndMembers: what each event changes, in its own organisation alone.
func TestTeamsAndMembers(t *testing.T) {
	t.Parallel()
	const members = `SELECT o.name || ' ' || u.name || ' ' || m.role FROM org_members m JOIN orgs o ON o.id = m.org_id JOIN users u ON u.id = m.user_id`
	const teams = `SELECT o.name || ':' || t.name || ' ' || coalesce((SELECT group_concat(name, '+') FROM
		(SELECT u.name FROM team_members m JOIN users u ON u.id = m.user_id WHERE m.team_id = t.id ORDER BY u.name)), '-') || ' ' ||
		coalesce((SELECT group_concat(a.package || '=' || a.permission) FROM team_access a WHERE a.team_id = t.id), '-')
		FROM teams t JOIN orgs o ON o.id = t.org_id`
	const theOther = "other:developers ann+bob -, other:web bob @other/web=read-only"
	for name, c := range map[string]struct {
		more           []eventlog.Event
		members, teams string
	}{
		"as they were": {
			nil,
			"acme ann owner, acme bob developer, other ann owner, other bob admin",
			"acme:developers ann+bob -, acme:web bob @acme/web=read-only, " + theOther,
		},
		"another role and another access": {
			[]eventlog.Event{
				by("ann", orgdomain.TeamMemberRemoved{Org: "acme", Team: "developers", User: "bob"}),
				by("ann", orgdomain.OrgMemberSet{Org: "acme", User: "bob", Role: orgdomain.Owner}),
				by("ann", orgdomain.TeamAccessSet{Org: "acme", Team: "web", Package: "@acme/web", Permission: orgdomain.ReadWrite}),
			},
			"acme ann owner, acme bob owner, other ann owner, other bob admin",
			"acme:developers ann -, acme:web bob @acme/web=read-write, " + theOther,
		},
		"a member who leaves": {
			[]eventlog.Event{by("ann", orgdomain.OrgMemberRemoved{Org: "acme", User: "bob"})},
			"acme ann owner, other ann owner, other bob admin",
			"acme:developers ann -, acme:web - @acme/web=read-only, " + theOther,
		},
		"a team that goes": {
			[]eventlog.Event{by("ann", orgdomain.TeamDeleted{Org: "acme", Team: "web"})},
			"acme ann owner, acme bob developer, other ann owner, other bob admin",
			"acme:developers ann+bob -, " + theOther,
		},
		"an access taken, and an organisation of nobody's": {
			[]eventlog.Event{
				by("ann", orgdomain.TeamAccessRemoved{Org: "acme", Team: "web", Package: "@acme/web"}),
				by(eventlog.HarnessActor, orgdomain.OrgCreated{Name: "empty"}),
			},
			"acme ann owner, acme bob developer, other ann owner, other bob admin",
			"acme:developers ann+bob -, acme:web bob -, empty:developers - -, " + theOther,
		},
	} {
		p, err := follow(t, people(c.more...)...)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := rows(t, p, members); got != c.members {
			t.Errorf("%s: the members are\n%s\nwant\n%s", name, got, c.members)
		}
		if got := rows(t, p, teams); got != c.teams {
			t.Errorf("%s: the teams are\n%s\nwant\n%s", name, got, c.teams)
		}
	}
}

func rows(t *testing.T, p *projection.Projection, query string) string {
	t.Helper()
	p.Bind(func() (time.Time, error) { return at(), nil })
	db, err := p.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found, err := db.QueryContext(t.Context(), query)
	if err != nil {
		t.Fatal(err)
	}
	defer found.Close() //nolint:errcheck // a test's
	var out []string
	for found.Next() {
		var s string
		if err := found.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := found.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return strings.Join(out, ", ")
}
