package orgdomain_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/npmtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

const (
	harness = write.HarnessActor

	owner, admin, dev = "olga", "adam", "dana"
	eve               = "eve" // who is in no organisation
	acme, web         = "acme", "@acme/web"
)

func start() time.Time { return npmtest.Start() }

// step is a write of somebody's.
type step struct {
	actor string
	p     write.Payload
}

// tell has each step be taken, one by one, and is the last one's refusal.
func tell(t *testing.T, d *npmtest.World, steps ...step) error {
	t.Helper()
	for i, s := range steps {
		if err := d.Tell(s.actor, s.p); err != nil {
			if i < len(steps)-1 {
				t.Fatalf("%s by %s: %v", s.p.WriteType(), s.actor, err)
			}
			return err //nolint:wrapcheck // for the test to see
		}
	}
	return nil
}

func signUp(name string) step {
	return step{name, orgdomain.UserCreated{Name: name, Email: name + "@acme.test"}}
}

// world is acme, with one of each role and the team web, which has olga in it and a
// package; and empty, which the harness made.
func world(t *testing.T) *npmtest.World {
	t.Helper()
	d := npmtest.New(t)
	d.PackageMade(t, 1001, "@acme/web")
	d.PackageMade(t, 1002, "@acme/docs")
	d.PackageMade(t, 1003, "loose")
	if err := tell(
		t, d, signUp(owner), signUp(admin), signUp(dev), signUp(eve),
		step{owner, orgdomain.OrgCreated{Name: acme}},
		step{owner, orgdomain.OrgMemberSet{Org: acme, User: admin, Role: orgdomain.Admin}},
		step{owner, orgdomain.OrgMemberSet{Org: acme, User: dev, Role: orgdomain.Developer}},
		step{admin, orgdomain.TeamCreated{Org: acme, Team: "web"}},
		step{admin, orgdomain.TeamMemberAdded{Org: acme, Team: "web", User: owner}},
		step{admin, orgdomain.TeamAccessSet{Org: acme, Team: "web", Package: web, Permission: orgdomain.ReadOnly}},
		step{harness, orgdomain.OrgCreated{Name: "empty"}},
		step{dev, granular("live", nil)},
		step{dev, granular("dead", nil)},
		step{dev, orgdomain.TokenRevoked{Token: "dead"}},
	); err != nil {
		t.Fatal(err)
	}
	return d
}

// granular is dana's token over @acme, changed.
func granular(token string, change func(*orgdomain.TokenIssued)) orgdomain.TokenIssued {
	p := orgdomain.TokenIssued{Token: token, User: dev, Kind: orgdomain.Granular, Name: "ci", Scopes: []string{"@acme"}, Access: orgdomain.ReadWrite}
	if change != nil {
		change(&p)
	}
	return p
}

// token is granular of a new token.
func token(change func(*orgdomain.TokenIssued)) step { return step{dev, granular("new", change)} }

func after(d time.Duration) *time.Time { return new(start().Add(d)) }

const day = 24 * time.Hour

type refusal struct {
	name string
	step
	want error
}

