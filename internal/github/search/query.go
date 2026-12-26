// Package search is GitHub's search syntax for users and repositories (card
// 071): the query (keywords and qualifiers, ranges and dates), what matches
// it and the order results come in. It works on what the projection reads
// (orgproj.SearchRepo and SearchAccount), so REST's GET /search/users and
// GET /search/repositories, and GraphQL's Query.search (cards 098 and 273),
// share one reading of a query.
//
// The syntax is GitHub's docs' ("Understanding the search syntax",
// "Searching for repositories", "Searching users"): believed, except what
// org-users recorded. A qualifier or form the twin doesn't model is
// ErrNotImplemented, never ignored: a search that silently drops part of its
// query hands back a plausible wrong list.
package search

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Errors. ErrNotImplemented is wrapped with what the twin can't do.
var (
	// ErrMissing is a query with nothing in it (captured: org-users, GET
	// /search/repositories without q is a 422 with code missing).
	ErrMissing = errors.New("search query missing")
	// ErrTooLong is a query over MaxLength characters (believed: GitHub's
	// docs, "Limitations on query length").
	ErrTooLong = errors.New("search query too long")
	// ErrNotImplemented is a part of a query the twin doesn't model.
	ErrNotImplemented = errors.New("not implemented")
)

// qualCreated is the created: qualifier, of repositories and users alike.
const (
	qualCreated = "created"
	qualType    = "type"
	qualSort    = "sort"
)

// The order parameter's values, and the state a closed issue has.
const (
	orderAsc    = "asc"
	orderDesc   = "desc"
	stateClosed = "closed"
)

// MaxLength is the longest query GitHub takes, in characters, qualifiers
// included (believed: GitHub's docs).
const MaxLength = 256

// A token is one part of a query: a keyword, or a qualifier key:value, and
// whether it is negated with a leading "-", or quoted from its start (so
// "NOT" in quotes is a word to look for).
type token struct {
	negated bool
	quoted  bool
	key     string // "" for a keyword
	value   string
}

// tokens splits a query on whitespace, keeping a double-quoted part (a
// phrase, or a qualifier's value) together.
func tokens(q string) ([]token, error) {
	var (
		out    []token
		cur    strings.Builder
		quoted bool
		has    bool
	)
	flush := func() {
		if has {
			out = append(out, readToken(cur.String()))
		}
		cur.Reset()
		has = false
	}
	for _, c := range q {
		switch {
		case c == '"':
			quoted = !quoted
			cur.WriteRune(c)
			has = true
		case unicode.IsSpace(c) && !quoted:
			flush()
		default:
			cur.WriteRune(c)
			has = true
		}
	}
	if quoted {
		return nil, fmt.Errorf("%w: a query with an unclosed quote", ErrNotImplemented)
	}
	flush()
	return out, nil
}

// readToken reads one whitespace-separated part.
func readToken(s string) token {
	var t token
	if len(s) > 1 && s[0] == '-' {
		t.negated, s = true, s[1:]
	}
	if i := strings.IndexByte(s, ':'); i > 0 && !strings.Contains(s[:i], `"`) {
		t.key, s = strings.ToLower(s[:i]), s[i+1:]
	}
	t.quoted = t.key == "" && strings.HasPrefix(s, `"`)
	t.value = strings.Trim(s, `"`)
	return t
}

// GitHub's boolean operators. Only NOT is modelled: no document says how AND
// and OR group with each other and with the qualifiers.
const (
	opAnd = "AND"
	opOr  = "OR"
	opNot = "NOT"
)

// maxOperators is how many operators a query may have (GitHub's REST docs,
// "Limitations on query length"). The words of the refusal past it aren't
// known, so it isn't implemented.
const maxOperators = 5

func operator(t token) bool {
	return t.key == "" && !t.negated && !t.quoted && (t.value == opAnd || t.value == opOr || t.value == opNot)
}

