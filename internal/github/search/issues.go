package search

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Issue search (card 098): GET /search/issues and GraphQL's
// search(type: ISSUE) read one query the same way. The syntax is GitHub's
// docs' ("Searching issues and pull requests"): believed, except what
// issues-rest and issues-graphql recorded (a repo: scope with is:issue,
// is:open and label:, the missing q's 422, sort=comments). The qualifiers
// include those the issue lists' filters compute (card 093); unrecognised
// qualifiers return ErrNotImplemented, never ignored.

// in: fields of an issue.
const (
	inTitle    = "title"
	inBody     = "body"
	inComments = "comments"
)

// The values of is:, state: and type:'s kinds and of no:.
const (
	kindIssue = "issue"
	kindPull  = "pr"
	stateOpen = "open"
	noLabel   = "label"
	noMilest  = "milestone"
	noAssign  = "assignee"

	qualIs              = "is"
	qualState           = "state"
	qualReviewRequested = "review-requested"
)

// Issues is a parsed issue search.
type Issues struct {
	terms   [][]string
	negated []bool
	in      []string
	// Scopes are the repo:, org: and user: qualifiers, any of which an
	// issue's repository must meet.
	Scopes             []Scope
	filters            []func(prproj.SearchIssue) bool
	statusFilters      []issueStatusFilter
	usesReviewRequests bool // whether the projection needs to read current review requests
	// sort and order are a sort: qualifier's (GraphQL's only way to sort,
	// and REST's too), "" for none.
	sort, order string
}

// Sort is the sort: qualifier's sort and order, "" for none. The qualifier's
// form is created, updated or comments, with -asc or -desc after it
// (descending without one: believed, as the sort parameter's default).
func (is *Issues) Sort() (sort, order string) { return is.sort, is.order }

// ParseIssues reads an issue search. The qualifiers modelled are repo:,
// org:, user:, is:issue|pr|open|closed|merged|unmerged|locked|unlocked,
// state:, type: (issue or pr, else an issue type's name), author: (a login
// or @me), assignee:, mentions:, review-requested: (a login or @me), status:
// (success, failure or pending), label: (a comma between names is "or",
// repeated qualifiers "and"), milestone: (its title), no:label|milestone|assignee,
// reason:, in:title,body,comments, created:, updated:, closed: and
// comments:, each negatable with "-" but the scopes and in:. Every other
// qualifier (involves:, commenter:, reactions:, project:, language:, is:draft
// and the rest) is not implemented, as are AND, OR and NOT.
func ParseIssues(q string, viewer prproj.Viewer) (Issues, error) {
	p, err := parse(q)
	if err != nil {
		return Issues{}, err
	}
	out := Issues{terms: p.terms, negated: p.negated}
	for _, t := range p.qualifiers {
		if err := out.qualifier(t, viewer); err != nil {
			return Issues{}, err
		}
	}
	return out, nil
}

func (is *Issues) qualifier(t token, viewer prproj.Viewer) error {
	switch t.key {
	case ScopeUser, ScopeOrg, ScopeRepo:
		if t.negated {
			return fmt.Errorf("%w: a negated %s: qualifier", ErrNotImplemented, t.key)
		}
		if t.key == ScopeRepo && strings.Count(t.value, "/") != 1 {
			return badValue(t)
		}
		is.Scopes = append(is.Scopes, Scope{Kind: t.key, Name: t.value})
		return nil
	case "in":
		f, err := fields(t, inTitle, inBody, inComments)
		is.in = append(is.in, f...)
		return err
	case "sort":
		return is.sortBy(t)
	case "status":
		return is.addStatusFilter(t)
	case "author", qualReviewRequested:
		is.usesReviewRequests = is.usesReviewRequests || t.key == qualReviewRequested
		if strings.EqualFold(t.value, "@me") {
			t.value = string(viewer)
		}
	}
	f, err := issueFilter(t)
	if err != nil {
		return err
	}
	if t.negated {
		is.filters = append(is.filters, func(d prproj.SearchIssue) bool { return !f(d) })
	} else {
		is.filters = append(is.filters, f)
	}
	return nil
}

