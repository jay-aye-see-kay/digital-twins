package prdb

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Card 099: the issue events the state writes as it applies each cause
// (docs/domain-issues.md#events-and-the-timeline). A cause is never stored as
// its event: the events are derived here, in the order GitHub lists them for
// the cause (captured: issues-rest 207 to 220 and 545 to 556), each with its
// own ID, ids.Child of the cause's sequence and its place among the events
// the cause made.

// The REST names of the events the twin writes.
const (
	evClosed               = "closed"
	evReopened             = "reopened"
	evLabeled              = "labeled"
	evUnlabeled            = "unlabeled"
	evMilestoned           = "milestoned"
	evDemilestoned         = "demilestoned"
	evAssigned             = "assigned"
	evUnassigned           = "unassigned"
	evLocked               = "locked"
	evUnlocked             = "unlocked"
	evRenamed              = "renamed"
	evMentioned            = "mentioned"
	evSubscribed           = "subscribed"
	evUnsubscribed         = "unsubscribed"
	evCommentDeleted       = "comment_deleted"
	evCommentPinned        = "issue_comment_pinned"
	evCommentUnpinned      = "issue_comment_unpinned"
	evTypeAdded            = "issue_type_added"
	evTypeChanged          = "issue_type_changed"
	evTypeRemoved          = "issue_type_removed"
	evBlockedByAdded       = "blocked_by_added"
	evBlockedByRemoved     = "blocked_by_removed"
	evBlockingAdded        = "blocking_added"
	evBlockingRemoved      = "blocking_removed"
	evSubIssueAdded        = "sub_issue_added"
	evSubIssueRemoved      = "sub_issue_removed"
	evParentIssueAdded     = "parent_issue_added"
	evParentIssueRemoved   = "parent_issue_removed"
	evMerged               = "merged"
	evPinned               = "pinned"
	evUnpinned             = "unpinned"
	evReviewRequested      = "review_requested"
	evReviewRequestRemoved = "review_request_removed"
	evReadyForReview       = "ready_for_review"
	evConvertToDraft       = "convert_to_draft"
	evHeadRefDeleted       = "head_ref_deleted"
	evReviewDismissed      = "review_dismissed"
	evTransferred          = "transferred"
	evBaseRefChanged       = "base_ref_changed"
	evHeadRefForcePushed   = "head_ref_force_pushed"
	evBaseRefForcePushed   = "base_ref_force_pushed"
)

// eventPre is what an event's cause is about to change that its events name:
// read before the cause is applied.
type eventPre struct {
	// issueID is the issue the cause is on, 0 when it makes one.
	issueID int64
	// title is the issue's title, milestone the title of its milestone ("" for
	// none), typeID its type (0 for none), and parent the issue a sub-issue
	// hangs from (0 for none).
	title, milestone string
	typeID, parent   int64
	// commentAuthor is the author of the comment a cause deletes.
	commentAuthor int64
	// base is a pull request's base branch before an edit that names one.
	base string
	// moved is the branch a push or another ref update moves, with its tip
	// before (card 128): a move that isn't a fast-forward is a force push.
	moved movedBranch
	// retargets are the open pull requests the cause moves onto another
	// base (apply_retarget.go).
	retargets []retarget
}

// movedBranch is a branch a cause moves and its tip before the move ("" for
// a branch that didn't exist).
type movedBranch struct {
	repoID      int64
	branch, tip string
}

// issueEventRow is one event to write.
type issueEventRow struct {
	issueID, actor, user, other int64
	kind                        string
	name, color, prev, reason   string
	typeID, review, ref         int64
	sha                         string
	// lands is the event's time when it is later than the cause's (a stale
	// dismissal the push lag delays), which reads show once it is reached.
	lands string
}

// eventWriter writes the events of one cause.
type eventWriter struct {
	tx    statedb.Tx
	write write.Write
	n     int
	// actor is the cause's actor, looked up when the first event needs it.
	actor int64
}

