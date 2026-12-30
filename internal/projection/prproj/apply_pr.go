package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// pullFeature is what is done to the pull request itself.
func pullFeature() feature {
	return feature{
		Name:   "pull requests",
		Tables: slices.Concat(pullTables(), pullChildTables()),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypePROpened:               projection.Checked(checkPROpened, applyPROpened),
			prdomain.TypePREdited:               projection.Checked(checkPREdited, applyPREdited),
			prdomain.TypePRClosed:               projection.Checked(checkPRClosed, applyPRClosed),
			prdomain.TypePRReopened:             projection.Checked(checkPRReopened, applyPRReopened),
			prdomain.TypePRMerged:               projection.Checked(checkPRMerged, applyPRMerged),
			prdomain.TypePRReadyForReview:       projection.Checked(checkPRReadyForReview, applyPRReady),
			prdomain.TypePRConvertedToDraft:     projection.Checked(checkPRConvertedToDraft, applyPRDraft),
			prdomain.TypePRReviewRequested:      projection.Checked(checkPRReviewRequested, applyPRReviewRequested),
			prdomain.TypePRReviewRequestRemoved: projection.Checked(checkPRReviewRequestRemoved, applyPRReviewRequestRemoved),
			prdomain.TypeHeadRefDeleted:         projection.Checked(checkHeadRefDeleted, applyHeadRefDeleted),
		},
		Bumps: pullBumpRules(),
	}
}

// pullBumpRules are the rules for what is done to the pull request itself.
func pullBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		prdomain.TypePROpened:   none(projection.Captured, "domain-pull-requests.md updatedAt: pr_opened sets it to createdAt"),
		prdomain.TypePREdited:   pull(false, "pr_edited (title, body; a base change is believed)"),
		prdomain.TypePRClosed:   pull(false, "pr_closed"),
		prdomain.TypePRReopened: pull(false, "pr_reopened"),
		prdomain.TypePRMerged: {
			Bumps: "the pull request; and the open pull requests whose head is its base, as a merge is a push to the base", Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: pr_merged (squash, captured); the pull requests headed at its base are believed, as for commits_pushed",
			rows: func(ctx context.Context, tx projection.Tx, p eventlog.Payload) ([]bump, error) {
				m, ok := p.(prdomain.PRMerged)
				if !ok {
					return nil, fmt.Errorf("%w: %T", ErrPayload, p)
				}
				repoID, err := repoIDOf(ctx, tx, m.Repo)
				if err != nil {
					return nil, err
				}
				base, err := one[string](ctx, tx, `SELECT base_branch FROM pulls WHERE repo_id = ? AND number = ?`, repoID, m.Number)
				if err != nil {
					return nil, err
				}
				return []bump{pullBump(m.Repo, m.Number), headPullsBump(m.Repo, base)}, nil
			},
		},
		prdomain.TypePRReadyForReview:       pull(false, "pr_ready_for_review"),
		prdomain.TypePRConvertedToDraft:     pull(false, "pr_converted_to_draft"),
		prdomain.TypePRReviewRequested:      pull(false, "pr_review_requested"),
		prdomain.TypePRReviewRequestRemoved: pull(false, "pr_review_request_removed"),
		prdomain.TypeHeadRefDeleted: {
			Bumps: "the pull request; and the open pull requests it retargeted onto its base", Status: projection.Captured,
			Source: "domain-pull-requests.md updatedAt: head_ref_deleted (captured); the pull requests retargeted are believed, as for a base change",
			rows: rowsOf(func(d prdomain.HeadRefDeleted) []bump {
				return []bump{pullBump(d.Repo, d.Number), {query: bumpRetargeted, args: []any{d.Number, key(d.Repo)}}}
			}),
		},
	}
}

// pullIDOf finds a pull request by repository and number.
func pullIDOf(ctx context.Context, tx projection.Tx, repo string, number int) (int64, error) {
	return one[int64](ctx, tx, `SELECT p.id FROM pulls p JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ? AND p.number = ?`, key(repo), number)
}