// foldNot turns each NOT and the keyword after it into the keyword negated,
// as "-" does (believed: GitHub's docs, "Understanding the search syntax",
// "Exclude certain results"). They say it works for string keywords alone,
// not numerals or dates, and don't say what it does before anything else, so
// that isn't implemented; nor are AND and OR.
func foldNot(ts []token) ([]token, error) {
	out := make([]token, 0, len(ts))
	operators := 0
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		if !operator(t) {
			out = append(out, t)
			continue
		}
		if t.value != opNot {
			return nil, fmt.Errorf("%w: the %s operator", ErrNotImplemented, t.value)
		}
		if operators++; operators > maxOperators {
			return nil, fmt.Errorf("%w: more than five operators", ErrNotImplemented)
		}
		i++
		if i == len(ts) || ts[i].key != "" || ts[i].negated || operator(ts[i]) || !strings.ContainsFunc(ts[i].value, unicode.IsLetter) {
			return nil, fmt.Errorf("%w: the NOT operator before anything but a word", ErrNotImplemented)
		}
		word := ts[i]
		word.negated = true
		out = append(out, word)
	}
	return out, nil
}

// parsed is what every query has: its keywords, each as its words, and
// whether each is negated, and its qualifiers.
type parsed struct {
	terms      [][]string
	negated    []bool
	qualifiers []token
}

func parse(q string) (parsed, error) {
	if strings.TrimSpace(q) == "" {
		return parsed{}, ErrMissing
	}
	if len([]rune(q)) > MaxLength {
		return parsed{}, ErrTooLong
	}
	ts, err := tokens(q)
	if err != nil {
		return parsed{}, err
	}
	if ts, err = foldNot(ts); err != nil {
		return parsed{}, err
	}
	var p parsed
	for _, t := range ts {
		if t.key != "" {
			p.qualifiers = append(p.qualifiers, t)
			continue
		}
		w := words(t.value)
		if len(w) == 0 {
			continue
		}
		p.terms, p.negated = append(p.terms, w), append(p.negated, t.negated)
	}
	return p, nil
}

// sorting is what a query's sort: qualifier asks, "" for none.
type sorting struct{ sort, order string }

// Sort is the sort: qualifier's sort and order, "" for none. The qualifier's
// form is one of the sort parameter's values, with -asc or -desc after it
// (descending without one: believed, as the sort parameter's default).
func (s *sorting) Sort() (sort, order string) { return s.sort, s.order }

// read reads a sort: qualifier: one of known, then -asc or -desc. A second
// one isn't implemented, nor a negated one.
func (s *sorting) read(t token, known ...string) error {
	key, order, _ := strings.Cut(strings.ToLower(t.value), "-")
	if t.negated || s.sort != "" || !slices.Contains(known, key) || order != "" && order != orderAsc && order != orderDesc {
		return badValue(t)
	}
	s.sort, s.order = key, order
	return nil
}

// words are a text's words as search compares them: its runs of letters
// and digits, lower case. believed: GitHub splits names and logins on
// punctuation (captured: "sandbox" finds sandbox-a and private-sandbox,
// "ghtwin" finds ghtwin-lab with in:login, and "ghtwin-alpha" finds
// ghtwin-alpha but not ghtwin-bravo, so a keyword's words must all match,
// together and in order). Whether a word matches a longer one by its prefix
// isn't known; it doesn't here.
func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c)
	})
}