func peopleRefused() []refusal {
	user := func(name, email string) step { return step{harness, orgdomain.UserCreated{Name: name, Email: email}} }
	return []refusal{
		{"a name in capitals", user("Zoe", "z@x.test"), write.ErrInvalid},
		{"no name", user("", "z@x.test"), write.ErrInvalid},
		{"a name of two words", user("z oe", "z@x.test"), write.ErrInvalid},
		{"a name with a slash", user("z/oe", "z@x.test"), write.ErrInvalid},
		{"a name with a new line", user("zoe\n", "z@x.test"), write.ErrInvalid},
		{"a name that begins with a period", user(".zoe", "z@x.test"), write.ErrInvalid},
		{"a name of a trusted publisher", user("trust:1", "z@x.test"), write.ErrInvalid},
		{"a name too long", user(strings.Repeat("z", 214), "z@x.test"), write.ErrInvalid},
		{"the harness's name", user(harness, "z@x.test"), write.ErrInvalid},
		{"nobody's name", user(orgdomain.Anonymous, "z@x.test"), write.ErrInvalid},
		{"an address with no @", user("zoe", "zoe"), write.ErrInvalid},
		{"an address with no domain", user("zoe", "z@x"), write.ErrInvalid},
		{"an address too long", user("zoe", "z@"+strings.Repeat("x", 250)+".test"), write.ErrInvalid},
		{"signing up someone else", step{eve, orgdomain.UserCreated{Name: "zoe", Email: "z@x.test"}}, write.ErrNotAllowed},
		{"a user there is", user(dev, "z@x.test"), write.ErrExists},
		{"a user with an organisation's scope", user(acme, "z@x.test"), write.ErrExists},

		{"an organisation in capitals", step{eve, orgdomain.OrgCreated{Name: "Acme"}}, write.ErrInvalid},
		{"an organisation called twin", step{eve, orgdomain.OrgCreated{Name: harness}}, write.ErrInvalid},
		{"an organisation with a user's scope", step{eve, orgdomain.OrgCreated{Name: dev}}, write.ErrExists},
		{"an organisation there is", step{eve, orgdomain.OrgCreated{Name: acme}}, write.ErrExists},
		{"an organisation by nobody", step{"zoe", orgdomain.OrgCreated{Name: "zoes"}}, write.ErrReference},
		{"an organisation by one who isn't signed in", step{orgdomain.Anonymous, orgdomain.OrgCreated{Name: "zoes"}}, write.ErrReference},
	}
}

func membersRefused() []refusal {
	set := func(actor, org, user string, role orgdomain.Role) step {
		return step{actor, orgdomain.OrgMemberSet{Org: org, User: user, Role: role}}
	}
	return []refusal{
		{"npm's website's word for a developer", set(owner, acme, eve, "member"), write.ErrInvalid},
		{"no role", set(owner, acme, eve, ""), write.ErrInvalid},
		{"into an organisation there isn't", set(owner, "none", eve, orgdomain.Admin), write.ErrReference},
		{"of nobody", set(owner, acme, "zoe", orgdomain.Admin), write.ErrReference},
		{"by an admin", set(admin, acme, eve, orgdomain.Developer), write.ErrNotAllowed},
		{"by a developer", set(dev, acme, dev, orgdomain.Owner), write.ErrNotAllowed},
		{"by a stranger", set(eve, acme, eve, orgdomain.Developer), write.ErrNotAllowed},
		{"by nobody", set("zoe", acme, eve, orgdomain.Developer), write.ErrReference},
		{"the last owner made less", set(owner, acme, owner, orgdomain.Admin), write.ErrInvalid},
		{"the last owner made less by the harness", set(harness, acme, owner, orgdomain.Developer), write.ErrInvalid},
		{"removing the last owner", step{owner, orgdomain.OrgMemberRemoved{Org: acme, User: owner}}, write.ErrInvalid},
		{"removing one who isn't in it", step{owner, orgdomain.OrgMemberRemoved{Org: acme, User: eve}}, write.ErrReference},
		{"removing from an organisation there isn't", step{owner, orgdomain.OrgMemberRemoved{Org: "none", User: eve}}, write.ErrReference},
		{"removing by an admin", step{admin, orgdomain.OrgMemberRemoved{Org: acme, User: dev}}, write.ErrNotAllowed},
		{"leaving", step{dev, orgdomain.OrgMemberRemoved{Org: acme, User: dev}}, write.ErrNotAllowed},
	}
}