func applyPROpened(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.PROpened) error {
	repoID, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	author, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	headRepoID := repoID
	if p.Cross() {
		if headRepoID, err = repoIDOf(ctx, tx, p.HeadRepo); err != nil {
			return err
		}
		if err := fetchHead(ctx, tx, repoID, headRepoID, p.Head); err != nil {
			return err
		}
	}
	number, err := nextNumber(ctx, tx, repoID)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO pulls (id, repo_id, number, is_draft, base_branch, head_branch,
			head_repo_id, head_owner_id, maintainer_can_modify)
		VALUES (?, ?, ?, ?, ?, ?, ?, (SELECT owner_id FROM repos WHERE id = ?), ?)`,
		ev.Seq, repoID, number, b2i(p.Draft), p.Base, p.Head, headRepoID, headRepoID, b2i(p.MaintainerCanModify)); err != nil {
		return err
	}
	if err := insertIssue(ctx, tx, ev, repoID, number, ev.Seq, author, p.Title, p.Body); err != nil {
		return err
	}
	return subscribeCause(ctx, tx, ev, ids.Child(ev.Seq, 1), author)
}

// pullOfIssue is the condition that an issues row is pull request id's
// facet, for an UPDATE of issues.
const pullOfIssue = `pull_id = ?`

func applyPREdited(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.PREdited) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	var title, base any
	if p.Title != nil {
		title = *p.Title
	}
	if p.Base != nil {
		base = *p.Base
	}
	var body any
	if p.Body != nil {
		body = null(*p.Body)
	}
	// A new base is a new base_sha (believed): pull_git takes the base's tip. A closed pull request
	// keeps the commits it was closed with.
	if err := execOne(ctx, tx, `UPDATE pulls SET base_branch = COALESCE(?, base_branch),
			base_sha = CASE WHEN ? IS NULL OR NOT `+pullIsOpen+` THEN base_sha END WHERE id = ?`, base, base, id); err != nil {
		return err
	}
	if err := editIssue(ctx, tx, ev, pullOfIssue, id, title, p.Body != nil, body); err != nil {
		return err
	}
	if p.Body == nil {
		return nil
	}
	editor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE issues SET editor_id = ? WHERE pull_id = ?`, editor, id); err != nil {
		return err
	}
	// The edit goes in the body's history, as a plain issue's (card 130).
	issue, err := one[int64](ctx, tx, `SELECT id FROM issues WHERE pull_id = ?`, id)
	if err != nil {
		return err
	}
	return recordEdit(ctx, tx, ev, issue, nil)
}

// freeze pins a pull request to the commits it spans now, which the
// pull_git system computed after the last event that could move them.
func freeze(ctx context.Context, tx projection.Tx, id int64) error {
	return execOne(ctx, tx, `UPDATE pulls SET frozen_head_sha = head_sha, frozen_merge_base_sha = merge_base_sha WHERE id = ?`, id)
}

func applyPRClosed(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.PRClosed) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if err := freeze(ctx, tx, id); err != nil {
		return err
	}
	closer, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issues SET state = 'closed', closed_at = ?, closed_by_id = ? WHERE `+pullOfIssue, ts(ev), closer, id)
}

// applyPRReopened opens the pull request again, following its branches; a
// head in a fork is fetched again first.
func applyPRReopened(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.PRReopened) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	var (
		repoID   int64
		headRepo sql.NullInt64
		head     string
	)
	if err := tx.QueryRowContext(ctx, `SELECT repo_id, head_repo_id, head_branch FROM pulls WHERE id = ?`, id).Scan(&repoID, &headRepo, &head); err != nil {
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	if headRepo.Valid && headRepo.Int64 != repoID {
		if err := fetchHead(ctx, tx, repoID, headRepo.Int64, head); err != nil {
			return err
		}
	}
	if err := execOne(ctx, tx, `UPDATE issues SET state = 'open', closed_at = NULL, closed_by_id = NULL WHERE `+pullOfIssue, id); err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE pulls SET frozen_head_sha = NULL, frozen_merge_base_sha = NULL,
		base_sha = NULL WHERE id = ?`, id) // believed: a reopen takes the base's tip again
}

// mergingPull is a pull request as what is done to it needs it: a merge, its base changed, its
// head deleted.
type mergingPull struct {
	id, repoID, author int64
	number             int
	state              prdomain.State
	draft, queued      bool
	locked             bool
	title              string
	body               sql.NullString
	base, head         string
	authorLog, headSHA string
	mergeBase          string
	// cross is that its head is in a fork, live that its head branch is there, and headDeleted
	// that the pull request's was deleted, whatever is there now.
	cross, live, headDeleted bool
	// behind is that the head doesn't have the base's tip, and conflicting that it conflicts
	// with that (mergeable.go).
	behind, conflicting bool
	// headOwner is the head repository's owner: the base's own, or the fork's.
	headOwner  string
	headRepoID sql.NullInt64
	settings   orgdomain.RepoSettings
	// auto is the merge that auto-merge waits to make, if enabler has it enabled.
	auto    prdomain.PRMerged
	enabler string
}