// sortBy reads a sort: qualifier: created, updated or comments, then -asc or
// -desc. The reactions and interactions sorts aren't implemented.
func (is *Issues) sortBy(t token) error {
	if t.negated || is.sort != "" {
		return badValue(t)
	}
	key, order, _ := strings.Cut(strings.ToLower(t.value), "-")
	if order != "" && order != orderAsc && order != orderDesc {
		return badValue(t)
	}
	switch key {
	case SortCreated, SortUpdated, SortComments:
		is.sort, is.order = key, order
		return nil
	}
	return badValue(t)
}

// issueFilter is a filtering qualifier's test.
func issueFilter(t token) (func(prproj.SearchIssue) bool, error) {
	switch t.key {
	case qualIs:
		return isFilter(t)
	case qualState:
		switch strings.ToLower(t.value) {
		case stateOpen:
			return func(d prproj.SearchIssue) bool { return d.State == prdomain.Open }, nil
		case stateClosed:
			return closedIssue, nil
		}
		return nil, badValue(t)
	case qualType:
		return issueTypeFilter(t.value), nil
	case "author":
		return func(d prproj.SearchIssue) bool { return t.value != "" && strings.EqualFold(d.Author.Login, t.value) }, nil
	case "assignee":
		return func(d prproj.SearchIssue) bool { return hasFold(d.Assignees, t.value) }, nil
	case "mentions":
		return func(d prproj.SearchIssue) bool { return hasFold(d.Mentions, t.value) }, nil
	case qualReviewRequested:
		return func(d prproj.SearchIssue) bool {
			return d.Pull != nil && t.value != "" && hasFold(d.RequestedReviewers, t.value)
		}, nil
	case "label":
		return labelFilter(t), nil
	case "milestone":
		return func(d prproj.SearchIssue) bool {
			return d.Milestone != nil && strings.EqualFold(d.Milestone.Title, t.value)
		}, nil
	case "no":
		return noFilter(t)
	case "reason":
		return reasonFilter(t)
	case qualCreated, "updated", "closed":
		return issueDate(t)
	case "comments":
		in, err := intRange(t)
		if err != nil {
			return nil, err
		}
		return func(d prproj.SearchIssue) bool { return in(d.Comments) }, nil
	}
	return nil, notImplemented(t)
}

// issueTypeFilter matches the issue/PR kind or a named issue type.
func issueTypeFilter(value string) func(prproj.SearchIssue) bool {
	switch strings.ToLower(value) {
	case kindIssue:
		return func(d prproj.SearchIssue) bool { return d.Pull == nil }
	case kindPull:
		return func(d prproj.SearchIssue) bool { return d.Pull != nil }
	default:
		return func(d prproj.SearchIssue) bool { return d.TypeName != "" && strings.EqualFold(d.TypeName, value) }
	}
}

// closedIssue is is:closed: a closed issue or pull request, a merged one
// included (believed: GitHub's docs, "is:closed").
func closedIssue(d prproj.SearchIssue) bool { return d.State != prdomain.Open }

// isFilter reads is:'s values.
func isFilter(t token) (func(prproj.SearchIssue) bool, error) {
	switch strings.ToLower(t.value) {
	case kindIssue:
		return func(d prproj.SearchIssue) bool { return d.Pull == nil }, nil
	case kindPull:
		return func(d prproj.SearchIssue) bool { return d.Pull != nil }, nil
	case stateOpen:
		return func(d prproj.SearchIssue) bool { return d.State == prdomain.Open }, nil
	case stateClosed:
		return closedIssue, nil
	case "merged":
		return func(d prproj.SearchIssue) bool { return d.State == prdomain.Merged }, nil
	case "unmerged":
		return func(d prproj.SearchIssue) bool { return d.Pull != nil && d.State != prdomain.Merged }, nil
	case "locked":
		return func(d prproj.SearchIssue) bool { return d.Locked }, nil
	case "unlocked":
		return func(d prproj.SearchIssue) bool { return !d.Locked }, nil
	}
	return nil, badValue(t)
}

