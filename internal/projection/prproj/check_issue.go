package prproj

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What a write to an issue is held to, and to what a pull request has as one: its labels,
// milestone, assignees and lock (docs/domain-issues.md).

// checkedIssue is an issue, or a pull request as one, as a check finds it, and what may start a
// workflow run.
type checkedIssue struct {
	id, author  int64
	repo        int64
	pull        int64 // the pull request's ID, 0 for a plain issue
	fullName    string
	number      int
	title, body string
	login       string // the author's
	state       prdomain.State
	reason      prdomain.StateReason
	locked      bool
	milestone   int   // its number, 0 for none
	typeID      int64 // 0 for none
	assignees   int
}

func issueNow(db projection.DB, where string, args ...any) (is checkedIssue, ok bool) {
	return is, db.Get(`SELECT i.id, i.author_id, i.repo_id, COALESCE(i.pull_id, 0), o.login || '/' || r.name, i.number, i.title, COALESCE(i.body, ''), a.login, i.state, COALESCE(i.state_reason, ''), i.locked,
			COALESCE((SELECT m.number FROM milestones m WHERE m.id = i.milestone_id), 0), COALESCE(i.type_id, 0), (SELECT count(*) FROM issue_assignees s WHERE s.issue_id = i.id)
		FROM issues i JOIN repos r ON r.id = i.repo_id JOIN actors o ON o.id = r.owner_id JOIN actors a ON a.id = i.author_id WHERE `+where, args,
		&is.id, &is.author, &is.repo, &is.pull, &is.fullName, &is.number, &is.title, &is.body, &is.login, &is.state, &is.reason, &is.locked, &is.milestone, &is.typeID, &is.assignees)
}

// issueIn is repoAccess for a write to an issue or a pull request that is there.
func issueIn(db projection.DB, ev eventlog.Event, repo string, number int, need orgdomain.Permission) (orgproj.RepoAccess, checkedIssue, error) {
	a, err := repoAccess(db, ev, repo, need)
	if err != nil {
		return a, checkedIssue{}, err
	}
	is, err := issueAt(db, a, number)
	return a, is, err
}

func issueAt(db projection.DB, a orgproj.RepoAccess, number int) (checkedIssue, error) {
	is, ok := issueNow(db, `i.repo_id = ? AND i.number = ?`, a.ID, number)
	if !ok {
		return is, fmt.Errorf("%w: issue #%d in %s", eventlog.ErrReference, number, a.FullName)
	}
	return is, nil
}

// plainIssueIn is issueIn for what only an issue has: a pull request has writes of its own
// (pr_closed, pr_edited, …).
func plainIssueIn(db projection.DB, ev eventlog.Event, repo string, number int, need orgdomain.Permission) (orgproj.RepoAccess, checkedIssue, error) {
	a, err := repoAccess(db, ev, repo, need)
	if err != nil {
		return a, checkedIssue{}, err
	}
	is, err := plainIssueAt(db, a, number)
	return a, is, err
}

func plainIssueAt(db projection.DB, a orgproj.RepoAccess, number int) (checkedIssue, error) {
	is, err := issueAt(db, a, number)
	if err == nil && is.pull != 0 {
		err = fmt.Errorf("%w: #%d in %s is a pull request", eventlog.ErrInvalid, number, a.FullName)
	}
	return is, err
}

// changedIssueIn is plainIssueIn for a write that its author may do, or someone with triage
// (believed: GitHub's docs on triage, "close, reopen and assign all issues").
func changedIssueIn(db projection.DB, ev eventlog.Event, repo string, number int, what string) (orgproj.RepoAccess, checkedIssue, error) {
	a, is, err := plainIssueIn(db, ev, repo, number, orgdomain.Read)
	if err == nil && !standingOn(a, is.author, false).ChangeState() {
		err = fmt.Errorf("%w: %q is neither the author of #%d nor has triage, so can't %s", eventlog.ErrNotAllowed, ev.Actor, number, what)
	}
	return a, is, err
}

