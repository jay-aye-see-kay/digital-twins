package prproj

import (
	"context"
	"database/sql"
	"regexp"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Mentions (card 093): who an issue's text names with @login, for the issue
// lists' mentioned filters. GitHub keeps two answers, as the captures show
// (issues-rest, both versions: bravo's issue mentioned ghtwin-admin when it
// was opened, and an edit took the mention out of the body):
//
//   - who the issue mentions now, in its body or one of its issue comments:
//     the repository list's mentioned=ghtwin-admin was then empty (309,
//     638), and GraphQL's filterBy.mentioned found the issue whose body
//     still had it (issues-graphql 131);
//   - who it has ever mentioned: GET /issues?filter=mentioned as
//     ghtwin-admin still listed it after the edit (331, 657).
//
// The mentions system keeps both in issue_mentions, recomputing an issue's
// current mentions after each event that changes its body or its comments.
// Believed: a mention is "@" and a login (GitHub's rule for logins: letters,
// digits and single hyphens), not inside a code span or block, not part of a
// word, an email address or a team (@org/team), naming an account that
// exists; review comments and review bodies don't count.

func mentionTables() []string {
	return []string{
		// current says the issue's body or one of its comments names the user
		// now; a row stays, current 0, once the text no longer does.
		`CREATE TABLE issue_mentions (
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		current INTEGER NOT NULL CHECK (current IN (0, 1)),
		PRIMARY KEY (issue_id, user_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX issue_mentions_by_user ON issue_mentions (user_id, issue_id)`,
	}
}

// mentionPattern finds "@login": the "@" not after a word character, a dot
// or another "@" (an email address or "a@@b"), the login not followed by a
// slash (a team) or more login characters.
var mentionPattern = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.@/` + "`" + `])@([A-Za-z0-9](?:[A-Za-z0-9]|-[A-Za-z0-9]){0,38})(?:$|[^A-Za-z0-9_/-])`)

// codePattern is a fenced code block or an inline code span, whose text
// mentions no one.
var codePattern = regexp.MustCompile("(?s)```.*?(?:```|$)|`[^`\n]*`")

// mentionedLogins are the logins text mentions, lower case, in order of
// first mention.
func mentionedLogins(text string) []string {
	text = codePattern.ReplaceAllString(text, " ")
	var out []string
	seen := map[string]bool{}
	// A match takes the character after the login, so a mention right after
	// another ("@a @b") needs the search to resume at that character.
	for i := 0; i < len(text); {
		loc := mentionPattern.FindStringSubmatchIndex(text[i:])
		if loc == nil {
			break
		}
		login := key(text[i+loc[2] : i+loc[3]])
		if !seen[login] {
			seen[login] = true
			out = append(out, login)
		}
		i += loc[3]
	}
	return out
}

// mentionedIssue is the issue whose text the event changed, if any: an
// opened issue or pull request, an edit of its body, or an issue comment
// posted, edited or deleted.
func mentionedIssue(ctx context.Context, tx *sql.Tx, ev eventlog.Event) (int64, bool, error) {
	var repo string
	var number int
	switch p := ev.Payload.(type) {
	case prdomain.IssueOpened, prdomain.PROpened:
		return ids.Child(ev.Seq, 1), true, nil
	case prdomain.IssueEdited:
		if p.Body == nil {
			return 0, false, nil
		}
		repo, number = p.Repo, p.Number
	case prdomain.PREdited:
		if p.Body == nil {
			return 0, false, nil
		}
		repo, number = p.Repo, p.Number
	case prdomain.IssueCommentPosted:
		repo, number = p.Repo, p.Number
	case prdomain.IssueCommentEdited:
		repo, number = p.Repo, p.Number
	case prdomain.IssueCommentDeleted:
		repo, number = p.Repo, p.Number
	default:
		return 0, false, nil
	}
	id, err := issueIDOf(ctx, tx, repo, number)
	return id, err == nil, err
}

// runMentions is the mentions system: the issue's current mentions,
// recomputed from its body and issue comments, and every user it has ever
// mentioned kept.
func runMentions(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	id, ok, err := mentionedIssue(ctx, tx, ev)
	if err != nil || !ok {
		return err
	}
	texts, err := queryAll(ctx, tx, func(rows *sql.Rows) (string, error) {
		var s sql.NullString
		return s.String, scanErr(rows.Scan(&s))
	}, `SELECT body FROM issues WHERE id = ?1 UNION ALL SELECT body FROM (SELECT body FROM issue_comments WHERE issue_id = ?1 ORDER BY id)`, id)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE issue_mentions SET current = 0 WHERE issue_id = ?`, id); err != nil {
		return err
	}
	logins := mentionedLogins(strings.Join(texts, "\n"))
	for _, login := range logins {
		if err := exec(ctx, tx, `INSERT INTO issue_mentions (issue_id, user_id, current)
			SELECT ?, id, 1 FROM actors WHERE login_key = ? AND kind = 'User'
			ON CONFLICT (issue_id, user_id) DO UPDATE SET current = 1`, id, login); err != nil {
			return err
		}
	}
	return nil
}
