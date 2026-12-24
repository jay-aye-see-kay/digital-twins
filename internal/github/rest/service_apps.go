package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The App operations (card 081, docs/server.md#apps). Most take
// the App's JWT (apps_auth.go has decided who the App is before they run),
// GET /apps/{slug} takes anything, DELETE /installation/token an
// installation token, and GET /orgs/{org}/installations an owner's token.
// The installation body is captured (org-users 023); the App and token
// bodies are GitHub's description's, believed.

// installationTokenLife is how long an installation token lives: an hour
// (GitHub's docs, "Installation tokens expire one hour from the time you
// create them").
const installationTokenLife = time.Hour

// maxTokenRepos is how many repositories a token may be narrowed to (the
// docs: "Up to 500 repositories can be listed").
const maxTokenRepos = 500

// jwtApp is the App the request's JWT authenticated.
func (s *service) jwtApp(ctx context.Context) (orgproj.App, error) {
	c := auth.CredentialFrom(ctx)
	slug := c.App
	if c.Viewer == "" {
		// No credential: the edge's 401 (captured: org-apps 032).
		return orgproj.App{}, exchangeFrom(ctx).requireAuth("", restDocs)
	}
	if slug == "" {
		// The router only runs a JWT operation for a JWT or for no
		// credential (apps_auth.go).
		return orgproj.App{}, fmt.Errorf("%w: a JWT operation without a JWT", errUnmapped)
	}
	a, err := s.reader.AppBySlug(ctx, slug)
	if err != nil {
		return orgproj.App{}, fmt.Errorf("app: %w", err)
	}
	return a, nil
}

// unrenderableApp names an App appObj can't serve.
const unrenderableApp = "an App registered without its homepage or permissions"

func renderable(a orgproj.App) bool { return a.URL != nil && a.Permissions != nil }

// appObj is the integration body: the App as GitHub shows it. count is
// installations_count, sent only to the App itself (nil leaves it out).
func (s *service) appObj(x *exchange, a orgproj.App, count *int) (*obj, error) {
	if !renderable(a) {
		return nil, x.notImplemented(unrenderableApp)
	}
	perms := newObj()
	for _, name := range sortedKeys(a.Permissions) {
		perms.set(name, a.Permissions[name])
	}
	o := newObj().set("id", a.ID).set("slug", a.Slug).set("node_id", a.NodeID())
	if a.ClientID != "" { // a built-in App's isn't known (believed present on GitHub; card 147 captures it)
		o.set("client_id", a.ClientID)
	}
	o.set("owner", x.simpleUser(a.Owner)).set("name", a.Name).
		set("description", optString(a.Description)).set("external_url", *a.URL).
		set("html_url", webURL+"apps/"+a.Slug).
		set("created_at", timestamp(a.CreatedAt)).set("updated_at", timestamp(a.UpdatedAt)).
		set("permissions", perms).
		set("events", a.Events)
	if count != nil {
		o.set("installations_count", *count)
	}
	return o, nil
}

// installationObj is the installation body (captured: org-users 023). Its
// times are local to a user, as an invitation's (localTimestamp), and UTC
// with milliseconds to the App's JWT (captured: org-apps 003 and 004), which
// fits the zone being the viewer's: an App has no profile to set one.
func (s *service) installationObj(x *exchange, in orgproj.Installation) (*obj, error) {
	stamp := localTimestamp
	if x.cred.App != "" {
		stamp = utcMsTimestamp
	}
	created, err := stamp(in.CreatedAt)
	if err != nil {
		return nil, err
	}
	updated, err := stamp(in.UpdatedAt)
	if err != nil {
		return nil, err
	}
	var suspendedBy, suspendedAt any
	if sus := in.Suspension; sus != nil {
		suspendedBy = x.simpleUser(sus.By)
		if suspendedAt, err = stamp(sus.At); err != nil {
			return nil, err
		}
	}
	perms := newObj()
	for _, name := range sortedKeys(in.Permissions) {
		perms.set(name, in.Permissions[name])
	}
	id := strconv.FormatInt(in.ID, 10)
	return newObj().set("id", in.ID).set("client_id", in.ClientID).set("account", x.simpleUser(in.Account.Actor)).
		set("repository_selection", in.Selection).
		set("access_tokens_url", x.api+"/app/installations/"+id+"/access_tokens").
		set("repositories_url", x.api+"/installation/repositories").
		set("html_url", webURL+"organizations/"+in.Account.Login+"/settings/installations/"+id).
		set("app_id", in.AppID).set("app_slug", in.AppSlug).
		set("target_id", in.Account.ID).set("target_type", in.Account.Kind).
		set("permissions", perms).
		set("events", in.Events).
		set("created_at", created).set("updated_at", updated).
		set("single_file_name", nil). // documented constants: no single-file installation,
		set("has_multiple_single_files", false).
		set("single_file_paths", []string{}).
		set("suspended_by", suspendedBy).
		set("suspended_at", suspendedAt), nil
}

func (s *service) installation(x *exchange, in orgproj.Installation) (*oas.Installation, error) {
	o, err := s.installationObj(x, in)
	if err != nil {
		return nil, err
	}
	var out oas.Installation
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AppsGetAuthenticated is GET /app: the App its JWT names.
func (s *service) AppsGetAuthenticated(ctx context.Context) (oas.NilIntegration, error) {
	x := exchangeFrom(ctx)
	a, err := s.jwtApp(ctx)
	if err != nil {
		return oas.NilIntegration{}, err
	}
	ins, err := s.reader.AppInstallations(ctx, a.Slug)
	if err != nil {
		return oas.NilIntegration{}, fmt.Errorf("installations: %w", err)
	}
	n := len(ins)
	o, err := s.appObj(x, a, &n)
	if err != nil {
		return oas.NilIntegration{}, err
	}
	var out oas.Integration
	if err := decodeInto(o, &out); err != nil {
		return oas.NilIntegration{}, err
	}
	return oas.NewNilIntegration(out), nil
}

// AppsGetBySlug is GET /apps/{app_slug}: 404 for an App the caller may not
// see (orgproj.Reader.SeesApp).
func (s *service) AppsGetBySlug(ctx context.Context, params oas.AppsGetBySlugParams) (oas.AppsGetBySlugRes, error) {
	x, c := exchangeFrom(ctx), auth.CredentialFrom(ctx)
	if x.strayJWT {
		err := x.fail(http.StatusUnauthorized, "Bad credentials")
		x.problem.docs, x.problem.unversioned = restDocs, true
		return nil, err
	}
	a, err := s.reader.AppBySlug(ctx, params.AppSlug)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	sees, err := s.reader.SeesApp(ctx, c.Viewer, a)
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	if !sees {
		return nil, x.notFound()
	}
	o, err := s.appObj(x, a, nil)
	if err != nil {
		return nil, err
	}
	var out oas.Integration
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	res := oas.NewNilIntegration(out)
	return &res, nil
}

// AppsListInstallations is GET /app/installations: the App's, by ID.
func (s *service) AppsListInstallations(ctx context.Context, params oas.AppsListInstallationsParams) (*oas.AppsListInstallationsOKHeaders, error) {
	x := exchangeFrom(ctx)
	if params.Since.Set || params.Outdated.Set {
		return nil, x.notImplemented("since and outdated")
	}
	a, err := s.jwtApp(ctx)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	ins, err := s.reader.AppInstallations(ctx, a.Slug)
	if err != nil {
		return nil, fmt.Errorf("installations: %w", err)
	}
	page := window(ins, p)
	out := make([]oas.Installation, len(page))
	for i, in := range page {
		got, err := s.installation(x, in)
		if err != nil {
			return nil, err
		}
		out[i] = *got
	}
	return &oas.AppsListInstallationsOKHeaders{Link: optLink(x.link("/app/installations", p, len(ins))), Response: out}, nil
}

// sortedKeys are a permission map's names, sorted, so a body doesn't
// depend on map order.
func sortedKeys(m map[string]string) []string { return slices.Sorted(maps.Keys(m)) }

// window is one page of a list held whole.
func window[T any](all []T, p pagination) []T {
	a := p.args()
	if a.Offset >= len(all) {
		return nil
	}
	return all[a.Offset:min(len(all), a.Offset+a.Size)]
}

// AppsGetInstallation is GET /app/installations/{id}: 404 for an
// installation that isn't the App's.
func (s *service) AppsGetInstallation(ctx context.Context, params oas.AppsGetInstallationParams) (oas.AppsGetInstallationRes, error) {
	x := exchangeFrom(ctx)
	a, err := s.jwtApp(ctx)
	if err != nil {
		return nil, err
	}
	in, err := s.reader.AppInstallation(ctx, a.Slug, int64(params.InstallationID))
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("installation: %w", err)
	}
	return s.installation(x, in)
}

// AppsSuspendInstallation is PUT /app/installations/{id}/suspended: the App
// suspending its own installation (docs/server.md#apps).
func (s *service) AppsSuspendInstallation(ctx context.Context, params oas.AppsSuspendInstallationParams) (oas.AppsSuspendInstallationRes, error) {
	err := s.suspension(ctx, int64(params.InstallationID), func(app, org string) eventlog.Payload {
		return orgdomain.AppInstallationSuspended{App: app, Org: org}
	})
	if err != nil {
		return nil, err
	}
	return &oas.AppsSuspendInstallationNoContent{}, nil
}

// AppsUnsuspendInstallation is DELETE /app/installations/{id}/suspended.
func (s *service) AppsUnsuspendInstallation(ctx context.Context, params oas.AppsUnsuspendInstallationParams) (oas.AppsUnsuspendInstallationRes, error) {
	err := s.suspension(ctx, int64(params.InstallationID), func(app, org string) eventlog.Payload {
		return orgdomain.AppInstallationUnsuspended{App: app, Org: org}
	})
	if err != nil {
		return nil, err
	}
	return &oas.AppsUnsuspendInstallationNoContent{}, nil
}

// suspension appends the event, which the App causes as itself, about its
// installation with the ID: 404 for one that isn't its own, and a 501 for what no
// document says of (orgdomain's open questions).
func (s *service) suspension(ctx context.Context, id int64, event func(app, org string) eventlog.Payload) error {
	x := exchangeFrom(ctx)
	if err := s.writeGate(x, auth.ViewerFrom(ctx)); err != nil {
		return err
	}
	a, err := s.jwtApp(ctx)
	if err != nil {
		return err
	}
	in, err := s.reader.AppInstallation(ctx, a.Slug, id)
	if errors.Is(err, orgproj.ErrNotFound) {
		return x.notFound()
	}
	if err != nil {
		return fmt.Errorf("installation: %w", err)
	}
	var undocumented []refusalCase
	for _, open := range []error{orgdomain.ErrAlreadySuspended, orgdomain.ErrNotSuspended, orgdomain.ErrOthersSuspension} {
		undocumented = append(undocumented, refusalCase{err: open, answer: func() error { return x.notImplemented(open.Error()) }})
	}
	return s.command(x, auth.Viewer(a.Slug+orgdomain.BotSuffix), event(a.Slug, in.Account.Login), refusals{cases: undocumented})
}

// installationOn answers the three lookups of the App's installation on an
// account or a repository: 404 if it isn't installed there (believed:
// GitHub's docs give only the 200).
func (s *service) installationOn(ctx context.Context, x *exchange, find func(slug string) (orgproj.Installation, error)) (*oas.Installation, error) {
	a, err := s.jwtApp(ctx)
	if err != nil {
		return nil, err
	}
	in, err := find(a.Slug)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("installation: %w", err)
	}
	return s.installation(x, in)
}