func checkIssueOpened(db projection.DB, ev eventlog.Event, p prdomain.IssueOpened) error {
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Read)
	switch {
	case err != nil:
		return err
	case db.Has(`SELECT 1 FROM blocks WHERE blocker_id = ? AND user_id = ?`, a.OwnerID, a.By.ID):
		// Believed, from GitHub's docs on blocking a user from an organisation and from a
		// personal account ("In repositories you own, blocked users also cannot: Open issues").
		// It is the only write a block refuses here: both APIs refuse the others themselves
		// (internal/github/blocks).
		return fmt.Errorf("%w: %w: %s has blocked %q", eventlog.ErrInvalid, orgdomain.ErrBlocked, a.Owner, ev.Actor)
	case p.Title == "":
		return prdomain.ErrNoIssueTitle
	case (len(p.Labels) > 0 || len(p.Assignees) > 0 || p.Milestone != 0 || p.Type != "") && !a.Role.AtLeast(orgdomain.Triage):
		return fmt.Errorf("%w: %q doesn't have triage, so can't set labels, assignees, a milestone or a type", eventlog.ErrNotAllowed, ev.Actor)
	}
	seen := map[string]bool{}
	for _, l := range p.Labels {
		if _, err := labelIn(db, a, p.Repo, l); err != nil {
			return err
		}
		if seen[key(l)] {
			return fmt.Errorf("%w: label %q twice", eventlog.ErrInvalid, l)
		}
		seen[key(l)] = true
	}
	people := map[int64]bool{}
	for _, u := range p.Assignees {
		id, err := assignableIn(db, a, u)
		if err != nil {
			return err
		}
		if people[id] {
			return fmt.Errorf("%w: %q assigned twice", eventlog.ErrInvalid, u)
		}
		people[id] = true
	}
	if p.Milestone != 0 {
		if err := milestoneIn(db, a, p.Repo, p.Milestone); err != nil {
			return err
		}
	}
	if p.Type != "" {
		_, _, err = issueTypeIn(db, a, p.Type)
	}
	return err
}

func checkIssueEdited(db projection.DB, ev eventlog.Event, p prdomain.IssueEdited) error {
	a, is, err := plainIssueIn(db, ev, p.Repo, p.Number, orgdomain.Read)
	if err != nil {
		return err
	}
	if err := authorOrWrite(a, is.author, p.Number, "edit it"); err != nil {
		return err
	}
	return p.Valid()
}

func checkIssueClosed(db projection.DB, ev eventlog.Event, p prdomain.IssueClosed) error {
	a, is, err := changedIssueIn(db, ev, p.Repo, p.Number, "close it")
	if err != nil {
		return err
	}
	if is.state != prdomain.Open {
		return fmt.Errorf("%w: #%d is already %s", eventlog.ErrInvalid, p.Number, is.state)
	}
	if err := p.ReasonOrDefault().Closes(); err != nil {
		return err
	}
	return checkDuplicate(db, a, p.Repo, p.Number, p.ReasonOrDefault(), p.DuplicateOf)
}

func checkIssueReasonChanged(db projection.DB, ev eventlog.Event, p prdomain.IssueReasonChanged) error {
	a, is, err := changedIssueIn(db, ev, p.Repo, p.Number, "change why it is closed")
	if err != nil {
		return err
	}
	if is.state != prdomain.Closed {
		return fmt.Errorf("%w: #%d is open", eventlog.ErrInvalid, p.Number)
	}
	if err := p.Reason.Closes(); err != nil {
		return err
	}
	if db.Has(`SELECT 1 FROM issues WHERE id = ? AND state_reason = ? AND COALESCE(duplicate_of, 0) = ?`, is.id, string(p.Reason), p.DuplicateOf) {
		return fmt.Errorf("%w: #%d is already closed as %s", eventlog.ErrInvalid, p.Number, p.Reason)
	}
	return checkDuplicate(db, a, p.Repo, p.Number, p.Reason, p.DuplicateOf)
}

// checkDuplicate is the duplicate_of rule a close and a reason change share.
func checkDuplicate(db projection.DB, a orgproj.RepoAccess, repo string, number int, reason prdomain.StateReason, of int) error {
	switch {
	case of != 0 && reason != prdomain.Duplicate:
		return fmt.Errorf("%w: duplicate_of is for a duplicate", eventlog.ErrInvalid)
	case of == number:
		return fmt.Errorf("%w: #%d can't duplicate itself", eventlog.ErrInvalid, number)
	case of != 0 && !db.Has(`SELECT 1 FROM issues WHERE repo_id = ? AND number = ?`, a.ID, of):
		return fmt.Errorf("%w: issue #%d in %s", eventlog.ErrReference, of, repo)
	}
	return nil
}