// add writes the event after those the cause made already. An event without
// an actor is the cause's actor's.
func (w *eventWriter) add(r issueEventRow) {
	if r.actor == 0 {
		if w.actor == 0 {
			w.actor = actorIDOf(w.tx, w.write.Actor)
		}
		r.actor = w.actor
	}
	w.n++
	w.tx.ExecAll(`INSERT INTO issue_events (id, seq, issue_id, kind, actor_id, created_at, user_id, other_id, name, color, prev, type_id, state_reason, commit_sha, review_id, ref_id, lands_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ids.EventID(w.write.Seq, w.n), w.write.Seq, r.issueID, r.kind, r.actor, ts(w.write), nullID(r.user), nullID(r.other),
		null(r.name), null(r.color), null(r.prev), nullID(r.typeID), null(r.reason), null(r.sha), nullID(r.review), nullID(r.ref), null(r.lands))
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// preIssueEvents reads what the cause is about to change that its events
// name. A cause that makes an issue has none.
func preIssueEvents(tx statedb.Tx, w write.Write) eventPre {
	var pre eventPre
	if repo, branch, ok := prdomain.MovedBranchOf(w.Payload); ok {
		pre.moved = preMove(tx, repo, branch)
	}
	pre.retargets = retargetsOf(tx, w)
	p, ok := w.Payload.(prdomain.IssueEvent)
	if !ok {
		return pre
	}
	repo, number := p.Issue()
	pre.issueID = issueIDOf(tx, repo, number)
	if e, ok := w.Payload.(prdomain.PREdited); ok && e.Base != nil {
		pre.base = statedb.One[string](tx.DB, `SELECT base_branch FROM pulls WHERE id = (SELECT pull_id FROM issues WHERE id = ?)`, pre.issueID)
	}
	if d, ok := w.Payload.(prdomain.IssueCommentDeleted); ok {
		pre.commentAuthor = statedb.One[int64](tx.DB, `SELECT author_id FROM issue_comments WHERE id = ?`, d.Comment)
	}
	var milestone, typeID, parent sql.NullInt64
	var title string
	tx.Row(`SELECT title, milestone_id, type_id, (SELECT parent_id FROM sub_issues WHERE issue_id = issues.id) FROM issues WHERE id = ?`, []any{pre.issueID}, &title, &milestone, &typeID, &parent)
	pre.title, pre.typeID, pre.parent = title, typeID.Int64, parent.Int64
	if milestone.Valid {
		pre.milestone = statedb.One[string](tx.DB, `SELECT title FROM milestones WHERE id = ?`, milestone.Int64)
	}
	return pre
}

// recordIssueEvents writes the events the cause made, after it is applied.
func recordIssueEvents(tx statedb.Tx, w write.Write, pre eventPre) {
	r := &eventRecorder{eventWriter: &eventWriter{tx: tx, write: w}, pre: pre}
	r.stateChanger()
	for _, step := range []func() bool{r.opening, r.lifecycle, r.facets, r.people, r.subscriptions, r.links, r.pullEvents, r.repoWide, r.forcePushes} {
		if step() {
			return
		}
	}
}

// stateChanger subscribes the user who closed, reopened or merged to the
// thread, as GitHub's notification reason "you changed the thread state"
// does (docs; captured: bravo closing admin's issue read SUBSCRIBED, and the
// issue's participants counted bravo, issues-graphql 31). An ignore is kept.
func (r *eventRecorder) stateChanger() {
	switch r.write.Payload.(type) {
	case prdomain.IssueClosed, prdomain.IssueReopened, prdomain.PRClosed, prdomain.PRReopened, prdomain.PRMerged:
	default:
		return
	}
	user := actorIDOf(r.tx, r.write.Actor)
	subscribeIssue(r.tx, r.pre.issueID, user, r.write)
}

// eventRecorder writes the events of one cause: each method handles the
// causes of a group and says whether the cause was one of them.
type eventRecorder struct {
	*eventWriter
	pre eventPre
}

// own is an event of the cause's issue by the cause's actor.
func (r *eventRecorder) own(kind string) issueEventRow {
	return issueEventRow{issueID: r.pre.issueID, kind: kind}
}

// opening writes an opened issue's or pull request's events: its milestone,
// assignees, labels and type as the create applied them, in the order GitHub
// lists them (captured: issues-rest 211, the issue made with all of them),
// then who its body mentions.
func (r *eventRecorder) opening() bool {
	var (
		repo, body string
		p          prdomain.IssueOpened
	)
	switch q := r.write.Payload.(type) {
	case prdomain.IssueOpened:
		p, repo, body = q, q.Repo, q.Body
	case prdomain.PROpened:
		repo, body = q.Repo, q.Body
	default:
		return false
	}
	id := ids.Child(r.write.Seq, 1)
	if p.Milestone != 0 {
		title := statedb.One[string](r.tx.DB, `SELECT m.title FROM milestones m JOIN repos r ON r.id = m.repo_id WHERE r.full_name_key = ? AND m.number = ?`, key(repo), p.Milestone)
		r.add(issueEventRow{issueID: id, kind: evMilestoned, name: title})
	}
	for _, u := range p.Assignees {
		user := actorIDOf(r.tx, u)
		r.add(issueEventRow{issueID: id, kind: evAssigned, user: user})
	}
	labels := r.createdLabels(repo, p.Labels)
	for _, l := range labels {
		r.labelEvent(id, evLabeled, repo, l)
	}
	if p.Type != "" {
		r.typeEvent(id, 0)
	}
	author := actorIDOf(r.tx, r.write.Actor)
	r.mentions(id, author, body)
	return true
}

// createdLabels is the labels a create names, in the order GitHub applies
// them: the order the labels were made in, not the order the request gave
// (captured: new-repos 67 sent capture and bug, and GitHub labeled bug, the
// repository's default, first).
func (r *eventRecorder) createdLabels(repo string, names []string) []string {
	type label struct {
		id   int64
		name string
	}
	var all []label
	for _, n := range names {
		var l label
		r.tx.Row(`SELECT l.id, l.name FROM labels l JOIN repos r ON r.id = l.repo_id WHERE r.full_name_key = ? AND l.name_key = ?`, []any{key(repo), key(n)}, &l.id, &l.name)
		all = append(all, l)
	}
	slices.SortFunc(all, func(a, b label) int { return cmp.Compare(a.id, b.id) })
	out := make([]string, len(all))
	for i, l := range all {
		out[i] = l.name
	}
	return out
}

// labelEvent writes a labeled or unlabeled event naming the label of the
// repository, with its colour now.
func (r *eventRecorder) labelEvent(issueID int64, kind, repo, label string) {
	id, name, color := labelOf(r.tx, `r.full_name_key = ? AND l.name_key = ?`, key(repo), key(label))
	r.add(issueEventRow{issueID: issueID, kind: kind, name: name, color: color, ref: id})
}

func labelOf(tx statedb.Tx, cond string, args ...any) (id int64, name, color string) {
	tx.Row(`SELECT l.id, l.name, l.color FROM labels l JOIN repos r ON r.id = l.repo_id WHERE `+cond, args, &id, &name, &color)
	return id, name, color
}

// typeEvent writes the event of an issue's type having changed from the one
// it had (0 for none) to the one it has now (none included): added, changed
// or removed, naming the type, its colour and its ID.
func (r *eventRecorder) typeEvent(issueID, was int64) {
	var now sql.NullInt64
	r.tx.Row(`SELECT type_id FROM issues WHERE id = ?`, []any{issueID}, &now)
	row := issueEventRow{issueID: issueID, typeID: now.Int64}
	switch {
	case now.Int64 == was:
		return
	case was == 0:
		row.kind = evTypeAdded
	case now.Int64 == 0:
		row.kind, row.typeID = evTypeRemoved, was
	default:
		row.kind = evTypeChanged
	}
	row.name, row.color = r.typeOf(row.typeID)
	if row.kind == evTypeChanged {
		row.prev, _ = r.typeOf(was)
		row.ref = was
	}
	r.add(row)
}

// typeOf is an issue type's name and colour.
func (r *eventRecorder) typeOf(id int64) (name, color string) {
	r.tx.Row(`SELECT name, color FROM issue_types WHERE id = ?`, []any{id}, &name, &color)
	return name, color
}

// mentions writes who a body newly mentions: a mentioned event by each user
// named that the issue hasn't recorded as mentioned, and a subscribed event
// by each who isn't the author (believed: the documentation says only an
// issue's body mentions; the one capture, issues-rest 211, shows both events
// by the user the body named and none from a comment's mention of the
// author, who is subscribed already).
func (r *eventRecorder) mentions(issueID, author int64, text string) {
	for _, login := range mentionedLogins(text) {
		var user int64
		err := r.tx.QueryRowContext(r.tx.Context(), `SELECT id FROM actors WHERE login_key = ? AND kind = 'User'`, key(login)).Scan(&user)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			panic(fmt.Sprintf("find the mentioned user: %v", err))
		}
		var seen int
		r.tx.Row(`SELECT COUNT(*) FROM issue_mentions WHERE issue_id = ? AND user_id = ?`, []any{issueID, user}, &seen)
		if seen > 0 {
			continue
		}
		r.add(issueEventRow{issueID: issueID, actor: user, kind: evMentioned})
		if user == author {
			continue
		}
		r.add(issueEventRow{issueID: issueID, actor: user, kind: evSubscribed})
		subscribeIssue(r.tx, issueID, user, r.write)
	}
}

// closeReason is a closed event's state_reason: GitHub leaves it null for a
// close as completed (captured: issues-rest 211).
func closeReason(reason prdomain.StateReason) string {
	if reason == prdomain.Completed {
		return ""
	}
	return string(reason)
}

// lifecycle writes the events of an issue or pull request opening and
// closing, being renamed and merged.
func (r *eventRecorder) lifecycle() bool {
	var rows []issueEventRow
	switch p := r.write.Payload.(type) {
	case prdomain.IssueClosed:
		row := r.closedAsDuplicate(closeReason(p.ReasonOrDefault()), p.Repo, p.DuplicateOf)
		rows = []issueEventRow{row}
	case prdomain.IssueReasonChanged:
		row := r.closedAsDuplicate(closeReason(p.Reason), p.Repo, p.DuplicateOf)
		rows = []issueEventRow{row}
	case prdomain.PRClosed:
		rows = []issueEventRow{r.closed("")}
	case prdomain.IssueReopened, prdomain.PRReopened:
		row := r.own(evReopened)
		row.reason = string(prdomain.Reopened)
		rows = []issueEventRow{row}
	case prdomain.IssueEdited:
		r.edited(p.Title, p.Body)
		return true
	case prdomain.PREdited:
		r.edited(p.Title, p.Body)
		r.baseChanged(p.Base)
		return true
	default:
		return false
	}
	r.addAll(rows)
	return true
}

func (r *eventRecorder) closed(reason string) issueEventRow {
	row := r.own(evClosed)
	row.reason = reason
	return row
}

// closedAsDuplicate is a closed event that, for a close as a duplicate of
// an issue (a number in the repository), keeps which one, for GraphQL's
// ClosedEvent.duplicateOf (card 100).
func (r *eventRecorder) closedAsDuplicate(reason, repo string, duplicateOf int) issueEventRow {
	row := r.closed(reason)
	if duplicateOf == 0 {
		return row
	}
	row.ref = issueIDOf(r.tx, repo, duplicateOf)
	return row
}

func (r *eventRecorder) addAll(rows []issueEventRow) {
	for _, row := range rows {
		r.add(row)
	}
}

// edited writes a rename when the title changed, and the mentions a new body
// makes.
func (r *eventRecorder) edited(title, body *string) {
	if title != nil && *title != r.pre.title {
		row := r.own(evRenamed)
		row.name, row.prev = *title, r.pre.title
		r.add(row)
	}
	if body == nil {
		return
	}
	author := statedb.One[int64](r.tx.DB, `SELECT author_id FROM issues WHERE id = ?`, r.pre.issueID)
	r.mentions(r.pre.issueID, author, *body)
}

// facets writes the events of labels, milestones, the lock, the type, pins
// and comments.
func (r *eventRecorder) facets() bool {
	switch p := r.write.Payload.(type) {
	case prdomain.IssueLabeled:
		r.labelEvent(r.pre.issueID, evLabeled, p.Repo, p.Label)
		return true
	case prdomain.IssueUnlabeled:
		r.labelEvent(r.pre.issueID, evUnlabeled, p.Repo, p.Label)
		return true
	case prdomain.IssueMilestoned:
		r.milestoned(p)
		return true
	case prdomain.IssueDemilestoned:
		row := r.own(evDemilestoned)
		row.name = r.pre.milestone
		r.add(row)
		return true
	case prdomain.IssueLocked:
		row := r.own(evLocked)
		row.name = string(p.Reason)
		r.add(row)
		return true
	case prdomain.IssueUnlocked:
		r.add(r.own(evUnlocked))
		return true
	case prdomain.IssueTypeChanged:
		r.typeEvent(r.pre.issueID, r.pre.typeID)
		return true
	case prdomain.IssueCommentPinned:
		row := r.own(evCommentPinned)
		row.ref = p.Comment
		r.add(row)
		return true
	case prdomain.IssueCommentUnpinned:
		row := r.own(evCommentUnpinned)
		row.ref = p.Comment
		r.add(row)
		return true
	case prdomain.IssueCommentDeleted:
		r.commentDeleted()
		return true
	case prdomain.IssuePinned:
		r.add(r.own(evPinned))
		return true
	case prdomain.IssueUnpinned:
		r.add(r.own(evUnpinned))
		return true
	case prdomain.IssueTransferred:
		r.add(r.own(evTransferred))
		return true
	}
	return false
}

// subscriptions writes the event of a thread subscription (card 101): only
// an unsubscribe has one (believed: the captured kinds are the mentioned
// user's subscribed and admin's unsubscribed, and no capture shows what an
// explicit watch writes, so the twin writes nothing for one).
func (r *eventRecorder) subscriptions() bool {
	p, ok := r.write.Payload.(prdomain.IssueSubscriptionSet)
	if !ok {
		return false
	}
	if p.State != orgdomain.Unsubscribed {
		return true
	}
	r.add(r.own(evUnsubscribed))
	return true
}

// commentDeleted writes the event of a comment deleted. Believed: only a
// comment someone else wrote leaves an event, as
// GitHub's page shows "deleted a comment from" for a moderator's removal and
// nothing for an author's own; captured: bravo's removal of admin's comment
// did (issues-rest 211), charlie's of its own (133) left none. The comment's
// author is the event's user, for GraphQL's deletedCommentAuthor.
func (r *eventRecorder) commentDeleted() {
	actor := actorIDOf(r.tx, r.write.Actor)
	if actor == r.pre.commentAuthor {
		return
	}
	row := r.own(evCommentDeleted)
	row.user = r.pre.commentAuthor
	r.add(row)
}

// milestoned writes a demilestoned event for the milestone the issue leaves,
// when it had one, and a milestoned event for the one it enters (captured:
// issues-rest 211, bravo's move from milestone one to two).
func (r *eventRecorder) milestoned(p prdomain.IssueMilestoned) {
	title := statedb.One[string](r.tx.DB, `SELECT m.title FROM milestones m JOIN repos r ON r.id = m.repo_id WHERE r.full_name_key = ? AND m.number = ?`, key(p.Repo), p.Milestone)
	if r.pre.milestone != "" {
		row := r.own(evDemilestoned)
		row.name = r.pre.milestone
		r.add(row)
	}
	row := r.own(evMilestoned)
	row.name = title
	r.add(row)
}

// people writes the events of assignees and review requests.
func (r *eventRecorder) people() bool {
	var kind, login string
	switch p := r.write.Payload.(type) {
	case prdomain.IssueAssigned:
		kind, login = evAssigned, p.User
	case prdomain.IssueUnassigned:
		kind, login = evUnassigned, p.User
	case prdomain.PRReviewRequested:
		if p.Team != "" {
			r.teamRequest(evReviewRequested, p.Repo, p.Team)
			return true
		}
		kind, login = evReviewRequested, p.Reviewer
	case prdomain.PRReviewRequestRemoved:
		if p.Team != "" {
			r.teamRequest(evReviewRequestRemoved, p.Repo, p.Team)
			return true
		}
		kind, login = evReviewRequestRemoved, p.Reviewer
	default:
		return false
	}
	user := actorIDOf(r.tx, login)
	row := r.own(kind)
	row.user = user
	r.add(row)
	return true
}

// teamRequest writes a team's review request event, or its removal's: no
// user, and the team's ID in ref_id, which REST shows as requested_team
// (issue-event's schema).
func (r *eventRecorder) teamRequest(kind, repo, slug string) {
	team := teamIDOf(r.tx, repo, slug)
	row := r.own(kind)
	row.ref = team
	r.add(row)
}

// links writes the events of sub-issues and dependencies: one on each issue
// of the link, the parent's or the blocker's first (captured: issues-rest
// 548, where each pair has the same second and the parent's or blocker's
// event the lower ID).
func (r *eventRecorder) links() bool {
	switch p := r.write.Payload.(type) {
	case prdomain.SubIssueAdded:
		sub := issueIDOf(r.tx, p.SubRepo, p.SubNumber)
		if r.pre.parent != 0 {
			r.pair(r.pre.parent, sub, evSubIssueRemoved, evParentIssueRemoved)
		}
		r.pair(r.pre.issueID, sub, evSubIssueAdded, evParentIssueAdded)
		return true
	case prdomain.SubIssueRemoved:
		sub := issueIDOf(r.tx, p.SubRepo, p.SubNumber)
		r.pair(r.pre.issueID, sub, evSubIssueRemoved, evParentIssueRemoved)
		return true
	case prdomain.BlockedByAdded:
		blocker := issueIDOf(r.tx, p.BlockerRepo, p.BlockerNumber)
		r.pair(blocker, r.pre.issueID, evBlockingAdded, evBlockedByAdded)
		return true
	case prdomain.BlockedByRemoved:
		blocker := issueIDOf(r.tx, p.BlockerRepo, p.BlockerNumber)
		r.pair(blocker, r.pre.issueID, evBlockingRemoved, evBlockedByRemoved)
		return true
	}
	return false
}

// pair writes the two events of a link: first on the issue that has the
// other as its sub-issue or that blocks it, then on the other, each naming
// the other issue.
func (r *eventRecorder) pair(first, second int64, firstKind, secondKind string) {
	r.add(issueEventRow{issueID: first, kind: firstKind, other: second})
	r.add(issueEventRow{issueID: second, kind: secondKind, other: first})
}

// pullEvents writes a pull request's own: merged (with the merge commit),
// ready for review, back to a draft, its head branch deleted and a review
// dismissed. The shapes of all but merged are GitHub's description's, not
// captured.
func (r *eventRecorder) pullEvents() bool {
	switch p := r.write.Payload.(type) {
	case prdomain.MergeGroupMerged:
		r.landed(p)
		return true
	case prdomain.PRMerged:
		sha := statedb.One[string](r.tx.DB, `SELECT merge_commit_sha FROM pulls WHERE id = (SELECT pull_id FROM issues WHERE id = ?)`, r.pre.issueID)
		row := r.own(evMerged)
		row.sha = sha
		r.addAll([]issueEventRow{row, r.closed("")})
		return true
	case prdomain.AutoMergeEnabled:
		r.add(r.own(autoMergeEnabledKind(p.Method)))
		return true
	case prdomain.AutoMergeDisabled:
		return true // runAutoMerge
	case prdomain.PRReadyForReview:
		r.add(r.own(evReadyForReview))
		return true
	case prdomain.PRConvertedToDraft:
		r.add(r.own(evConvertToDraft))
		return true
	case prdomain.HeadRefDeleted:
		r.add(r.own(evHeadRefDeleted))
		r.retargeted()
		return true
	case prdomain.ReviewDismissed:
		state := statedb.One[string](r.tx.DB, `SELECT state FROM reviews WHERE id = ?`, p.Review)
		row := r.own(evReviewDismissed)
		row.review, row.reason, row.name = p.Review, state, p.Message
		r.add(row)
		return true
	}
	return false
}

// landed writes the events of each pull request a merge queue landed, after those of
// its leaving the queue: a merge's, by who enqueued it, whom that subscribes as a merge
// by hand does.
func (r *eventRecorder) landed(p prdomain.MergeGroupMerged) {
	r.n = statedb.One[int](r.tx.DB, `SELECT count(*) FROM issue_events WHERE seq = ?`, r.write.Seq)
	for _, number := range p.Numbers {
		row := issueEventRow{kind: evMerged}
		r.tx.Row(`SELECT i.id, p.merged_by_id, p.merge_commit_sha FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id
			WHERE r.full_name_key = ? AND p.number = ?`, []any{key(p.Repo), number}, &row.issueID, &row.actor, &row.sha)
		r.addAll([]issueEventRow{row, {issueID: row.issueID, actor: row.actor, kind: evClosed}})
		subscribeIssue(r.tx, row.issueID, row.actor, r.write)
	}
}

// repoWide writes the events a label or a milestone deleted makes on each
// issue that had it: unlabeled (captured: new-repos 75, the deleter as the
// actor) and demilestoned (believed).
func (r *eventRecorder) repoWide() bool {
	switch p := r.write.Payload.(type) {
	case prdomain.BranchRenamed:
		// The open pull requests based on it retargeted (card 135).
		r.retargeted()
		return true
	case prdomain.LabelDeleted:
		type held struct {
			issue, label int64
			name, color  string
		}
		rows := statedb.All(r.tx.DB, func(rows *sql.Rows) (held, error) {
			var h held
			return h, rows.Scan(&h.issue, &h.label, &h.name, &h.color)
		}, `SELECT il.issue_id, l.id, l.name, l.color FROM issue_labels il JOIN labels l ON l.id = il.label_id JOIN repos r ON r.id = l.repo_id
			WHERE r.full_name_key = ? AND l.name_key = ? ORDER BY il.issue_id`, key(p.Repo), key(p.Label))
		for _, h := range rows {
			r.add(issueEventRow{issueID: h.issue, kind: evUnlabeled, name: h.name, color: h.color, ref: h.label})
		}
		return true
	case prdomain.MilestoneDeleted:
		type held struct {
			issue int64
			title string
		}
		rows := statedb.All(r.tx.DB, func(rows *sql.Rows) (held, error) {
			var h held
			return h, rows.Scan(&h.issue, &h.title)
		}, `SELECT i.id, m.title FROM issues i JOIN milestones m ON m.id = i.milestone_id JOIN repos r ON r.id = m.repo_id
			WHERE r.full_name_key = ? AND m.number = ? ORDER BY i.id`, key(p.Repo), p.Number)
		for _, h := range rows {
			r.add(issueEventRow{issueID: h.issue, kind: evDemilestoned, name: h.title})
		}
		return true
	}
	return false
}
