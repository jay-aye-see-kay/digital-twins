package prdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// The reads both APIs build on (cards 018 and 019): viewer-aware lookups of
// pull requests and keyset- or position-paginated listings of what hangs off
// them, in read.go (pull requests), read_children.go (labels, files, commits,
// comments, reviews, threads, reactions, people), read_assoc.go
// (authorAssociation), read_place.go (where a review comment sits in the
// diff) and read_decision.go (reviewDecision). Every read
// takes the Viewer, so who may see what is decided here, once: a pull request
// and everything on it is visible exactly when its repository is (docs/
// domain-pull-requests.md "Visibility"), except a pending review and its
// comments, which only their author sees (card 034).

// ErrNotFound means there is no such thing, or the viewer can't see it: the
// same answer (a 404 on REST, NOT_FOUND on GraphQL). It is the organisation
// reader's, so one check serves both modules.
var ErrNotFound = orgdb.ErrNotFound

// ErrHidden is wrapped with ErrNotFound for a review, thread or review
// comment that exists but is pending and not the viewer's: REST's 404 for one
// differs from its 404 for an unknown ID (captured 2026-12-02, review-extras).
var ErrHidden = errors.New("pending, and not the viewer's")

// ErrInconsistent means the state holds something its own rules forbid
// (a review comment on a line that is in no diff): a bug, never answered with
// a default.
var ErrInconsistent = errors.New("inconsistent state")

// Viewer is who is reading, as the organisation module defines it.
type Viewer = orgdb.Viewer

// Reader reads the pull request domain from a state. Every read goes
// through State.Read, at the clock's now. It reads repositories and accounts through the organisation reader.
type Reader struct {
	p   *statedb.State
	org *orgdb.Reader
}

// NewReader returns a reader of p, which must be bound to a clock
// (State.Bind), and of org's repositories and accounts.
func NewReader(p *statedb.State, org *orgdb.Reader) *Reader {
	return &Reader{p: p, org: org}
}

// PullRef says which pull request, in which repository, a thing belongs to:
// what a node ID or a URL needs, without the rest of the pull request.
type PullRef struct {
	ID, RepoID int64
	Number     int
	// Repo is "owner/name" as the repository spells it.
	Repo string
}

// NodeID is the pull request's node ID.
func (r PullRef) NodeID() string { return ids.NodeInRepo(ids.PullRequest, r.RepoID, r.ID) }

// WebPath is the pull request's web path, "/owner/name/pull/n".
func (r PullRef) WebPath() string { return fmt.Sprintf("/%s/pull/%d", r.Repo, r.Number) }

// Pull is a pull request as a viewer sees it.
type Pull struct {
	PullRef
	// Repository is the base repository as the viewer sees it.
	Repository orgdb.Repo
	// HeadRepository is the repository the head branch is in, as the viewer
	// sees it: the base, or a fork. It is nil once the fork is deleted
	// (captured 2026-12-02, forks 047 and 048: REST's head.repo and GraphQL's
	// headRepository null), or when the viewer can't see the fork (believed).
	HeadRepository *orgdb.Repo
	// HeadOwner is the head repository's owner, kept after the fork is
	// deleted: the head's label and user, and headRepositoryOwner (captured).
	HeadOwner orgdb.Actor
	// IsCrossRepository says the head is in a fork, which it still is once
	// the fork is gone (captured: true at forks 048).
	IsCrossRepository bool
	// MaintainerCanModify says the base's maintainers may push to a fork's
	// head branch: what the opener allowed, while the pull request is open
	// and the fork exists (captured: true while open, forks 017 to 038, and
	// false in the close's own answer, 045, with the fork still there, and
	// after the fork was deleted, 047). Believed: a merged one is false too,
	// and a reopened one has the opener's flag again (the flag is kept).
	MaintainerCanModify bool
	Author              orgdb.Account
	// AuthorAssociation is computed on read (read_assoc.go).
	AuthorAssociation Association
	Title             string
	Body              *string
	State             prdomain.State
	IsDraft, Locked   bool
	// LockReason is GraphQL's activeLockReason in the model's lower case
	// ("off-topic", "too heated", "resolved", "spam"), nil without one.
	LockReason             *string
	BaseBranch, HeadBranch string
	// HeadDeleted says the head branch was deleted through the API
	// (head_ref_deleted), which a reopen refuses (prdomain.PRReopened).
	HeadDeleted bool
	// HeadSHA and BaseSHA are headRefOid and baseRefOid: a closed or merged
	// pull request keeps the head it had.
	HeadSHA, BaseSHA string
	// MergeCommit is the commit a merge made, nil unless merged.
	MergeCommit *Commit
	// MergeMethod is how it was merged, "" unless merged (revertPullRequest
	// reverts one commit, so it refuses a rebase's several).
	MergeMethod gitmodel.MergeMethod
	// TestMergeSHA is REST's merge_commit_sha while not merged: the test
	// merge's SHA, "" for null (it conflicts, or none is readable yet). While
	// mergeable is hidden it is the one readable before (captured: the old
	// SHA through the null after a base move; mergeable.go).
	TestMergeSHA string
	// PotentialMergeCommit is GraphQL's potentialMergeCommit: the test merge
	// while mergeable reads true, else nil (captured: null while UNKNOWN or
	// CONFLICTING, and on a merged pull request believed).
	PotentialMergeCommit *Commit
	MergedBy             *orgdb.Account
	// ClosedBy is who last closed or merged it, nil while open (REST's
	// closed_by: observed null again after a reopen).
	ClosedBy *orgdb.Account
	// LastEditedAt is the last body edit's time, nil if never edited.
	LastEditedAt *time.Time
	Editor       *orgdb.Account
	// Decision is reviewDecision as the reviews system last computed it
	// (one of the Decision constants, the unmodelled ones included), "" for
	// GraphQL's null.
	Decision string
	// Milestone is nil without one.
	Milestone                          *Milestone
	CreatedAt, UpdatedAt               time.Time
	ClosedAt, MergedAt                 *time.Time
	Additions, Deletions, ChangedFiles int
	// Commits, Comments and Reviews are the counts of the connections of that
	// name (Comments are issue comments only, as REST's), and ReviewComments
	// every review comment.
	Commits, Comments, Reviews, ReviewComments int
	// TotalComments is GraphQL's totalCommentsCount: issue comments, review
	// comments and reviews with a body (docs/domain-pull-requests.md).
	TotalComments int
	// conflicting is whether the test merge conflicts, nil while mergeable is
	// hidden at the clock's now (mergeable.go).
	conflicting *bool
	// rebaseable is the test rebase's answer, nil while mergeable is
	// hidden (mergeable.go testRebase).
	rebaseable *bool
	// DecisionTurnsOn is what a Decision that isn't known turns on, else "".
	DecisionTurnsOn prdomain.Unknown
	// RequiresReview says the base branch's rule asks for an approval: a
	// number of them, a code owner's or one of the last push
	// (prdomain.Decision.Asked).
	RequiresReview bool
	// checksGate is the checks gate's kind on the head (gate.go: "blocked",
	// "unstable" or ""), and behind says the base branch's checks rule is
	// strict and the head doesn't have the base's tip (card 145).
	checksGate string
	behind     bool
	// conversationsOpen says the base branch's rule holds a merge for a
	// review thread left unresolved (card 170).
	conversationsOpen bool
	// baseLocked says a layer of the base branch locks it or lets nobody update
	// it, and signatures what the
	// commits are to one that asks for verified signatures (card 174).
	baseLocked bool
	signatures prdomain.Signatures
	// viewerState is what the base branch's layers leave of the merge state for a
	// viewer who is exempt, or may be, from one of them, "" for anyone else
	// (read_exempt.go).
	viewerState string
	// HasMergeQueue says its base has a merge queue, and Queued that it is in it.
	HasMergeQueue, Queued bool
	// AutoMerge is nil unless enabled: a merged one keeps it.
	AutoMerge *AutoMerge
}