func teamsRefused() []refusal {
	access := func(actor, team, pkg string, permission orgdomain.Permission) step {
		return step{actor, orgdomain.TeamAccessSet{Org: acme, Team: team, Package: pkg, Permission: permission}}
	}
	return []refusal{
		{"a team with a space", step{owner, orgdomain.TeamCreated{Org: acme, Team: "the web"}}, write.ErrInvalid},
		{"a team with punctuation", step{owner, orgdomain.TeamCreated{Org: acme, Team: "web-2"}}, write.ErrInvalid},
		{"a team there is", step{owner, orgdomain.TeamCreated{Org: acme, Team: "web"}}, write.ErrExists},
		{"a second developers", step{owner, orgdomain.TeamCreated{Org: acme, Team: orgdomain.Developers}}, write.ErrExists},
		{"a team by a developer", step{dev, orgdomain.TeamCreated{Org: acme, Team: "docs"}}, write.ErrNotAllowed},
		{"a team of nowhere", step{owner, orgdomain.TeamCreated{Org: "none", Team: "docs"}}, write.ErrReference},
		{"deleting the developers", step{owner, orgdomain.TeamDeleted{Org: acme, Team: orgdomain.Developers}}, write.ErrInvalid},
		{"deleting a team there isn't", step{owner, orgdomain.TeamDeleted{Org: acme, Team: "docs"}}, write.ErrReference},
		{"deleting by a developer", step{dev, orgdomain.TeamDeleted{Org: acme, Team: "web"}}, write.ErrNotAllowed},

		{"a stranger in a team", step{owner, orgdomain.TeamMemberAdded{Org: acme, Team: "web", User: eve}}, write.ErrReference},
		{"in a team there isn't", step{owner, orgdomain.TeamMemberAdded{Org: acme, Team: "docs", User: dev}}, write.ErrReference},
		{"in a team twice", step{owner, orgdomain.TeamMemberAdded{Org: acme, Team: "web", User: owner}}, write.ErrExists},
		{"in the developers already", step{owner, orgdomain.TeamMemberAdded{Org: acme, Team: orgdomain.Developers, User: dev}}, write.ErrExists},
		{"in a team by a developer", step{dev, orgdomain.TeamMemberAdded{Org: acme, Team: "web", User: dev}}, write.ErrNotAllowed},
		{"out of a team one isn't in", step{owner, orgdomain.TeamMemberRemoved{Org: acme, Team: "web", User: dev}}, write.ErrReference},
		{"out of a team there isn't", step{owner, orgdomain.TeamMemberRemoved{Org: acme, Team: "docs", User: dev}}, write.ErrReference},
		{"out of a team by a developer", step{dev, orgdomain.TeamMemberRemoved{Org: acme, Team: "web", User: owner}}, write.ErrNotAllowed},

		{"npm's own word for read-write", access(owner, "web", web, "write"), write.ErrInvalid},
		{"a token's permission", access(owner, "web", web, orgdomain.StageOnly), write.ErrInvalid},
		{"access to no name", access(owner, "web", "@acme", orgdomain.ReadOnly), write.ErrInvalid},
		{"access to a package there isn't", access(owner, "web", "@acme/none", orgdomain.ReadOnly), write.ErrReference},
		{"access of a team there isn't", access(owner, "docs", web, orgdomain.ReadOnly), write.ErrReference},
		{"access by a developer", access(dev, "web", web, orgdomain.ReadOnly), write.ErrNotAllowed},
		{"access outside the scope", access(owner, "web", "loose", orgdomain.ReadOnly), orgdomain.ErrNotImplemented},
		{"taking what a team hasn't", step{owner, orgdomain.TeamAccessRemoved{Org: acme, Team: "web", Package: "@acme/docs"}}, write.ErrReference},
		{"taking from a team there isn't", step{owner, orgdomain.TeamAccessRemoved{Org: acme, Team: "docs", Package: web}}, write.ErrReference},
		{"taking by a developer", step{dev, orgdomain.TeamAccessRemoved{Org: acme, Team: "web", Package: web}}, write.ErrNotAllowed},
	}
}

// many are names of packages.
func many(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("p%d", i)
	}
	return out
}