// AppsGetOrgInstallation is GET /orgs/{org}/installation.
func (s *service) AppsGetOrgInstallation(ctx context.Context, params oas.AppsGetOrgInstallationParams) (*oas.Installation, error) {
	return s.installationOn(ctx, exchangeFrom(ctx), func(slug string) (orgproj.Installation, error) {
		return s.reader.AppInstallationOn(ctx, slug, params.Org)
	})
}

// AppsGetUserInstallation is GET /users/{username}/installation. The twin
// installs Apps on organisations only, and an organisation's login is a
// user's here, as on GET /users/{username} (believed).
func (s *service) AppsGetUserInstallation(ctx context.Context, params oas.AppsGetUserInstallationParams) (*oas.Installation, error) {
	return s.installationOn(ctx, exchangeFrom(ctx), func(slug string) (orgproj.Installation, error) {
		return s.reader.AppInstallationOn(ctx, slug, params.Username)
	})
}

// AppsGetRepoInstallation is GET /repos/{owner}/{repo}/installation: the
// installation that covers the repository.
func (s *service) AppsGetRepoInstallation(ctx context.Context, params oas.AppsGetRepoInstallationParams) (oas.AppsGetRepoInstallationRes, error) {
	return s.installationOn(ctx, exchangeFrom(ctx), func(slug string) (orgproj.Installation, error) {
		return s.reader.AppInstallationFor(ctx, slug, params.Owner+"/"+params.Repo)
	})
}