// Mergeable says what GitHub's mergeable reads: known is false for UNKNOWN,
// which a merged pull request always is (observed). A closed one keeps its
// last value. For a consistency setting's time after it is opened, reopened,
// given a new base or its head or base moves, it is unknown (mergeable.go).
func (p Pull) Mergeable() (known, mergeable bool) {
	if p.State == prdomain.Merged || p.conflicting == nil {
		return false, false
	}
	return true, !*p.conflicting
}

// Rebaseable is REST's rebaseable: known is false (null) while mergeable
// is unknown and once merged (captured); otherwise whether a rebase merge
// can be made (mergeable.go testRebase), false once closed. GraphQL's
// canBeRebased is the value, false when unknown (believed).
func (p Pull) Rebaseable() (known, rebaseable bool) {
	if p.State == prdomain.Merged || p.rebaseable == nil {
		return false, false
	}
	return true, *p.rebaseable
}

// The merge states the twin models: GraphQL's MergeStateStatus values, and
// REST's mergeable_state in lower case (captured alike in merge-gate).
const (
	MergeStateUnknown  = "UNKNOWN"
	MergeStateDirty    = "DIRTY"
	MergeStateBlocked  = "BLOCKED"
	MergeStateBehind   = "BEHIND"
	MergeStateUnstable = "UNSTABLE"
	MergeStateClean    = "CLEAN"
)

// MergeState is GraphQL's mergeStateStatus and REST's mergeable_state
// (captured in pr-bumps, review-decision and merge-gate): UNKNOWN while
// mergeable is (after an open or a move, once merged); DIRTY for a conflict,
// whatever the reviews (merge-gate 083); BLOCKED when the base's rule
// requires approvals and reviewDecision isn't APPROVED; CLEAN otherwise, a
// draft and a closed pull request included (a change request without a rule
// is CLEAN). Where that decision is DecisionUnmodelled it is UNKNOWN, "the
// state cannot currently be determined", unless something else blocks: the
// twin's own answer, not GitHub's, as REST has no way to refuse one field.
// The merge itself is refused by name (docs/app-writers.md).
//
// Card 170 (believed): BLOCKED too while a review thread is unresolved under a
// rule that asks for them resolved (prdomain.ConversationsOpen).
//
// Card 174 (believed): BLOCKED too while the base is locked, or a ruleset lets
// nobody update it (card 228), and while a commit
// is unsigned under a rule that asks for signatures; UNKNOWN, as for a decision,
// where that turns on a signature the twin can't verify. A linear history
// required changes nothing: a squash still works.
//
// Card 145 (believed, docs/domain-checks.md C7): BLOCKED too while a context
// the base's checks rule requires hasn't passed on the head (missing,
// pending or failing); then BEHIND under a strict rule while the head
// doesn't have the base's tip; then UNSTABLE while a report the rule doesn't
// require isn't passing (pending or failing: the enum's "Mergeable with
// non-passing commit status"). HAS_HOOKS and DRAFT need what the twin
// doesn't model (pre-receive hooks; DRAFT is deprecated), so it never says
// them.
//
// Card 237 (believed): it is the same for everyone but someone exempt from a
// ruleset of the base, for whom that ruleset asks nothing.
func (p Pull) MergeState() string {
	known, ok := p.Mergeable()
	switch {
	case !known:
		return MergeStateUnknown
	case !ok:
		return MergeStateDirty
	case p.viewerState != "":
		return p.viewerState
	}
	return p.layersState()
}