func tokensRefused() []refusal {
	return []refusal{
		{"a token of two words", step{dev, granular("a b", nil)}, write.ErrInvalid},
		{"a token too long", step{dev, granular(strings.Repeat("a", 256), nil)}, write.ErrInvalid},
		{"no kind", token(func(p *orgdomain.TokenIssued) { p.Kind = "" }), write.ErrInvalid},
		{"npm's old kind", token(func(p *orgdomain.TokenIssued) { p.Kind = "automation" }), write.ErrInvalid},
		{"a session that says what it may do", token(func(p *orgdomain.TokenIssued) { p.Kind = orgdomain.Session }), write.ErrInvalid},
		{"a session from an address", step{dev, orgdomain.TokenIssued{Token: "new", User: dev, Kind: orgdomain.Session, CIDR: []string{"10.0.0.0/8"}}}, write.ErrInvalid},
		{"no name", token(func(p *orgdomain.TokenIssued) { p.Name = " " }), write.ErrInvalid},
		{"a permission there isn't", token(func(p *orgdomain.TokenIssued) { p.Access = "write" }), write.ErrInvalid},
		{"staging organisations", token(func(p *orgdomain.TokenIssued) { p.Orgs, p.OrgAccess = []string{acme}, orgdomain.StageOnly }), write.ErrInvalid},
		{"nothing at all", token(func(p *orgdomain.TokenIssued) { p.Scopes, p.Access = nil, "" }), write.ErrInvalid},
		{"no access to what it names", token(func(p *orgdomain.TokenIssued) { p.Access = orgdomain.NoAccess }), write.ErrInvalid},
		{"access to nothing", token(func(p *orgdomain.TokenIssued) { p.Scopes = nil }), write.ErrInvalid},
		{"access to no organisation", token(func(p *orgdomain.TokenIssued) { p.OrgAccess = orgdomain.ReadOnly }), write.ErrInvalid},
		{"51 packages and scopes", token(func(p *orgdomain.TokenIssued) { p.Packages = many(50) }), write.ErrInvalid},
		{"51 organisations", token(func(p *orgdomain.TokenIssued) { p.Orgs = many(51) }), write.ErrInvalid},
		{"all packages and one", token(func(p *orgdomain.TokenIssued) { p.Packages = []string{"*", "web"} }), write.ErrInvalid},
		{"no package's name", token(func(p *orgdomain.TokenIssued) { p.Packages = []string{"Web"} }), write.ErrInvalid},
		{"a package twice", token(func(p *orgdomain.TokenIssued) { p.Packages = []string{"web", "web"} }), write.ErrInvalid},
		{"a scope twice, once with its @", token(func(p *orgdomain.TokenIssued) { p.Scopes = []string{"@acme", "acme"} }), write.ErrInvalid},
		{"nobody's scope", token(func(p *orgdomain.TokenIssued) { p.Scopes = []string{"@none"} }), write.ErrReference},
		{"an organisation there isn't", token(func(p *orgdomain.TokenIssued) { p.Orgs = []string{"none"} }), write.ErrReference},
		{"an organisation the user isn't in", step{eve, orgdomain.TokenIssued{Token: "new", User: eve, Kind: orgdomain.Granular, Name: "n", Orgs: []string{acme}}}, write.ErrReference},
		{"an address and no range", token(func(p *orgdomain.TokenIssued) { p.CIDR = []string{"10.0.0.1"} }), write.ErrInvalid},
		{"a range of IPv6", token(func(p *orgdomain.TokenIssued) { p.CIDR = []string{"::/0"} }), write.ErrInvalid},

		{"dead when made", token(func(p *orgdomain.TokenIssued) { p.ExpiresAt = after(0) }), write.ErrInvalid},
		{"a session dead when made", step{dev, orgdomain.TokenIssued{Token: "new", User: dev, Kind: orgdomain.Session, ExpiresAt: after(0)}}, write.ErrInvalid},
		{"less than a day", token(func(p *orgdomain.TokenIssued) { p.ExpiresAt = after(day - time.Second) }), write.ErrInvalid},
		{"a part of a second", token(func(p *orgdomain.TokenIssued) { p.ExpiresAt = after(2*day + time.Millisecond) }), write.ErrInvalid},
		{"over 90 days with write", token(func(p *orgdomain.TokenIssued) { p.ExpiresAt = after(90*day + time.Second) }), write.ErrInvalid},
		{"over 90 days to stage", token(func(p *orgdomain.TokenIssued) { p.Access, p.ExpiresAt = orgdomain.StageOnly, after(91*day) }), write.ErrInvalid},
		{"over 90 days to manage", token(func(p *orgdomain.TokenIssued) {
			p.Access, p.Orgs, p.OrgAccess, p.ExpiresAt = orgdomain.ReadOnly, []string{acme}, orgdomain.ReadWrite, after(91*day)
		}), write.ErrInvalid},
		{"the year 10000, in UTC", token(func(p *orgdomain.TokenIssued) {
			p.Access, p.ExpiresAt = orgdomain.ReadOnly, new(time.Date(9999, 12, 31, 23, 59, 59, 0, time.FixedZone("", -12*60*60)))
		}), write.ErrInvalid},

		{"for someone else", step{eve, granular("new", nil)}, write.ErrNotAllowed},
		{"for nobody", step{harness, granular("new", func(p *orgdomain.TokenIssued) { p.User = "zoe" })}, write.ErrReference},
		{"a token in use", step{dev, granular("live", nil)}, write.ErrExists},
		{"a token used before", step{dev, granular("dead", nil)}, write.ErrExists},
		{"revoking what there isn't", step{dev, orgdomain.TokenRevoked{Token: "none"}}, write.ErrReference},
		{"revoking twice", step{dev, orgdomain.TokenRevoked{Token: "dead"}}, write.ErrInvalid},
		{"revoking someone else's", step{owner, orgdomain.TokenRevoked{Token: "live"}}, write.ErrNotAllowed},
	}
}

