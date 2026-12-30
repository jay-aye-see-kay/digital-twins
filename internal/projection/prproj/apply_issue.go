package prproj

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
)

// The issue's rows (card 089): a plain issue's life, and the facets an issue
// and a pull request share, applied to issues and the tables that hang on it
// whichever the number is.

// issueFeature is a plain issue's own life, and the facets an issue and a pull
// request share.
func issueFeature() feature {
	return feature{
		Name:   "issues",
		Tables: issueTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeIssueOpened:       projection.Checked(checkIssueOpened, applyIssueOpened),
			prdomain.TypeIssueEdited:       projection.Checked(checkIssueEdited, applyIssueEdited),
			prdomain.TypeIssueClosed:       projection.Checked(checkIssueClosed, applyIssueClosed),
			prdomain.TypeIssueReopened:     projection.Checked(checkIssueReopened, applyIssueReopened),
			prdomain.TypeIssueLabeled:      projection.Checked(checkIssueLabeled, applyIssueLabeled),
			prdomain.TypeIssueUnlabeled:    projection.Checked(checkIssueUnlabeled, applyIssueUnlabeled),
			prdomain.TypeIssueMilestoned:   projection.Checked(checkIssueMilestoned, applyIssueMilestoned),
			prdomain.TypeIssueDemilestoned: projection.Checked(checkIssueDemilestoned, applyIssueDemilestoned),
			prdomain.TypeIssueAssigned:     projection.Checked(checkIssueAssigned, applyIssueAssigned),
			prdomain.TypeIssueUnassigned:   projection.Checked(checkIssueUnassigned, applyIssueUnassigned),
			prdomain.TypeIssueLocked:       projection.Checked(checkIssueLocked, applyIssueLocked),
			prdomain.TypeIssueUnlocked:     projection.Checked(checkIssueUnlocked, applyIssueUnlocked),
		},
		Bumps: issueBumpRules(),
	}
}

// issueBumpRules are the rules for a plain issue's own life, and for the
// facets an issue and a pull request share: each bumps the issue's
// updated_at, plain issue or pull request alike. The pull request rows are
// captured (domain-pull-requests.md updatedAt, as pr_* events before card
// 089); a plain issue's are captured where issues-rest and new-repos show
// them, believed (the pull request's rule) elsewhere.
func issueBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypeIssueOpened:       none(projection.Captured, "domain-issues.md updatedAt: issue_opened sets it to createdAt, labels given included (new-repos 068); a milestone given moves its updated_at (issues-rest 012)"),
		prdomain.TypeIssueEdited:       issue("domain-issues.md updatedAt: issue_edited (issues-rest 031 to 045)"),
		prdomain.TypeIssueClosed:       issue("domain-issues.md updatedAt: issue_closed (issues-rest 054)"),
		prdomain.TypeIssueReopened:     issue("domain-issues.md updatedAt: issue_reopened (issues-rest 065)"),
		prdomain.TypeIssueLabeled:      pull(false, "issue_labeled"),
		prdomain.TypeIssueUnlabeled:    pull(false, "issue_unlabeled"),
		prdomain.TypeIssueMilestoned:   milestoning(pull(false, "issue_milestoned")),
		prdomain.TypeIssueDemilestoned: milestoning(pull(false, "issue_demilestoned")),
		prdomain.TypeIssueAssigned:     assignment(true),
		prdomain.TypeIssueUnassigned:   assignment(false),
		prdomain.TypeIssueLocked:       pull(false, "issue_locked"),
		prdomain.TypeIssueUnlocked:     pull(false, "issue_unlocked"),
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
		Bumps: "the issue, when it has one assignee after an add or none after a removal", Status: projection.Believed,
		Source: "domain-issues.md updatedAt: issue_assigned and issue_unassigned (issues-rest 176 to 183, 516 to 523; pr-bumps 85, 93)",
		rows: func(ctx context.Context, tx projection.Tx, p eventlog.Payload) ([]bump, error) {
			pe, ok := p.(prdomain.IssueEvent)
			if !ok {
				return nil, fmt.Errorf("%w: %T is not on an issue", ErrPayload, p)
			}
			repo, number := pe.Issue()
			left, err := one[int](ctx, tx, `SELECT COUNT(*) FROM issue_assignees WHERE issue_id =
				(SELECT id FROM issues WHERE number = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?))`, number, key(repo))
			if err != nil {
				return nil, err
			}
			if (added && left != 1) || (!added && left != 0) {
				return nil, nil
			}
			return []bump{pullBump(repo, number)}, nil
		},
	}
}