func findMergingPull(tx projection.Tx, p prdomain.PRMerged) (mergingPull, error) {
	return mergingPullBy(tx, `r.full_name_key = ? AND p.number = ?`, key(p.Repo), p.Number)
}

// mergingPullBy is the one pull request, p of the repository r, that meets a
// condition.
func mergingPullBy(tx projection.Tx, where string, args ...any) (mergingPull, error) {
	all := mergingPulls(tx.DB, where, args...)
	if len(all) != 1 {
		return mergingPull{}, fmt.Errorf("%w: find the pull request: there are %d", projection.ErrFault, len(all))
	}
	return all[0], nil
}

// mergingPulls are those, by number.
func mergingPulls(db projection.DB, where string, args ...any) []mergingPull {
	return projection.All(db, func(r *sql.Rows) (pr mergingPull, err error) {
		var method, title sql.NullString
		err = r.Scan(&pr.id, &pr.repoID, &pr.author, &pr.number, &pr.state, &pr.draft, &pr.locked, &pr.queued, &pr.title, &pr.body, &pr.base, &pr.head, &pr.authorLog, &pr.headSHA, &pr.mergeBase,
			&pr.cross, &pr.live, &pr.headDeleted, &pr.behind, &pr.conflicting, &pr.headOwner, &pr.headRepoID, projection.ScanJSON(&pr.settings),
			&pr.auto.Repo, &pr.enabler, &method, &title, &pr.auto.CommitMessage)
		pr.auto.Number, pr.auto.Method, pr.auto.CommitTitle, pr.auto.Auto = pr.number, gitmodel.MergeMethod(method.String), title.String, true
		return pr, err //nolint:wrapcheck // All says what it is of
	}, `SELECT p.id, p.repo_id, i.author_id, p.number, i.state, p.is_draft, i.locked, EXISTS (SELECT 1 FROM merge_queue_entries q WHERE q.pull_id = p.id), i.title, i.body, p.base_branch, p.head_branch, a.login, COALESCE(p.head_sha, ''), COALESCE(p.merge_base_sha, ''),
			p.head_repo_id IS NOT p.repo_id, EXISTS (SELECT 1 FROM git_branches b WHERE b.repo_id = p.head_repo_id AND b.name = p.head_branch), p.head_deleted, p.base_in_head IS 0, p.conflicting IS 1, h.login, p.head_repo_id, r.settings,
			o.login || '/' || r.name, COALESCE(e.login, ''), am.method, am.title, am.message
		FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN actors a ON a.id = i.author_id JOIN actors h ON h.id = p.head_owner_id JOIN repos r ON r.id = p.repo_id JOIN actors o ON o.id = r.owner_id
			LEFT JOIN auto_merges am ON am.pull_id = p.id LEFT JOIN actors e ON e.id = am.enabler_id
		WHERE `+where+` ORDER BY p.repo_id, p.number`, args...)
}

// input is what a merge of the pull request needs but for its base (as the domain's
// mergeInput).
func (pr mergingPull) input(p prdomain.PRMerged, merger gitmodel.Identity, ev eventlog.Event) prdomain.MergeInput {
	return prdomain.MergeInput{
		Method: p.Method, Head: pr.headSHA, Number: pr.number, Title: pr.title, Body: pr.body.String,
		HeadLabel: pr.headOwner + "/" + pr.head, Settings: pr.settings, CommitTitle: p.CommitTitle, CommitMessage: p.CommitMessage,
		Author: prdomain.ActorIdentity(pr.authorLog, pr.author), Merger: merger, At: ev.At,
	}
}