// ForAnyone is the pull request with the merge state of someone no ruleset exempts.
func (p Pull) ForAnyone() Pull {
	p.viewerState = ""
	return p
}

// layersState is what the base's layers make of the merge state of a pull request
// that doesn't conflict.
func (p Pull) layersState() string {
	switch {
	case p.baseLocked, p.checksGate == "blocked", p.conversationsOpen, p.signatures == prdomain.SignaturesUnsigned,
		p.RequiresReview && p.Decision != DecisionApproved && p.Decision != DecisionUnmodelled:
		return MergeStateBlocked
	case p.RequiresReview && p.Decision == DecisionUnmodelled, p.signatures == prdomain.SignaturesUnverifiable:
		return MergeStateUnknown
	case p.behind:
		return MergeStateBehind
	case p.checksGate == "unstable":
		return MergeStateUnstable
	}
	return MergeStateClean
}

// PullSort is how pull requests are ordered.
type PullSort string

// The orderings of pull request listings the twin serves. The ID order is
// GitHub's default (oldest first, observed).
const (
	SortID      PullSort = ""
	SortCreated PullSort = "created"
	SortUpdated PullSort = "updated"
	// SortComments is REST's issue list sort=comments: by TotalComments
	// (observed 2026-12-01), keyset like the others.
	SortComments PullSort = "comments"
	// SortIssueComments is by the issue comment count (Comments): REST's
	// pulls sort=popularity and GraphQL's pullRequests(orderBy: COMMENTS)
	// (captured 2026-12-02, pr-orders: review comments don't count), then
	// the ID in the same direction.
	SortIssueComments PullSort = "issue-comments"
	// SortState is by state, open, then closed, then merged (the order of
	// GraphQL's PullRequestState; believed), then the ID: GraphQL's
	// Issue.closedByPullRequestsReferences(orderByState: true), card 130b.
	SortState PullSort = "state"
)

// The values of PullQuery.Assignee and Milestone that aren't a login or a
// number: none of them, or any.
const (
	FilterNone = "none"
	FilterAny  = "*"
)

// PullQuery selects and orders a repository's pull requests.
type PullQuery struct {
	Page       statedb.PageArgs
	Sort       PullSort
	Descending bool
	// States keeps those states; empty means all.
	States []prdomain.State
	// Labels keeps pull requests with any label of these names, ignoring
	// case; nil keeps all, and an empty list none (observed 2026-11-29 on
	// cli/cli: two labels count their union, and labels: [] counts 0).
	Labels []string
	// Base and Head keep pull requests with that base or head branch, if set,
	// and HeadOwner those whose head repository's owner has that login
	// (REST's head "owner:branch"), ignoring case.
	Base, Head, HeadOwner string
	// AllLabels keeps pull requests with every one of these labels, ignoring
	// case: REST's issue list (GitHub's documented rule).
	AllLabels []string
	// Creator keeps pull requests opened by that login, ignoring case.
	Creator string
	// Assignee is FilterNone, FilterAny or a login; Milestone is FilterNone,
	// FilterAny or a milestone's number. Empty keeps all.
	Assignee, Milestone string
	// Since keeps pull requests updated at or after it, if set.
	Since *time.Time
	// Mentioned keeps issues and pull requests that mentioned the user with
	// that login, ignoring case (apply_mentions.go): REST's filter=mentioned
	// and GraphQL's filterBy.mentioned (card 093).
	Mentioned string
	// Type is FilterNone, FilterAny or the name of an issue type of the
	// repository's owner, ignoring case. Empty keeps all. A pull request has
	// no type.
	Type string
	// PlainOnly keeps plain issues: GraphQL's issue connections list no
	// pull request.
	PlainOnly bool
	// RESTList says the query is one of REST's issue lists, which leave pull
	// requests out when the consistency setting issue_lists_exclude_pulls
	// says so (consistency.Settings), as of the read's now.
	RESTList bool
	// LabelID, MilestoneID and TypeID keep the issues with that label,
	// milestone or type, by database ID (GraphQL's Label.issues,
	// Milestone.issues and IssueType.issues); 0 keeps all.
	LabelID, MilestoneID, TypeID int64
	// Commit keeps the pull requests whose commits, as a read sees them
	// (shownTables), include the commit with that SHA, or whose merge made
	// it (REST's repos/list-pull-requests-associated-with-commit, card 127).
	Commit string
	// ClosedByPull keeps the plain issues the pull request with that
	// database ID says it closes, and ClosingIssue the pull requests that
	// say they close the issue with that issue ID (closing_refs, card 130b);
	// either only while the pull request is against its repository's
	// default branch. 0 keeps all.
	ClosedByPull, ClosingIssue int64
}