func checkIssueReopened(db projection.DB, ev eventlog.Event, p prdomain.IssueReopened) error {
	_, is, err := changedIssueIn(db, ev, p.Repo, p.Number, "reopen it")
	if err == nil && is.state != prdomain.Closed {
		err = fmt.Errorf("%w: #%d is already open", eventlog.ErrInvalid, p.Number)
	}
	return err
}

// labelIn is the ID of a repository's label by its name, in any case.
func labelIn(db projection.DB, a orgproj.RepoAccess, repo, name string) (id int64, err error) {
	if !db.Get(`SELECT id FROM labels WHERE repo_id = ? AND name_key = ?`, []any{a.ID, key(name)}, &id) {
		err = fmt.Errorf("%w: label %q in %s", eventlog.ErrReference, name, repo)
	}
	return id, err
}

func milestoneIn(db projection.DB, a orgproj.RepoAccess, repo string, number int) error {
	if !db.Has(`SELECT 1 FROM milestones WHERE repo_id = ? AND number = ?`, a.ID, number) {
		return fmt.Errorf("%w: milestone %d in %s", eventlog.ErrReference, number, repo)
	}
	return nil
}

func hasLabel(db projection.DB, is checkedIssue, name string) bool {
	return db.Has(`SELECT 1 FROM issue_labels il JOIN labels l ON l.id = il.label_id WHERE il.issue_id = ? AND l.name_key = ?`, is.id, key(name))
}

