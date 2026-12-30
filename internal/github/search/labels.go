package search

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
)

// Label search (card 098): GET /search/labels finds the labels of one
// repository by keywords in their names and descriptions. GitHub's docs say
// the endpoint takes no qualifiers, so any is ErrNotImplemented. Captured
// (issues-rest 343 and 669, both versions): q=cap found three labels whose
// names have the word (cap-a-a, cap-b-a and cap-new-a, in the first
// version), not the default labels, and q without repository_id was a 422.
// Terms match as a keyword does in the other searches: whole words, in
// order, in the name or the description (believed for the description).

// Labels is a parsed label search.
type Labels struct{ terms [][]string }

// ParseLabels reads a label search's q: keywords only, each of which a
// label's name or description must have (believed: all of them, as in the
// other searches).
func ParseLabels(q string) (Labels, error) {
	p, err := parse(q)
	if err != nil {
		return Labels{}, err
	}
	if len(p.qualifiers) > 0 {
		return Labels{}, fmt.Errorf("%w: the %s: qualifier (label search takes keywords only)", ErrNotImplemented, p.qualifiers[0].key)
	}
	for _, n := range p.negated {
		if n {
			return Labels{}, fmt.Errorf("%w: a negated keyword in a label search", ErrNotImplemented)
		}
	}
	return Labels{terms: p.terms}, nil
}

// Match says whether a label meets the search.
func (ls Labels) Match(l prdb.Label) bool {
	for _, term := range ls.terms {
		if !contains(l.Name, term) && (l.Description == nil || !contains(*l.Description, term)) {
			return false
		}
	}
	return true
}

// SortLabels orders labels in place by sort, created or updated, descending
// unless order is asc, with the ID as the tie-break in the same direction.
// Without a sort the order is best match: every result scores the same (the
// twin has no relevance model; GitHub's score was 1.0 in every capture), so
// it is the ID, ascending (believed; GitHub's order among equal scores
// followed no rule that issues-rest's first page shows: cap-new-a, the newest
// of the three, then cap-a-a, the oldest).
func SortLabels(labels []prdb.Label, sort, order string) error {
	var key func(prdb.Label) int64
	switch sort {
	case "":
	case SortCreated:
		key = func(l prdb.Label) int64 { return unixNano(l.CreatedAt) }
	case SortUpdated:
		key = func(l prdb.Label) int64 { return unixNano(l.UpdatedAt) }
	default:
		return fmt.Errorf("%w: sort=%s", ErrNotImplemented, sort)
	}
	sortBy(labels, key, func(l prdb.Label) int64 { return l.ID }, order)
	return nil
}