// milestoning is a rule that also moves the updated_at of the milestone the
// event takes the issue out of and of the one it puts it in, which
// setMilestone does when it applies the event (captured, card 095).
func milestoning(r rule) rule {
	r.Bumps += " and the milestones it leaves and enters"
	return r
}

// pullIsOpen is the condition that pull request row pulls (unaliased) is open:
// its issue's state.
const pullIsOpen = `EXISTS (SELECT 1 FROM issues oi WHERE oi.pull_id = pulls.id AND oi.state = 'open')`

// issueIDOf finds an issue (a plain issue or a pull request's) by repository
// and number.
func issueIDOf(ctx context.Context, tx projection.Tx, repo string, number int) (int64, error) {
	return one[int64](ctx, tx, `SELECT i.id FROM issues i JOIN repos r ON r.id = i.repo_id WHERE r.full_name_key = ? AND i.number = ?`, key(repo), number)
}

// nextNumber is the number a repository's next issue or pull request takes:
// one counter for both, as the domain's (believed to be GitHub's: numbers
// are never reused, so a deleted or transferred issue's number, in
// gone_issues, stays used; card 092).
func nextNumber(ctx context.Context, tx projection.Tx, repoID int64) (int, error) {
	return one[int](ctx, tx, `SELECT COALESCE(MAX(number), 0) + 1 FROM (SELECT number FROM issues WHERE repo_id = ?1
		UNION ALL SELECT number FROM gone_issues WHERE repo_id = ?1)`, repoID)
}

// insertIssue makes the issues row of a new number, opened by event ev: its
// ID is ids.Child of the event's sequence, for a plain issue as for a pull
// request's facet (pull is the pull's ID, or 0).
func insertIssue(ctx context.Context, tx projection.Tx, ev eventlog.Event, repoID int64, number int, pull, author int64, title, body string) error {
	var pullID any
	if pull != 0 {
		pullID = pull
	}
	settings, err := consistproj.Load(ctx, tx)
	if err != nil {
		return fmt.Errorf("search delay: %w", err)
	}
	indexed := projection.FormatTime(ev.At.Add(time.Duration(settings.SearchDelay) * time.Second))
	return execOne(ctx, tx, `INSERT INTO issues (id, repo_id, number, pull_id, author_id, title, body, state, created_at, updated_at, search_visible_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'open', ?, ?, ?)`,
		ids.Child(ev.Seq, 1), repoID, number, pullID, author, title, null(body), ts(ev), ts(ev), indexed)
}

// editIssue changes an issue's title and body (setBody says the body is
// changed, to body, nil for none); a body edit sets last_edited_at. where is
// a condition on issues with one argument, arg.
func editIssue(ctx context.Context, tx projection.Tx, ev eventlog.Event, where string, arg, title any, setBody bool, body any) error {
	return execOne(ctx, tx, `UPDATE issues SET title = COALESCE(?, title),
			body = CASE WHEN ? THEN ? ELSE body END, last_edited_at = CASE WHEN ? THEN ? ELSE last_edited_at END WHERE `+where,
		title, setBody, body, setBody, ts(ev), arg)
}

func applyIssueOpened(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.IssueOpened) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	author, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	number, err := nextNumber(ctx, tx, repoID)
	if err != nil {
		return err
	}
	if err := insertIssue(ctx, tx, ev, repoID, number, 0, author, p.Title, p.Body); err != nil {
		return err
	}
	id := ids.Child(ev.Seq, 1)
	if err := subscribeCause(ctx, tx, ev, id, author); err != nil {
		return err
	}
	for _, l := range p.Labels {
		label, err := labelIDOf(ctx, tx, p.Repo, l)
		if err != nil {
			return err
		}
		if err := execOne(ctx, tx, `INSERT INTO issue_labels (issue_id, label_id, seq) VALUES (?, ?, ?)`, id, label, ev.Seq); err != nil {
			return err
		}
	}
	for i, u := range p.Assignees {
		user, err := actorIDOf(ctx, tx, u)
		if err != nil {
			return err
		}
		if err := execOne(ctx, tx, `INSERT INTO issue_assignees (issue_id, user_id, seq, pos) VALUES (?, ?, ?, ?)`, id, user, ev.Seq, i); err != nil {
			return err
		}
		if err := subscribeCause(ctx, tx, ev, id, user); err != nil {
			return err
		}
	}
	if p.Type != "" {
		if err := setIssueType(ctx, tx, id, p.Type); err != nil {
			return err
		}
	}
	if p.Milestone != 0 {
		return setMilestone(ctx, tx, ev, id, p.Milestone)
	}
	return nil
}

