package graphql

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/search"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Query.search for issues (card 098, docs/graphql-pull-requests.md#search):
// search(type: ISSUE, query: ...) finds the issues and pull requests the
// viewer can read, by the syntax REST's GET /search/issues reads
// (internal/github/search). Recorded in issues-graphql 155 and 156, both
// answered while GitHub's index left out the lab admin's issues (declared:
// causeSearchHidden): issueCount, pageInfo and nodes of a repo: and is:issue
// query, and of one with is:open and label:. Believed: the sort: qualifier
// as the only way to sort, the counts of the types not searched (0), the
// cursors (positions as "cursor:N", which is how GitHub's search cursors read
// when decoded), issueSearchType LEXICAL and no fallback reason. Other types
// (REPOSITORY, USER, DISCUSSION, ISSUE_ADVANCED, ISSUE_HYBRID,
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

// searchPositions pages the found issues by position, with search's cursors.
func searchPositions(found []prproj.SearchIssue, p projection.PageArgs) (projection.Paged[prproj.SearchIssue], error) {
	var err error
	if p.After != "" {
		if p.After, err = fromSearchCursor(p.After); err != nil {
			return projection.Paged[prproj.SearchIssue]{}, err
		}
	}
	if p.Before != "" {
		if p.Before, err = fromSearchCursor(p.Before); err != nil {
			return projection.Paged[prproj.SearchIssue]{}, err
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

// Search is Query.search: only type ISSUE, over issues and pull requests.
func (q queryResolver) Search(ctx context.Context, after, before *string, first, last *int, query string, typeArg model.SearchType) (*model.SearchResultItemConnection, error) {
	if typeArg != model.SearchTypeIssue {
		return nil, notImplementedArg("search(type: " + string(typeArg) + ")")
	}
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
	found, err := parsed.Find(ctx, q.r.pulls, v)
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
	a := connArgs{first: first, last: last, after: after, before: before, field: "search"}
	return serve(ctx, a, true,
		func(p projection.PageArgs) (projection.Paged[prproj.SearchIssue], error) {
			return searchPositions(found, p)
		},
		func(page projection.Paged[prproj.SearchIssue], fault bool) (*model.SearchResultItemConnection, error) {
			lexical := model.IssueSearchTypeLexical
			c := &model.SearchResultItemConnection{IssueCount: page.Total, IssueSearchType: &lexical, PageInfo: pageInfo(page)}
			if fault {
				return c, nil
			}
			c.Nodes, c.Edges = make([]model.SearchResultItem, len(page.Items)), make([]*model.SearchResultItemEdge, len(page.Items))
			for i, d := range page.Items {
				n, err := searchNode(d, v)
				if err != nil {
					return nil, err
				}
				c.Nodes[i], c.Edges[i] = n, &model.SearchResultItemEdge{Cursor: page.Cursors[i], Node: n}
			}
			return c, nil
		})
}
