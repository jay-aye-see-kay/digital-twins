package graphql

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/search"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Query.search (docs/graphql-pull-requests.md#search) finds what the viewer
// can read, by the syntax REST's searches read (internal/github/search):
// type ISSUE (card 098) issues and pull requests, as GET /search/issues;
// REPOSITORY and USER (card 273) repositories, and users and organisations,
// as GET /search/repositories and /search/users. Recorded in issues-graphql
// 155 and 156 for ISSUE, both answered while GitHub's index left out the lab
// admin's issues (declared: causeSearchHidden): issueCount, pageInfo and
// nodes of a repo: and is:issue query, and of one with is:open and label:.
// Believed: the sort: qualifier as the only way to sort, the counts of the
// types not searched (0), the cursors (positions as "cursor:N", which is how
// GitHub's search cursors read when decoded), issueSearchType LEXICAL for
// issues and null for the rest, no fallback reason, and all of REPOSITORY and
// USER. Other types (DISCUSSION, ISSUE_ADVANCED, ISSUE_HYBRID,
// ISSUE_SEMANTIC) and textMatches are not implemented.

// searchCursorPrefix is what a search cursor holds before its position.
const searchCursorPrefix = "cursor:"

// searchLimit is how many results a search can reach, across its pages
// (the schema's "a maximum of 1,000 results").
const searchLimit = 1000

// toSearchCursor turns a position cursor (projection.PositionCursor) into
// GitHub's search cursor.
func toSearchCursor(position string) (string, error) {
	n, err := projection.DecodePosition(position)
	if err != nil {
		return "", fmt.Errorf("search cursor: %w", err)
	}
	return base64.StdEncoding.EncodeToString([]byte(searchCursorPrefix + strconv.Itoa(n))), nil
}

