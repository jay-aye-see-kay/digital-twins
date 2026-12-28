package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What the operations on the configuration variables and on the secrets of GitHub Actions
// share (cards 379 and 381, docs/actions-config.md): whose they are and who may, the
// lists' pages, the selected repositories of an organisation's, and the refusals. Nothing
// is captured: each answer says what it rests on.

const (
	// msgActionsNotSelected is the 409's message: the status is the description's
	// ("Response when the visibility of the variable is not set to selected"), the words
	// are the twin's.
	msgActionsNotSelected = "Visibility is not set to selected"
	// actionsPerPage and actionsMaxPerPage are the page of a list of variables: "The
	// number of results per page (max 30)", "Default: 10" (documented: the
	// description's variables-per-page).
	actionsPerPage    = 10
	actionsMaxPerPage = 30
)

// actionsRepo finds the repository for its variables or secrets, or answers why it
// can't. A person needs to write to it (documented: "you must have write access", "you
// must be a repository collaborator"), with a scope for it (scope is the check). An App
// needs the permission (installationGate) on a repository that its installation covers.
// The 403's words are believed: those of the repository's other settings.
func (s *service) actionsRepo(ctx context.Context, x *exchange, owner, name string, scope scopeCheck) (orgproj.Repo, error) {
	r, err := s.repo(ctx, x, auth.ViewerFrom(ctx), owner, name)
	if err != nil {
		return r, err
	}
	if g := x.cred.Installation; g != nil {
		return r, s.covers(ctx, x, r, g)
	}
	if err := x.requireAuth(auth.ViewerFrom(ctx), x.op.docs); err != nil {
		return r, err // believed: nobody's, of a public repository
	}
	if !r.Permission.AtLeast(orgdomain.Write) {
		return r, x.needRepoAdmin()
	}
	if r.Private() {
		return r, scope(x.notFound) // as any read of a private repository without the scope
	}
	return r, scope(x.needRepoAdmin)
}