// OrgsListAppInstallations is GET /orgs/{org}/installations: an owner's
// (captured: org-users 023, the owner's 200; members and a non-member get
// the 404). An installation token of an App installed on the organisation
// reads it too (believed), with organization_administration (the gate).
func (s *service) OrgsListAppInstallations(ctx context.Context, params oas.OrgsListAppInstallationsParams) (*oas.OrgsListAppInstallationsOKHeaders, error) {
	x, c := exchangeFrom(ctx), auth.CredentialFrom(ctx)
	if err := x.requireAuth(c.Viewer, x.op.docs); err != nil {
		return nil, err
	}
	o, err := s.org(ctx, x, c.Viewer, params.Org)
	if err != nil {
		return nil, err
	}
	if !o.ViewerIsOwner && (c.Installation == nil || !strings.EqualFold(c.Installation.Org, o.Login)) {
		return nil, x.notFound()
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	ins, err := s.reader.OrgInstallations(ctx, o.Login)
	if err != nil {
		return nil, fmt.Errorf("installations: %w", err)
	}
	page := window(ins, p)
	objs := make([]*obj, len(page))
	for i, in := range page {
		if objs[i], err = s.installationObj(x, in); err != nil {
			return nil, err
		}
	}
	var out oas.OrgsListAppInstallationsOK
	if err := decodeInto(newObj().set("total_count", len(ins)).set("installations", objs), &out); err != nil {
		return nil, err
	}
	path := "/organizations/" + strconv.FormatInt(o.ID, 10) + "/installations"
	return &oas.OrgsListAppInstallationsOKHeaders{Link: optLink(x.link(path, p, len(ins))), Response: out}, nil
}

// The refusals of a token request, captured (org-apps 018 to 020): GitHub's
// own wording, and the operation's documentation at its old address, the
// 404 for an installation that isn't the App's included.
const (
	msgTokenRepos       = "There is at least one repository that does not exist or is not accessible to the parent installation." //nolint:gosec // G101: GitHub's message, not a credential
	msgTokenPermissions = "The level of access for permissions requested are not granted to this installation."                   //nolint:gosec // G101: GitHub's message, not a credential
	docsTokenOp         = "https://docs.github.com/rest/reference/apps#create-an-installation-access-token-for-an-app"            //nolint:gosec // G101: a URL, not a credential
)

// AppsCreateInstallationAccessToken is POST
// /app/installations/{id}/access_tokens: a command handler (write.go) that
// appends the bot's token_issued, with the token drawn from the twin's
// seeded source, an hour's life on the clock, and the repositories and
// permissions asked for, which may only narrow the installation's.
func (s *service) AppsCreateInstallationAccessToken(ctx context.Context, req oas.OptAppsCreateInstallationAccessTokenReq, params oas.AppsCreateInstallationAccessTokenParams) (oas.AppsCreateInstallationAccessTokenRes, error) {
	x := exchangeFrom(ctx)
	if err := s.writeGate(x, auth.ViewerFrom(ctx)); err != nil {
		return nil, err
	}
	a, err := s.jwtApp(ctx)
	if err != nil {
		return nil, err
	}
	in, err := s.reader.AppInstallation(ctx, a.Slug, int64(params.InstallationID))
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.failDocs(http.StatusNotFound, "Not Found", docsTokenOp)
	}
	if err != nil {
		return nil, fmt.Errorf("installation: %w", err)
	}
	if in.Suspension != nil {
		return nil, x.notImplemented(orgdomain.ErrInstallationSuspended.Error())
	}
	unprocessable := func(msg string) func() error {
		return func() error { return x.failDocs(http.StatusUnprocessableEntity, msg, docsTokenOp) }
	}
	repos, perms, err := s.tokenAsk(ctx, x, in, req)
	if err != nil {
		return nil, err
	}
	if len(repos) > maxTokenRepos {
		return nil, x.notImplemented("a token narrowed to more than 500 repositories")
	}
	if perms != nil {
		if _, ok := orgdomain.Within(perms, in.Permissions); !ok {
			return nil, unprocessable(msgTokenPermissions)()
		}
	}
	token := s.newToken()
	expires := s.clock.Now().Add(installationTokenLife).Truncate(time.Second)
	bot := a.Slug + orgdomain.BotSuffix
	issued := orgdomain.TokenIssued{Token: token, Login: bot, Installation: in.ID, Repositories: repos, Permissions: perms, ExpiresAt: &expires}
	if err := s.command(x, auth.Viewer(bot), issued, refusals{
		notAllowed: unprocessable(msgTokenRepos), reference: unprocessable(msgTokenRepos),
	}); err != nil {
		return nil, err
	}
	return s.tokenBody(ctx, x, bot, token)
}