// contains says whether the text has the keyword's words, together and in
// order.
func contains(text string, term []string) bool {
	w := words(text)
	for i := 0; i+len(term) <= len(w); i++ {
		match := true
		for j, t := range term {
			if w[i+j] != t {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// notImplemented is the error for a qualifier the twin doesn't model.
func notImplemented(t token) error {
	return fmt.Errorf("%w: the %s: qualifier", ErrNotImplemented, t.key)
}

// badValue is the error for a qualifier value the twin can't read.
func badValue(t token) error {
	return fmt.Errorf("%w: %s:%s", ErrNotImplemented, t.key, t.value)
}

// intRange reads a number qualifier's value: n, >n, >=n, <n, <=n, a..b, with
// * for an open end (GitHub's docs, "Query for values between a range").
func intRange(t token) (func(int) bool, error) {
	lo, hi, err := bounds(t.value, func(s string) (lower, upper int64, err error) {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("%w: %w", ErrNotImplemented, err)
		}
		return n, n + 1, nil
	})
	if err != nil {
		return nil, badValue(t)
	}
	return func(n int) bool { return int64(n) >= lo && int64(n) < hi }, nil
}

// Open ends of a range.
const (
	minBound = -1 << 62
	maxBound = 1 << 62
)

// bounds reads a range as a half-open interval [lower, upper) of int64s,
// where read gives one value's own interval (a number is [n, n+1), a day is
// its 24 hours).
func bounds(v string, read func(string) (lower, upper int64, err error)) (lower, upper int64, err error) {
	value := func(s string, open int64) (lo, hi int64, err error) {
		if s == "*" {
			return open, open, nil
		}
		return read(s)
	}
	if a, b, ok := strings.Cut(v, ".."); ok {
		lo, _, err := value(a, minBound)
		if err != nil {
			return 0, 0, err
		}
		_, hi, err := value(b, maxBound)
		return lo, hi, err
	}
	for _, op := range []string{">=", "<=", ">", "<"} {
		rest, ok := strings.CutPrefix(v, op)
		if !ok {
			continue
		}
		lo, hi, err := read(rest)
		if err != nil {
			return 0, 0, err
		}
		switch op {
		case ">=":
			return lo, maxBound, nil
		case "<=":
			return minBound, hi, nil
		case ">":
			return hi, maxBound, nil
		default:
			return minBound, lo, nil
		}
	}
	return read(v)
}

// dateLayouts are the forms a date qualifier takes (GitHub's docs: ISO 8601
// dates, with an optional time and offset; a time without an offset is
// UTC, believed).
var dateLayouts = []string{"2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05", "2006-01-02"} //nolint:gochecknoglobals // constant layouts

// dateRange reads a date qualifier's value, as intRange does.
func dateRange(t token) (func(time.Time) bool, error) {
	lo, hi, err := dateBounds(t.value)
	if err != nil {
		return nil, badValue(t)
	}
	return func(at time.Time) bool { s := at.Unix(); return s >= lo && s < hi }, nil
}

// dateBounds reads a date or a range of them as [lower, upper) in Unix seconds. A
// date alone is its whole day in UTC (believed), and a time its second.
func dateBounds(v string) (lower, upper int64, err error) {
	return bounds(v, func(s string) (lower, upper int64, err error) {
		for i, layout := range dateLayouts {
			d, err := time.Parse(layout, s)
			if err != nil {
				continue
			}
			span := time.Second
			if i == len(dateLayouts)-1 {
				span = 24 * time.Hour
			}
			return d.Unix(), d.Add(span).Unix(), nil
		}
		return 0, 0, ErrNotImplemented
	})
}

// Dates reads a range of dates outside a query, as a parameter that takes the
// created: qualifier's syntax has it: [from, to), either zero if it is open.
func Dates(v string) (from, to time.Time, err error) {
	lo, hi, err := dateBounds(v)
	if err != nil {
		return from, to, fmt.Errorf("%w: the dates %q", ErrNotImplemented, v)
	}
	if lo != minBound {
		from = time.Unix(lo, 0).UTC()
	}
	if hi != maxBound {
		to = time.Unix(hi, 0).UTC()
	}
	return from, to, nil
}

// boolValue reads true or false.
func boolValue(t token) (bool, error) {
	switch strings.ToLower(t.value) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, badValue(t)
}

// fields reads an in: qualifier's comma-separated fields, each one of
// known, or else not implemented: ErrNotImplemented for the one the twin
// can't search.
func fields(t token, known ...string) ([]string, error) {
	if t.negated {
		return nil, fmt.Errorf("%w: a negated in: qualifier", ErrNotImplemented)
	}
	var out []string
	for f := range strings.SplitSeq(strings.ToLower(t.value), ",") {
		ok := false
		for _, k := range known {
			ok = ok || f == k
		}
		if !ok {
			return nil, fmt.Errorf("%w: in:%s", ErrNotImplemented, f)
		}
		out = append(out, f)
	}
	return out, nil
}
