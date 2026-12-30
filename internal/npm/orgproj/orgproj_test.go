package orgproj_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/npmtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
)

// follow is npm once somebody did each, and the error of the last.
func follow(t *testing.T, events ...eventlog.Draft) (*npmtest.World, error) {
	t.Helper()
	w := npmtest.New(t)
	w.PackageMade(t, 1001, "@acme/web")
	w.PackageMade(t, 1002, "@other/web")
	for _, d := range events {
		if _, _, err := w.Do(d); err != nil {
			return w, err //nolint:wrapcheck // for the test to see
		}
	}
	return w, nil
}

func by(actor string, p eventlog.Payload) eventlog.Draft {
	return eventlog.Draft{Actor: actor, Payload: p}
}

// people are ann and bob, and two organisations with a team of one name.
func people(more ...eventlog.Draft) []eventlog.Draft {
	return append([]eventlog.Draft{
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
		more           []eventlog.Draft
		members, teams string
	}{
		"as they were": {
			nil,
			"acme ann owner, acme bob developer, other ann owner, other bob admin",
			"acme:developers ann+bob -, acme:web bob @acme/web=read-only, " + theOther,
		},
		"another role and another access": {
			[]eventlog.Draft{
				by("ann", orgdomain.TeamMemberRemoved{Org: "acme", Team: "developers", User: "bob"}),
				by("ann", orgdomain.OrgMemberSet{Org: "acme", User: "bob", Role: orgdomain.Owner}),
				by("ann", orgdomain.TeamAccessSet{Org: "acme", Team: "web", Package: "@acme/web", Permission: orgdomain.ReadWrite}),
			},
			"acme ann owner, acme bob owner, other ann owner, other bob admin",
			"acme:developers ann -, acme:web bob @acme/web=read-write, " + theOther,
		},
		"a member who leaves": {
			[]eventlog.Draft{by("ann", orgdomain.OrgMemberRemoved{Org: "acme", User: "bob"})},
			"acme ann owner, other ann owner, other bob admin",
			"acme:developers ann -, acme:web - @acme/web=read-only, " + theOther,
		},
		"a team that goes": {
			[]eventlog.Draft{by("ann", orgdomain.TeamDeleted{Org: "acme", Team: "web"})},
			"acme ann owner, acme bob developer, other ann owner, other bob admin",
			"acme:developers ann+bob -, " + theOther,
		},
		"an access taken, and an organisation of nobody's": {
			[]eventlog.Draft{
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

func rows(t *testing.T, w *npmtest.World, query string) string {
	t.Helper()
	db, err := w.State.Read(t.Context())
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