// labelFilter is label:'s test: the issue has any of the names, comma
// separated, ignoring case.
func labelFilter(t token) func(prproj.SearchIssue) bool {
	names := strings.Split(t.value, ",")
	return func(d prproj.SearchIssue) bool {
		return slices.ContainsFunc(names, func(n string) bool { return hasFold(d.Labels, n) })
	}
}

// noFilter is no:label, no:milestone and no:assignee.
func noFilter(t token) (func(prproj.SearchIssue) bool, error) {
	switch strings.ToLower(t.value) {
	case noLabel:
		return func(d prproj.SearchIssue) bool { return len(d.Labels) == 0 }, nil
	case noMilest:
		return func(d prproj.SearchIssue) bool { return d.Milestone == nil }, nil
	case noAssign:
		return func(d prproj.SearchIssue) bool { return len(d.Assignees) == 0 }, nil
	}
	return nil, badValue(t)
}

// reasonFilter is reason:completed, reason:"not planned", reason:duplicate
// and reason:reopened, which a plain issue's state reason answers.
func reasonFilter(t token) (func(prproj.SearchIssue) bool, error) {
	var want prdomain.StateReason
	switch strings.ToLower(strings.ReplaceAll(t.value, "_", " ")) {
	case "completed":
		want = prdomain.Completed
	case "not planned":
		want = prdomain.NotPlanned
	case "duplicate":
		want = prdomain.Duplicate
	case "reopened":
		want = prdomain.Reopened
	default:
		return nil, badValue(t)
	}
	return func(d prproj.SearchIssue) bool { return d.StateReason == want }, nil
}

// issueDate is created:, updated: and closed:; a closed: test never matches
// an issue that is open.
func issueDate(t token) (func(prproj.SearchIssue) bool, error) {
	in, err := dateRange(t)
	if err != nil {
		return nil, err
	}
	switch t.key {
	case qualCreated:
		return func(d prproj.SearchIssue) bool { return in(d.CreatedAt) }, nil
	case "updated":
		return func(d prproj.SearchIssue) bool { return in(d.UpdatedAt) }, nil
	}
	return func(d prproj.SearchIssue) bool { return d.ClosedAt != nil && in(*d.ClosedAt) }, nil
}

// hasFold says whether the list has the name, ignoring case.
func hasFold(list []string, name string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.EqualFold(s, name) })
}

// Find reads the matches after CheckPermissions and before sorting and
// pagination. Read rollups only for status searches and only after the
// other predicates match, so an unmodelled rollup outside the search
// cannot fail the query.
func (is *Issues) Find(ctx context.Context, r *prproj.Reader, v prproj.Viewer) ([]prproj.SearchIssue, error) {
	all, err := r.SearchableIssues(ctx, v, is.usesReviewRequests)
	if err != nil {
		return nil, fmt.Errorf("read search candidates: %w", err)
	}
	var found []prproj.SearchIssue
	for _, d := range all {
		if !is.matchFields(d) {
			continue
		}
		if len(is.statusFilters) > 0 {
			state, err := r.SearchIssueRollupState(ctx, v, d.Pull)
			if err != nil {
				return nil, fmt.Errorf("read head rollup: %w", err)
			}
			if !is.matchStatus(state) {
				continue
			}
		}
		found = append(found, d)
	}
	return found, nil
}

// CheckPermissions runs before validating search scopes or reading matches.
// Like a mixed GraphQL rollup read, status search requires both source
// permissions from an installation token: even the result count could
// reveal data from the kind the token can't read.
func (is *Issues) CheckPermissions(ctx context.Context) error {
	g := auth.CredentialFrom(ctx).Installation
	if len(is.statusFilters) == 0 || g == nil {
		return nil
	}
	checks := auth.Permissions{{"checks": "read"}}
	statuses := auth.Permissions{{"statuses": "read"}}
	hasChecks, hasStatuses := checks.Permits(g.Permissions), statuses.Permits(g.Permissions)
	switch {
	case hasChecks && hasStatuses:
		return nil
	case hasChecks || hasStatuses:
		return fmt.Errorf("%w: status: qualifier with only one of checks:read and statuses:read", ErrNotImplemented)
	default:
		return auth.ErrIntegration
	}
}

