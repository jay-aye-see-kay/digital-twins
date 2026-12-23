package prdomain

import (
	"strings"
	"unicode/utf8"
)

// Which branches a protection rule's pattern matches, and which rule a
// branch gets (docs/domain-branch-protection.md#the-rule). GitHub's docs say
// it matches with Ruby's File.fnmatch and File::FNM_PATHNAME, so this is that
// function (dir.c of Ruby 2.6), byte for byte, without the flags GitHub
// doesn't set. path.Match isn't it: it has no "**/" and lets a wildcard match
// a leading dot.

// EffectivePattern is the index of the pattern whose rule a branch gets, or
// -1 for none: the branch's exact name, else the first pattern that matches
// it. patterns are a repository's rules', in the order the rules were made.
// It is the one precedence rule, which the domain and the projection share.
func EffectivePattern(patterns []string, branch string) int {
	wildcard := -1
	for i, p := range patterns {
		switch {
		case p == branch:
			return i
		case wildcard < 0 && MatchesBranch(p, branch):
			wildcard = i
		}
	}
	return wildcard
}

// MatchesBranch says whether a rule's pattern matches a branch's name,
// existing or not, as File.fnmatch(pattern, branch, File::FNM_PATHNAME).
func MatchesBranch(pattern, branch string) bool {
	p, s := pattern, branch
	// Where to go on after a "**/" whose rest didn't match here: the pattern
	// after it, and the path part it was tried at.
	var afterDirs, tried string
	inDirs := false
	for {
		for strings.HasPrefix(p, "**/") {
			p = p[len("**/"):]
			afterDirs, tried, inDirs = p, s, true
		}
		restP, restS, ok := matchPart(p, s)
		if ok {
			restS = fromSlash(restS)
			if restP != "" && restS != "" {
				p, s = restP[1:], restS[1:]
				continue
			}
			if restP == "" && restS == "" {
				return true
			}
		}
		// Let the last "**/" take one more directory, but not a hidden one.
		if !inDirs || strings.HasPrefix(tried, ".") {
			return false
		}
		next := fromSlash(tried)
		if next == "" {
			return false
		}
		tried = next[1:]
		p, s = afterDirs, tried
	}
}

// fromSlash is a path from its first "/" on, "" without one.
func fromSlash(s string) string {
	if i := strings.IndexByte(s, '/'); i >= 0 {
		return s[i:]
	}
	return ""
}

// matchPart matches the first path part of a pattern against the first of a
// name. On a match it returns what is left of each: restP at the pattern's
// next "/" or end, restS anywhere in the name's part (a last "*" takes the
// rest of it unread).
func matchPart(p, s string) (restP, restS string, ok bool) {
	if strings.HasPrefix(s, ".") && !strings.HasPrefix(unescape(p), ".") {
		return "", "", false // a wildcard doesn't match a leading dot
	}
	// Where to go on when what follows the last "*" doesn't match here.
	var afterStar, tried string
	star := false
	for {
		switch {
		case strings.HasPrefix(p, "*"):
			p = strings.TrimLeft(p, "*")
			if atPartEnd(unescape(p)) {
				return unescape(p), s, true
			}
			if atPartEnd(s) {
				return "", "", false
			}
			afterStar, tried, star = p, s, true
			continue
		case atPartEnd(s):
			p = unescape(p)
			return p, s, atPartEnd(p)
		}
		if next, took, one := matchOne(p, s); one {
			p, s = next, s[took:]
			continue
		}
		if !star {
			return "", "", false
		}
		_, n := utf8.DecodeRuneInString(tried)
		tried = tried[n:]
		p, s = afterStar, tried
	}
}

// matchOne matches the pattern's next element, "?", a set or a character,
// against the name's next character, which there is: the pattern after it,
// and the character's length.
func matchOne(p, s string) (next string, took int, ok bool) {
	c, n := utf8.DecodeRuneInString(s)
	switch {
	case strings.HasPrefix(p, "?"):
		return p[1:], n, true
	case strings.HasPrefix(p, "["):
		next, ok = matchSet(p[1:], c)
		return next, n, ok
	}
	p = unescape(p)
	if atPartEnd(p) || !strings.HasPrefix(p, s[:n]) {
		return "", 0, false
	}
	return p[n:], n, true
}

// matchSet matches a set, whose "[" was read, against a character: the
// pattern after the set's "]". A set that isn't closed matches nothing, not
// even itself, and a "]" closes it even when first.
func matchSet(p string, c rune) (next string, ok bool) {
	negated := strings.HasPrefix(p, "!") || strings.HasPrefix(p, "^")
	if negated {
		p = p[1:]
	}
	in := false
	for p != "" {
		if p[0] == ']' {
			return p[1:], in != negated
		}
		lo, rest := setRune(p)
		hi := lo
		if len(rest) > 1 && rest[0] == '-' && rest[1] != ']' {
			hi, rest = setRune(rest[1:])
		}
		// Ruby compares the ends themselves first, so a backwards range
		// ("[z-a]") still matches its ends.
		in = in || c == lo || c == hi || (lo < c && c < hi)
		p = rest
	}
	return "", false
}

// setRune is a set's next character, escaped or not.
func setRune(p string) (c rune, rest string) {
	p = unescape(p)
	c, n := utf8.DecodeRuneInString(p)
	return c, p[n:]
}

// unescape drops a "\" that escapes the next character, or that ends the
// pattern.
func unescape(p string) string { return strings.TrimPrefix(p, `\`) }

// atPartEnd says a pattern or a name is at the end of a path part.
func atPartEnd(s string) bool { return s == "" || s[0] == '/' }
