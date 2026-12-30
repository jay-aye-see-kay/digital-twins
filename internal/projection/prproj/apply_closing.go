package prproj

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/urls"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Closing references (card 130b): the issues a pull request's body says it
// closes, which GraphQL's PullRequest.closingIssuesReferences and
// Issue.closedByPullRequestsReferences list. GitHub's documented rule
// ("Linking a pull request to an issue"): a closing keyword (close, closes,
// closed, fix, fixes, fixed, resolve, resolves, resolved), in any case and
// optionally followed by a colon, then the issue as #N (the pull request's
// own repository), owner/repo#N or the issue's URL; each issue needs its own
// keyword ("Closes #1, #2" links #1 only). The link counts only while the pull
// request is against its repository's default branch: that is checked at read
// time (closingLinked), so a base change or a default branch change moves it
// without a recomputation.
//
// believed: that the body is the only source (GitHub also closes issues a
// commit message names when it reaches the default branch, which isn't the
// link these fields list as far as the docs say), that the reference resolves
// when the body is written (an issue opened later isn't linked until the body
// is edited again), that a pull request's number links nothing, that text
// in a code span or a fenced block links nothing, and that manual links
// (the sidebar's "Development") don't exist: the twin has no cause for one.
// The table is rewritten from the body whenever an event sets it.

// closingPattern finds a keyword and its reference. The keyword must not end
// a longer word; the reference is #N, owner/repo#N or an issue URL.
var closingPattern = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_])(?:close[sd]?|fix(?:e[sd])?|resolve[sd]?)(?:[ \t]*:[ \t]*|[ \t]+)` +
	`(?:#(\d+)|([A-Za-z0-9](?:[A-Za-z0-9-]{0,38}))/([A-Za-z0-9._-]+)#(\d+)|` +
	regexp.QuoteMeta(urls.Web) + `([A-Za-z0-9](?:[A-Za-z0-9-]{0,38}))/([A-Za-z0-9._-]+)/issues/(\d+))`)

// closingStop are the characters that, right after a reference's number,
// make it no reference (#12abc, #12/x).
const closingStop = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_/#"

// codePattern matches fenced code blocks and code spans, which link nothing.
var codePattern = regexp.MustCompile("(?s)```.*?(?:```|$)|`[^`\n]*`")

// closingRef is one reference: the repository ("" for the pull request's
// own) and the number.
type closingRef struct {
	repo   string
	number int
}

// closingRefs are the references a body makes, in order, once each.
func closingRefs(body string) []closingRef {
	text := codePattern.ReplaceAllString(body, " ")
	var out []closingRef
	seen := map[closingRef]bool{}
	for _, at := range closingPattern.FindAllStringSubmatchIndex(text, -1) {
		if end := at[1]; end < len(text) && strings.ContainsRune(closingStop, rune(text[end])) {
			continue // the number runs on into a word or a path: no reference
		}
		m := make([]string, len(at)/2)
		for i := range m {
			if at[2*i] >= 0 {
				m[i] = text[at[2*i]:at[2*i+1]]
			}
		}
		var ref closingRef
		var digits string
		switch {
		case m[1] != "":
			digits = m[1]
		case m[4] != "":
			ref.repo, digits = m[2]+"/"+m[3], m[4]
		default:
			ref.repo, digits = m[5]+"/"+m[6], m[7]
		}
		n, err := strconv.Atoi(digits)
		if err != nil || n <= 0 {
			continue
		}
		ref.number, ref.repo = n, strings.ToLower(ref.repo)
		if !seen[ref] {
			seen[ref] = true
			out = append(out, ref)
		}
	}
	return out
}

// closingBody is the body an event sets on a pull request, and the pull
// request; ok is false for an event that sets none.
func closingBody(ctx context.Context, tx projection.Tx, ev eventlog.Event) (pull int64, body string, ok bool, err error) {
	switch p := ev.Payload.(type) {
	case prdomain.PROpened:
		return ev.Seq, p.Body, true, nil
	case prdomain.PREdited:
		if p.Body == nil {
			return 0, "", false, nil
		}
		pull, err := pullIDOf(ctx, tx, p.Repo, p.Number)
		return pull, *p.Body, err == nil, err
	}
	return 0, "", false, nil
}

// runClosingRefs is the closing references system: it rewrites a pull
// request's references from the body an event set. A reference to no issue,
// or to a pull request, links nothing.
func runClosingRefs(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	pull, body, ok, err := closingBody(ctx, tx, ev)
	if err != nil || !ok {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM closing_refs WHERE pull_id = ?`, pull); err != nil {
		return err
	}
	for pos, ref := range closingRefs(body) {
		repo := `(SELECT repo_id FROM pulls WHERE id = ?)`
		args := []any{pull, ev.Seq, pos, pull, ref.number}
		if ref.repo != "" {
			repo = `(SELECT id FROM repos WHERE full_name_key = ?)`
			args[3] = ref.repo
		}
		if err := exec(ctx, tx, `INSERT OR IGNORE INTO closing_refs (pull_id, issue_id, seq, pos)
			SELECT ?, i.id, ?, ? FROM issues i WHERE i.repo_id = `+repo+` AND i.number = ? AND i.pull_id IS NULL`, args...); err != nil {
			return err
		}
	}
	return nil
}

// closingFeature is card 130b's: the issues a pull request's body closes.
func closingFeature() feature {
	return feature{Name: "closing references", Tables: closingTables()}
}

// closingTables are the closing references (card 130b): one row per pull
// request and issue its body links, pos the reference's place in the body.
func closingTables() []string {
	return []string{
		`CREATE TABLE closing_refs (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		issue_id INTEGER NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
		seq INTEGER NOT NULL,
		pos INTEGER NOT NULL,
		PRIMARY KEY (pull_id, issue_id)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX closing_refs_by_issue ON closing_refs (issue_id, pull_id)`,
	}
}

// closingLinked is the condition that closing_refs row cr counts: its pull
// request is against its repository's default branch.
const closingLinked = `EXISTS (SELECT 1 FROM pulls cp JOIN repos cpr ON cpr.id = cp.repo_id WHERE cp.id = cr.pull_id AND cp.base_branch = cpr.default_branch)`