// pullColumns is the pulls row a read takes, in scanPull's order, from a query
// on pulls p, repos r and the repository's owner o.
const pullColumns = `p.id, p.repo_id, o.login || '/' || r.name, p.number, i.author_id, i.title, i.body, i.state,
	p.is_draft, i.locked, i.lock_reason, p.base_branch, p.head_branch, ` + shownHeadSHA + `, p.base_sha,
	p.merge_commit_sha, p.merged_by_id, i.milestone_id, i.created_at, ` + pullUpdatedAt + `, i.closed_at, p.merged_at,
	` + shownCounts + `, i.comment_count, p.review_count, p.review_comment_count,
	i.total_comment_count, i.closed_by_id, i.last_edited_at, COALESCE(p.review_decision, ''),
	` + shownConflicting + `,
	` + shownMergeSHA + `, ` + shownRebaseable + `,
	p.review_asked, p.review_unknown,
	p.head_repo_id, p.head_owner_id, p.head_repo_id IS NOT p.repo_id, p.maintainer_can_modify, i.editor_id,
	COALESCE(p.merge_method, ''), p.head_deleted,
	COALESCE(` + shownChecksGate + `, ''), ` + shownChecksBehind + `, ` + shownConversationsOpen + `,
	` + shownBaseLocked + `, ` + shownSignatures + `, ` + autoMergeColumn + `, ` + queueColumns

// pullUpdatedAt is an issue's (i) updatedAt, a pull request's included, as
// read at the clock's now: a pending (delayed) bump once the clock has
// reached it, else the last one (bump.go). Lists ordered by updated sort on
// it too, so for a delayed bump's window they sort and build cursors on the
// stale value, as GitHub's do.
const pullUpdatedAt = `(CASE WHEN i.pending_visible_at <= ` + statedb.ReadNow + ` THEN i.pending_updated_at ELSE i.updated_at END)`

// pullFrom joins a viewer to the pull requests (p, with their issues i) of
// the repositories they may see. It has one bind argument,
// orgdb.AccessKey.
const pullFrom = `FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id JOIN actors o ON o.id = r.owner_id` + orgdb.ViewerJoin

// pullRow is a pulls row before its relations are read.
type pullRow struct {
	Pull
	authorID                int64
	mergedByID, milestoneID sql.NullInt64
	closedByID, editorID    sql.NullInt64
	mergeSHA                sql.NullString
	created, updated        string
	closed, merged          sql.NullString
	lastEdited              sql.NullString
	headSHA, baseSHA        sql.NullString
	body, lockReason        sql.NullString
	state                   string
	draft, locked           int
	conflictKnown           sql.NullInt64
	testMergeSHA            sql.NullString
	rebaseable              sql.NullInt64
	headRepoID              sql.NullInt64
	headOwnerID             int64
	cross, maintainer       int
	headDeleted             int
	autoMerge               sql.NullString
}

func scanPull(scan func(dest ...any) error) (pullRow, error) {
	var (
		x       pullRow
		require int
	)
	if err := scan(&x.ID, &x.RepoID, &x.Repo, &x.Number, &x.authorID, &x.Title, &x.body, &x.state,
		&x.draft, &x.locked, &x.lockReason, &x.BaseBranch, &x.HeadBranch, &x.headSHA, &x.baseSHA,
		&x.mergeSHA, &x.mergedByID, &x.milestoneID, &x.created, &x.updated, &x.closed, &x.merged,
		&x.Additions, &x.Deletions, &x.ChangedFiles, &x.Commits, &x.Comments, &x.Reviews, &x.ReviewComments,
		&x.TotalComments, &x.closedByID, &x.lastEdited, &x.Decision, &x.conflictKnown, &x.testMergeSHA, &x.rebaseable, &require, &x.DecisionTurnsOn,
		&x.headRepoID, &x.headOwnerID, &x.cross, &x.maintainer, &x.editorID, &x.MergeMethod, &x.headDeleted,
		&x.checksGate, &x.behind, &x.conversationsOpen, &x.baseLocked, &x.signatures, &x.autoMerge, &x.HasMergeQueue, &x.Queued); err != nil {
		return pullRow{}, err
	}
	x.RequiresReview, x.HeadDeleted = require != 0, x.headDeleted != 0
	return x, nil
}

// env is what a viewer's reads of one state go by: the viewer, the database, and what they
// have read of it so far, so that a page of a hundred pull requests by three people asks for
// three accounts. Each map is filled by kept. The reads of one request share it (Memo).
type env struct {
	r  *Reader
	v  Viewer
	db statedb.ReadDB

	accounts      map[int64]orgdb.Account
	repos         map[int64]orgdb.Repo
	wholePulls    map[int64]Pull
	pullRefs      map[int64]PullRef
	issueRefs     map[int64]IssueRef
	milestones    map[int64]Milestone
	comments      map[int64]ReviewComment // review comments
	commits       map[commitKey]Commit    // a branch's, or a pull request's test merge
	apps          map[int64]orgdb.App
	workflowNames map[nameKey]string
	// assoc are each repository's association sets (read_assoc.go).
	assoc map[int64]*repoSets
	// exempt are the layers of each base branch that exempts someone, as the viewer
	// sees them (read_exempt.go).
	exempt map[baseBranch]exemption
}

