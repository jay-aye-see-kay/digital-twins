package search

import (
	"cmp"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// in: fields of a user. email is the public email.
const (
	inLogin = "login"
	inEmail = "email"
)

// Users is a parsed user search.
type Users struct {
	terms   [][]string
	negated []bool
	in      []string
	filters []func(orgproj.SearchAccount) bool
	sorting // followers, repositories or joined
}

// ParseUsers reads a user search. The qualifiers modelled are
// in:login,name,email, type:user|org, repos: (public repositories),
// followers:, created:, location:, fullname: and
// sort:followers|repositories|joined, each negatable with "-" but in:, sort:
// and type: (whose negation GitHub ignores). language: (the languages of a
// user's repositories, which the twin doesn't detect), is:sponsorable and
// GitHub's other qualifiers are not implemented.
func ParseUsers(q string) (Users, error) {
	p, err := parse(q)
	if err != nil {
		return Users{}, err
	}
	out := Users{terms: p.terms, negated: p.negated}
	for _, t := range p.qualifiers {
		if t.key == "in" {
			f, err := fields(t, inLogin, inName, inEmail)
			if err != nil {
				return Users{}, err
			}
			out.in = append(out.in, f...)
			continue
		}
		if t.key == qualSort {
			if err := out.read(t, SortFollowers, SortRepositories, SortJoined); err != nil {
				return Users{}, err
			}
			continue
		}
		f, err := userFilter(t)
		if err != nil {
			return Users{}, err
		}
		if t.negated && t.key == qualType {
			// -type:org filters nothing: GitHub found ghtwin-lab, an
			// organisation, with the users (captured: search 066).
			continue
		}
		if t.negated {
			out.filters = append(out.filters, func(a orgproj.SearchAccount) bool { return !f(a) })
		} else {
			out.filters = append(out.filters, f)
		}
	}
	return out, nil
}

// userFilter is a filtering qualifier's test.
func userFilter(t token) (func(orgproj.SearchAccount) bool, error) {
	switch t.key {
	case qualType:
		kind := map[string]string{"user": orgproj.KindUser, "org": orgproj.KindOrganization}[strings.ToLower(t.value)]
		if kind == "" {
			return nil, badValue(t)
		}
		return func(a orgproj.SearchAccount) bool { return a.Kind == kind }, nil
	case "repos", "followers":
		in, err := intRange(t)
		if err != nil {
			return nil, err
		}
		if t.key == "repos" {
			return func(a orgproj.SearchAccount) bool { return in(a.PublicRepos) }, nil
		}
		return func(a orgproj.SearchAccount) bool { return in(a.Followers) }, nil
	case qualCreated:
		in, err := dateRange(t)
		return func(a orgproj.SearchAccount) bool { return in(a.CreatedAt) }, err
	case "location", "fullname":
		term := words(t.value)
		if len(term) == 0 {
			return nil, badValue(t)
		}
		return func(a orgproj.SearchAccount) bool {
			v := a.Location
			if t.key == "fullname" {
				v = a.Name
			}
			return v != nil && contains(*v, term)
		}, nil
	}
	return nil, notImplemented(t)
}

// Match says whether an account meets the search. Its keywords are looked
// for in the login, the name and the public email unless in: says which
// (believed: GitHub's docs).
func (us *Users) Match(a orgproj.SearchAccount) bool {
	for _, f := range us.filters {
		if !f(a) {
			return false
		}
	}
	in := us.in
	if len(in) == 0 {
		in = []string{inLogin, inName, inEmail}
	}
	for i, term := range us.terms {
		found := slices.ContainsFunc(in, func(f string) bool { return userHas(a, f, term) })
		if found == us.negated[i] {
			return false
		}
	}
	return true
}

func userHas(a orgproj.SearchAccount, field string, term []string) bool {
	switch field {
	case inLogin:
		return containsPrefix(a.Login, term)
	case inName:
		return a.Name != nil && contains(*a.Name, term)
	}
	return a.Email != nil && contains(*a.Email, term)
}

// User sorts (GitHub's description).
const (
	SortFollowers    = "followers"
	SortRepositories = "repositories"
	SortJoined       = "joined"
)

// SortUsers orders accounts in place: followers, repositories (public ones)
// or joined (created_at), descending unless order is asc, with ties in best
// match order whichever way (captured: search 071 and 072, sort=followers
// both ways, and 074, sort=repositories ascending, whose equals all come in
// best match's order); otherwise best match, whatever order asks. Every
// result scores 1.0 (as on GitHub, captured), so best match is GitHub's
// order among equal scores (bestMatchUsers).
func SortUsers(accounts []orgproj.SearchAccount, sort, order string) {
	var key func(orgproj.SearchAccount) int64
	switch sort {
	case SortFollowers:
		key = func(a orgproj.SearchAccount) int64 { return int64(a.Followers) }
	case SortRepositories:
		key = func(a orgproj.SearchAccount) int64 { return int64(a.PublicRepos) }
	case SortJoined:
		key = func(a orgproj.SearchAccount) int64 { return unixNano(a.CreatedAt) }
	}
	desc := order != orderAsc
	slices.SortStableFunc(accounts, func(a, b orgproj.SearchAccount) int {
		c := 0
		if key != nil {
			c = cmp.Compare(key(a), key(b))
			if desc {
				c = -c
			}
		}
		return cmp.Or(c, bestMatchUsers(a, b))
	})
}

// bestMatchUsers is user search's order among equal scores, believed (card
// 086): public repositories, then ID, both descending. It fits every order
// captured: ghtwin in:login (org-users 178 and its repeats: ghtwin-lab with
// 2 public repositories, then ghtwin-bravo, ghtwin-alpha and ghtwin-admin
// with none, newest first) and the search run's (ghtwin type:user, and the
// ties of every sort). Organisations first, then users newest first, fits
// them too: they differ only if a user owns a public repository, which none
// of the lab's does. The repository searches' best-match ties fit no rule
// (causeBestMatch in internal/fidelity), so this one is users' only.
func bestMatchUsers(a, b orgproj.SearchAccount) int {
	return cmp.Or(-cmp.Compare(a.PublicRepos, b.PublicRepos), -cmp.Compare(a.ID, b.ID))
}

// Describe is the error's text for the twin's 501: what of the query isn't
// implemented.
func Describe(err error) string {
	return strings.TrimPrefix(err.Error(), ErrNotImplemented.Error()+": ")
}

// containsPrefix is contains, but the keyword's last word may be the start
// of the text's word: ghtwin-al finds ghtwin-alpha by its login (captured:
// search 067). Only a login is known to match so.
func containsPrefix(text string, term []string) bool {
	if len(term) == 0 {
		return true
	}
	w := words(text)
	last := len(term) - 1
	for i := 0; i+len(term) <= len(w); i++ {
		if slices.Equal(w[i:i+last], term[:last]) && strings.HasPrefix(w[i+last], term[last]) {
			return true
		}
	}
	return false
}