func checkIssueLabeled(db projection.DB, ev eventlog.Event, p prdomain.IssueLabeled) error {
	a, is, err := issueIn(db, ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	if _, err := labelIn(db, a, p.Repo, p.Label); err != nil {
		return err
	}
	if hasLabel(db, is, p.Label) {
		return fmt.Errorf("%w: #%d already has label %q", eventlog.ErrExists, p.Number, p.Label)
	}
	return nil
}

func checkIssueUnlabeled(db projection.DB, ev eventlog.Event, p prdomain.IssueUnlabeled) error {
	_, is, err := issueIn(db, ev, p.Repo, p.Number, orgdomain.Triage)
	if err == nil && !hasLabel(db, is, p.Label) {
		err = fmt.Errorf("%w: #%d doesn't have label %q", eventlog.ErrReference, p.Number, p.Label)
	}
	return err
}

func checkIssueMilestoned(db projection.DB, ev eventlog.Event, p prdomain.IssueMilestoned) error {
	a, is, err := issueIn(db, ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	if err := milestoneIn(db, a, p.Repo, p.Milestone); err != nil {
		return err
	}
	if is.milestone == p.Milestone {
		return fmt.Errorf("%w: #%d is already in milestone %d", eventlog.ErrExists, p.Number, p.Milestone)
	}
	return nil
}

func checkIssueDemilestoned(db projection.DB, ev eventlog.Event, p prdomain.IssueDemilestoned) error {
	_, is, err := issueIn(db, ev, p.Repo, p.Number, orgdomain.Triage)
	if err == nil && is.milestone == 0 {
		err = fmt.Errorf("%w: #%d is in no milestone", eventlog.ErrInvalid, p.Number)
	}
	return err
}

// assignableIn is personIn for one who can be assigned to the repository's issues (assignable).
func assignableIn(db projection.DB, a orgproj.RepoAccess, login string) (int64, error) {
	id, err := personIn(db, a, login)
	if err == nil && !db.Has(`SELECT 1 FROM actors a JOIN repos r ON r.id = ?2 WHERE a.id = ?1 AND `+assignable, id, a.ID, orgdomain.AssignableAtLeast.Rank()) {
		err = fmt.Errorf("%w: %q can't be assigned in %s", eventlog.ErrNotAllowed, login, a.FullName)
	}
	return id, err
}

func assigned(db projection.DB, is checkedIssue, login string) bool {
	return db.Has(`SELECT 1 FROM issue_assignees ia JOIN actors a ON a.id = ia.user_id WHERE ia.issue_id = ? AND a.login_key = ?`, is.id, key(login))
}

func checkIssueAssigned(db projection.DB, ev eventlog.Event, p prdomain.IssueAssigned) error {
	a, is, err := issueIn(db, ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	if _, err := assignableIn(db, a, p.User); err != nil {
		return err
	}
	if assigned(db, is, p.User) {
		return fmt.Errorf("%w: %q is already assigned to #%d", eventlog.ErrExists, p.User, p.Number)
	}
	return nil
}

func checkIssueUnassigned(db projection.DB, ev eventlog.Event, p prdomain.IssueUnassigned) error {
	_, is, err := issueIn(db, ev, p.Repo, p.Number, orgdomain.Triage)
	if err == nil && !assigned(db, is, p.User) {
		err = fmt.Errorf("%w: %q is not assigned to #%d", eventlog.ErrReference, p.User, p.Number)
	}
	return err
}

func checkIssueLocked(db projection.DB, ev eventlog.Event, p prdomain.IssueLocked) error {
	_, is, err := issueIn(db, ev, p.Repo, p.Number, orgdomain.Write)
	switch {
	case err != nil:
		return err
	case !p.Reason.Valid():
		return fmt.Errorf("%w: lock reason %q (want off-topic, too heated, resolved or spam)", eventlog.ErrInvalid, p.Reason)
	case is.locked:
		return fmt.Errorf("%w: #%d is already locked", eventlog.ErrInvalid, p.Number)
	}
	return nil
}

func checkIssueUnlocked(db projection.DB, ev eventlog.Event, p prdomain.IssueUnlocked) error {
	_, is, err := issueIn(db, ev, p.Repo, p.Number, orgdomain.Write)
	if err == nil && !is.locked {
		err = fmt.Errorf("%w: #%d is not locked", eventlog.ErrInvalid, p.Number)
	}
	return err
}

// issueTypeIn is the enabled issue type of that name of the repository's owner, with its name as
// that has it. A user has none.
func issueTypeIn(db projection.DB, a orgproj.RepoAccess, name string) (id int64, called string, err error) {
	var enabled bool
	switch {
	case !db.Get(`SELECT id, name, enabled FROM issue_types WHERE org_id = ? AND name_key = ?`, []any{a.OwnerID, key(name)}, &id, &called, &enabled):
		err = fmt.Errorf("%w: issue type %q of %s", eventlog.ErrReference, name, a.Owner)
	case !enabled:
		err = fmt.Errorf("%w: issue type %q is disabled", eventlog.ErrInvalid, called)
	}
	return id, called, err
}

func checkIssueTypeChanged(db projection.DB, ev eventlog.Event, p prdomain.IssueTypeChanged) error {
	a, is, err := plainIssueIn(db, ev, p.Repo, p.Number, orgdomain.Triage)
	if err != nil {
		return err
	}
	if p.Type == "" {
		if is.typeID == 0 {
			return fmt.Errorf("%w: #%d has no type", eventlog.ErrInvalid, p.Number)
		}
		return nil
	}
	id, name, err := issueTypeIn(db, a, p.Type)
	if err == nil && id == is.typeID {
		err = fmt.Errorf("%w: #%d is already a %s", eventlog.ErrInvalid, p.Number, name)
	}
	return err
}

func checkIssueDeleted(db projection.DB, ev eventlog.Event, p prdomain.IssueDeleted) error {
	_, _, err := plainIssueIn(db, ev, p.Repo, p.Number, orgdomain.Admin)
	return err
}

func checkIssueTransferred(db projection.DB, ev eventlog.Event, p prdomain.IssueTransferred) error {
	from, _, err := plainIssueIn(db, ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	to, err := repoAccess(db, ev, p.To, orgdomain.Write)
	switch {
	case err != nil:
		return fmt.Errorf("the repository transferred to: %w", err)
	case from.ID == to.ID:
		return fmt.Errorf("%w: #%d is already in %s", eventlog.ErrInvalid, p.Number, p.Repo)
	case from.OwnerID != to.OwnerID:
		return fmt.Errorf("%w: %s and %s have different owners", eventlog.ErrInvalid, p.Repo, p.To)
	}
	return nil
}

func checkIssueSubscriptionSet(db projection.DB, ev eventlog.Event, p prdomain.IssueSubscriptionSet) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if _, err := orgproj.UserOf(db, ev); err != nil {
		return err
	}
	_, _, err := issueIn(db, ev, p.Repo, p.Number, orgdomain.Read)
	return err
}