func TestRefusals(t *testing.T) {
	t.Parallel()
	for about, table := range map[string][]refusal{"people": peopleRefused(), "members": membersRefused(), "teams": teamsRefused(), "tokens": tokensRefused()} {
		for _, c := range table {
			if err := tell(t, world(t), c.step); !errors.Is(err, c.want) {
				t.Errorf("%s, %s: %v, want %v", about, c.name, err, c.want)
			}
		}
	}
}

// TestAllowed has what is on the other side of a refusal.
func TestAllowed(t *testing.T) {
	t.Parallel()
	for name, steps := range map[string][]step{
		"names npm has": {signUp("npm-cli-ops"), signUp("a_b.c"), signUp("9"), signUp(strings.Repeat("z", 211))},
		"the harness, for somebody": {
			{harness, orgdomain.UserCreated{Name: "zoe", Email: "z@x.test"}},
			{harness, orgdomain.OrgMemberSet{Org: "empty", User: "zoe", Role: orgdomain.Developer}},
			{harness, orgdomain.OrgMemberRemoved{Org: "empty", User: "zoe"}},
			{harness, granular("new", nil)},
			{harness, orgdomain.TokenRevoked{Token: "new"}},
		},
		"an owner leaves once there is another": {
			{owner, orgdomain.OrgMemberSet{Org: acme, User: eve, Role: orgdomain.Owner}},
			{owner, orgdomain.OrgMemberRemoved{Org: acme, User: owner}},
			{eve, orgdomain.TeamMemberAdded{Org: acme, Team: "web", User: eve}},
		},
		"the same role again": {{owner, orgdomain.OrgMemberSet{Org: acme, User: owner, Role: orgdomain.Owner}}},
		"a member who left and came back is a developer, and in no other team": {
			{owner, orgdomain.TeamMemberAdded{Org: acme, Team: "web", User: dev}},
			{owner, orgdomain.OrgMemberRemoved{Org: acme, User: dev}},
			{owner, orgdomain.OrgMemberSet{Org: acme, User: dev, Role: orgdomain.Developer}},
			{admin, orgdomain.TeamMemberRemoved{Org: acme, Team: orgdomain.Developers, User: dev}},
			{admin, orgdomain.TeamMemberAdded{Org: acme, Team: "web", User: dev}},
		},
		"another role puts nobody back among the developers": {
			{admin, orgdomain.TeamMemberRemoved{Org: acme, Team: orgdomain.Developers, User: dev}},
			{owner, orgdomain.OrgMemberSet{Org: acme, User: dev, Role: orgdomain.Admin}},
			{dev, orgdomain.TeamMemberAdded{Org: acme, Team: orgdomain.Developers, User: dev}},
		},
		"a team made again has nobody and no access": {
			{admin, orgdomain.TeamAccessSet{Org: acme, Team: "web", Package: web, Permission: orgdomain.ReadWrite}},
			{admin, orgdomain.TeamDeleted{Org: acme, Team: "web"}},
			{admin, orgdomain.TeamCreated{Org: acme, Team: "web"}},
			{admin, orgdomain.TeamMemberAdded{Org: acme, Team: "web", User: owner}},
			{admin, orgdomain.TeamAccessSet{Org: acme, Team: "web", Package: web, Permission: orgdomain.ReadWrite}},
			{admin, orgdomain.TeamAccessRemoved{Org: acme, Team: "web", Package: web}},
		},
		"tokens at the edges": {
			{dev, granular("a", func(p *orgdomain.TokenIssued) { p.ExpiresAt = after(day) })},
			{dev, granular("b", func(p *orgdomain.TokenIssued) { p.ExpiresAt = after(90 * day) })},
			{dev, granular("c", func(p *orgdomain.TokenIssued) { p.Access, p.ExpiresAt = orgdomain.ReadOnly, after(9000*day) })},
			{dev, granular("d", func(p *orgdomain.TokenIssued) { p.Packages = many(49) })},
			{dev, granular("e", func(p *orgdomain.TokenIssued) { p.Scopes, p.Packages = nil, []string{"*"} })},
			{dev, granular("f", func(p *orgdomain.TokenIssued) { p.Scopes = []string{"acme", "@eve"} })},
			{dev, granular("g", func(p *orgdomain.TokenIssued) { p.Access, p.Orgs = orgdomain.NoAccess, []string{acme} })},
			{dev, granular("h", func(p *orgdomain.TokenIssued) { p.CIDR = []string{"10.0.0.1/8", "0.0.0.0/0"} })},
			{dev, orgdomain.TokenIssued{Token: "i", User: dev, Kind: orgdomain.Session, ExpiresAt: after(time.Second)}},
		},
		// What npm makes: told here in pieces, as a whole one in this file would be
		// taken for somebody's (docs/npm.md, "Tokens").
		"tokens of npm's own shapes": {
			{dev, granular("npm_"+strings.Repeat("aB3", 12), nil)},
			{dev, granular(strings.Repeat("0", 8)+strings.Repeat("-0000", 3)+"-"+strings.Repeat("0", 12), nil)},
		},
	} {
		if err := tell(t, world(t), steps...); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestEnds: when a token ends that doesn't say, by npm's description.
func TestEnds(t *testing.T) {
	t.Parallel()
	read := granular("t", func(p *orgdomain.TokenIssued) { p.Access = "" })
	if read.PackagesPermission() != orgdomain.ReadOnly || read.OrgsPermission() != orgdomain.NoAccess {
		t.Errorf("with a scope and no permission: %s, %s", read.PackagesPermission(), read.OrgsPermission())
	}
	manages := granular("t", func(p *orgdomain.TokenIssued) {
		p.Access, p.Orgs, p.OrgAccess = "", []string{acme}, orgdomain.ReadWrite
	})
	for _, c := range []struct {
		p    orgdomain.TokenIssued
		want *time.Time
	}{
		{granular("t", nil), after(7 * day)},
		{granular("t", func(p *orgdomain.TokenIssued) { p.Access = orgdomain.StageOnly }), after(7 * day)},
		{manages, after(7 * day)},
		{read, after(30 * day)},
		{granular("t", func(p *orgdomain.TokenIssued) { p.ExpiresAt = after(day) }), after(day)},
		{orgdomain.TokenIssued{Token: "t", User: dev, Kind: orgdomain.Session}, nil},
	} {
		if got, want := said(c.p.Ends(start())), said(c.want); got != want {
			t.Errorf("%+v ends %s, want %s", c.p, got, want)
		}
	}
}

func said(t *time.Time) string {
	if t == nil {
		return "never"
	}
	return t.Format(time.RFC3339)
}
