package prdb

import (
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// The issue's rows (card 089): a plain issue's life, and the facets an issue
// and a pull request share, applied to issues and the tables that hang on it
// whichever the number is.

// issueFeature is a plain issue's own life, and the facets an issue and a pull
// request share.
func issueFeature() feature {
	return feature{
		tables: slices.Concat(issueTables(), issueTriggers()),
		// What they bump, for a plain issue's own life, and for the facets an issue and a pull
		// request share: each bumps the issue's updated_at, plain issue or pull request alike. The
		// pull request rows are captured (domain-pull-requests.md updatedAt, as pr_* writes before
		// card 089); a plain issue's are captured where issues-rest and new-repos show them,
		// believed (the pull request's rule) elsewhere.
		writes: []change{
			{statedb.Checked(checkIssueOpened, applyIssueOpened), none(orgdb.Captured, "domain-issues.md updatedAt: issue_opened sets it to createdAt, labels given included (new-repos 068); a milestone given moves its updated_at (issues-rest 012)")},
			{statedb.Checked(checkIssueEdited, applyIssueEdited), issue("domain-issues.md updatedAt: issue_edited (issues-rest 031 to 045)")},
			{statedb.Checked(checkIssueClosed, applyIssueClosed), issue("domain-issues.md updatedAt: issue_closed (issues-rest 054)")},
			{statedb.Checked(checkIssueReopened, applyIssueReopened), issue("domain-issues.md updatedAt: issue_reopened (issues-rest 065)")},
			{statedb.Checked(checkIssueLabeled, applyIssueLabeled), pull(false, "issue_labeled")},
			{statedb.Checked(checkIssueUnlabeled, applyIssueUnlabeled), pull(false, "issue_unlabeled")},
			{statedb.Checked(checkIssueMilestoned, applyIssueMilestoned), milestoning(pull(false, "issue_milestoned"))},
			{statedb.Checked(checkIssueDemilestoned, applyIssueDemilestoned), milestoning(pull(false, "issue_demilestoned"))},
			{statedb.Checked(checkIssueAssigned, applyIssueAssigned), assignment(true)},
			{statedb.Checked(checkIssueUnassigned, applyIssueUnassigned), assignment(false)},
			{statedb.Checked(checkIssueLocked, applyIssueLocked), pull(false, "issue_locked")},
			{statedb.Checked(checkIssueUnlocked, applyIssueUnlocked), pull(false, "issue_unlocked")},
		},
	}
}

// assignment is the rule for an assignee added or taken off (card 096): it
// bumps the issue only when it leaves it with its first assignee or with
// none. Captured: adding two assignees to a closed issue bumped, taking the
// first of the two off did not, and taking the last off did (issues-rest
// 176, 178 and 183, and the second version's 516, 518 and 523); a pull
// request's one assignee, added and taken off, bumped both times
// (pr-bumps 85 and 93). So a second assignee, and the removal of one while
// others stay, bump nothing: believed as a rule about the number of
// assignees (from none to one, one to none); that it is about the first
// assignee changing, which the captures fit as well, isn't told apart.
func assignment(added bool) rule {
	return rule{
		Bumps: "the issue, when it has one assignee after an add or none after a removal", Status: orgdb.Believed,
		Source: "domain-issues.md updatedAt: issue_assigned and issue_unassigned (issues-rest 176 to 183, 516 to 523; pr-bumps 85, 93)",
		rows: rowsOf(func(tx statedb.Tx, pe prdomain.IssueEvent) []bump {
			repo, number := pe.Issue()
			left := statedb.One[int](tx.DB, `SELECT COUNT(*) FROM issue_assignees WHERE issue_id =
				(SELECT id FROM issues WHERE number = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?))`, number, key(repo))
			if (added && left != 1) || (!added && left != 0) {
				return nil
			}
			return []bump{pullBump(repo, number)}
		}),
	}
}

// milestoning is a rule that also moves the updated_at of the milestone the
// write takes the issue out of and of the one it puts it in, which
// setMilestone does when it applies the write (captured, card 095).
func milestoning(r rule) rule {
	r.Bumps += " and the milestones it leaves and enters"
	return r
}

// pullIsOpen is the condition that pull request row pulls (unaliased) is open,
// in the words of the indexes that have only those.
const pullIsOpen = `pulls.open = 1`

// issueIDOf finds an issue (a plain issue or a pull request's) by repository
// and number.
func issueIDOf(tx statedb.Tx, repo string, number int) int64 {
	return statedb.One[int64](tx.DB, `SELECT i.id FROM issues i JOIN repos r ON r.id = i.repo_id WHERE r.full_name_key = ? AND i.number = ?`, key(repo), number)
}

// nextNumber is the number a repository's next issue or pull request takes:
// one counter for both (believed to be GitHub's: numbers
// are never reused, so a deleted or transferred issue's number, in
// gone_issues, stays used; card 092).
func nextNumber(tx statedb.Tx, repoID int64) int {
	return statedb.One[int](tx.DB, `SELECT max(COALESCE((SELECT max(number) FROM issues WHERE repo_id = ?1), 0),
		COALESCE((SELECT max(number) FROM gone_issues WHERE repo_id = ?1), 0)) + 1`, repoID)
}

// insertIssue makes the issues row of a new number, opened by write w: its
// ID is ids.Child of the write's sequence, for a plain issue as for a pull
// request's facet (pull is the pull's ID, or 0).
func insertIssue(tx statedb.Tx, w write.Write, repoID int64, number int, pull, author int64, title, body string) {
	var pullID any
	if pull != 0 {
		pullID = pull
	}
	settings := consistency.Load(tx.DB)
	indexed := statedb.FormatTime(w.At.Add(time.Duration(settings.SearchDelay) * time.Second))
	tx.Exec(`INSERT INTO issues (id, repo_id, number, pull_id, author_id, title, body, state, created_at, updated_at, search_visible_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'open', ?, ?, ?)`,
		ids.Child(w.Seq, 1), repoID, number, pullID, author, title, null(body), ts(w), ts(w), indexed)
}

// editIssue changes an issue's title and body (setBody says the body is
// changed, to body, nil for none); a body edit sets last_edited_at. where is
// a condition on issues with one argument, arg.
func editIssue(tx statedb.Tx, w write.Write, where string, arg, title any, setBody bool, body any) {
	tx.Exec(`UPDATE issues SET title = COALESCE(?, title),
			body = CASE WHEN ? THEN ? ELSE body END, last_edited_at = CASE WHEN ? THEN ? ELSE last_edited_at END WHERE `+where,
		title, setBody, body, setBody, ts(w), arg)
}

func applyIssueOpened(tx statedb.Tx, w write.Write, p prdomain.IssueOpened) {
	repoID := repoIDOf(tx, p.Repo)
	author := actorIDOf(tx, w.Actor)
	number := nextNumber(tx, repoID)
	insertIssue(tx, w, repoID, number, 0, author, p.Title, p.Body)
	id := ids.Child(w.Seq, 1)
	subscribeCause(tx, w, id, author)
	for _, l := range p.Labels {
		label := labelIDOf(tx, p.Repo, l)
		tx.Exec(`INSERT INTO issue_labels (issue_id, label_id, seq) VALUES (?, ?, ?)`, id, label, w.Seq)
	}
	for i, u := range p.Assignees {
		user := actorIDOf(tx, u)
		tx.Exec(`INSERT INTO issue_assignees (issue_id, user_id, seq, pos) VALUES (?, ?, ?, ?)`, id, user, w.Seq, i)
		subscribeCause(tx, w, id, user)
	}
	if p.Type != "" {
		setIssueType(tx, id, p.Type)
	}
	if p.Milestone != 0 {
		setMilestone(tx, w, id, p.Milestone)
		return
	}
}

// subscribeCause writes the thread subscriptions a cause makes (card 101):
// the issue's author on an open, a commenter, an assignee or a user a body
// mentions (believed, from GitHub's docs; the mentioned user's subscribed
// event is captured, issues-rest 211). None of them overrides an ignore.
func subscribeCause(tx statedb.Tx, w write.Write, issueID, user int64) {
	subscribeIssue(tx, issueID, user, w)
}

func applyIssueEdited(tx statedb.Tx, w write.Write, p prdomain.IssueEdited) {
	id := issueIDOf(tx, p.Repo, p.Number)
	var title, body any
	if p.Title != nil {
		title = *p.Title
	}
	if p.Body != nil {
		body = null(*p.Body)
	}
	editIssue(tx, w, `id = ?`, id, title, p.Body != nil, body)
	if p.Body == nil {
		return
	}
	// The body's editor is GraphQL's editor (card 092; believed: a title
	// edit doesn't set lastEditedAt, captured, so it isn't an edit of it).
	editor := actorIDOf(tx, w.Actor)
	tx.Exec(`UPDATE issues SET editor_id = ? WHERE id = ?`, editor, id)
	recordEdit(tx, w, id, nil)
}

func applyIssueClosed(tx statedb.Tx, w write.Write, p prdomain.IssueClosed) {
	id := issueIDOf(tx, p.Repo, p.Number)
	closer := actorIDOf(tx, w.Actor)
	var dup any
	if p.DuplicateOf != 0 {
		dup = p.DuplicateOf
	}
	tx.Exec(`UPDATE issues SET state = 'closed', state_reason = ?, duplicate_of = ?, closed_at = ?, closed_by_id = ? WHERE id = ?`,
		string(p.ReasonOrDefault()), dup, ts(w), closer, id)
}

// applyIssueReopened opens the issue again: state_reason reopened, and no
// closer or close time (captured 2026-12-03, issues-rest 065).
func applyIssueReopened(tx statedb.Tx, _ write.Write, p prdomain.IssueReopened) {
	id := issueIDOf(tx, p.Repo, p.Number)
	tx.Exec(`UPDATE issues SET state = 'open', state_reason = ?, duplicate_of = NULL, closed_at = NULL, closed_by_id = NULL WHERE id = ?`,
		string(prdomain.Reopened), id)
}

func applyIssueLabeled(tx statedb.Tx, w write.Write, p prdomain.IssueLabeled) {
	id := issueIDOf(tx, p.Repo, p.Number)
	label := labelIDOf(tx, p.Repo, p.Label)
	tx.Exec(`INSERT INTO issue_labels (issue_id, label_id, seq) VALUES (?, ?, ?)`, id, label, w.Seq)
}

func applyIssueUnlabeled(tx statedb.Tx, _ write.Write, p prdomain.IssueUnlabeled) {
	id := issueIDOf(tx, p.Repo, p.Number)
	label := labelIDOf(tx, p.Repo, p.Label)
	tx.Exec(`DELETE FROM issue_labels WHERE issue_id = ? AND label_id = ?`, id, label)
}

// setMilestone puts the issue in the milestone of that number, and moves the
// updated_at of the milestone it leaves and of the one it enters to the
// write's time (captured: issues-rest 012 opened #1 in milestone 1, whose
// updated_at moved to its creation; 042 moved it to milestone 2, which took
// that second, and milestone 1 a second later; 044 took it out of 2, which
// took that second; pr-bumps 069). It is here, not in the updated_at system,
// because by then the milestone it left is forgotten.
func setMilestone(tx statedb.Tx, w write.Write, id int64, number int) {
	tx.ExecAll(`UPDATE milestones SET updated_at = ? WHERE id = (SELECT milestone_id FROM issues WHERE id = ?)`, ts(w), id)
	tx.Exec(`UPDATE issues SET milestone_id = (SELECT m.id FROM milestones m WHERE m.repo_id = issues.repo_id AND m.number = ?) WHERE id = ?`, number, id)
	tx.ExecAll(`UPDATE milestones SET updated_at = ? WHERE id = (SELECT milestone_id FROM issues WHERE id = ?)`, ts(w), id)
}

func applyIssueMilestoned(tx statedb.Tx, w write.Write, p prdomain.IssueMilestoned) {
	id := issueIDOf(tx, p.Repo, p.Number)
	setMilestone(tx, w, id, p.Milestone)
}

func applyIssueDemilestoned(tx statedb.Tx, w write.Write, p prdomain.IssueDemilestoned) {
	id := issueIDOf(tx, p.Repo, p.Number)
	tx.ExecAll(`UPDATE milestones SET updated_at = ? WHERE id = (SELECT milestone_id FROM issues WHERE id = ?)`, ts(w), id)
	tx.Exec(`UPDATE issues SET milestone_id = NULL WHERE id = ?`, id)
}

func applyIssueAssigned(tx statedb.Tx, w write.Write, p prdomain.IssueAssigned) {
	id := issueIDOf(tx, p.Repo, p.Number)
	user := actorIDOf(tx, p.User)
	tx.Exec(`INSERT INTO issue_assignees (issue_id, user_id, seq) VALUES (?, ?, ?)`, id, user, w.Seq)
	subscribeCause(tx, w, id, user)
}

func applyIssueUnassigned(tx statedb.Tx, _ write.Write, p prdomain.IssueUnassigned) {
	id := issueIDOf(tx, p.Repo, p.Number)
	user := actorIDOf(tx, p.User)
	tx.Exec(`DELETE FROM issue_assignees WHERE issue_id = ? AND user_id = ?`, id, user)
}

func applyIssueLocked(tx statedb.Tx, _ write.Write, p prdomain.IssueLocked) {
	id := issueIDOf(tx, p.Repo, p.Number)
	tx.Exec(`UPDATE issues SET locked = 1, lock_reason = ? WHERE id = ?`, null(string(p.Reason)), id)
}

func applyIssueUnlocked(tx statedb.Tx, _ write.Write, p prdomain.IssueUnlocked) {
	id := issueIDOf(tx, p.Repo, p.Number)
	tx.Exec(`UPDATE issues SET locked = 0, lock_reason = NULL WHERE id = ?`, id)
}
