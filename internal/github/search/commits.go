package search

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Commit search (card 112): GET /search/commits. The syntax is GitHub's
// docs' ("Searching commits"): believed, as no lab recording has an answer
// yet (git-rest's two asked as the flagged admin and got the flagged 422,
// which flaggedSearch gives). Keywords match the message. Only each
// repository's default branch is searched (GitHub's docs). The qualifiers
// modelled are the scopes (user:, org:, repo:), author: and committer: (a
// login), author-name:, committer-name:, author-email:, committer-email:,
// author-date:, committer-date:, merge:, hash:, parent:, tree: and
// is:public|private, each but the scopes negatable with "-"; any other is
// ErrNotImplemented, never ignored.

// CommitHit is a commit on a repository's default branch, and the
// repository.
type CommitHit struct {
	Repo   orgproj.Repo
	Commit prproj.Commit
}

// Commits is a parsed commit search.
type Commits struct {
	terms   [][]string
	negated []bool
	// Scopes are the user:, org: and repo: qualifiers, any of which a
	// commit's repository must meet, as repository search's.
	Scopes  []Scope
	filters []func(CommitHit) bool
}

// ParseCommits reads a commit search.
func ParseCommits(q string) (Commits, error) {
	p, err := parse(q)
	if err != nil {
		return Commits{}, err
	}
	out := Commits{terms: p.terms, negated: p.negated}
	for _, t := range p.qualifiers {
		if err := out.qualifier(t); err != nil {
			return Commits{}, err
		}
	}
	return out, nil
}

func (cs *Commits) qualifier(t token) error {
	switch t.key {
	case ScopeUser, ScopeOrg, ScopeRepo:
		if t.negated {
			return fmt.Errorf("%w: a negated %s: qualifier", ErrNotImplemented, t.key)
		}
		if t.key == ScopeRepo && strings.Count(t.value, "/") != 1 {
			return badValue(t)
		}
		cs.Scopes = append(cs.Scopes, Scope{Kind: t.key, Name: t.value})
		return nil
	}
	f, err := commitFilter(t)
	if err != nil {
		return err
	}
	if t.negated {
		cs.filters = append(cs.filters, func(h CommitHit) bool { return !f(h) })
	} else {
		cs.filters = append(cs.filters, f)
	}
	return nil
}

// minHash is the shortest hash: or parent: value read as a prefix of a SHA
// (believed: GitHub's docs show a full SHA; git's own shortest
// abbreviation is 4, GitHub's links 7).
const minHash = 7

// commitFilter is a filtering qualifier's test.
func commitFilter(t token) (func(CommitHit) bool, error) {
	if role, _, _ := strings.Cut(t.key, "-"); role == roleAuthor || role == roleCommitter {
		return identityFilter(t)
	}
	switch t.key {
	case "merge":
		want, err := boolValue(t)
		return func(h CommitHit) bool { return (len(h.Commit.ParentSHAs) > 1) == want }, err
	case "hash", "parent", "tree":
		v := strings.ToLower(t.value)
		if len(v) < minHash {
			return nil, badValue(t)
		}
		return func(h CommitHit) bool {
			switch t.key {
			case "hash":
				return strings.HasPrefix(h.Commit.SHA, v)
			case "tree":
				return strings.HasPrefix(h.Commit.TreeSHA, v)
			}
			return slices.ContainsFunc(h.Commit.ParentSHAs, func(p string) bool { return strings.HasPrefix(p, v) })
		}, nil
	case qualIs:
		switch v := strings.ToLower(t.value); v {
		case "public", "private":
			return func(h CommitHit) bool { return string(h.Repo.Visibility) == v }, nil
		}
		return nil, badValue(t)
	}
	return nil, notImplemented(t)
}

// The two roles a commit's identity qualifiers name.
const (
	roleAuthor    = "author"
	roleCommitter = "committer"
)

// identityFilter reads the author and committer qualifiers: a login (the
// account the commit's email belongs to), a name or an email, whole and
// without case (believed), or a date range of the commit's own dates.
func identityFilter(t token) (func(CommitHit) bool, error) {
	role, field, _ := strings.Cut(t.key, "-")
	who := func(h CommitHit) prproj.GitIdentity {
		if role == roleAuthor {
			return h.Commit.Author
		}
		return h.Commit.Committer
	}
	switch field {
	case "":
		return func(h CommitHit) bool {
			u := who(h).User
			return u != nil && strings.EqualFold(u.Login, t.value)
		}, nil
	case "name":
		return func(h CommitHit) bool { return strings.EqualFold(who(h).Name, t.value) }, nil
	case "email":
		return func(h CommitHit) bool { return strings.EqualFold(who(h).Email, t.value) }, nil
	case "date":
		in, err := dateRange(t)
		return func(h CommitHit) bool { return in(who(h).At) }, err
	}
	return nil, notImplemented(t)
}

// Match says whether a commit meets the search.
func (cs *Commits) Match(h CommitHit) bool {
	if len(cs.Scopes) > 0 && !slices.ContainsFunc(cs.Scopes, func(s Scope) bool { return s.covers(h.Repo) }) {
		return false
	}
	for _, f := range cs.filters {
		if !f(h) {
			return false
		}
	}
	for i, term := range cs.terms {
		if contains(h.Commit.Message, term) == cs.negated[i] {
			return false
		}
	}
	return true
}

// Commit sorts (GitHub's description).
const (
	SortAuthorDate    = "author-date"
	SortCommitterDate = "committer-date"
)

// SortCommits orders commits in place by sort and order: author-date or
// committer-date, descending unless order is asc. Without a sort the order
// is best match, and every result scores the same (the twin has no
// relevance model), so it is the committer date, newest first (believed,
// as issue search's best match). Ties keep the order they came in: the
// repositories by ID, each one's history as git log walks it.
func SortCommits(hits []CommitHit, sort, order string) error {
	var key func(CommitHit) int64
	switch sort {
	case "", SortCommitterDate:
		key = func(h CommitHit) int64 { return unixNano(h.Commit.Committer.At) }
	case SortAuthorDate:
		key = func(h CommitHit) int64 { return unixNano(h.Commit.Author.At) }
	default:
		return fmt.Errorf("%w: sort=%s", ErrNotImplemented, sort)
	}
	desc := sort == "" || order != orderAsc
	slices.SortStableFunc(hits, func(a, b CommitHit) int {
		c := cmp.Compare(key(a), key(b))
		if desc {
			return -c
		}
		return c
	})
	return nil
}
