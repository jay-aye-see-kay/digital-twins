package prproj_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

func baseEvents(t *testing.T) []eventlog.Event {
	t.Helper()
	events, err := world.Base().Events()
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func baseRepos() []string {
	return []string{world.RepoAPI, world.RepoOps, world.RepoBilling, world.RepoDotfiles, world.RepoNotes}
}

// The oracles that run against the story run against the base world too,
// which is what the twin serves: the validation index and the tables agree,
// counts and updated_at are what the rows and the doc say, after every event. The rebuild of it
// is in shards/worlds.
func TestBaseWorldAgreesWithItsOracles(t *testing.T) {
	t.Parallel()

	events := baseEvents(t)
	t.Run("domain and projection", func(t *testing.T) { t.Parallel(); prtest.CheckDomainAgreement(t, events, baseRepos()) })
	t.Run("counts", func(t *testing.T) { t.Parallel(); checkCounts(t, events) })
	t.Run("updated_at", func(t *testing.T) { t.Parallel(); checkUpdatedAt(t, events) })
}

// TestBasePullRequestCast is the table in docs/base-world.md, as the tables
// say it: later cards talk about acme/api#5, so it has to be true.
func TestBasePullRequestCast(t *testing.T) {
	t.Parallel()

	w := newTwin(t)
	w.replay(baseEvents(t), nil)
	const q = `SELECT r.full_name_key || '#' || p.number || ' ' || a.login || ' ' || i.state || CASE WHEN p.is_draft THEN ' draft' ELSE '' END || ' ' ||
		p.head_branch || '>' || p.base_branch || ' c' || p.commit_count || ' f' || p.changed_files
		FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id JOIN actors a ON a.id = i.author_id ORDER BY r.full_name_key, p.number`
	want := []string{
		"acme/api#1 alice merged health-check>main c2 f2",
		"acme/api#2 bob merged fix-pagination>main c2 f2",
		"acme/api#3 alice open rework-config>main c5 f2",
		"acme/api#4 bob open draft rate-limiting>main c1 f1",
		"acme/api#5 alice closed drop-v1>main c1 f1",
		"acme/api#6 bob merged readme-badges>main c1 f1",
		"acme/api#7 alice open request-logging>main c1 f1",
		"acme/api#8 bob merged fix-typo>main c1 f1",
		"acme/api#9 alice merged refactor-handlers>main c5 f3",
		"acme/api#10 bob merged openapi-spec>main c2 f1",
		"acme/api#11 alice open rework-routes>main c1 f2",
		"acme/api#12 bob merged hotfix-health>release c1 f1",
		"acme/billing#1 dave open invoice-export>main c1 f1",
		"acme/billing#2 dave merged fix-rounding>main c2 f2",
		"acme/billing#3 dave closed draft usage-pricing>main c1 f1",
		"acme/ops#1 bob merged deploy-runbook>main c1 f1",
		"acme/ops#2 alice open oncall-rota>main c1 f1",
		"acme/ops#3 bob open draft rotate-certs>main c1 f1",
		"frank/dotfiles#1 frank merged fish>main c1 f1",
		"frank/notes#1 frank open april-notes>main c1 f1",
	}
	got := w.strings(q)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the pull requests\n got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestBaseWorldCoversWhatItPromises checks the variety docs/base-world.md says
// the pull requests have: every review state, dismissed, resolved and unresolved
// and outdated threads, replies, every reaction subject, labels, milestones, an
// old author date, an email that maps to no account, same-second events.
func TestBaseWorldCoversWhatItPromises(t *testing.T) {
	t.Parallel()

	w := newTwin(t)
	w.replay(baseEvents(t), nil)
	atLeast := func(what, query string, n int) {
		t.Helper()
		var got int
		if _, err := fmt.Sscan(w.value(query), &got); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if got < n {
			t.Errorf("%s: %d, want at least %d", what, got, n)
		}
	}
	for _, state := range []string{"approved", "changes_requested", "commented"} {
		atLeast("reviews "+state, `SELECT count(*) FROM reviews WHERE state = '`+state+`'`, 2)
	}
	atLeast("dismissed reviews", `SELECT count(*) FROM reviews WHERE dismissed`, 1)
	atLeast("resolved threads", `SELECT count(*) FROM review_threads WHERE is_resolved`, 2)
	atLeast("unresolved threads", `SELECT count(*) FROM review_threads WHERE NOT is_resolved`, 2)
	atLeast("outdated threads", `SELECT count(*) FROM review_threads WHERE is_outdated`, 2)
	atLeast("range threads", `SELECT count(*) FROM review_threads WHERE start_line IS NOT NULL`, 1)
	atLeast("replies", `SELECT count(*) FROM review_comments WHERE reply_to_id IS NOT NULL`, 3)
	for _, subject := range []string{"issue", "issue_comment", "review_comment"} {
		atLeast("reactions on a "+subject, `SELECT count(*) FROM reactions WHERE subject = '`+subject+`'`, 1)
	}
	atLeast("labelled pull requests", `SELECT count(DISTINCT l.issue_id) FROM issue_labels l JOIN issues i ON i.id = l.issue_id WHERE i.pull_id IS NOT NULL`, 8)
	atLeast("pull requests in a milestone", `SELECT count(*) FROM issues WHERE pull_id IS NOT NULL AND milestone_id IS NOT NULL`, 4)
	atLeast("a closed milestone", `SELECT count(*) FROM milestones WHERE state = 'closed'`, 1)
	atLeast("commits dated before 2025", `SELECT count(*) FROM git_commits WHERE authored_at < '2025-01-01'`, 1)
	atLeast("commits by an email that maps to no account", `SELECT count(*) FROM git_commits WHERE author_email NOT LIKE '%@users.noreply.github.com'`, 1)
	atLeast("rebased pull requests", `SELECT count(*) FROM pulls WHERE merge_method = 'rebase'`, 1)
	atLeast("squashed pull requests", `SELECT count(*) FROM pulls WHERE merge_method = 'squash'`, 3)
	atLeast("merge-committed pull requests", `SELECT count(*) FROM pulls WHERE merge_method = 'merge'`, 2)
	atLeast("a pull request with a base that isn't main", `SELECT count(*) FROM pulls WHERE base_branch != 'main'`, 1)
	atLeast("seconds with more than two comments, reviews or reactions", `SELECT count(*) FROM (
		SELECT at FROM (SELECT created_at AS at FROM issue_comments UNION ALL SELECT submitted_at FROM reviews UNION ALL SELECT created_at FROM reactions)
		GROUP BY at HAVING count(*) > 2)`, 1)
	for _, who := range []string{"alice", "bob", "dana", "dave", "erin", "frank", "acme-reader[bot]"} {
		atLeast("activity by "+who, `SELECT count(*) FROM (
			SELECT author_id FROM issues UNION ALL SELECT author_id FROM issue_comments UNION ALL SELECT author_id FROM reviews UNION ALL SELECT user_id FROM reactions)
			WHERE author_id = (SELECT id FROM actors WHERE login = '`+who+`')`, 1)
	}
}