// commitKey is a commit of a repository, by the repository's ID.
type commitKey struct {
	repo int64
	sha  string
}

func (r *Reader) env(ctx context.Context, v Viewer) (*env, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read pull requests: %w", err)
	}
	e := memoOf(ctx).env(ctx, r, v)
	e.r, e.v, e.db = r, v, db
	return e, nil
}

// account is a user or bot by ID.
func (e *env) account(ctx context.Context, id int64) (orgdb.Account, error) {
	return kept(&e.accounts, id, func() (orgdb.Account, error) {
		a, err := e.r.org.AccountByID(ctx, id, orgdb.KindUser, orgdb.KindBot)
		if err != nil {
			return orgdb.Account{}, fmt.Errorf("pull request actor: %w", err)
		}
		return a, nil
	})
}

// repo is a repository as the viewer sees it.
func (e *env) repo(ctx context.Context, id int64) (orgdb.Repo, error) {
	return kept(&e.repos, id, func() (orgdb.Repo, error) {
		rp, err := e.r.org.RepoByID(ctx, e.v, id)
		if err != nil {
			return orgdb.Repo{}, fmt.Errorf("pull request repository: %w", err)
		}
		return rp, nil
	})
}

func parseTime(s, what string, id int64) (time.Time, error) {
	t, err := statedb.ParseTime(s)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %s of %d: %w", statedb.ErrDatabase, what, id, err)
	}
	return t, nil
}

func parseOptionalTime(s sql.NullString, what string, id int64) (*time.Time, error) {
	if !s.Valid {
		return nil, nil //nolint:nilnil // NULL is "not set": no time and no error
	}
	t, err := parseTime(s.String, what, id)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func optional(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	return &s.String
}

// times parses the row's timestamps into p.
func (x pullRow) times(p *Pull) error {
	var err error
	if p.CreatedAt, err = parseTime(x.created, "created_at", p.ID); err != nil {
		return err
	}
	if p.UpdatedAt, err = parseTime(x.updated, "updated_at", p.ID); err != nil {
		return err
	}
	if p.ClosedAt, err = parseOptionalTime(x.closed, "closed_at", p.ID); err != nil {
		return err
	}
	if p.MergedAt, err = parseOptionalTime(x.merged, "merged_at", p.ID); err != nil {
		return err
	}
	p.LastEditedAt, err = parseOptionalTime(x.lastEdited, "last_edited_at", p.ID)
	return err
}

// pull turns a row into a Pull: the author, merger, milestone, merge commit,
// repository and authorAssociation it needs.
func (e *env) pull(ctx context.Context, x pullRow) (Pull, error) {
	p, err := kept(&e.wholePulls, x.ID, func() (Pull, error) { return e.pullOf(ctx, x) })
	if err != nil {
		return Pull{}, err
	}
	return e.shown(ctx, p), nil
}

// shown is a pull request that an answer is made of, which notes what is missing from its
// checks: each answer has notes of its own, whoever read the pull request first.
func (e *env) shown(ctx context.Context, p Pull) Pull {
	if p.State == prdomain.Open {
		e.r.noteMissing(ctx, p.Repository, p.HeadSHA, true)
	}
	return p
}

func (e *env) pullOf(ctx context.Context, x pullRow) (Pull, error) { //nolint:funlen // one step for each thing a row refers to
	p := x.Pull
	err := x.times(&p)
	if err != nil {
		return Pull{}, err
	}
	// pull_git sets the head and base in the write that opens the pull request,
	// so a NULL here is a bug, not a pull request without one.
	if !x.headSHA.Valid || !x.baseSHA.Valid {
		return Pull{}, fmt.Errorf("%w: pull request %d has no head or base commit", ErrInconsistent, p.ID)
	}
	p.HeadSHA, p.BaseSHA = x.headSHA.String, x.baseSHA.String
	p.State, p.IsDraft, p.Locked = prdomain.State(x.state), x.draft != 0, x.locked != 0
	p.Body, p.LockReason = optional(x.body), optional(x.lockReason)
	if x.conflictKnown.Valid {
		c := x.conflictKnown.Int64 != 0
		p.conflicting = &c
	}
	if x.rebaseable.Valid {
		r := x.rebaseable.Int64 != 0
		p.rebaseable = &r
	}
	if p.Repository, err = e.repo(ctx, p.RepoID); err != nil {
		return Pull{}, err
	}
	if err := e.head(ctx, &p, x); err != nil {
		return Pull{}, err
	}
	if p.Author, err = e.account(ctx, x.authorID); err != nil {
		return Pull{}, err
	}
	if p.Editor, err = e.optionalAccount(ctx, x.editorID); err != nil {
		return Pull{}, err
	}
	if p.MergedBy, err = e.optionalAccount(ctx, x.mergedByID); err != nil {
		return Pull{}, err
	}
	if p.ClosedBy, err = e.optionalAccount(ctx, x.closedByID); err != nil {
		return Pull{}, err
	}
	if p.AutoMerge, err = e.autoMerge(ctx, p.ID, x.autoMerge); err != nil {
		return Pull{}, err
	}
	if x.milestoneID.Valid {
		m, err := e.milestone(ctx, x.milestoneID.Int64)
		if err != nil {
			return Pull{}, err
		}
		p.Milestone = &m
	}
	if x.mergeSHA.Valid {
		c, err := e.commit(ctx, p.RepoID, x.mergeSHA.String)
		if err != nil {
			return Pull{}, err
		}
		p.MergeCommit = &c
	} else if err := e.withTestMerge(ctx, &p, x.testMergeSHA); err != nil {
		return Pull{}, err
	}
	assoc, err := e.associations(ctx, p.RepoID, []int64{x.authorID})
	if err != nil {
		return Pull{}, err
	}
	p.AuthorAssociation = assoc[x.authorID]
	p.viewerState, err = e.viewerState(ctx, p)
	return p, err
}

// head sets where the pull request's head is: its repository as the viewer
// sees it (nil once a fork is deleted or if the viewer can't see it), its
// owner, and what that means for maintainer_can_modify.
func (e *env) head(ctx context.Context, p *Pull, x pullRow) error {
	p.IsCrossRepository = x.cross != 0
	if !p.IsCrossRepository {
		p.HeadRepository, p.HeadOwner = &p.Repository, p.Repository.Owner
		return nil
	}
	owner, err := e.r.org.AccountByID(ctx, x.headOwnerID, orgdb.KindUser, orgdb.KindOrganization)
	if err != nil {
		return fmt.Errorf("pull request head owner: %w", err)
	}
	p.HeadOwner = owner.Actor
	if !x.headRepoID.Valid {
		return nil // the fork was deleted
	}
	rp, err := e.repo(ctx, x.headRepoID.Int64)
	switch {
	case errors.Is(err, ErrNotFound):
		return nil // a fork the viewer can't see
	case err != nil:
		return err
	}
	p.HeadRepository, p.MaintainerCanModify = &rp, x.maintainer != 0 && p.State == prdomain.Open
	return nil
}

// withTestMerge sets an unmerged pull request's test merge: REST's SHA, and
// GraphQL's potentialMergeCommit while mergeable reads true.
func (e *env) withTestMerge(ctx context.Context, p *Pull, sha sql.NullString) error {
	if !sha.Valid {
		return nil
	}
	p.TestMergeSHA = sha.String
	if known, ok := p.Mergeable(); !known || !ok {
		return nil
	}
	c, err := e.testMerge(ctx, p.RepoID, p.TestMergeSHA)
	if err != nil {
		return err
	}
	p.PotentialMergeCommit = &c
	return nil
}

// optionalAccount is the account with the ID, or nil for a NULL one.
func (e *env) optionalAccount(ctx context.Context, id sql.NullInt64) (*orgdb.Account, error) {
	if !id.Valid {
		return nil, nil //nolint:nilnil // no account is not an error
	}
	a, err := e.account(ctx, id.Int64)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// Pull returns the pull request with the number in the repository
// "owner/name", or ErrNotFound if there is none, the number is an issue's, or
// the viewer can't read the repository.
func (r *Reader) Pull(ctx context.Context, v Viewer, repo string, number int) (Pull, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Pull{}, err
	}
	return e.onePull(ctx, `r.full_name_key = ? AND p.number = ?`, fmt.Sprintf("%s#%d", repo, number), strings.ToLower(repo), number)
}

// PullByID returns the pull request with the database ID (what a node ID
// holds), or ErrNotFound as Pull does.
func (r *Reader) PullByID(ctx context.Context, v Viewer, id int64) (Pull, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Pull{}, err
	}
	return e.pullByID(ctx, id)
}

