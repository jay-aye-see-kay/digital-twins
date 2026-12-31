package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/artifact"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/joblog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/releaseasset"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
)

// service is the organisation domain over REST: one method per operation in
// the operations table (optable), on the ogen server's Handler interface (a new operation
// there fails to compile until it is implemented here). It decides nothing
// about who may see what: orgdb.Reader does, once, for REST and GraphQL
// alike. What lives here is REST's own: statuses, GitHub's messages, the
// shape of a body for each kind of viewer, query parameters and Link headers.
// See docs/rest-organisation.md.
//
// Operations only run inside twin.Exclusive, so reading is safe.
type service struct {
	reader *orgdb.Reader
	pulls  *prdb.Reader
	// writer writes a write operation's write (write.go).
	writer Writer
	// deliveries are what the Apps' webhooks were sent, nil without WithDeliveries.
	deliveries Deliveries
	// feed is the events feed, nil without WithFeed.
	feed Feed
	// packages are read by service_package.go, nil without WithPackages.
	packages *pkgdb.Reader
	// logs sign the links to jobs' logs, nil without WithLogs.
	logs *joblog.Links
	// artifacts sign the links to artifacts, nil without WithArtifacts.
	artifacts *artifact.Links
	// assetLinks sign the links to releases' assets, nil without WithReleaseAssets.
	assetLinks *releaseasset.Links
	// table says how each write treats an App: the operations table, but for
	// this package's tests of a write that isn't open to Apps yet.
	table optable.Table
	// clock and random are the twin's, for what depends on neither domain:
	// the versions served now (GET /versions) and GitHub's random choices
	// (GET /zen).
	clock  Clock
	random Random
}

var _ oas.Handler = (*service)(nil)

const genericDocs = restDocs

// Words of REST's query parameters and bodies.
const (
	wordAdmin   = "admin"
	wordMember  = "member"
	wordAll     = "all"
	wordPublic  = "public"
	wordPrivate = "private"
)

func optLink(link string) oas.OptString {
	if link == "" {
		return oas.OptString{}
	}
	return oas.NewOptString(link)
}

// bot is the 403 GitHub answers an App's installation token on an operation
// that is the user's own (believed: not observed, since no installation token
// was available; the message is GitHub's usual one for an integration).
func (x *exchange) bot() error {
	return x.fail(http.StatusForbidden, "Resource not accessible by integration")
}

// user resolves the authenticated user of an operation that is theirs: 401
// for an anonymous caller (with the documentation_url that operation sends)
// and the integration 403 for an App's bot.
func (s *service) user(ctx context.Context, x *exchange, v auth.Viewer, unauthDocs string) (orgdb.Account, error) {
	if err := x.requireAuth(v, unauthDocs); err != nil {
		return orgdb.Account{}, err
	}
	kind, err := s.reader.ViewerKind(ctx, v)
	if err != nil {
		return orgdb.Account{}, fmt.Errorf("viewer: %w", err)
	}
	if kind != orgdb.KindUser {
		return orgdb.Account{}, x.bot()
	}
	a, err := s.reader.User(ctx, string(v))
	if err != nil {
		return orgdb.Account{}, fmt.Errorf("viewer: %w", err)
	}
	return a, nil
}

// org finds an organisation as the viewer sees it, or answers 404.
func (s *service) org(ctx context.Context, x *exchange, v auth.Viewer, login string) (orgdb.Org, error) {
	o, err := s.reader.Org(ctx, v, login)
	if errors.Is(err, orgdb.ErrNotFound) {
		return orgdb.Org{}, x.notFound()
	}
	if err != nil {
		return orgdb.Org{}, fmt.Errorf("organization: %w", err)
	}
	return o, nil
}

// simpleUsers builds a list of accounts.
func (x *exchange) simpleUsers(accounts []orgdb.Account) ([]oas.SimpleUser, error) {
	objs := make([]*obj, len(accounts))
	for i, a := range accounts {
		objs[i] = x.simpleUser(a.Actor)
	}
	return decodeAll[oas.SimpleUser](objs)
}

// repo finds a repository as the viewer sees it, or answers 404.
func (s *service) repo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgdb.Repo, error) {
	r, err := s.reader.Repo(ctx, v, owner+"/"+name)
	if errors.Is(err, orgdb.ErrNotFound) {
		return orgdb.Repo{}, x.notFound()
	}
	if err != nil {
		return orgdb.Repo{}, fmt.Errorf("repository: %w", err)
	}
	return r, nil
}

// needsPush is the answer for a viewer who can read a repository but not push
// to it, on an operation that needs push access. Observed 2026-11-29: a
// non-member on a public repository gets a 403 with GitHub's message, and a
// member with only base read on a private repository gets a 404 (the
// operation hides what only writers may ask about). Whether the 404 is the
// repository being private or the role being read-only is not known: only
// those two cases were seen, so the rule is believed.
func (x *exchange) needsPush(r orgdb.Repo, message string) error {
	if r.Private() {
		return x.notFound()
	}
	return x.fail(http.StatusForbidden, message)
}