func (is *Issues) addStatusFilter(t token) error {
	v := strings.ToLower(t.value)
	switch v {
	case string(prproj.RollupSuccess), string(prproj.RollupFailure), string(prproj.RollupPending):
		is.statusFilters = append(is.statusFilters, issueStatusFilter{state: prproj.RollupState(v), negated: t.negated})
		return nil
	}
	return badValue(t)
}

type issueStatusFilter struct {
	state   prproj.RollupState
	negated bool
}

func (is *Issues) matchStatus(state prproj.RollupState) bool {
	for _, f := range is.statusFilters {
		if (state == f.state) == f.negated {
			return false
		}
	}
	return true
}

// matchFields applies all predicates that don't need a rollup.
func (is *Issues) matchFields(d prproj.SearchIssue) bool {
	if len(is.Scopes) > 0 && !slices.ContainsFunc(is.Scopes, func(s Scope) bool { return s.covers(d.Repository) }) {
		return false
	}
	for _, f := range is.filters {
		if !f(d) {
			return false
		}
	}
	in := is.in
	if len(in) == 0 {
		in = []string{inTitle, inBody, inComments}
	}
	for i, term := range is.terms {
		found := slices.ContainsFunc(in, func(f string) bool { return issueHas(d, f, term) })
		if found == is.negated[i] {
			return false
		}
	}
	return true
}

// issueHas says whether an issue's field has the keyword.
func issueHas(d prproj.SearchIssue, field string, term []string) bool {
	switch field {
	case inTitle:
		return contains(d.Title, term)
	case inBody:
		return d.Body != nil && contains(*d.Body, term)
	}
	return slices.ContainsFunc(d.CommentBodies, func(c string) bool { return contains(c, term) })
}

// Issue sorts (GitHub's description). The reactions and interactions sorts
// aren't implemented: the search has no reaction counts to order by.
const (
	SortComments = "comments"
	SortCreated  = "created"
)

// SortIssues orders issues in place by sort and order: comments (the total
// count, as REST's list sorts by), created or updated, descending unless
// order is asc, and among equal values the lower ID first whichever the
// order (captured once: issues-rest 667, sort=comments with three comments
// each, listed #1 then #7). Without a sort the order is best match, and
// every result scores the same (the twin has no relevance model; GitHub's
// score was 1.0 in every capture), so it is newest first whatever order says
// (captured once: issues-rest 666 listed #7 before #1; created, updated and
// ID order can't be told apart there, and it is the opposite of the sorts'
// ties).
func SortIssues(items []prproj.SearchIssue, sort, order string) error {
	var key func(prproj.SearchIssue) int64
	switch sort {
	case "":
		sortBy(items, func(d prproj.SearchIssue) int64 { return unixNano(d.CreatedAt) }, func(d prproj.SearchIssue) int64 { return d.ID }, orderDesc)
		return nil
	case SortComments:
		key = func(d prproj.SearchIssue) int64 { return int64(d.TotalComments) }
	case SortCreated:
		key = func(d prproj.SearchIssue) int64 { return unixNano(d.CreatedAt) }
	case SortUpdated:
		key = func(d prproj.SearchIssue) int64 { return unixNano(d.UpdatedAt) }
	default:
		return fmt.Errorf("%w: sort=%s", ErrNotImplemented, sort)
	}
	desc := order != orderAsc
	slices.SortStableFunc(items, func(a, b prproj.SearchIssue) int {
		c := cmp.Compare(key(a), key(b))
		if desc {
			c = -c
		}
		return cmp.Or(c, cmp.Compare(a.ID, b.ID))
	})
	return nil
}