func (e *env) pullByID(ctx context.Context, id int64) (Pull, error) {
	if p, ok := e.wholePulls[id]; ok {
		return e.shown(ctx, p), nil
	}
	return e.onePull(ctx, `p.id = ?`, fmt.Sprintf("pull request %d", id), id)
}

func (e *env) onePull(ctx context.Context, cond, what string, args ...any) (Pull, error) {
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (pullRow, error) { return scanPull(rows.Scan) },
		`SELECT `+pullColumns+` `+pullFrom+` WHERE `+orgdb.RepoVisible+` AND `+cond, append([]any{orgdb.AccessKey(ctx, e.v)}, args...)...)
	if err != nil {
		return Pull{}, err
	}
	if len(rows) == 0 {
		return Pull{}, fmt.Errorf("%w: %s", ErrNotFound, what)
	}
	return e.pull(ctx, rows[0])
}

// filters are the query's conditions on a pull request p, and their
// arguments in order.
func (q PullQuery) filters() (conds []string, args []any) {
	if len(q.States) > 0 {
		for _, s := range q.States {
			args = append(args, string(s))
		}
		conds = append(conds, `i.state IN (`+placeholders(len(q.States))+`)`)
	}
	switch {
	case q.Labels == nil:
	case len(q.Labels) == 0:
		conds = append(conds, `0`) // an empty list keeps none (observed)
	default:
		for _, l := range q.Labels {
			args = append(args, strings.ToLower(l))
		}
		conds = append(conds, `EXISTS (SELECT 1 FROM issue_labels il JOIN labels l ON l.id = il.label_id WHERE il.issue_id = i.id AND l.name_key IN (`+placeholders(len(q.Labels))+`))`)
	}
	if q.Base != "" {
		conds, args = append(conds, `p.base_branch = ?`), append(args, q.Base)
	}
	if q.Head != "" {
		conds, args = append(conds, `p.head_branch = ?`), append(args, q.Head)
	}
	if q.HeadOwner != "" {
		conds, args = append(conds, `p.head_owner_id IN (SELECT id FROM actors WHERE login_key = ?)`), append(args, key(q.HeadOwner))
	}
	if q.Commit != "" {
		conds = append(conds, `(p.merge_commit_sha = ? OR CASE WHEN `+lagPending+`
			THEN EXISTS (SELECT 1 FROM pull_commits_before c WHERE c.pull_id = p.id AND c.sha = ?)
			ELSE EXISTS (SELECT 1 FROM pull_commits c WHERE c.pull_id = p.id AND c.sha = ?) END)`)
		args = append(args, q.Commit, q.Commit, q.Commit)
	}
	c, a := q.issueFilters()
	return append(conds, c...), append(args, a...)
}