// tokenAsk is what a token request narrows to: repository names (from names
// and IDs, in the order asked, each once), nil for none asked, and
// permissions, nil for none asked. A repository that isn't the
// installation's organisation's is the 422.
func (s *service) tokenAsk(ctx context.Context, x *exchange, in orgproj.Installation, req oas.OptAppsCreateInstallationAccessTokenReq) ([]string, map[string]string, error) {
	if !req.Set {
		return nil, nil, nil
	}
	byName, err := s.reader.InstallationRepoIDs(ctx, in.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("installation repositories: %w", err)
	}
	var repos []string
	seen := map[int64]bool{}
	add := func(name string, id int64) {
		if !seen[id] {
			seen[id] = true
			repos = append(repos, name)
		}
	}
	bad := func() error { return x.failDocs(http.StatusUnprocessableEntity, msgTokenRepos, docsTokenOp) }
	for _, name := range req.Value.Repositories {
		id, ok := byName[orgdomain.Fold(name)]
		if !ok {
			return nil, nil, bad()
		}
		add(name, id)
	}
	for _, want := range req.Value.RepositoryIds {
		found := false
		for name, id := range byName {
			if id == int64(want) {
				add(name, id)
				found = true
				break
			}
		}
		if !found {
			return nil, nil, bad()
		}
	}
	if req.Value.Repositories != nil || req.Value.RepositoryIds != nil {
		if repos == nil {
			repos = []string{}
		}
	}
	if !req.Value.Permissions.Set {
		return repos, nil, nil
	}
	data, err := req.Value.Permissions.Value.MarshalJSON()
	if err != nil {
		return nil, nil, fmt.Errorf("permissions: %w", err)
	}
	perms := map[string]string{}
	if err := json.Unmarshal(data, &perms); err != nil {
		return nil, nil, fmt.Errorf("permissions: %w", err)
	}
	return repos, perms, nil
}

