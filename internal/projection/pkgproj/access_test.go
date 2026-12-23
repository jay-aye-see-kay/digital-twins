package pkgproj_test

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain/pkgtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	pusherApp = "pusher"
	pusherBot = pusherApp + orgdomain.BotSuffix
)

// accessWorld is the base world with a log that is asked, after every event,
// whether its domain and the projection agree on everybody's access, and on each
// package's versions and tags.
type accessWorld struct {
	*fixture

	pkgs *pkgdomain.Domain
	orgs *orgproj.Reader
}

func newAccessWorld(t *testing.T) *accessWorld {
	t.Helper()
	store, err := blob.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &accessWorld{}
	l, err := eventlog.Load(bytes.NewReader(world.BaseJSONL()), nil, func() []eventlog.Domain {
		org := orgdomain.New()
		pkgs := pkgdomain.New(org, store)
		if a.pkgs == nil { // the log's own; the rest are rehearsals'
			a.pkgs = pkgs
		}
		return []eventlog.Domain{org, prdomain.New(org), pkgs}
	})
	if err != nil {
		t.Fatal(err)
	}
	p := newProjection(t, store)
	if err := p.Rebuild(l.Events()); err != nil {
		t.Fatal(err)
	}
	l.Subscribe(p)
	events := l.Events()
	a.fixture = &fixture{t: t, log: l, store: store, proj: p, reader: pkgproj.NewReader(p), now: events[len(events)-1].At, owner: world.Owner}
	a.orgs = orgproj.NewReader(p)
	p.Bind(func() (time.Time, error) { return a.now, nil })
	return a
}

// do appends an event and checks that the two agree.
func (a *accessWorld) do(actor string, p eventlog.Payload) {
	a.t.Helper()
	ev := a.as(actor, p)
	a.checkAgreement(string(ev.Type()))
}

// refused is that an event is, with the error.
func (a *accessWorld) refused(actor string, p eventlog.Payload, want error) {
	a.t.Helper()
	if _, err := a.log.Append(eventlog.Draft{Actor: actor, At: a.now, Payload: p}); !errors.Is(err, want) {
		a.t.Errorf("%s %+v: %v, want %v", actor, p, err, want)
	}
}

func str(rows *sql.Rows) (string, error) {
	var s string
	return s, rows.Scan(&s) //nolint:wrapcheck // a test
}

func (a *accessWorld) query(query string) []string {
	a.t.Helper()
	db, err := a.proj.Read(a.t.Context())
	if err != nil {
		a.t.Fatal(err)
	}
	out, err := projection.QueryAll(a.t.Context(), db, str, query)
	if err != nil {
		a.t.Fatal(err)
	}
	return out
}

// names are the packages', deleted ones too, that the condition keeps.
func (a *accessWorld) names(where string) []pkgdomain.Name {
	a.t.Helper()
	rows := a.query(`SELECT DISTINCT p.type || ' ' || o.login || ' ' || p.name FROM packages p JOIN actors o ON o.id = p.owner_id` + where)
	out := make([]pkgdomain.Name, 0, len(rows))
	for _, s := range rows {
		f := strings.Fields(s)
		out = append(out, pkgdomain.Name{Kind: pkgdomain.Kind(f[0]), Owner: f[1], Name: f[2]})
	}
	return out
}