// issueFilters are the conditions only REST's issue list sets (card 026),
// on an issue i: they serve the pull request listing and the issue listing
// alike.
func (q PullQuery) issueFilters() (conds []string, args []any) {
	for _, l := range q.AllLabels {
		conds = append(conds, `EXISTS (SELECT 1 FROM issue_labels il JOIN labels l ON l.id = il.label_id WHERE il.issue_id = i.id AND l.name_key = ?)`)
		args = append(args, strings.ToLower(l))
	}
	if q.Creator != "" {
		conds, args = append(conds, `i.author_id IN (SELECT id FROM actors WHERE login_key = ?)`), append(args, key(q.Creator))
	}
	switch q.Assignee {
	case "":
	case FilterNone:
		conds = append(conds, `NOT EXISTS (SELECT 1 FROM issue_assignees ia WHERE ia.issue_id = i.id)`)
	case FilterAny:
		conds = append(conds, `EXISTS (SELECT 1 FROM issue_assignees ia WHERE ia.issue_id = i.id)`)
	default:
		conds = append(conds, `EXISTS (SELECT 1 FROM issue_assignees ia JOIN actors a ON a.id = ia.user_id WHERE ia.issue_id = i.id AND a.login_key = ?)`)
		args = append(args, key(q.Assignee))
	}
	switch q.Milestone {
	case "":
	case FilterNone:
		conds = append(conds, `i.milestone_id IS NULL`)
	case FilterAny:
		conds = append(conds, `i.milestone_id IS NOT NULL`)
	default:
		conds = append(conds, `i.milestone_id IN (SELECT id FROM milestones m WHERE m.repo_id = i.repo_id AND m.number = ?)`)
		args = append(args, q.Milestone)
	}
	if q.Since != nil {
		conds, args = append(conds, pullUpdatedAt+` >= ?`), append(args, statedb.FormatTime(*q.Since))
	}
	c2, a2 := q.listFilters()
	conds, args = append(conds, c2...), append(args, a2...)
	return conds, args
}

// listFilters are the conditions the issue lists of card 093 add to
// issueFilters': mentions, issue type, plain issues only, and the label,
// milestone and type of GraphQL's Label.issues, Milestone.issues and
// IssueType.issues.
func (q PullQuery) listFilters() (conds []string, args []any) {
	if q.Mentioned != "" {
		conds = append(conds, `EXISTS (SELECT 1 FROM issue_mentions im JOIN actors ma ON ma.id = im.user_id WHERE im.issue_id = i.id AND ma.login_key = ?)`)
		args = append(args, key(q.Mentioned))
	}
	switch q.Type {
	case "":
	case FilterNone:
		conds = append(conds, `i.type_id IS NULL`)
	case FilterAny:
		conds = append(conds, `i.type_id IS NOT NULL`)
	default:
		conds = append(conds, `i.type_id IN (SELECT t.id FROM issue_types t WHERE t.org_id = r.owner_id AND t.name_key = ?)`)
		args = append(args, key(q.Type))
	}
	if q.PlainOnly {
		conds = append(conds, `i.pull_id IS NULL`)
	}
	if q.RESTList {
		conds = append(conds, `(i.pull_id IS NULL OR NOT (SELECT issue_lists_exclude_pulls FROM consistency WHERE id = 1))`)
	}
	if q.LabelID != 0 {
		conds, args = append(conds, `EXISTS (SELECT 1 FROM issue_labels il WHERE il.issue_id = i.id AND il.label_id = ?)`), append(args, q.LabelID)
	}
	if q.MilestoneID != 0 {
		conds, args = append(conds, `i.milestone_id = ?`), append(args, q.MilestoneID)
	}
	if q.TypeID != 0 {
		conds, args = append(conds, `i.type_id = ?`), append(args, q.TypeID)
	}
	if q.ClosedByPull != 0 {
		conds = append(conds, `EXISTS (SELECT 1 FROM closing_refs cr WHERE cr.issue_id = i.id AND cr.pull_id = ? AND `+closingLinked+`)`)
		args = append(args, q.ClosedByPull)
	}
	if q.ClosingIssue != 0 {
		conds = append(conds, `EXISTS (SELECT 1 FROM closing_refs cr WHERE cr.pull_id = i.pull_id AND cr.issue_id = ? AND `+closingLinked+`)`)
		args = append(args, q.ClosingIssue)
	}
	return conds, args
}