// fromSearchCursor reads a search cursor back as a position cursor.
func fromSearchCursor(c string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(c)
	rest, ok := strings.CutPrefix(string(raw), searchCursorPrefix)
	if err != nil || !ok {
		return "", fmt.Errorf("%w: %q", projection.ErrCursor, c)
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 {
		return "", fmt.Errorf("%w: %q", projection.ErrCursor, c)
	}
	return projection.PositionCursor(n), nil
}

// searchPositions pages what a search found by position, with search's cursors.
func searchPositions[T any](found []T, p projection.PageArgs) (projection.Paged[T], error) {
	var err error
	if p.After != "" {
		if p.After, err = fromSearchCursor(p.After); err != nil {
			return projection.Paged[T]{}, err
		}
	}
	if p.Before != "" {
		if p.Before, err = fromSearchCursor(p.Before); err != nil {
			return projection.Paged[T]{}, err
		}
	}
	page, err := projection.PaginatePositions(found[:min(len(found), searchLimit)], p)
	if err != nil {
		return page, fmt.Errorf("search page: %w", err)
	}
	page.Total = len(found)
	for i, c := range page.Cursors {
		if page.Cursors[i], err = toSearchCursor(c); err != nil {
			return page, err
		}
	}
	if n := len(page.Cursors); n > 0 {
		page.StartCursor, page.EndCursor = page.Cursors[0], page.Cursors[n-1]
	}
	return page, nil
}

// searchNode is a found issue as the union's member: a pull request for a
// pull request's issue, an Issue otherwise.
func searchNode(d prproj.SearchIssue, v prproj.Viewer) (model.SearchResultItem, error) {
	if d.Pull != nil {
		return pullModel(*d.Pull, v)
	}
	return issueModel(d.Issue, v)
}

// searchFault is the error for a query the twin can't read: always not
// implemented, since GraphQL's search answers a query it dislikes with an
// empty result on GitHub, which no capture shows and the twin won't guess.
func searchFault(err error) error {
	switch {
	case errors.Is(err, search.ErrNotImplemented):
		return notImplementedArg("search(query:) with " + search.Describe(err))
	case errors.Is(err, search.ErrMissing):
		return notImplementedArg("search(query:) that is empty")
	case errors.Is(err, search.ErrTooLong):
		return notImplementedArg("search(query:) of over 256 characters")
	}
	return fmt.Errorf("search: %w", err)
}

// searchResults is a search's connection over what it found: count sets the
// type's own count, of every match, and node makes a result's node.
func searchResults[T any](ctx context.Context, a connArgs, found []T, count func(c *model.SearchResultItemConnection, total int),
	node func(T) (model.SearchResultItem, error)) (*model.SearchResultItemConnection, error) {
	a.field = "search"
	return serve(ctx, a, true,
		func(p projection.PageArgs) (projection.Paged[T], error) { return searchPositions(found, p) },
		func(page projection.Paged[T], fault bool) (*model.SearchResultItemConnection, error) {
			c := &model.SearchResultItemConnection{PageInfo: pageInfo(page)}
			count(c, page.Total)
			if fault {
				return c, nil
			}
			c.Nodes, c.Edges = make([]model.SearchResultItem, len(page.Items)), make([]*model.SearchResultItemEdge, len(page.Items))
			for i, d := range page.Items {
				n, err := node(d)
				if err != nil {
					return nil, err
				}
				c.Nodes[i], c.Edges[i] = n, &model.SearchResultItemEdge{Cursor: page.Cursors[i], Node: n}
			}
			return c, nil
		})
}

// Search is Query.search, over issues and pull requests, repositories, or
// users and organisations.
func (q queryResolver) Search(ctx context.Context, after, before *string, first, last *int, query string, typeArg model.SearchType) (*model.SearchResultItemConnection, error) {
	a := connArgs{first: first, last: last, after: after, before: before}
	switch typeArg { //nolint:exhaustive // the other types are not implemented (default)
	case model.SearchTypeIssue:
		return q.r.searchIssues(ctx, a, query)
	case model.SearchTypeRepository:
		return q.r.searchRepos(ctx, a, query)
	case model.SearchTypeUser:
		return q.r.searchUsers(ctx, a, query)
	default:
		return nil, notImplementedArg("search(type: " + string(typeArg) + ")")
	}
}

func (r *Resolver) searchIssues(ctx context.Context, a connArgs, query string) (*model.SearchResultItemConnection, error) {
	v := viewerOf(ctx)
	parsed, err := search.ParseIssues(query, v)
	if err != nil {
		return nil, searchFault(err)
	}
	if err := parsed.CheckPermissions(ctx); err != nil {
		if errors.Is(err, auth.ErrIntegration) {
			return nil, integrationForbidden()
		}
		return nil, searchFault(err)
	}
	found, err := parsed.Find(ctx, r.pulls, v)
	switch {
	case errors.Is(err, prproj.ErrRollupState):
		return nil, notImplementedArg("search(query:) with status: qualifier and " + err.Error())
	case err != nil:
		return nil, fail(err, "Could not resolve to a search result.")
	}
	sort, order := parsed.Sort()
	if err := search.SortIssues(found, sort, order); err != nil {
		return nil, searchFault(err)
	}
	lexical := model.IssueSearchTypeLexical
	return searchResults(ctx, a, found,
		func(c *model.SearchResultItemConnection, total int) {
			c.IssueCount, c.IssueSearchType = total, &lexical
		},
		func(d prproj.SearchIssue) (model.SearchResultItem, error) { return searchNode(d, v) })
}

// searchRepos is search(type: REPOSITORY). REST refuses a flagged viewer's
// repository search and a scope that names nothing the viewer can see with a
// 422. What GraphQL says to a flagged viewer isn't known, so it isn't
// implemented; such a scope finds nothing, as in an issue search (believed).
func (r *Resolver) searchRepos(ctx context.Context, a connArgs, query string) (*model.SearchResultItemConnection, error) {
	v := viewerOf(ctx)
	parsed, err := search.ParseRepos(query)
	if err != nil {
		return nil, searchFault(err)
	}
	flagged, err := r.reader.Flagged(ctx, string(v))
	if err != nil {
		return nil, fmt.Errorf("search repositories: %w", err)
	}
	if flagged {
		return nil, notImplementedArg("search(type: REPOSITORY) as a flagged user")
	}
	for _, sc := range parsed.Scopes {
		if sc.Kind != search.ScopeOrg {
			continue
		}
		owner, err := r.reader.Owner(ctx, sc.Name)
		if err != nil && !errors.Is(err, orgproj.ErrNotFound) {
			return nil, fmt.Errorf("search scope: %w", err)
		}
		if err == nil && owner.Kind != orgproj.KindOrganization {
			return nil, notImplementedArg("search(query:) with org: naming a user") // as REST
		}
	}
	all, err := r.reader.SearchableRepos(ctx, v)
	if err != nil {
		return nil, fmt.Errorf("search repositories: %w", err)
	}
	found := slices.DeleteFunc(all, func(d orgproj.SearchRepo) bool { return !parsed.Match(d) })
	sort, order := parsed.Sort()
	if err := search.SortRepos(found, sort, order); err != nil {
		return nil, searchFault(err)
	}
	return searchResults(ctx, a, found,
		func(c *model.SearchResultItemConnection, total int) { c.RepositoryCount = total },
		func(d orgproj.SearchRepo) (model.SearchResultItem, error) { return repoModel(d.Repo, v) })
}

// searchUsers is search(type: USER): users and organisations, never bots or
// a flagged account.
func (r *Resolver) searchUsers(ctx context.Context, a connArgs, query string) (*model.SearchResultItemConnection, error) {
	parsed, err := search.ParseUsers(query)
	if err != nil {
		return nil, searchFault(err)
	}
	all, err := r.reader.SearchableAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("search users: %w", err)
	}
	found := slices.DeleteFunc(all, func(d orgproj.SearchAccount) bool { return !parsed.Match(d) })
	sort, order := parsed.Sort()
	search.SortUsers(found, sort, order)
	return searchResults(ctx, a, found,
		func(c *model.SearchResultItemConnection, total int) { c.UserCount = total },
		func(d orgproj.SearchAccount) (model.SearchResultItem, error) {
			if d.Kind != orgproj.KindOrganization {
				return userModel(d.Account), nil
			}
			o, err := r.reader.OrgByID(ctx, viewerOf(ctx), d.ID)
			if err != nil {
				return nil, fmt.Errorf("search users: %w", err)
			}
			return orgModel(o), nil
		})
}
