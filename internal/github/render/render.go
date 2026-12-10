// Package render is the little the twin knows of how GitHub renders a
// comment's Markdown (card 094): it doesn't render Markdown, so it serves the
// rendering only of a body whose rendering is certain, a single line of
// plain words, and says "not implemented" for any other.
package render

import (
	"html"
	"strings"
	"unicode"
)

// Plain reports whether a comment's body is certain to render as one
// paragraph holding exactly its text: one line of words separated by single
// spaces, using only letters, digits and the punctuation . , ! ? ; ( ) % (no
// Markdown syntax, no mention, link, issue reference, emoji code, quote or
// entity), not starting like a list item. Captured: "A comment after the
// merge." is <p dir="auto">A comment after the merge.</p> (media-types 54),
// and its text is the body (media-types 54, issues-graphql 56); everything
// else is believed to render more than that.
func Plain(body string) bool { return plainLine(body, false) }

// Text is a body's rendering as GitHub's bodyText gives it, with ok false
// for a body whose rendering isn't certain: paragraphs, each a Plain line
// (one that may also name a user, as @login), separated by one blank line,
// render as the paragraphs' text joined by a single newline. Captured:
// "Opened by a collaborator.\n\nMentions @ghtwin-admin." is
// "Opened by a collaborator.\nMentions @ghtwin-admin." (issues-graphql 11),
// and an empty body is "". A one-line body is its own text (Plain's
// captures).
func Text(body string) (text string, ok bool) {
	if body == "" {
		return "", true
	}
	paras := strings.Split(body, "\n\n")
	for _, p := range paras {
		if !plainLine(p, true) {
			return "", false
		}
	}
	return strings.Join(paras, "\n"), true
}

// plainLine is Plain for one line; mentions also allows a user named as
// @login, where the @ starts a word (the text of the link GitHub makes of
// it; believed to be the login as typed).
func plainLine(body string, mentions bool) bool {
	if body == "" || strings.Contains(body, "  ") || strings.TrimSpace(body) != body {
		return false
	}
	runes := []rune(body)
	for i, r := range runes {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ':
		case strings.ContainsRune(".,!?;()%", r):
		case mentions && r == '@' && (i == 0 || runes[i-1] == ' ') && i < len(runes)-1 && isWord(runes[i+1]):
		case r == '-' && i > 0 && i < len(runes)-1 && isWord(runes[i-1]) && isWord(runes[i+1]):
		default:
			return false
		}
	}
	// "1. x" and "1) x" start a list.
	digits := strings.TrimLeft(body, "0123456789")
	return digits == body || !strings.HasPrefix(digits, ".") && !strings.HasPrefix(digits, ")")
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// HTML is the body's rendering as GitHub's body_html and bodyHTML give it,
// for a Plain body (captured: media-types 54 and 55).
func HTML(body string) string {
	return `<p dir="auto">` + html.EscapeString(body) + `</p>`
}
