package search

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Scope is a user:, org: or repo: qualifier: what a search is limited to.
// GitHub answers 422 when one names something that doesn't exist or the
// viewer can't see (believed), which the API checks before it searches.
type Scope struct {
	// Kind is the qualifier's key: user, org or repo.
	Kind string
	// Name is a login, or a repository's owner/name, as given.
	Name string
}

// The scope qualifiers.
const (
	ScopeUser = "user"
	ScopeOrg  = "org"
	ScopeRepo = "repo"
)

// in: fields of a repository. readme isn't modelled (the twin has no
// README content index).
const (
	inName        = "name"
	inDescription = "description"
	inTopics      = "topics"
	inReadme      = "readme"
)

// Repos is a parsed repository search.
type Repos struct {
	terms   [][]string
	negated []bool
	in      []string
	// Scopes are the user:, org: and repo: qualifiers, any of which a
	// repository must meet (believed: GitHub's docs say several user: or
	// repo: qualifiers widen the search).
	Scopes  []Scope
	forks   string // "" (none), "true" (with forks) or "only"
	sorting        // stars, forks or updated
	filters []func(orgproj.SearchRepo) bool
}

// ParseRepos reads a repository search. The qualifiers modelled are user:,
// org:, repo:, in:name,description,topics, is:public|private,
// fork:true|only, archived:, template:, mirror:, stars:, forks:, size:,
// topics:, topic:, created:, pushed: and sort:stars|forks|updated, each
// negatable with "-" but the scopes, in:, fork: and sort:. language: is not
// implemented: the twin doesn't detect a repository's language (REST's
// language is null), so the search would be a silent empty list. So is every
// other qualifier (license:, good-first-issues:, help-wanted-issues:,
// followers: and GitHub's others), user:@me, and is:internal (the twin has
// no internal repositories: Enterprise Cloud's).
func ParseRepos(q string) (Repos, error) {
	p, err := parse(q)
	if err != nil {
		return Repos{}, err
	}
	out := Repos{terms: p.terms, negated: p.negated}
	for _, t := range p.qualifiers {
		if err := out.qualifier(t); err != nil {
			return Repos{}, err
		}
	}
	if slices.Contains(out.in, inReadme) {
		return Repos{}, fmt.Errorf("%w: in:readme (README contents aren't indexed)", ErrNotImplemented)
	}
	return out, nil
}

func (rs *Repos) qualifier(t token) error {
	switch t.key {
	case ScopeUser, ScopeOrg, ScopeRepo:
		if t.negated {
			return fmt.Errorf("%w: a negated %s: qualifier", ErrNotImplemented, t.key)
		}
		if t.key == ScopeRepo && strings.Count(t.value, "/") != 1 || strings.HasPrefix(t.value, "@") {
			return badValue(t)
		}
		rs.Scopes = append(rs.Scopes, Scope{Kind: t.key, Name: t.value})
		return nil
	case "in":
		f, err := fields(t, inName, inDescription, inTopics, inReadme)
		rs.in = append(rs.in, f...)
		return err
	case "fork":
		return rs.fork(t)
	case qualSort:
		return rs.read(t, SortStars, SortForks, SortUpdated)
	}
	f, err := repoFilter(t)
	if err != nil {
		return err
	}
	if t.negated {
		rs.filters = append(rs.filters, func(r orgproj.SearchRepo) bool { return !f(r) })
	} else {
		rs.filters = append(rs.filters, f)
	}
	return nil
}

// fork reads fork:true (forks too) and fork:only (forks alone). Without
// it a search leaves forks out (believed: GitHub's docs, "By default, forks
// are not shown in search results").
func (rs *Repos) fork(t token) error {
	v := strings.ToLower(t.value)
	if t.negated || (v != "true" && v != "only") {
		return badValue(t)
	}
	rs.forks = v
	return nil
}