// subscribeCause writes the thread subscriptions a cause makes (card 101):
// the issue's author on an open, a commenter, an assignee or a user a body
// mentions (believed, from GitHub's docs; the mentioned user's subscribed
// event is captured, issues-rest 211). None of them overrides an ignore.
func subscribeCause(ctx context.Context, tx projection.Tx, ev eventlog.Event, issueID, user int64) error {
	return subscribeIssue(ctx, tx, issueID, user, ev)
}

func applyIssueEdited(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.IssueEdited) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	var title, body any
	if p.Title != nil {
		title = *p.Title
	}
	if p.Body != nil {
		body = null(*p.Body)
	}
	if err := editIssue(ctx, tx, ev, `id = ?`, id, title, p.Body != nil, body); err != nil {
		return err
	}
	if p.Body == nil {
		return nil
	}
	// The body's editor is GraphQL's editor (card 092; believed: a title
	// edit doesn't set lastEditedAt, captured, so it isn't an edit of it).
	editor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE issues SET editor_id = ? WHERE id = ?`, editor, id); err != nil {
		return err
	}
	return recordEdit(ctx, tx, ev, id, nil)
}

func applyIssueClosed(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.IssueClosed) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	closer, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	var dup any
	if p.DuplicateOf != 0 {
		dup = p.DuplicateOf
	}
	return execOne(ctx, tx, `UPDATE issues SET state = 'closed', state_reason = ?, duplicate_of = ?, closed_at = ?, closed_by_id = ? WHERE id = ?`,
		string(p.ReasonOrDefault()), dup, ts(ev), closer, id)
}

// applyIssueReopened opens the issue again: state_reason reopened, and no
// closer or close time (captured 2026-12-03, issues-rest 065).
func applyIssueReopened(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.IssueReopened) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issues SET state = 'open', state_reason = ?, duplicate_of = NULL, closed_at = NULL, closed_by_id = NULL WHERE id = ?`,
		string(prdomain.Reopened), id)
}

func applyIssueLabeled(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.IssueLabeled) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	label, err := labelIDOf(ctx, tx, p.Repo, p.Label)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO issue_labels (issue_id, label_id, seq) VALUES (?, ?, ?)`, id, label, ev.Seq)
}

func applyIssueUnlabeled(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.IssueUnlabeled) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	label, err := labelIDOf(ctx, tx, p.Repo, p.Label)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM issue_labels WHERE issue_id = ? AND label_id = ?`, id, label)
}

// setMilestone puts the issue in the milestone of that number, and moves the
// updated_at of the milestone it leaves and of the one it enters to the
// event's time (captured: issues-rest 012 opened #1 in milestone 1, whose
// updated_at moved to its creation; 042 moved it to milestone 2, which took
// that second, and milestone 1 a second later; 044 took it out of 2, which
// took that second; pr-bumps 069). It is here, not in the updated_at system,
// because by then the milestone it left is forgotten.
func setMilestone(ctx context.Context, tx projection.Tx, ev eventlog.Event, id int64, number int) error {
	if err := exec(ctx, tx, `UPDATE milestones SET updated_at = ? WHERE id = (SELECT milestone_id FROM issues WHERE id = ?)`, ts(ev), id); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE issues SET milestone_id = (SELECT m.id FROM milestones m WHERE m.repo_id = issues.repo_id AND m.number = ?) WHERE id = ?`, number, id); err != nil {
		return err
	}
	return exec(ctx, tx, `UPDATE milestones SET updated_at = ? WHERE id = (SELECT milestone_id FROM issues WHERE id = ?)`, ts(ev), id)
}

func applyIssueMilestoned(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.IssueMilestoned) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	return setMilestone(ctx, tx, ev, id, p.Milestone)
}

func applyIssueDemilestoned(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.IssueDemilestoned) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE milestones SET updated_at = ? WHERE id = (SELECT milestone_id FROM issues WHERE id = ?)`, ts(ev), id); err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issues SET milestone_id = NULL WHERE id = ?`, id)
}

func applyIssueAssigned(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.IssueAssigned) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, p.User)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO issue_assignees (issue_id, user_id, seq) VALUES (?, ?, ?)`, id, user, ev.Seq); err != nil {
		return err
	}
	return subscribeCause(ctx, tx, ev, id, user)
}

func applyIssueUnassigned(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.IssueUnassigned) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, p.User)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM issue_assignees WHERE issue_id = ? AND user_id = ?`, id, user)
}

func applyIssueLocked(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.IssueLocked) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issues SET locked = 1, lock_reason = ? WHERE id = ?`, null(string(p.Reason)), id)
}

func applyIssueUnlocked(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.IssueUnlocked) error {
	id, err := issueIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issues SET locked = 0, lock_reason = NULL WHERE id = ?`, id)
}