// applyPRMerged makes the merge in git, with the function the domain's index
// uses (prdomain.PlanMerge), and moves the base branch to what it made. The
// pull request is frozen at the commits it spanned before the merge.
func applyPRMerged(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.PRMerged) error {
	pr, err := findMergingPull(tx, p)
	if err != nil {
		return err
	}
	merger, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	store, err := loadStore(ctx, tx, pr.repoID)
	if err != nil {
		return err
	}
	base, ok := store.Tip(pr.base)
	if !ok {
		return fmt.Errorf("%w: base branch %q has no tip", projection.ErrFault, pr.base)
	}
	in := pr.input(p, prdomain.ActorIdentity(ev.Actor, merger), ev)
	in.Base = base.SHA
	commits, err := prdomain.PlanMerge(store, in)
	if err != nil {
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	if err := freeze(ctx, tx, pr.id); err != nil {
		return err
	}
	for _, c := range commits {
		if err := insertCommit(ctx, tx, pr.repoID, c); err != nil {
			return err
		}
	}
	tip := commits[len(commits)-1].SHA
	if err := moveBranch(ctx, tx, ev, pr.repoID, pr.base, tip); err != nil {
		return err
	}
	if err := fetchForkHeads(ctx, tx, pr.repoID, pr.base); err != nil {
		return err
	}
	if err := markMerged(ctx, tx, ev, pr.id, merger, tip, p.Method); err != nil {
		return err
	}
	if err := recordMergeRequest(ctx, tx, ev, p.Async, pr.id, merger, pr.headSHA, tip); err != nil {
		return err
	}
	// believed: a merge counts as a push to the base (GitHub's pushed_at moves
	// when the merge button is used).
	return recordPush(ctx, tx, pr.repoID, ev)
}

// recordMergeRequest keeps an asynchronous merge's request (card 121) under
// the UUID its event's sequence gives, for pulls/get-merge-async-result; a
// merge that isn't one (a nil a) keeps nothing. tip is "" for one that only added
// the pull request to a merge queue.
func recordMergeRequest(ctx context.Context, tx projection.Tx, ev eventlog.Event, a *prdomain.AsyncMerge, pullID, requester int64, head, tip string) error {
	if a == nil {
		return nil
	}
	return execOne(ctx, tx, `INSERT INTO merge_requests (uuid, pull_id, requester_id, method, action, expected_head_sha, bypass_rules, merge_commit_sha, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?)`, ids.MergeRequestUUID(ev.Seq), pullID, requester, a.Method, a.Action, head, b2i(a.BypassRules), tip, ts(ev))
}

// markMerged records the merge on the pull request and closes its issue as
// merged.
func markMerged(ctx context.Context, tx projection.Tx, ev eventlog.Event, pullID, merger int64, tip string, method gitmodel.MergeMethod) error {
	if err := execOne(ctx, tx, `UPDATE pulls SET merged_at = ?, merged_by_id = ?, merge_commit_sha = ?, merge_method = ? WHERE id = ?`,
		ts(ev), merger, tip, null(string(method)), pullID); err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issues SET state = 'merged', closed_at = ?, closed_by_id = ? WHERE `+pullOfIssue, ts(ev), merger, pullID)
}

func applyPRReady(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.PRReadyForReview) error {
	return setDraft(ctx, tx, p.Repo, p.Number, false)
}

func applyPRDraft(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.PRConvertedToDraft) error {
	return setDraft(ctx, tx, p.Repo, p.Number, true)
}

func setDraft(ctx context.Context, tx projection.Tx, repo string, number int, draft bool) error {
	id, err := pullIDOf(ctx, tx, repo, number)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE pulls SET is_draft = ? WHERE id = ?`, b2i(draft), id)
}

func labelIDOf(ctx context.Context, tx projection.Tx, repo, name string) (int64, error) {
	return one[int64](ctx, tx, `SELECT l.id FROM labels l JOIN repos r ON r.id = l.repo_id WHERE r.full_name_key = ? AND l.name_key = ?`, key(repo), key(name))
}

func applyPRReviewRequested(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.PRReviewRequested) error {
	if p.Team != "" {
		return requestTeamReview(ctx, tx, ev, p.Repo, p.Number, p.Team)
	}
	return requestReview(ctx, tx, ev, p.Repo, p.Number, p.Reviewer)
}

func applyPRReviewRequestRemoved(ctx context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.PRReviewRequestRemoved) error {
	if p.Team != "" {
		return withdrawTeamReviewRequest(ctx, tx, p.Repo, p.Number, p.Team)
	}
	return withdrawReviewRequest(ctx, tx, p.Repo, p.Number, p.Reviewer)
}

// teamIDOf is the ID of the team with the slug in the organisation that owns
// the repository.
func teamIDOf(ctx context.Context, tx projection.Tx, repo, slug string) (int64, error) {
	return one[int64](ctx, tx, `SELECT t.id FROM teams t JOIN repos r ON r.owner_id = t.org_id WHERE r.full_name_key = ? AND t.slug_key = ?`, key(repo), key(slug))
}