// tokenAlphabet is what an installation token's 36 characters after "ghs_"
// are drawn from (GitHub's classic format, ghs_ and 36 letters and digits).
const tokenAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// newToken draws an installation token from the twin's seeded source, so a
// run replays exactly from its seed and requests.
func (s *service) newToken() string {
	var b strings.Builder
	b.WriteString("ghs_")
	for range 36 {
		b.WriteByte(tokenAlphabet[s.random.IntN(len(tokenAlphabet))])
	}
	return b.String()
}

// tokenBody is the 201 of a token made: read back as the token's credential.
func (s *service) tokenBody(ctx context.Context, x *exchange, bot, token string) (oas.AppsCreateInstallationAccessTokenRes, error) {
	c, err := s.reader.CredentialForToken(ctx, token)
	if err != nil || c.Installation == nil {
		return nil, fmt.Errorf("the token just made: %w", err)
	}
	g := c.Installation
	perms := newObj()
	for _, name := range sortedKeys(g.Permissions) {
		perms.set(name, g.Permissions[name])
	}
	o := newObj().set("token", token).set("expires_at", timestamp(*g.ExpiresAt)).set("permissions", perms)
	selection := g.Selection
	if g.Narrowed() {
		selection = "selected" // believed
	}
	o.set("repository_selection", selection)
	if g.Narrowed() {
		objs := make([]*obj, 0, len(g.Repos))
		for _, id := range g.Repos {
			r, err := s.reader.RepoByID(ctx, auth.Viewer(bot), id)
			if err != nil {
				return nil, fmt.Errorf("token repository: %w", err)
			}
			ro, err := s.repoObj(ctx, x, auth.Viewer(bot), r)
			if err != nil {
				return nil, err
			}
			objs = append(objs, ro)
		}
		o.set("repositories", objs)
	}
	var out oas.InstallationToken
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AppsRevokeInstallationAccessToken is DELETE /installation/token: the
// installation token revokes itself (204). A user's token is refused with
// a 403 that, unlike the installation repositories' one, has no full stop
// (captured: org-apps 036).
func (s *service) AppsRevokeInstallationAccessToken(ctx context.Context) error {
	x, c := exchangeFrom(ctx), auth.CredentialFrom(ctx)
	if c.Viewer == "" {
		// The API's own 401, with the operation's documentation (captured:
		// org-apps 037 and 075).
		return x.failDocs(http.StatusUnauthorized, "Requires authentication", x.op.docs)
	}
	if !auth.IsBot(c.Viewer) {
		return x.fail(http.StatusForbidden, "You must authenticate with an installation access token in order to revoke it")
	}
	if err := s.writeGate(x, c.Viewer); err != nil {
		return err
	}
	return s.command(x, c.Viewer, orgdomain.TokenRevoked{Token: c.Installation.Token}, refusals{})
}