// writesActionsRepo is actionsRepo for a write: an archived repository is read-only
// (believed, as its other settings).
func (s *service) writesActionsRepo(ctx context.Context, x *exchange, owner, name string) (orgproj.Repo, error) {
	if err := s.writeGate(x, auth.ViewerFrom(ctx)); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.actionsRepo(ctx, x, owner, name, x.requireAccepted)
	if err != nil {
		return r, err
	}
	if r.Archived {
		return r, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}

// actionsOrg finds the organisation for its variables or secrets: for an owner
// (documented: "Organization owners can create secrets or variables at the organization
// level"), and an App that is installed there. Anybody else gets the 404 of an
// organisation's other settings (believed).
func (s *service) actionsOrg(ctx context.Context, x *exchange, login string) (orgproj.Org, error) {
	if _, err := s.org(ctx, x, auth.ViewerFrom(ctx), login); err != nil {
		return orgproj.Org{}, err
	}
	if err := x.requireAuth(auth.ViewerFrom(ctx), x.op.docs); err != nil && x.cred.Installation == nil {
		return orgproj.Org{}, err // believed
	}
	return s.orgWebhooks(ctx, x, login, x.scoped(scopeAdminOrg))
}

// writesActionsOrg is actionsOrg for a write.
func (s *service) writesActionsOrg(ctx context.Context, x *exchange, login string) (orgproj.Org, error) {
	if err := s.writeGate(x, auth.ViewerFrom(ctx)); err != nil {
		return orgproj.Org{}, err
	}
	return s.orgWebhooks(ctx, x, login, x.requireAccepted)
}

// actionsPage is a page of a list of variables or secrets, with the links of the whole
// list at path. most is the largest page, and def the page of a request that names none.
func actionsPage[T any](x *exchange, all []T, perPage, page oas.OptString, def, most int64, path string) ([]T, oas.OptString, error) {
	p, err := x.paginate(perPage.Value, page.Value)
	if err != nil {
		return nil, oas.OptString{}, err
	}
	if n, ok := wholeNumber(perPage.Value); !ok || n < 1 {
		p.perPage = def
	}
	p.perPage = min(p.perPage, most)
	args := p.args()
	return all[min(args.Offset, len(all)):min(args.Offset+args.Size, len(all))], optLink(x.link(path, p, len(all))), nil
}

// actionsList is a page of variables or secrets as their answers have them, each made
// by shown, with the links of the whole list.
func actionsList[T any, P interface {
	*T
	coder
}](x *exchange, all []orgproj.ActionsEntry, perPage, pageNo oas.OptString, def, most int64, path string, shown func(orgproj.ActionsEntry) *obj) ([]T, oas.OptString, error) {
	page, link, err := actionsPage(x, all, perPage, pageNo, def, most, path)
	if err != nil {
		return nil, link, err
	}
	objs := make([]*obj, len(page))
	for i, e := range page {
		objs[i] = shown(e)
	}
	list, err := decodeAll[T, P](objs)
	return list, link, err
}

// orgActionsList is a page of an organisation's variables or secrets for an owner, with
// how many there are and the links of the whole list.
func orgActionsList[T any, P interface {
	*T
	coder
}](ctx context.Context, s *service, org string, kind orgproj.ActionsKind, perPage, pageNo oas.OptString, def, most int64, shown func(*exchange, orgproj.Org, orgproj.ActionsEntry) *obj) ([]T, int, oas.OptString, error) {
	x := exchangeFrom(ctx)
	o, err := s.actionsOrg(ctx, x, org)
	if err != nil {
		return nil, 0, oas.OptString{}, err
	}
	all, err := s.reader.OrgActionsValues(ctx, kind, o.ID)
	if err != nil {
		return nil, 0, oas.OptString{}, fmt.Errorf("%ss: %w", kind, err)
	}
	list, link, err := actionsList[T, P](x, all, perPage, pageNo, def, most, fmt.Sprintf("/organizations/%d/actions/%ss", o.ID, kind),
		func(e orgproj.ActionsEntry) *obj { return shown(x, o, e) })
	return list, len(all), link, err
}

// actionsValueOf answers a read of one that isn't there: the 404.
func actionsValueOf(x *exchange, e orgproj.ActionsEntry, err error) (orgproj.ActionsEntry, error) {
	if errors.Is(err, orgproj.ErrNotFound) {
		return e, x.notFound()
	}
	if err != nil {
		return e, fmt.Errorf("actions value: %w", err)
	}
	return e, nil
}

// actionsRefusals answer the domain refusing a write of a variable or a secret. A name
// that is taken is the operation's own (taken). A reader's 403 and an owner's 404 were
// answered before; a limit, and selected repositories where they can't be, have no
// documented answer and are refused by name.
func (x *exchange) actionsRefusals(what string, forbidden func() error, taken func() error) refusals {
	return refusals{
		notAllowed: forbidden, exists: taken, reference: x.notFound,
		invalid: x.unrecorded("a " + what + " that GitHub's documentation doesn't allow"),
		cases: []refusalCase{
			{err: orgdomain.ErrActionsNotSelected, answer: func() error { return x.fail(http.StatusConflict, msgActionsNotSelected) }},
			{err: orgdomain.ErrActionsLimit, answer: x.unrecorded("a " + what + " over a limit that GitHub documents, without its answer")},
			{err: orgdomain.ErrActionsSelection, answer: x.unrecorded("selected repositories with another visibility than selected, or that aren't the organization's")},
		},
	}
}

// selectedRepoNames are the repositories that a body selects by their IDs, as events
// name them: nil if it names none. One that isn't the organisation's, or that the caller
// can't see, is refused by name: what GitHub answers isn't documented.
func (s *service) selectedRepoNames(ctx context.Context, x *exchange, o orgproj.Org, ids []int) ([]string, error) {
	if ids == nil {
		return nil, nil
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		r, err := s.reader.RepoByID(ctx, auth.ViewerFrom(ctx), int64(id))
		switch {
		case errors.Is(err, orgproj.ErrNotFound) || err == nil && !strings.EqualFold(r.Owner.Login, o.Login):
			return nil, x.notImplemented(fmt.Sprintf("GitHub's answer to selecting repository %d, which is not one of %s", id, o.Login))
		case err != nil:
			return nil, fmt.Errorf("selected repository: %w", err)
		}
		out = append(out, r.FullName())
	}
	return out, nil
}

// selectedRepo is the repository of an organisation that a path names by its ID, or the
// 404 (believed, as any path that names nothing).
func (s *service) selectedRepo(ctx context.Context, x *exchange, o orgproj.Org, id int) (orgproj.Repo, error) {
	r, err := s.reader.RepoByID(ctx, auth.ViewerFrom(ctx), int64(id))
	switch {
	case errors.Is(err, orgproj.ErrNotFound) || err == nil && !strings.EqualFold(r.Owner.Login, o.Login):
		return r, x.notFound()
	case err != nil:
		return r, fmt.Errorf("selected repository: %w", err)
	}
	return r, nil
}

// actionsSelected is the repositories selected for an organisation's variable or
// secret, as the caller sees them, or the 409 for one whose visibility isn't "selected".
func (s *service) actionsSelected(ctx context.Context, x *exchange, e orgproj.ActionsEntry) ([]orgproj.Repo, error) {
	if e.Visibility != orgdomain.ActionsVisibilitySelected {
		return nil, x.fail(http.StatusConflict, msgActionsNotSelected)
	}
	ids, err := s.reader.ActionsSelectedRepos(ctx, e.ID)
	if err != nil {
		return nil, fmt.Errorf("selected repositories: %w", err)
	}
	out := make([]orgproj.Repo, 0, len(ids))
	for _, id := range ids {
		r, err := s.reader.RepoByID(ctx, auth.ViewerFrom(ctx), id)
		if errors.Is(err, orgproj.ErrNotFound) {
			continue // an App's installation that doesn't cover it
		}
		if err != nil {
			return nil, fmt.Errorf("selected repository: %w", err)
		}
		out = append(out, r)
	}
	return out, nil
}

// isSelected says whether a repository is among those selected.
func (s *service) isSelected(ctx context.Context, e orgproj.ActionsEntry, repoID int64) (bool, error) {
	ids, err := s.reader.ActionsSelectedRepos(ctx, e.ID)
	if err != nil {
		return false, fmt.Errorf("selected repositories: %w", err)
	}
	if slices.Contains(ids, repoID) {
		return true, nil
	}
	return false, nil
}