// requestID is the ID of the request the event makes by itself: its sequence,
// or, where the pull request's code owners were asked, whose requests are
// children of an earlier event's and so have higher IDs, its child 0. Either
// way IDs keep the order of asking.
func requestID(ctx context.Context, tx projection.Tx, ev eventlog.Event, pull int64) (int64, error) {
	last, err := one[int64](ctx, tx, `SELECT COALESCE(max(id), 0) FROM (SELECT id FROM pull_review_requests WHERE pull_id = ?1
		UNION ALL SELECT id FROM pull_team_review_requests WHERE pull_id = ?1)`, pull)
	if err != nil {
		return 0, err
	}
	if last > ev.Seq {
		return ids.Child(ev.Seq, 0), nil
	}
	return ids.Database(ev.Seq), nil
}

func requestTeamReview(ctx context.Context, tx projection.Tx, ev eventlog.Event, repo string, number int, slug string) error {
	id, err := pullIDOf(ctx, tx, repo, number)
	if err != nil {
		return err
	}
	team, err := teamIDOf(ctx, tx, repo, slug)
	if err != nil {
		return err
	}
	request, err := requestID(ctx, tx, ev, id)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO pull_team_review_requests (pull_id, team_id, id, as_code_owner) VALUES (?, ?, ?, 0)`, id, team, request)
}

func withdrawTeamReviewRequest(ctx context.Context, tx projection.Tx, repo string, number int, slug string) error {
	id, err := pullIDOf(ctx, tx, repo, number)
	if err != nil {
		return err
	}
	team, err := teamIDOf(ctx, tx, repo, slug)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM pull_team_review_requests WHERE pull_id = ? AND team_id = ?`, id, team)
}

func requestReview(ctx context.Context, tx projection.Tx, ev eventlog.Event, repo string, number int, login string) error {
	id, err := pullIDOf(ctx, tx, repo, number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, login)
	if err != nil {
		return err
	}
	request, err := requestID(ctx, tx, ev, id)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO pull_review_requests (pull_id, user_id, id, as_code_owner) VALUES (?, ?, ?, 0)`, id, user, request); err != nil {
		return err
	}
	return subscribeLogin(ctx, tx, ev, repo, number, login)
}

func withdrawReviewRequest(ctx context.Context, tx projection.Tx, repo string, number int, login string) error {
	id, err := pullIDOf(ctx, tx, repo, number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, login)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `DELETE FROM pull_review_requests WHERE pull_id = ? AND user_id = ?`, id, user)
}

// applyHeadRefDeleted deletes the branch, and freezes every open pull request
// whose head it was at its head commit (the domain does the same). Deleting a
// branch is a push of the ref to GitHub: it moves the repository's pushed_at
// (captured 2026-12-02: sandbox-a's moved to push-lag's and review-extras'
// branch deletions, read by pr-orders).
func applyHeadRefDeleted(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.HeadRefDeleted) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	var repoID int64
	var head string
	if err := tx.QueryRowContext(ctx, `SELECT repo_id, head_branch FROM pulls WHERE id = ?`, id).Scan(&repoID, &head); err != nil {
		return fmt.Errorf("%w: %w", projection.ErrFault, err)
	}
	// A merged pull request's head deleted moves the open pull requests
	// based on it onto its base (apply_retarget.go).
	rts, err := retargetsOf(ctx, tx, ev)
	if err != nil {
		return err
	}
	if err := applyRetargets(ctx, tx, rts); err != nil {
		return err
	}
	// The pull requests from this branch of this repository (the domain
	// refuses deleting a head in a fork).
	if err := exec(ctx, tx, `UPDATE pulls SET frozen_head_sha = head_sha WHERE head_repo_id = ? AND head_branch = ? AND head_deleted = 0 AND `+pullIsOpen, repoID, head); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE pulls SET head_deleted = 1 WHERE head_repo_id = ? AND head_branch = ? AND head_deleted = 0`, repoID, head); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `DELETE FROM git_branches WHERE repo_id = ? AND name = ?`, repoID, head); err != nil {
		return err
	}
	if err := orgproj.RecordBranchDeleted(ctx, tx, repoID, ev.At); err != nil {
		return fmt.Errorf("record the branch deletion: %w", err)
	}
	return nil
}