// placeholders is n SQL placeholders, comma-separated.
func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// Pulls lists the pull requests of the repository "owner/name" the viewer can
// read, as Repository.pullRequests does: oldest first by default, or by
// created or updated time or a comment count, each ending in the ID as a
// tie-break in the same direction (captured for the issue comment count,
// 2026-12-02 pr-orders; believed for the times, as the organisation
// listings). An unknown or hidden repository is ErrNotFound.
func (r *Reader) Pulls(ctx context.Context, v Viewer, repo string, q PullQuery) (statedb.Paged[Pull], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return statedb.Paged[Pull]{}, err
	}
	// The repository decides visibility, and a listing of an empty repository
	// is not the same answer as a hidden one.
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return statedb.Paged[Pull]{}, err
	}
	return e.pulls(ctx, q, []string{`p.repo_id = ?`}, []any{repoID})
}

// PullsAcross lists the pull requests the query keeps in every repository
// the viewer can read, by the same orders as Pulls: GraphQL's User,
// Label and Milestone pullRequests (card 130), which set Creator, LabelID
// or MilestoneID.
func (r *Reader) PullsAcross(ctx context.Context, v Viewer, q PullQuery) (statedb.Paged[Pull], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return statedb.Paged[Pull]{}, err
	}
	return e.pulls(ctx, q, []string{issuesShown(ctx, v)}, nil)
}

// pulls is a page of the pull requests the query keeps, with the scope's
// conditions and their arguments.
func (e *env) pulls(ctx context.Context, q PullQuery, scope []string, scopeArgs []any) (statedb.Paged[Pull], error) {
	filters, filterArgs := q.filters()
	conds := slices.Concat([]string{orgdb.RepoVisible}, scope, filters)
	args := slices.Concat([]any{orgdb.AccessKey(ctx, e.v)}, scopeArgs, filterArgs)
	spec := statedb.Spec[pullRow]{
		Select: pullColumns, From: pullFrom, Where: conds, Args: args, ID: "p.id",
		Descending: q.Descending, Page: q.Page, Scan: scanPull,
	}
	switch q.Sort {
	case SortID:
	case SortCreated:
		spec.Key, spec.CheckKey = "i.created_at", isTimestamp
	case SortUpdated:
		spec.Key, spec.CheckKey = pullUpdatedAt, isTimestamp
	case SortComments:
		// Zero-padded, so the count sorts as text as it does as a number.
		spec.Key, spec.CheckKey = `printf('%010d', i.total_comment_count)`, isCount
	case SortIssueComments:
		spec.Key, spec.CheckKey = `printf('%010d', i.comment_count)`, isCount
	case SortState:
		spec.Key, spec.CheckKey = stateKey, isStateKey
	default:
		return statedb.Paged[Pull]{}, fmt.Errorf("%w: %q", orgdb.ErrSort, q.Sort)
	}
	page, err := statedb.Paginate(ctx, e.db, spec)
	if err != nil {
		return statedb.Paged[Pull]{}, fmt.Errorf("list pull requests: %w", err)
	}
	return mapPaged(page, func(x pullRow) (Pull, error) { return e.pull(ctx, x) })
}

// requirePull checks the viewer can read the pull request and returns its
// reference. Every read of something on a pull request starts here.
func (e *env) requirePull(ctx context.Context, pullID int64) (PullRef, error) {
	return kept(&e.pullRefs, pullID, func() (PullRef, error) { return e.readPullRef(ctx, pullID) })
}

func (e *env) readPullRef(ctx context.Context, pullID int64) (PullRef, error) {
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (PullRef, error) {
		var ref PullRef
		return ref, rows.Scan(&ref.ID, &ref.RepoID, &ref.Repo, &ref.Number)
	}, `SELECT p.id, p.repo_id, o.login || '/' || r.name, p.number `+pullFrom+` WHERE `+orgdb.RepoVisible+` AND p.id = ?`, orgdb.AccessKey(ctx, e.v), pullID)
	if err != nil {
		return PullRef{}, err
	}
	if len(rows) == 0 {
		return PullRef{}, fmt.Errorf("%w: pull request %d", ErrNotFound, pullID)
	}
	return rows[0], nil
}

// isTimestamp says whether a cursor key suits a time ordering.
func isTimestamp(s string) bool {
	_, err := statedb.ParseTime(s)
	return err == nil
}

// stateKey is SortState's key on an issue i: open, closed, merged.
const stateKey = `CASE i.state WHEN 'open' THEN '0' WHEN 'closed' THEN '1' ELSE '2' END`

// isStateKey says whether a cursor key suits the state ordering.
func isStateKey(s string) bool { return s == "0" || s == "1" || s == "2" }

// isCount says whether a cursor key suits the comments ordering: ten digits.
func isCount(s string) bool {
	if len(s) != 10 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// mapPaged converts the items of a page, keeping its cursors and flags.
func mapPaged[T, U any](p statedb.Paged[T], f func(T) (U, error)) (statedb.Paged[U], error) {
	out := statedb.Paged[U]{Cursors: p.Cursors, Total: p.Total, PageInfo: p.PageInfo, Items: make([]U, len(p.Items))}
	for i, it := range p.Items {
		u, err := f(it)
		if err != nil {
			return statedb.Paged[U]{}, err
		}
		out.Items[i] = u
	}
	return out, nil
}