// checkAgreement is that the two have the same roles, versions and tags.
func (a *accessWorld) checkAgreement(when string) {
	a.t.Helper()
	got := a.query(`SELECT u.login || ' ' || p.type || ' ' || o.login || '/' || p.name || ' ' || r.role FROM package_roles r
		JOIN packages p ON p.id = r.package_id AND p.deleted_at IS NULL JOIN actors o ON o.id = p.owner_id JOIN actors u ON u.id = r.user_id`)
	for _, line := range a.query(`SELECT p.type || ' ' || o.login || '/' || p.name || ' ' || pv.name || char(10) ||
		COALESCE((SELECT group_concat(name, ' ') FROM (SELECT t.name FROM package_tags t WHERE t.version_id = pv.id ORDER BY t.name)), '')
		FROM package_versions pv JOIN packages p ON p.id = pv.package_id AND p.deleted_at IS NULL JOIN actors o ON o.id = p.owner_id WHERE pv.deleted_at IS NULL`) {
		version, tags, _ := strings.Cut(line, "\n")
		got = append(got, fmt.Sprintf("%s %q", version, strings.Fields(tags)))
	}
	var want []string
	users := a.query(`SELECT login FROM actors WHERE kind = 'User'`)
	for _, n := range a.names(` WHERE p.deleted_at IS NULL`) {
		for _, u := range users {
			if role := a.pkgs.RoleOf(u, n); role != pkgdomain.RoleNone {
				want = append(want, fmt.Sprintf("%s %s %s/%s %s", u, n.Kind, n.Owner, n.Name, role))
			}
		}
		for v, tags := range a.pkgs.VersionTags(n) {
			want = append(want, fmt.Sprintf("%s %s/%s %s %q", n.Kind, n.Owner, n.Name, v, tags))
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		a.t.Fatalf("after %s: the projection has\n%s\nthe domain\n%s", when, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	a.checkDeletes(when, users)
}

// checkDeletes is that the domain and Authorise agree on who may delete, and
// restore, each package there is or was.
func (a *accessWorld) checkDeletes(when string, users []string) {
	a.t.Helper()
	for _, n := range a.names("") {
		kind, name := n.Kind, n.String()
		for _, u := range users {
			for act, p := range map[pkgproj.Action]eventlog.Payload{
				pkgproj.Delete:         pkgdomain.PackageDeleted{Kind: kind, Package: name},
				pkgproj.RestorePackage: pkgdomain.PackageRestored{Kind: kind, Package: name},
			} {
				domain := a.pkgs.Check(eventlog.Event{Seq: 1 << 40, At: a.now, Actor: u, Payload: p})
				may := domain == nil || errors.Is(domain, pkgdomain.ErrDeclined)
				cred := orgproj.Credential{Viewer: orgproj.Viewer(u), OAuth: true, Scopes: []string{"delete:packages", "write:packages"}}
				if err := a.reader.Authorise(a.t.Context(), cred, pkgproj.ViaREST, act, n); (err == nil) != may {
					a.t.Fatalf("after %s: %s, %T of %s: %v, and the domain says %v", when, u, p, name, err, domain)
				}
			}
		}
	}
}

func mustName(t *testing.T, s string) pkgdomain.Name {
	t.Helper()
	kind := pkgdomain.Container
	if strings.HasPrefix(s, "@") {
		kind = pkgdomain.NPM
	}
	n, err := pkgdomain.ParseName(kind, s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// caller is a credential, and the installation its events would name.
type caller struct {
	name string
	cred orgproj.Credential
}

// callers are the base world's viewers, the users with every packages scope, and
// an App that has the packages permission: one installation's tokens, narrowed
// in some ways.
func (a *accessWorld) callers() []caller {
	a.t.Helper()
	var out []caller
	add := func(name, token string) {
		c, err := a.orgs.CredentialForToken(a.t.Context(), token)
		if err != nil {
			a.t.Fatal(err)
		}
		out = append(out, caller{name, c})
	}
	for _, v := range world.Viewers() {
		switch v.Login {
		case "":
			out = append(out, caller{name: "anonymous"})
		case world.AppBot:
			add("reader app", v.Token) // which has no packages permission
		default:
			a.as(v.Login, orgdomain.TokenIssued{Token: "packages-" + v.Login, Login: v.Login, Scopes: []string{"delete:packages", "write:packages"}})
			add(v.Login, "packages-"+v.Login)
		}
	}
	perms := map[string]string{"metadata": "read", "packages": "write"}
	a.as(world.Owner, orgdomain.AppRegistered{Slug: pusherApp, Name: "Pusher", Owner: world.Org, Permissions: perms})
	installed := a.as(world.Owner, orgdomain.AppInstalled{App: pusherApp, Org: world.Org, Selection: orgdomain.SelectionAll, Permissions: perms})
	for _, tok := range []orgdomain.TokenIssued{
		{Token: "app"},
		{Token: "app.read", Permissions: map[string]string{"packages": "read"}},
		{Token: "app.metadata", Permissions: map[string]string{"metadata": "read"}},
		{Token: "app.ops", Repositories: []string{"ops"}},
	} {
		tok.Login, tok.Installation = pusherBot, installed.Seq
		a.as(orgdomain.HarnessActor, tok)
		add(tok.Token, tok.Token)
	}
	return out
}

// can is what the caller may do with the package, in one word: a role, "-" for
// what can't be told from no package, or why else not.
func (a *accessWorld) can(c caller, via pkgproj.Via, name string) string {
	a.t.Helper()
	n := mustName(a.t, name)
	actions := []pkgproj.Action{pkgproj.Pull, pkgproj.Publish, pkgproj.Delete, pkgproj.Restore}
	words := make([]string, len(actions))
	for i, act := range actions {
		words[i] = verdict(a.t, a.reader.Authorise(a.t.Context(), c.cred, via, act, n))
	}
	switch s := strings.Join(words, "/"); s {
	case "ok/ok/ok/ok":
		return "admin"
	case "ok/ok/role/role":
		return "write"
	case "ok/role/role/role":
		return "read"
	case "-/-/-/-":
		return "-"
	default:
		return s
	}
}

func verdict(t *testing.T, err error) string {
	t.Helper()
	for _, v := range []struct {
		err  error
		word string
	}{
		{pkgproj.ErrNotFound, "-"},
		{pkgproj.ErrRole, "role"},
		{pkgproj.ErrAnonymous, "anon"},
		{pkgproj.ErrScope, "scope"},
		{pkgproj.ErrIntegration, "app"},
		{pkgdomain.ErrDeclined, "K5"},
	} {
		if errors.Is(err, v.err) {
			return v.word
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	return "ok"
}

// TestWhoMayDoWhat is the design's table (docs/packages.md#who-may-do-what):
// every viewer of the base world, and an App with the packages permission,
// against each kind of package. The repositories are acme/billing (private; dave
// writes, mia triages through a team, members read) and acme/api (public; alice
// and bob write, mia maintains, members read).
func TestWhoMayDoWhat(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	a := newAccessWorld(t)
	from := func(repo string) map[string]string {
		return map[string]string{v1.AnnotationSource: "https://github.com/" + repo}
	}
	set := func(name string, v pkgdomain.Visibility) pkgdomain.PackageVisibilityChanged {
		return pkgdomain.PackageVisibilityChanged{Kind: pkgdomain.Container, Package: name, Visibility: v}
	}
	for _, name := range []string{"acme/private", "acme/internal", "acme/public", "acme/granted"} {
		a.do(world.Owner, pkgtest.Image(name, "1", nil))
	}
	a.do(world.Owner, set("acme/internal", pkgdomain.Internal))
	a.do(world.Owner, set("acme/public", pkgdomain.Public))
	a.do(world.Owner, pkgtest.Image("acme/billed", "1", from(world.RepoBilling)))
	a.do(world.Owner, pkgtest.Image("acme/api", "1", from(world.RepoAPI)))
	a.do(world.Dana, pkgtest.Image("acme/danas", "1", nil))
	a.do(world.Owner, pkgdomain.PackageAccessGranted{Kind: pkgdomain.Container, Package: "acme/granted", User: world.Dana, Role: pkgdomain.RoleWrite})
	a.do(world.Owner, pkgdomain.PackageAccessGranted{Kind: pkgdomain.Container, Package: "acme/granted", Team: world.TeamEng, Role: pkgdomain.RoleRead})
	a.do(world.Owner, pkgdomain.PackageAccessGranted{Kind: pkgdomain.Container, Package: "acme/granted", Team: world.TeamSecurity, Role: pkgdomain.RoleAdmin})
	a.do(world.Frank, pkgtest.Image("frank/granted", "1", nil))
	a.do(world.Frank, pkgdomain.PackageAccessGranted{Kind: pkgdomain.Container, Package: "frank/granted", User: world.Erin, Role: pkgdomain.RoleRead})
	a.do(world.Frank, pkgtest.Image("frank/notes", "1", from(world.RepoNotes)))

	packages := []string{
		"acme/private", "acme/internal", "acme/public", "acme/billed", "acme/api", "acme/granted", "acme/danas",
		"frank/granted", "frank/notes",
	}
	const (
		noScope   = "app/app/app/app"
		appWrites = "ok/ok/app/app"
		appReads  = "ok/app/app/app"
		appOpen   = "K5/K5/app/app" // nothing says (K5)
		appNone   = "-/-/app/app"
	)
	want := map[string][]string{
		world.Owner: {"admin", "admin", "admin", "admin", "admin", "admin", "admin", "-", "-"},
		world.Alice: {"-", "read", "read", "read", "write", "read", "-", "-", "write"},
		world.Bob:   {"-", "read", "read", "read", "write", "read", "-", "-", "-"},
		world.Dana:  {"-", "read", "read", "read", "read", "write", "admin", "-", "-"},
		world.Mia:   {"-", "read", "read", "read", "write", "admin", "-", "-", "-"},
		world.Tom:   {"-", "read", "read", "read", "read", "-", "-", "-", "-"},
		world.Carol: {"-", "-", "read", "-", "-", "-", "-", "-", "-"},
		world.Dave:  {"-", "-", "read", "write", "-", "-", "-", "-", "-"},
		world.Erin:  {"-", "-", "read", "-", "-", "-", "-", "read", "-"},
		world.Frank: {"-", "-", "read", "-", "-", "-", "-", "admin", "admin"},
		"anonymous": {"-/anon/anon/anon", "-/anon/anon/anon", "ok/anon/anon/anon", "-/anon/anon/anon", "-/anon/anon/anon", "-/anon/anon/anon", "-/anon/anon/anon", "-/anon/anon/anon", "-/anon/anon/anon"},

		"reader app":   slices.Repeat([]string{noScope}, 9),
		"app.metadata": slices.Repeat([]string{noScope}, 9),
		"app":          {appOpen, appOpen, "ok/K5/app/app", appWrites, appWrites, appOpen, appOpen, appNone, appNone},
		"app.read":     {"K5/app/app/app", "K5/app/app/app", appReads, appReads, appReads, "K5/app/app/app", "K5/app/app/app", "-/app/app/app", "-/app/app/app"},
		"app.ops":      {appOpen, appOpen, "ok/K5/app/app", appNone, appNone, appOpen, appOpen, appNone, appNone},
	}
	callers := a.callers()
	a.checkAgreement("the tokens")
	if len(callers) != len(want) {
		t.Errorf("%d callers, and %d rows", len(callers), len(want))
	}
	for _, c := range callers {
		for i, name := range packages {
			if got := a.can(c, pkgproj.ViaRegistry, name); got != want[c.name][i] {
				t.Errorf("%s on %s: %q, want %q", c.name, name, got, want[c.name][i])
			}
			a.checkReads(c, name)
			a.checkPublish(c, name)
		}
		for _, name := range []string{"acme/new", "frank/new", "nobody/new"} {
			a.checkPublish(c, name)
		}
		a.checkREST(c)
	}
	a.checkReplay()
}

// checkReads is that the reads give the package exactly when a pull is allowed.
func (a *accessWorld) checkReads(c caller, name string) {
	a.t.Helper()
	n, ctx := mustName(a.t, name), orgproj.WithCredential(a.t.Context(), c.cred)
	may := verdict(a.t, a.reader.Authorise(a.t.Context(), c.cred, pkgproj.ViaRegistry, pkgproj.Pull, n))
	_, pkg := a.reader.Package(ctx, c.cred.Viewer, n)
	_, versions := a.reader.Versions(ctx, c.cred.Viewer, n, projection.PageArgs{Size: 1})
	_, tag := a.reader.VersionByTag(ctx, c.cred.Viewer, n, "1")
	_, _, tags := a.reader.Tags(ctx, c.cred.Viewer, n, "", 1)
	for what, err := range map[string]error{"package": pkg, "versions": versions, "tag": tag, "tags": tags} {
		if got := verdict(a.t, err); got != may {
			a.t.Errorf("%s on %s: a pull is %q, and reading its %s %q", c.name, name, may, what, got)
		}
	}
}

// checkPublish is that the domain takes a push from whom Authorise allows, but
// for what a token was narrowed to, which only Authorise knows.
func (a *accessWorld) checkPublish(c caller, name string) {
	a.t.Helper()
	if c.cred.Viewer == "" || strings.HasPrefix(c.name, "app.") {
		return
	}
	ev := eventlog.Event{Seq: 1 << 40, At: a.now, Actor: string(c.cred.Viewer), Payload: pkgtest.Image(name, "2", nil)}
	if g := c.cred.Installation; g != nil {
		ev.Installation = g.Installation
	}
	domain := a.pkgs.Check(ev)
	err := a.reader.Authorise(a.t.Context(), c.cred, pkgproj.ViaRegistry, pkgproj.Publish, mustName(a.t, name))
	if (err == nil) != (domain == nil) || errors.Is(err, pkgdomain.ErrDeclined) != errors.Is(domain, pkgdomain.ErrDeclined) {
		a.t.Errorf("%s publishes %s: %v, and the domain says %v", c.name, name, err, domain)
	}
}

// checkREST is that REST answers a user as the registry does, and nobody else.
func (a *accessWorld) checkREST(c caller) {
	a.t.Helper()
	got, want := a.can(c, pkgproj.ViaREST, "acme/public"), a.can(c, pkgproj.ViaRegistry, "acme/public")
	switch {
	case c.cred.Viewer == "":
		want = "anon/anon/anon/anon"
	case c.cred.Installation != nil:
		want = "app/app/app/app"
	}
	if got != want {
		a.t.Errorf("%s on acme/public over REST: %q, want %q", c.name, got, want)
	}
}

// TestScopes is what each packages scope of a classic token lets the package's
// own administrator do.
func TestScopes(t *testing.T) {
	t.Parallel()
	a := newAccessWorld(t)
	a.do(world.Owner, pkgtest.Image("acme/web", "1", nil))
	for scopes, want := range map[string]string{
		"":                               "scope/scope/scope/scope",
		"repo":                           "scope/scope/scope/scope",
		"read:packages":                  "ok/scope/scope/scope",
		"write:packages":                 "ok/ok/scope/ok",
		"delete:packages":                "scope/scope/scope/scope",
		"delete:packages read:packages":  "ok/scope/ok/scope",
		"delete:packages write:packages": "admin",
	} {
		cred := orgproj.Credential{Viewer: world.Owner, OAuth: true, Scopes: strings.Fields(scopes)}
		c := caller{name: scopes, cred: cred}
		if got := a.can(c, pkgproj.ViaRegistry, "acme/web"); got != want {
			t.Errorf("%q: %q, want %q", scopes, got, want)
		}
		a.checkReads(c, "acme/web")
		_, err := a.reader.Packages(orgproj.WithCredential(t.Context(), cred), world.Owner, world.Org, pkgproj.PackageQuery{Page: projection.PageArgs{Size: 1}})
		if pull := strings.Contains(scopes, "read:") || strings.Contains(scopes, "write:"); (err == nil) != pull {
			t.Errorf("%q lists: %v", scopes, err)
		}
	}
	// A viewer with no credential told is refused, not taken at their word.
	if err := a.reader.Authorise(t.Context(), orgproj.Credential{Viewer: world.Owner}, pkgproj.ViaREST, pkgproj.Pull, mustName(t, "acme/web")); !errors.Is(err, pkgproj.ErrScope) {
		t.Errorf("a login alone: %v", err)
	}
	jwt := orgproj.Credential{Viewer: world.AppBot, App: world.App}
	if err := a.reader.Authorise(t.Context(), jwt, pkgproj.ViaRegistry, pkgproj.Pull, mustName(t, "acme/web")); !errors.Is(err, pkgproj.ErrIntegration) {
		t.Errorf("an App's JWT: %v", err)
	}
	if _, err := a.reader.Package(t.Context(), pusherBot, mustName(t, "acme/web")); !errors.Is(err, pkgproj.ErrIntegration) {
		t.Errorf("a bot by its login: %v", err)
	}
}

// TestAccessMoves is a package's access as its settings, its repository and its
// organisation change, each event leaving the domain and the projection agreed.
func TestAccessMoves(t *testing.T) { //nolint:funlen // one story, each step from the last
	t.Parallel()
	a := newAccessWorld(t)
	const web = "acme/web"
	kind := pkgdomain.Container
	role := func(when, login string, want pkgdomain.Role) {
		t.Helper()
		if got := a.pkgs.RoleOf(login, mustName(t, web)); got != want {
			t.Errorf("%s: %s has %q, want %q", when, login, got, want)
		}
	}
	grant := func(user string, r pkgdomain.Role) pkgdomain.PackageAccessGranted {
		return pkgdomain.PackageAccessGranted{Kind: kind, Package: web, User: user, Role: r}
	}
	inherit := func(on bool) pkgdomain.PackageInheritanceChanged {
		return pkgdomain.PackageInheritanceChanged{Kind: kind, Package: web, Inherits: on}
	}
	source := func(repo string, layer string) pkgdomain.ContainerManifestPushed {
		return pkgtest.Image(web, "", map[string]string{v1.AnnotationSource: "https://github.com/" + repo}, []byte(layer))
	}

	// Alice's first publish, linked, gives billing's people their access, and
	// she stays its administrator (K4).
	a.refused(world.Alice, source(world.RepoBilling, "1"), pkgdomain.ErrDeclined) // she only reads it (K1)
	a.do(world.Owner, orgdomain.CollaboratorAdded{Repo: world.RepoBilling, User: world.Alice, Permission: orgdomain.Write})
	a.do(world.Alice, source(world.RepoBilling, "1"))
	role("inherited", world.Alice, pkgdomain.RoleAdmin)
	role("inherited", world.Dave, pkgdomain.RoleWrite)
	role("inherited", world.Tom, pkgdomain.RoleRead)
	a.refused(world.Alice, grant(world.Tom, pkgdomain.RoleWrite), eventlog.ErrNotAllowed)
	a.refused(world.Dave, inherit(false), eventlog.ErrNotAllowed)
	a.do(world.Dave, pkgtest.Image(web, "2", nil, []byte("dave's"))) // an outside collaborator writes

	a.do(world.Alice, inherit(false))
	role("inheriting no more", world.Dave, pkgdomain.RoleNone)
	a.refused(world.Alice, inherit(false), eventlog.ErrInvalid)
	a.refused(world.Alice, grant(world.Dave, pkgdomain.RoleRead), eventlog.ErrNotAllowed) // no member
	a.do(world.Alice, grant(world.Tom, pkgdomain.RoleRead))
	a.refused(world.Alice, grant(world.Tom, pkgdomain.RoleRead), eventlog.ErrExists)
	a.do(world.Alice, grant(world.Tom, pkgdomain.RoleAdmin))
	role("granted", world.Tom, pkgdomain.RoleAdmin)
	a.do(world.Tom, inherit(true))
	role("overwritten", world.Tom, pkgdomain.RoleRead)
	a.do(world.Alice, inherit(false))
	role("and gone", world.Tom, pkgdomain.RoleNone)

	// Teams, and leaving them.
	team := pkgdomain.PackageAccessGranted{Kind: kind, Package: web, Team: world.TeamEng, Role: pkgdomain.RoleWrite}
	a.do(world.Alice, team)
	role("through a child team", world.Mia, pkgdomain.RoleWrite)
	a.do(world.Owner, orgdomain.TeamMemberRemoved{Org: world.Org, Team: world.TeamPlatform, Member: world.Mia})
	role("out of the team", world.Mia, pkgdomain.RoleNone)
	a.do(world.Alice, pkgdomain.PackageAccessRemoved{Kind: kind, Package: web, Team: world.TeamEng})
	role("the team's grant removed", world.Bob, pkgdomain.RoleNone)
	a.refused(world.Alice, pkgdomain.PackageAccessRemoved{Kind: kind, Package: web, Team: world.TeamEng}, eventlog.ErrReference)

	// Linked in its settings, it keeps the access it has.
	a.do(world.Alice, grant(world.Bob, pkgdomain.RoleRead))
	a.do(world.Alice, pkgdomain.PackageUnlinked{Kind: kind, Package: web})
	a.refused(world.Alice, inherit(true), eventlog.ErrReference)
	a.do(world.Alice, pkgdomain.PackageLinked{Kind: kind, Package: web, Repo: world.RepoBilling})
	role("linked later", world.Dave, pkgdomain.RoleNone)
	role("linked later", world.Bob, pkgdomain.RoleRead)
	a.do(world.Alice, inherit(true))
	role("told to inherit", world.Dave, pkgdomain.RoleWrite)
	a.do(world.Owner, orgdomain.RepoDeleted{Repo: world.RepoBilling})
	role("its repository deleted", world.Dave, pkgdomain.RoleNone)

	// Who leaves the organisation loses what only a member may have.
	a.do(world.Alice, grant(world.Bob, pkgdomain.RoleWrite))
	a.do(world.Owner, orgdomain.MemberRemoved{Org: world.Org, Member: world.Bob})
	a.do(world.Owner, orgdomain.MemberRemoved{Org: world.Org, Member: world.Alice})
	role("a member no more", world.Bob, pkgdomain.RoleNone)
	role("a member no more", world.Alice, pkgdomain.RoleNone)

	// Public, anybody may be given a role.
	a.do(world.Owner, pkgdomain.PackageVisibilityChanged{Kind: kind, Package: web, Visibility: pkgdomain.Public})
	a.refused(world.Owner, pkgdomain.PackageVisibilityChanged{Kind: kind, Package: web, Visibility: pkgdomain.Private}, eventlog.ErrNotAllowed)
	a.do(world.Owner, grant(world.Erin, pkgdomain.RoleWrite))
	role("public", world.Erin, pkgdomain.RoleWrite)
	role("public", world.Alice, pkgdomain.RoleRead)
	role("public", "", pkgdomain.RoleRead)
	a.checkReplay()
}

// TestOrgPackageSettings is what an organisation's settings do to new packages.
func TestOrgPackageSettings(t *testing.T) { //nolint:funlen // one story, each step from the last
	t.Parallel()
	a := newAccessWorld(t)
	kind, no, yes := pkgdomain.Container, false, true
	source := map[string]string{v1.AnnotationSource: "https://github.com/" + world.RepoAPI}
	settings := func(p pkgdomain.OrgPackageSettingsChanged) pkgdomain.OrgPackageSettingsChanged {
		p.Org = world.Org
		return p
	}
	push := func(name string) pkgdomain.ContainerManifestPushed { return pkgtest.Image(name, "", source) }
	visibility := func(name string, v pkgdomain.Visibility) pkgdomain.PackageVisibilityChanged {
		return pkgdomain.PackageVisibilityChanged{Kind: kind, Package: name, Visibility: v}
	}
	may := func(login, name string) string {
		cred := orgproj.Credential{Viewer: orgproj.Viewer(login), OAuth: true, Scopes: []string{"write:packages"}}
		return verdict(t, a.reader.Authorise(t.Context(), cred, pkgproj.ViaRegistry, pkgproj.Publish, mustName(t, name)))
	}

	a.refused(world.Bob, settings(pkgdomain.OrgPackageSettingsChanged{InheritAccess: &no}), eventlog.ErrNotAllowed)
	a.refused(world.Owner, settings(pkgdomain.OrgPackageSettingsChanged{}), eventlog.ErrInvalid)
	a.refused(world.Frank, pkgdomain.OrgPackageSettingsChanged{Org: world.Frank, InheritAccess: &no}, eventlog.ErrReference)

	a.do(world.Owner, settings(pkgdomain.OrgPackageSettingsChanged{InheritAccess: &no}))
	a.do(world.Bob, push("acme/one"))
	if p := a.pkg("one"); p.RepoID == nil || p.Inherits || a.pkgs.RoleOf(world.Mia, p.FullName()) != pkgdomain.RoleNone {
		t.Errorf("inheriting is off: %+v", p)
	}
	a.do(world.Owner, settings(pkgdomain.OrgPackageSettingsChanged{InheritAccess: &yes, PublicPackages: &no}))
	a.do(world.Bob, push("acme/two"))
	if p := a.pkg("two"); !p.Inherits || a.pkgs.RoleOf(world.Mia, p.FullName()) != pkgdomain.RoleWrite {
		t.Errorf("inheriting is on: %+v", p)
	}
	a.refused(world.Bob, visibility("acme/two", pkgdomain.Public), pkgdomain.ErrDeclined) // K22
	a.do(world.Bob, visibility("acme/two", pkgdomain.Internal))
	a.do(world.Owner, visibility("acme/two", pkgdomain.Public))

	a.do(world.Owner, settings(pkgdomain.OrgPackageSettingsChanged{PrivatePackages: &no}))
	a.refused(world.Bob, push("acme/three"), pkgdomain.ErrDeclined) // K21
	if got := may(world.Bob, "acme/three"); got != "K5" {
		t.Errorf("a member, where only internal ones may be published: %q", got)
	}
	a.do(world.Owner, settings(pkgdomain.OrgPackageSettingsChanged{InternalPackages: &no}))
	a.refused(world.Bob, push("acme/three"), eventlog.ErrNotAllowed)
	for who, want := range map[string]string{world.Bob: "-", world.Dave: "-", world.Erin: "-", world.Carol: "-", world.Owner: "ok"} {
		if got := may(who, "acme/three"); got != want {
			t.Errorf("%s, where members may publish nothing: %q, want %q", who, got, want)
		}
	}
	a.do(world.Bob, push("acme/one")) // the ones that are there stay his

	// A label on a later publish links the package, and leaves the access its
	// people were given.
	a.do(world.Owner, pkgtest.Image("acme/four", "", nil))
	a.do(world.Owner, pkgdomain.PackageAccessGranted{Kind: kind, Package: "acme/four", User: world.Dana, Role: pkgdomain.RoleRead})
	a.do(world.Owner, push("acme/four"))
	if p := a.pkg("four"); p.RepoID == nil || p.Inherits || a.pkgs.RoleOf(world.Dana, p.FullName()) != pkgdomain.RoleRead {
		t.Errorf("linked after a grant: %+v", p)
	}
	a.checkReplay()
}
