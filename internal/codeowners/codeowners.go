// Package codeowners reads a CODEOWNERS file: its lines, which of them owns a
// path, and what is wrong with it (docs/domain-branch-protection.md#codeowners).
// It knows the file alone: who an owner is, and whether they count, is the
// pull request domain's (prdomain.CodeOwners).
//
// The rules are GitHub's docs, "About code owners", and the error layout is
// the example of codeowners/errors in GitHub's REST description. All of it is
// believed.
package codeowners

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Paths are where GitHub looks for the file, in its order: the first one found
// is the repository's.
func Paths() []string { return []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"} }

// MaxSize is the size a file must be under to be loaded, 3 MB, in bytes.
const MaxSize = 3 << 20

// OwnerKind is how a line names an owner.
type OwnerKind int

// The ways to name an owner.
const (
	User  OwnerKind = iota // @login
	Team                   // @org/team
	Email                  // name@example.com
)

// Owner is an owner as a line names them, there or not.
type Owner struct {
	Kind OwnerKind
	// Text is the owner as written, and Column where, in characters from 1.
	Text   string
	Column int
	// Name is a user's login, a team's slug or the email address, and
	// Org a team's organisation.
	Name, Org string
}

// Rule is a valid line: a pattern and its owners, none for files nobody owns.
type Rule struct {
	// Line is the line's number, from 1, and Source its text.
	Line    int
	Source  string
	Pattern string
	Owners  []Owner

	match *regexp.Regexp
}

// File is a CODEOWNERS file read.
type File struct {
	rules  []Rule
	errors []Error
}

// Parse reads a file. A line with an error is skipped, and the others hold.
func Parse(text string) *File {
	f := &File{}
	n := 0
	for line := range strings.SplitSeq(text, "\n") {
		n++
		f.line(n, strings.TrimSuffix(line, "\r"))
	}
	return f
}

func (f *File) line(n int, source string) {
	words := split(source)
	if len(words) == 0 {
		return
	}
	pattern := words[0]
	bad := func(w word, kind, suggestion string) {
		f.errors = append(f.errors, Error{Line: n, Column: w.column, Source: source, Kind: kind, Suggestion: suggestion})
	}
	if suggestion, ok := checkPattern(pattern.text); !ok {
		bad(pattern, KindPattern, suggestion)
		return
	}
	r := Rule{Line: n, Source: source, Pattern: pattern.text, match: compile(pattern.text)}
	valid := true
	for _, w := range words[1:] {
		o, ok := parseOwner(w)
		if !ok {
			bad(w, KindOwner, "")
			valid = false
			continue
		}
		r.Owners = append(r.Owners, o)
	}
	if valid {
		f.rules = append(f.rules, r)
	}
}

// Rules are the valid lines, in order.
func (f *File) Rules() []Rule { return f.rules }

// Errors are what is wrong with the lines that were skipped, in order.
func (f *File) Errors() []Error { return f.errors }

// Match is the line that owns a path, the last that matches it, whether or not
// it names an owner. It is false when none does.
func (f *File) Match(path string) (Rule, bool) {
	for _, r := range slices.Backward(f.rules) {
		if r.match.MatchString(path) {
			return r, true
		}
	}
	return Rule{}, false
}

// word is a run of a line's characters that aren't blank.
type word struct {
	text   string
	column int
}

// split is a line's words up to its comment: a word that starts with #, first
// on the line or after others. A backslash keeps a blank in its word, as in
// gitignore.
func split(line string) []word {
	var (
		out     []word
		cur     strings.Builder
		start   int
		escaped bool
	)
	end := func() {
		if cur.Len() > 0 {
			out = append(out, word{cur.String(), start})
			cur.Reset()
		}
	}
	column := 0
	for _, c := range line {
		column++
		switch {
		case !escaped && (c == ' ' || c == '\t'):
			end()
			continue
		case cur.Len() == 0 && c == '#':
			return out
		case cur.Len() == 0:
			start = column
		}
		cur.WriteRune(c)
		escaped = c == '\\' && !escaped
	}
	end()
	return out
}

// tooManyStars is a run gitignore gives no meaning to.
var tooManyStars = regexp.MustCompile(`\*{3,}`)

// checkPattern is whether a pattern is valid, and what GitHub suggests for one
// that isn't, where its description has the words. Of gitignore's syntax,
// escaping a #, negating with ! and ranges in [ ] don't work (GitHub's docs).
func checkPattern(p string) (suggestion string, ok bool) {
	trailing := len(p) - len(strings.TrimRight(p, `\`))
	switch {
	case p == "/":
		return "The pattern `/` will never match anything, did you mean `*` instead?", false
	case tooManyStars.MatchString(p):
		return "Did you mean `" + tooManyStars.ReplaceAllString(p, "**") + "`?", false
	case strings.HasPrefix(p, "!"), strings.HasPrefix(p, `\#`), strings.ContainsAny(p, "[]"), trailing%2 == 1:
		return "", false
	}
	return "", true
}

// compile is a pattern as gitignore reads it, with GitHub's one difference: a
// last * stands for files of that directory and not for what is deeper.
func compile(pattern string) *regexp.Regexp {
	segs := strings.Split(pattern, "/")
	if last := len(segs) - 1; last > 0 && segs[last] == "" {
		segs[last] = "**" // a directory: everything under it
	}
	switch {
	case segs[0] == "":
		segs = segs[1:] // from the root
	case strings.Count(strings.TrimSuffix(pattern, "/"), "/") == 0 && segs[0] != "**":
		segs = append([]string{"**"}, segs...) // a name alone: at any depth
	}
	var re strings.Builder
	re.WriteString(`(?s)\A`)
	for i, seg := range segs {
		last := i == len(segs)-1
		switch {
		case seg == "**" && last:
			re.WriteString(`.+`)
		case seg == "**":
			re.WriteString(`(?:[^/]+/)*`)
		case !last:
			re.WriteString(glob(seg) + `/`)
		case seg == "*":
			re.WriteString(`[^/]+`)
		default:
			re.WriteString(glob(seg) + `(?:/.+)?`) // a directory by that name, too
		}
	}
	re.WriteString(`\z`)
	return regexp.MustCompile(re.String())
}

// glob is one segment of a pattern: * and ? stand for anything but a slash,
// and a backslash for the character after it.
func glob(seg string) string {
	var (
		re      strings.Builder
		escaped bool
	)
	for _, c := range seg {
		switch {
		case escaped:
			re.WriteString(regexp.QuoteMeta(string(c)))
			escaped = false
		case c == '\\':
			escaped = true
		case c == '*':
			re.WriteString(`[^/]*`)
		case c == '?':
			re.WriteString(`[^/]`)
		default:
			re.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return re.String()
}

var (
	loginText = regexp.MustCompile(`\A[A-Za-z0-9][A-Za-z0-9_-]*\z`)
	slugText  = regexp.MustCompile(`\A[A-Za-z0-9_-]+\z`)
	emailText = regexp.MustCompile(`\A[^@]+@[^@]+\z`)
)

// parseOwner reads an owner, false for an invalid one. An App's bot is one:
// "@app[bot]" isn't a login, and GitHub answers it with an Invalid owner
// (docs/domain-branch-protection.md#codeowners).
func parseOwner(w word) (Owner, bool) {
	o := Owner{Text: w.text, Column: w.column}
	name, at := strings.CutPrefix(w.text, "@")
	if !at {
		o.Kind, o.Name = Email, w.text
		return o, emailText.MatchString(w.text)
	}
	if org, slug, ok := strings.Cut(name, "/"); ok {
		o.Kind, o.Org, o.Name = Team, org, slug
		return o, loginText.MatchString(org) && slugText.MatchString(slug)
	}
	o.Name = name
	return o, loginText.MatchString(name)
}

// The kinds of error: the first two are the example's in GitHub's REST
// description, and the third is in answers people have quoted.
const (
	KindPattern = "Invalid pattern"
	KindOwner   = "Invalid owner"
	KindUnknown = "Unknown owner"
)

// Error is one thing wrong with a file.
type Error struct {
	Line, Column int
	Source       string
	Kind         string
	// Suggestion is empty where GitHub's is null.
	Suggestion string
}

// Message is the error laid out for a terminal, a caret under its column.
func (e Error) Message() string {
	head := fmt.Sprintf("%s on line %d:", e.Kind, e.Line)
	if e.Suggestion != "" {
		head += " " + e.Suggestion
	}
	before := e.Source
	for i := range e.Source {
		if utf8.RuneCountInString(e.Source[:i]) == e.Column-1 {
			before = e.Source[:i]
			break
		}
	}
	pad := strings.Map(func(c rune) rune {
		if c == '\t' {
			return c
		}
		return ' '
	}, before)
	return head + "\n\n  " + e.Source + "\n  " + pad + "^"
}

// Unknown is the error for an owner of the line who isn't there or can't own:
// the line holds without them.
func (r Rule) Unknown(o Owner) Error {
	e := Error{Line: r.Line, Column: o.Column, Source: r.Source, Kind: KindUnknown}
	switch o.Kind {
	case User:
		e.Suggestion = "make sure " + o.Text + " exists and has write access to the repository"
	case Team:
		e.Suggestion = "make sure the team " + o.Text + " exists, is publicly visible, and has write access to the repository"
	case Email:
	}
	return e
}