// repoFilter is a filtering qualifier's test.
func repoFilter(t token) (func(orgproj.SearchRepo) bool, error) {
	switch t.key {
	case "is":
		switch v := orgdomain.Visibility(strings.ToLower(t.value)); v {
		case orgdomain.Public, orgdomain.Private:
			return func(r orgproj.SearchRepo) bool { return r.Visibility == v }, nil
		}
		return nil, badValue(t)
	case "archived":
		want, err := boolValue(t)
		return func(r orgproj.SearchRepo) bool { return r.Archived == want }, err
	case "template":
		// believed: GitHub's docs, "Search based on whether a repository is a
		// template".
		want, err := boolValue(t)
		return func(r orgproj.SearchRepo) bool { return r.IsTemplate == want }, err
	case "mirror":
		// No event makes a mirror, so every repository is mirror:false, as
		// GraphQL's isMirror and REST's mirror_url say (believed: GitHub's
		// docs, "Search based on whether a repository is a mirror").
		want, err := boolValue(t)
		return func(orgproj.SearchRepo) bool { return !want }, err
	case "topic":
		name := strings.ToLower(t.value)
		return func(r orgproj.SearchRepo) bool { return slices.Contains(r.TopicNames(), name) }, nil
	case "stars", "forks", "size", "topics":
		in, err := intRange(t)
		if err != nil {
			return nil, err
		}
		count := map[string]func(orgproj.SearchRepo) int{
			"stars":  func(r orgproj.SearchRepo) int { return r.Stars },
			"forks":  func(r orgproj.SearchRepo) int { return r.Forks },
			"size":   func(r orgproj.SearchRepo) int { return r.Size },
			"topics": func(r orgproj.SearchRepo) int { return len(r.Topics) },
		}[t.key]
		return func(r orgproj.SearchRepo) bool { return in(count(r)) }, nil
	case qualCreated, "pushed":
		in, err := dateRange(t)
		if err != nil {
			return nil, err
		}
		if t.key == qualCreated {
			return func(r orgproj.SearchRepo) bool { return in(r.CreatedAt) }, nil
		}
		return func(r orgproj.SearchRepo) bool { return r.PushedAt != nil && in(*r.PushedAt) }, nil
	}
	return nil, notImplemented(t)
}

// Match says whether a repository meets the search.
func (rs *Repos) Match(r orgproj.SearchRepo) bool {
	switch {
	case rs.forks == "" && r.Fork, rs.forks == "only" && !r.Fork:
		return false
	case len(rs.Scopes) > 0 && !slices.ContainsFunc(rs.Scopes, func(s Scope) bool { return s.covers(r.Repo) }):
		return false
	}
	for _, f := range rs.filters {
		if !f(r) {
			return false
		}
	}
	in := rs.in
	if len(in) == 0 {
		in = []string{inName, inDescription, inTopics}
	}
	for i, term := range rs.terms {
		found := slices.ContainsFunc(in, func(f string) bool { return repoHas(r, f, term) })
		if found == rs.negated[i] {
			return false
		}
	}
	return true
}

// covers says whether the scope takes in the repository: user: names its
// owner, a user or an organisation (believed); org: its organisation; repo:
// it. Logins and names compare without case, as GitHub's do.
func (s Scope) covers(r orgproj.Repo) bool {
	switch s.Kind {
	case ScopeUser:
		return strings.EqualFold(r.Owner.Login, s.Name)
	case ScopeOrg:
		return r.Owner.Kind == orgproj.KindOrganization && strings.EqualFold(r.Owner.Login, s.Name)
	}
	return strings.EqualFold(r.FullName(), s.Name)
}

// repoHas says whether a repository's field has the keyword.
func repoHas(r orgproj.SearchRepo, field string, term []string) bool {
	switch field {
	case inName:
		return contains(r.Name, term)
	case inDescription:
		return r.Description != nil && contains(*r.Description, term)
	}
	return slices.ContainsFunc(r.TopicNames(), func(t string) bool { return contains(t, term) })
}

// Repository sorts (GitHub's description). help-wanted-issues is not
// implemented: no document says which issues it counts.
const (
	SortStars            = "stars"
	SortForks            = "forks"
	SortUpdated          = "updated"
	SortHelpWantedIssues = "help-wanted-issues"
)

// SortRepos orders repositories in place by sort and order: stars, forks
// or updated (updated_at), descending unless order is asc, with the ID as
// the tie-break in the same direction (as the twin's other listings). Any
// other sort, and none, is best match: every result scores the same (the
// twin has no relevance model; GitHub's score was 1.0 in every capture), so
// it is the ID, ascending (believed; GitHub's order among equal scores
// follows no rule the captures show, declared).
func SortRepos(repos []orgproj.SearchRepo, sort, order string) error {
	var key func(orgproj.SearchRepo) int64
	switch sort {
	case SortStars:
		key = func(r orgproj.SearchRepo) int64 { return int64(r.Stars) }
	case SortForks:
		key = func(r orgproj.SearchRepo) int64 { return int64(r.Forks) }
	case SortUpdated:
		key = func(r orgproj.SearchRepo) int64 { return unixNano(r.UpdatedAt) }
	case SortHelpWantedIssues:
		return fmt.Errorf("%w: sort=%s", ErrNotImplemented, sort)
	}
	sortBy(repos, key, func(r orgproj.SearchRepo) int64 { return r.ID }, order)
	return nil
}

// sortBy sorts by key then ID, descending unless order is asc, or by ID
// ascending when there is no key (best match).
func sortBy[T any](items []T, key, id func(T) int64, order string) {
	if key == nil {
		slices.SortStableFunc(items, func(a, b T) int { return cmp.Compare(id(a), id(b)) })
		return
	}
	desc := order != orderAsc
	slices.SortStableFunc(items, func(a, b T) int {
		c := cmp.Or(cmp.Compare(key(a), key(b)), cmp.Compare(id(a), id(b)))
		if desc {
			return -c
		}
		return c
	})
}

func unixNano(t time.Time) int64 { return t.UnixNano() }
