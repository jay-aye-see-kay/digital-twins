package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/search"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Search (card 071, docs/rest-organisation.md#search): GET /search/users and
// GET /search/repositories, from the projection, read with
// internal/github/search's syntax. What was captured (org-users,
// 2026-12-03, both versions, as admin, alpha, bravo, charlie and
// anonymously): q=ghtwin+in:login, q=ghtwin-alpha, q=org:ghtwin-lab,
// q=org:ghtwin-lab+sandbox and no q (a 422). Every score was 1.0,
// incomplete_results false, the body no-cache with no ETag, the budget
// search's (30 a minute, 10 anonymously). A private repository is found
// only by a viewer who can read it (captured: anonymous found the two
// public repositories, every member all four). The rest (the other
// qualifiers, the sorts, the 1,000-result cap, the 422s but the missing q)
// is from GitHub's docs and description, believed.

// The search operations.
const (
	opSearchUsers   = "search/users"
	opSearchRepos   = "search/repos"
	opSearchCommits = "search/commits"
	// Card 098: issues and pull requests, and labels (service_search_issues.go).
	opSearchIssues = "search/issues-and-pull-requests"
	opSearchLabels = "search/labels"
)

// searchOp says whether an operation is a search: it spends the search
// budget, not core, and isn't cached.
func searchOp(id string) bool {
	return id == opSearchUsers || id == opSearchRepos || id == opSearchIssues || id == opSearchLabels || id == opSearchCommits
}

// refuseMedia is a search's 501 for a media type the twin doesn't serve
// (text-match): after the query is validated, not before, as GitHub refused
// a flagged viewer's text-match search as flagged with the text-match media
// type header (captured: search 057; believed for the other refusals).
func (x *exchange) refuseMedia() error {
	if x.unsupportedMedia == "" {
		return nil
	}
	return x.notImplemented("media type " + x.unsupportedMedia)
}

// searchCap is how many results a search gives at most, however many match
// (GitHub's docs: "up to 1,000 results for each search"). total_count
// still counts every match (believed).
const searchCap = 1000

// GitHub's answers to a query it refuses, and their documentation URLs.
const (
	searchDocs      = "https://docs.github.com/v3/search"  // captured: no q
	searchDocsSlash = "https://docs.github.com/v3/search/" // captured: charlie's 422; believed for the rest
	resourceSearch  = "Search"
	codeMissing     = "missing"
	msgTooLong      = "The search is longer than 256 characters."
	msgFlagged      = "User flagged as spammy."
	msgCannotSearch = "The listed users and repositories cannot be searched either because the resources do not exist or you do not have permission to view them."
	msgSearchCap    = "Only the first 1000 search results are available"
)

// scoreOne is every result's score: 1.0 in every capture, written as GitHub
// writes it (a float, "1.0", which the generated encoder would write as 1).
// The twin has no relevance model.
var scoreOne = json.RawMessage("1.0") //nolint:gochecknoglobals // a constant JSON value

// searchFailed is GitHub's 422 for a query: "Validation Failed" with one
// error about q.
func (x *exchange) searchFailed(docs string, e fieldError) error {
	x.problem = &problem{status: http.StatusUnprocessableEntity, message: msgValidationFailed, docs: docs, fields: []fieldError{e}}
	return ErrProblem
}

// queryError answers a query search couldn't read. No q is GitHub's 422
// with code missing, which (captured) names repo in
// X-Accepted-OAuth-Scopes where a search's other answers name nothing.
func (x *exchange) queryError(err error) error {
	switch {
	case errors.Is(err, search.ErrMissing):
		repo := repoWord
		x.acceptedScopes = &repo
		return x.searchFailed(searchDocs, fieldError{Resource: resourceSearch, Field: "q", Code: codeMissing})
	case errors.Is(err, search.ErrTooLong):
		return x.searchFailed(searchDocsSlash, fieldError{Resource: resourceSearch, Field: "q", Code: codeInvalid, Message: msgTooLong})
	case errors.Is(err, search.ErrNotImplemented):
		return x.notImplemented(search.Describe(err))
	}
	return fmt.Errorf("search: %w", err)
}

// searchWindow is the page of a search's results: the request's page and
// per_page, inside the first searchCap. A page that starts past the cap is
// GitHub's 422 (believed: its docs and its message).
func (x *exchange) searchWindow(perPage, page string) (pagination, error) {
	p, err := x.paginate(perPage, page)
	if err != nil {
		return p, err
	}
	if (p.page-1)*p.perPage >= searchCap {
		return p, x.failDocs(http.StatusUnprocessableEntity, msgSearchCap, searchDocsSlash)
	}
	return p, nil
}

// searchPage cuts a page out of the results, never past the cap.
func searchPage[T any](items []T, p pagination) []T {
	return window(items[:min(len(items), searchCap)], p)
}

