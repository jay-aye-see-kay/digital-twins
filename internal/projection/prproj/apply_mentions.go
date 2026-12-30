package prproj

import (
	"context"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Mentions (card 093): the users an issue or a pull request has mentioned in
// its body or in a comment, which REST's filter=mentioned and GraphQL's
// filterBy.mentioned list by. A mention is a fact recorded when the text is
// written or edited, and it stays when an edit takes the text away: captured
// (issues-graphql 131, after steps 23 and 24 had replaced the body that named
// @ghtwin-admin with "Edited body."), the issue was still listed as mentioning
// admin, and its timeline kept the MentionedEvent (150). So the table is
// written by the system below and never read back from the text.
//
// believed: the rule for what counts as a mention (an @ and a login of an
// existing user, not inside a longer word, an email or a code span), that a
// mention in a review or review comment records as one in a comment does, and
// that a mention of oneself does too. The captures only name another user in a
// body and a comment (issues-rest 12 and 95).

// mentionPattern finds an @login. A login is alphanumerics and hyphens, 39 at
// most; the character before the @ must not be one that makes it part of a
// word or an address.
var mentionPattern = regexp.MustCompile("(?:^|[^A-Za-z0-9_@`./+-])@([A-Za-z0-9](?:[A-Za-z0-9-]{0,38}))")

// mentionedLogins are the logins an @ names in text, in order, once each.
func mentionedLogins(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range mentionPattern.FindAllStringSubmatch(text, -1) {
		login := strings.TrimRight(m[1], "-")
		if k := key(login); login != "" && !seen[k] {
			seen[k] = true
			out = append(out, login)
		}
	}
	return out
}

// mentionTexts is what an event wrote that can mention someone: the issue it
// is on (the repository and number, or for an opening the issue the event
// made) and the texts. ok is false for an event that wrote none.
func mentionTexts(ev eventlog.Event) (repo string, number int, opened bool, texts []string, ok bool) {
	switch p := ev.Payload.(type) {
	case prdomain.IssueOpened:
		return p.Repo, 0, true, []string{p.Body}, true
	case prdomain.PROpened:
		return p.Repo, 0, true, []string{p.Body}, true
	case prdomain.IssueEdited:
		if p.Body != nil {
			return p.Repo, p.Number, false, []string{*p.Body}, true
		}
	case prdomain.PREdited:
		if p.Body != nil {
			return p.Repo, p.Number, false, []string{*p.Body}, true
		}
	case prdomain.IssueCommentPosted:
		return p.Repo, p.Number, false, []string{p.Body}, true
	case prdomain.IssueCommentEdited:
		return p.Repo, p.Number, false, []string{p.Body}, true
	case prdomain.ReviewStarted:
		return p.Repo, p.Number, false, append([]string{p.Body}, inlineBodies(p.Comments)...), true
	case prdomain.ReviewCommentDrafted:
		return p.Repo, p.Number, false, []string{p.Comment.Body}, true
	case prdomain.ReviewSubmitted:
		return p.Repo, p.Number, false, append([]string{p.Body}, inlineBodies(p.Comments)...), true
	case prdomain.ReviewEdited:
		return p.Repo, p.Number, false, []string{p.Body}, true
	case prdomain.ReviewCommentEdited:
		return p.Repo, p.Number, false, []string{p.Body}, true
	}
	return "", 0, false, nil, false
}

func inlineBodies(cs []prdomain.InlineComment) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Body
	}
	return out
}

// runMentions is the mentions system: it records the users an event's text
// names against the issue (or pull request) it is on. A login that is no user
// mentions no one.
func runMentions(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	repo, number, opened, texts, ok := mentionTexts(ev)
	if !ok {
		return nil
	}
	var issueID int64
	if opened {
		issueID = ids.Child(ev.Seq, 1)
	} else {
		var err error
		if issueID, err = issueIDOf(ctx, tx, repo, number); err != nil {
			return err
		}
	}
	for _, text := range texts {
		for _, login := range mentionedLogins(text) {
			if err := exec(ctx, tx, `INSERT OR IGNORE INTO issue_mentions (issue_id, user_id, seq)
				SELECT ?, id, ? FROM actors WHERE login_key = ? AND kind = 'User'`, issueID, ev.Seq, key(login)); err != nil {
				return err
			}
		}
	}
	return nil
}