// searchResult writes a page of results past the encoder, after checking
// it fits the generated type (so score keeps GitHub's "1.0"): total_count,
// incomplete_results (always false: the twin's searches don't time out) and
// the items, then any more keys (the issue search's search_type), with the
// page's Link.
func (x *exchange) searchResult(path string, p pagination, total int, items []*obj, typed coder, more ...[2]any) error {
	body := newObj().set("total_count", total).set("incomplete_results", false).set("items", items)
	for _, kv := range more {
		key, _ := kv[0].(string)
		body.set(key, kv[1])
	}
	if err := decodeInto(body, typed); err != nil {
		return err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	x.text = &textBody{contentType: jsonContentType, body: string(raw), link: x.link(path, p, min(total, searchCap))}
	return errTextBody
}

// SearchUsers is GET /search/users: users and organisations (never bots),
// to anyone, never a flagged account (orgproj.SearchableAccounts).
func (s *service) SearchUsers(ctx context.Context, params oas.SearchUsersParams) (oas.SearchUsersRes, error) {
	x := exchangeFrom(ctx)
	q, err := search.ParseUsers(params.Q.Value)
	if err != nil {
		return nil, x.queryError(err)
	}
	p, err := x.searchWindow(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if err := x.refuseMedia(); err != nil {
		return nil, err
	}
	all, err := s.reader.SearchableAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("search users: %w", err)
	}
	var found []orgproj.SearchAccount
	for _, a := range all {
		if q.Match(a) {
			found = append(found, a)
		}
	}
	sort, order := params.Sort.Value, params.Order.Value
	if sort == "" {
		sort, order = q.Sort() // as the issue search's
	}
	search.SortUsers(found, sort, order)
	page := searchPage(found, p)
	items := make([]*obj, len(page))
	for i, a := range page {
		items[i] = x.simpleUser(a.Actor).set("score", scoreOne)
	}
	return nil, x.searchResult("/search/users", p, len(found), items, &oas.SearchUsersOK{})
}

// flaggedSearch is GitHub's refusal of a flagged viewer's repository search,
// before anything but a missing q (captured: org-users, charlie; search,
// admin: a query too long or naming what it can't search is refused as
// flagged, an empty one as missing).
func (s *service) flaggedSearch(ctx context.Context, x *exchange, v auth.Viewer) error {
	if v == "" {
		return nil
	}
	flagged, err := s.reader.Flagged(ctx, string(v))
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}
	if !flagged {
		return nil
	}
	return x.searchFailed(searchDocsSlash, fieldError{Resource: resourceSearch, Field: "q", Code: codeInvalid, Message: msgFlagged})
}

// SearchRepos is GET /search/repositories: the repositories the viewer can
// read, each as the organisation's list shows it (minimal-repository's
// fields, with permissions for a token's viewer) and its score.
func (s *service) SearchRepos(ctx context.Context, params oas.SearchReposParams) (oas.SearchReposRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	q, err := search.ParseRepos(params.Q.Value)
	if errors.Is(err, search.ErrMissing) {
		return nil, x.queryError(err)
	}
	if ferr := s.flaggedSearch(ctx, x, v); ferr != nil {
		return nil, ferr
	}
	if err != nil {
		return nil, x.queryError(err)
	}
	if err := s.searchable(ctx, x, v, q.Scopes); err != nil {
		return nil, err
	}
	p, err := x.searchWindow(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if err := x.refuseMedia(); err != nil {
		return nil, err
	}
	all, err := s.reader.SearchableRepos(ctx, v)
	if err != nil {
		return nil, fmt.Errorf("search repositories: %w", err)
	}
	var found []orgproj.SearchRepo
	for _, r := range all {
		if q.Match(r) {
			found = append(found, r)
		}
	}
	sort, order := params.Sort.Value, params.Order.Value
	if sort == "" {
		sort, order = q.Sort() // as the issue search's
	}
	if err := search.SortRepos(found, sort, order); err != nil {
		return nil, x.queryError(err)
	}
	page := searchPage(found, p)
	items := make([]*obj, len(page))
	for i, r := range page {
		o, err := s.repoObj(ctx, x, v, r.Repo)
		if err != nil {
			return nil, err
		}
		items[i] = o.set("score", scoreOne)
	}
	return nil, x.searchResult("/search/repositories", p, len(found), items, &oas.SearchReposOK{})
}

// searchable checks a search's user:, org: and repo: qualifiers: each must
// name an account, or a repository the viewer can read, else GitHub's 422
// (believed: GitHub's message for a scope that doesn't exist or can't be
// seen; not captured). org: naming a user is not implemented (what GitHub
// answers wasn't observed).
func (s *service) searchable(ctx context.Context, x *exchange, v auth.Viewer, scopes []search.Scope) error {
	for _, sc := range scopes {
		var err error
		switch sc.Kind {
		case search.ScopeRepo:
			_, err = s.reader.Repo(ctx, v, sc.Name)
		default:
			var a orgproj.Account
			a, err = s.reader.Owner(ctx, sc.Name)
			if err == nil && sc.Kind == search.ScopeOrg && a.Kind != orgproj.KindOrganization {
				return x.notImplemented("org: naming a user")
			}
		}
		if errors.Is(err, orgproj.ErrNotFound) {
			return x.searchFailed(searchDocsSlash, fieldError{Resource: resourceSearch, Field: "q", Code: codeInvalid, Message: msgCannotSearch})
		}
		if err != nil {
			return fmt.Errorf("search scope: %w", err)
		}
	}
	return nil
}
