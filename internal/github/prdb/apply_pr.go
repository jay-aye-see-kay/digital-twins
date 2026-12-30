package prdb

import (
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// pullFeature is what is done to the pull request itself.
func pullFeature() feature {
	return feature{
		tables: slices.Concat(pullTables(), pullChildTables()),
		// pullBumpRules are the rules for what is done to the pull request itself.
		writes: []change{
			{statedb.Checked(checkPROpened, applyPROpened), none(statedb.Captured, "domain-pull-requests.md updatedAt: pr_opened sets it to createdAt")},
			{statedb.Checked(checkPREdited, applyPREdited), pull(false, "pr_edited (title, body; a base change is believed)")},
			{statedb.Checked(checkPRClosed, applyPRClosed), pull(false, "pr_closed")},
			{statedb.Checked(checkPRReopened, applyPRReopened), pull(false, "pr_reopened")},
			{statedb.Checked(checkPRMerged, applyPRMerged), rule{
				Bumps: "the pull request; and the open pull requests whose head is its base, as a merge is a push to the base", Status: statedb.Captured,
				Source: "domain-pull-requests.md updatedAt: pr_merged (squash, captured); the pull requests headed at its base are believed, as for commits_pushed",
				rows: rowsOf(func(tx statedb.Tx, m prdomain.PRMerged) []bump {
					repoID := repoIDOf(tx, m.Repo)
					base := statedb.One[string](tx.DB, `SELECT base_branch FROM pulls WHERE repo_id = ? AND number = ?`, repoID, m.Number)
					return []bump{pullBump(m.Repo, m.Number), headPullsBump(m.Repo, base)}
				}),
			}},
			{statedb.Checked(checkPRReadyForReview, applyPRReady), pull(false, "pr_ready_for_review")},
			{statedb.Checked(checkPRConvertedToDraft, applyPRDraft), pull(false, "pr_converted_to_draft")},
			{statedb.Checked(checkPRReviewRequested, applyPRReviewRequested), pull(false, "pr_review_requested")},
			{statedb.Checked(checkPRReviewRequestRemoved, applyPRReviewRequestRemoved), pull(false, "pr_review_request_removed")},
			{statedb.Checked(checkHeadRefDeleted, applyHeadRefDeleted), rule{
				Bumps: "the pull request; and the open pull requests it retargeted onto its base", Status: statedb.Captured,
				Source: "domain-pull-requests.md updatedAt: head_ref_deleted (captured); the pull requests retargeted are believed, as for a base change",
				rows: rowsOf(func(_ statedb.Tx, d prdomain.HeadRefDeleted) []bump {
					return []bump{pullBump(d.Repo, d.Number), {query: bumpRetargeted, args: []any{d.Number, key(d.Repo)}}}
				}),
			}},
		},
	}
}

// pullIDOf finds a pull request by repository and number.
func pullIDOf(tx statedb.Tx, repo string, number int) int64 {
	return statedb.One[int64](tx.DB, `SELECT p.id FROM pulls p JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = ? AND p.number = ?`, key(repo), number)
}

func applyPROpened(tx statedb.Tx, w write.Write, p prdomain.PROpened) {
	repoID := repoIDOf(tx, p.Repo)
	author := actorIDOf(tx, w.Actor)
	headRepoID := repoID
	if p.Cross() {
		headRepoID = repoIDOf(tx, p.HeadRepo)
		fetchHead(tx, repoID, headRepoID, p.Head)
	}
	number := nextNumber(tx, repoID)
	tx.Exec(`INSERT INTO pulls (id, repo_id, number, is_draft, base_branch, head_branch,
			head_repo_id, head_owner_id, maintainer_can_modify)
		VALUES (?, ?, ?, ?, ?, ?, ?, (SELECT owner_id FROM repos WHERE id = ?), ?)`,
		w.Seq, repoID, number, b2i(p.Draft), p.Base, p.Head, headRepoID, headRepoID, b2i(p.MaintainerCanModify))
	insertIssue(tx, w, repoID, number, w.Seq, author, p.Title, p.Body)
	subscribeCause(tx, w, ids.Child(w.Seq, 1), author)
}

// pullOfIssue is the condition that an issues row is pull request id's
// facet, for an UPDATE of issues.
const pullOfIssue = `pull_id = ?`

func applyPREdited(tx statedb.Tx, w write.Write, p prdomain.PREdited) {
	id := pullIDOf(tx, p.Repo, p.Number)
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
	tx.Exec(`UPDATE pulls SET base_branch = COALESCE(?, base_branch),
			base_sha = CASE WHEN ? IS NULL OR NOT `+pullIsOpen+` THEN base_sha END WHERE id = ?`, base, base, id)
	editIssue(tx, w, pullOfIssue, id, title, p.Body != nil, body)
	if p.Body == nil {
		return
	}
	editor := actorIDOf(tx, w.Actor)
	tx.Exec(`UPDATE issues SET editor_id = ? WHERE pull_id = ?`, editor, id)
	// The edit goes in the body's history, as a plain issue's (card 130).
	issue := statedb.One[int64](tx.DB, `SELECT id FROM issues WHERE pull_id = ?`, id)
	recordEdit(tx, w, issue, nil)
}

// freeze pins a pull request to the commits it spans now, which the
// pull_git system computed after the last write that could move them.
func freeze(tx statedb.Tx, id int64) {
	tx.Exec(`UPDATE pulls SET frozen_head_sha = head_sha, frozen_merge_base_sha = merge_base_sha WHERE id = ?`, id)
}

func applyPRClosed(tx statedb.Tx, w write.Write, p prdomain.PRClosed) {
	id := pullIDOf(tx, p.Repo, p.Number)
	freeze(tx, id)
	closer := actorIDOf(tx, w.Actor)
	tx.Exec(`UPDATE issues SET state = 'closed', closed_at = ?, closed_by_id = ? WHERE `+pullOfIssue, ts(w), closer, id)
}

// applyPRReopened opens the pull request again, following its branches; a
// head in a fork is fetched again first.
func applyPRReopened(tx statedb.Tx, _ write.Write, p prdomain.PRReopened) {
	id := pullIDOf(tx, p.Repo, p.Number)
	var (
		repoID   int64
		headRepo sql.NullInt64
		head     string
	)
	tx.Row(`SELECT repo_id, head_repo_id, head_branch FROM pulls WHERE id = ?`, []any{id}, &repoID, &headRepo, &head)
	if headRepo.Valid && headRepo.Int64 != repoID {
		fetchHead(tx, repoID, headRepo.Int64, head)
	}
	tx.Exec(`UPDATE issues SET state = 'open', closed_at = NULL, closed_by_id = NULL WHERE `+pullOfIssue, id)
	tx.Exec(`UPDATE pulls SET frozen_head_sha = NULL, frozen_merge_base_sha = NULL,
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

func findMergingPull(tx statedb.Tx, p prdomain.PRMerged) mergingPull {
	return mergingPullBy(tx, `r.full_name_key = ? AND p.number = ?`, key(p.Repo), p.Number)
}

// mergingPullBy is the one pull request, p of the repository r, that meets a
// condition.
func mergingPullBy(tx statedb.Tx, where string, args ...any) mergingPull {
	all := mergingPulls(tx.DB, where, args...)
	if len(all) != 1 {
		panic(fmt.Sprintf("find the pull request: there are %d", len(all)))
	}
	return all[0]
}

// mergingPulls are those, by number.
func mergingPulls(db statedb.DB, where string, args ...any) []mergingPull {
	return statedb.All(db, func(r *sql.Rows) (pr mergingPull, err error) {
		var method, title sql.NullString
		err = r.Scan(&pr.id, &pr.repoID, &pr.author, &pr.number, &pr.state, &pr.draft, &pr.locked, &pr.queued, &pr.title, &pr.body, &pr.base, &pr.head, &pr.authorLog, &pr.headSHA, &pr.mergeBase,
			&pr.cross, &pr.live, &pr.headDeleted, &pr.behind, &pr.conflicting, &pr.headOwner, &pr.headRepoID, statedb.ScanJSON(&pr.settings),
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

// input is what a merge of the pull request needs but for its base.
func (pr mergingPull) input(p prdomain.PRMerged, merger gitmodel.Identity, w write.Write) prdomain.MergeInput {
	return prdomain.MergeInput{
		Method: p.Method, Head: pr.headSHA, Number: pr.number, Title: pr.title, Body: pr.body.String,
		HeadLabel: pr.headOwner + "/" + pr.head, Settings: pr.settings, CommitTitle: p.CommitTitle, CommitMessage: p.CommitMessage,
		Author: prdomain.ActorIdentity(pr.authorLog, pr.author), Merger: merger, At: w.At,
	}
}

// applyPRMerged makes the merge in git, with prdomain.PlanMerge, as its check
// did, and moves the base branch to what it made. The
// pull request is frozen at the commits it spanned before the merge.
func applyPRMerged(tx statedb.Tx, w write.Write, p prdomain.PRMerged) {
	pr := findMergingPull(tx, p)
	merger := actorIDOf(tx, w.Actor)
	store := statedb.Must(loadStore(tx.Context(), tx, pr.repoID))
	base, ok := store.Tip(pr.base)
	if !ok {
		panic(fmt.Sprintf("base branch %q has no tip", pr.base))
	}
	in := pr.input(p, prdomain.ActorIdentity(w.Actor, merger), w)
	in.Base = base.SHA
	commits := statedb.Must(prdomain.PlanMerge(store, in))
	freeze(tx, pr.id)
	for _, c := range commits {
		insertCommit(tx, pr.repoID, c)
	}
	tip := commits[len(commits)-1].SHA
	moveBranch(tx, w, pr.repoID, pr.base, tip)
	fetchForkHeads(tx, pr.repoID, pr.base)
	markMerged(tx, w, pr.id, merger, tip, p.Method)
	recordMergeRequest(tx, w, p.Async, pr.id, merger, pr.headSHA, tip)
	// believed: a merge counts as a push to the base (GitHub's pushed_at moves
	// when the merge button is used).
	recordPush(tx, pr.repoID, w)
}

// recordMergeRequest keeps an asynchronous merge's request (card 121) under
// the UUID its write's sequence gives, for pulls/get-merge-async-result; a
// merge that isn't one (a nil a) keeps nothing. tip is "" for one that only added
// the pull request to a merge queue.
func recordMergeRequest(tx statedb.Tx, w write.Write, a *prdomain.AsyncMerge, pullID, requester int64, head, tip string) {
	if a == nil {
		return
	}
	tx.Exec(`INSERT INTO merge_requests (uuid, pull_id, requester_id, method, action, expected_head_sha, bypass_rules, merge_commit_sha, at)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), ?)`, ids.MergeRequestUUID(w.Seq), pullID, requester, a.Method, a.Action, head, b2i(a.BypassRules), tip, ts(w))
}

// markMerged records the merge on the pull request and closes its issue as
// merged.
func markMerged(tx statedb.Tx, w write.Write, pullID, merger int64, tip string, method gitmodel.MergeMethod) {
	tx.Exec(`UPDATE pulls SET merged_at = ?, merged_by_id = ?, merge_commit_sha = ?, merge_method = ? WHERE id = ?`,
		ts(w), merger, tip, null(string(method)), pullID)
	tx.Exec(`UPDATE issues SET state = 'merged', closed_at = ?, closed_by_id = ? WHERE `+pullOfIssue, ts(w), merger, pullID)
}

func applyPRReady(tx statedb.Tx, _ write.Write, p prdomain.PRReadyForReview) {
	setDraft(tx, p.Repo, p.Number, false)
}

func applyPRDraft(tx statedb.Tx, _ write.Write, p prdomain.PRConvertedToDraft) {
	setDraft(tx, p.Repo, p.Number, true)
}

func setDraft(tx statedb.Tx, repo string, number int, draft bool) {
	id := pullIDOf(tx, repo, number)
	tx.Exec(`UPDATE pulls SET is_draft = ? WHERE id = ?`, b2i(draft), id)
}

func labelIDOf(tx statedb.Tx, repo, name string) int64 {
	return statedb.One[int64](tx.DB, `SELECT l.id FROM labels l JOIN repos r ON r.id = l.repo_id WHERE r.full_name_key = ? AND l.name_key = ?`, key(repo), key(name))
}

func applyPRReviewRequested(tx statedb.Tx, w write.Write, p prdomain.PRReviewRequested) {
	if p.Team != "" {
		requestTeamReview(tx, w, p.Repo, p.Number, p.Team)
		return
	}
	requestReview(tx, w, p.Repo, p.Number, p.Reviewer)
}

func applyPRReviewRequestRemoved(tx statedb.Tx, _ write.Write, p prdomain.PRReviewRequestRemoved) {
	if p.Team != "" {
		withdrawTeamReviewRequest(tx, p.Repo, p.Number, p.Team)
		return
	}
	withdrawReviewRequest(tx, p.Repo, p.Number, p.Reviewer)
}

// teamIDOf is the ID of the team with the slug in the organisation that owns
// the repository.
func teamIDOf(tx statedb.Tx, repo, slug string) int64 {
	return statedb.One[int64](tx.DB, `SELECT t.id FROM teams t JOIN repos r ON r.owner_id = t.org_id WHERE r.full_name_key = ? AND t.slug_key = ?`, key(repo), key(slug))
}

// requestID is the ID of the request the write makes by itself: its sequence,
// or, where the pull request's code owners were asked, whose requests are
// children of an earlier write's and so have higher IDs, its child 0. Either
// way IDs keep the order of asking.
func requestID(tx statedb.Tx, w write.Write, pull int64) int64 {
	last := statedb.One[int64](tx.DB, `SELECT COALESCE(max(id), 0) FROM (SELECT id FROM pull_review_requests WHERE pull_id = ?1
		UNION ALL SELECT id FROM pull_team_review_requests WHERE pull_id = ?1)`, pull)
	if last > w.Seq {
		return ids.Child(w.Seq, 0)
	}
	return ids.Database(w.Seq)
}

func requestTeamReview(tx statedb.Tx, w write.Write, repo string, number int, slug string) {
	id := pullIDOf(tx, repo, number)
	team := teamIDOf(tx, repo, slug)
	request := requestID(tx, w, id)
	tx.Exec(`INSERT INTO pull_team_review_requests (pull_id, team_id, id, as_code_owner) VALUES (?, ?, ?, 0)`, id, team, request)
}

func withdrawTeamReviewRequest(tx statedb.Tx, repo string, number int, slug string) {
	id := pullIDOf(tx, repo, number)
	team := teamIDOf(tx, repo, slug)
	tx.Exec(`DELETE FROM pull_team_review_requests WHERE pull_id = ? AND team_id = ?`, id, team)
}

func requestReview(tx statedb.Tx, w write.Write, repo string, number int, login string) {
	id := pullIDOf(tx, repo, number)
	user := actorIDOf(tx, login)
	request := requestID(tx, w, id)
	tx.Exec(`INSERT INTO pull_review_requests (pull_id, user_id, id, as_code_owner) VALUES (?, ?, ?, 0)`, id, user, request)
	subscribeLogin(tx, w, repo, number, login)
}

func withdrawReviewRequest(tx statedb.Tx, repo string, number int, login string) {
	id := pullIDOf(tx, repo, number)
	user := actorIDOf(tx, login)
	tx.Exec(`DELETE FROM pull_review_requests WHERE pull_id = ? AND user_id = ?`, id, user)
}

// applyHeadRefDeleted deletes the branch, and freezes every open pull request
// whose head it was at its head commit. Deleting a
// branch is a push of the ref to GitHub: it moves the repository's pushed_at
// (captured 2026-12-02: sandbox-a's moved to push-lag's and review-extras'
// branch deletions, read by pr-orders).
func applyHeadRefDeleted(tx statedb.Tx, w write.Write, p prdomain.HeadRefDeleted) {
	id := pullIDOf(tx, p.Repo, p.Number)
	var repoID int64
	var head string
	tx.Row(`SELECT repo_id, head_branch FROM pulls WHERE id = ?`, []any{id}, &repoID, &head)
	// A merged pull request's head deleted moves the open pull requests
	// based on it onto its base (apply_retarget.go).
	rts := retargetsOf(tx, w)
	applyRetargets(tx, rts)
	// The pull requests from this branch of this repository (a head
	// in a fork isn't deleted so).
	tx.ExecAll(`UPDATE pulls SET frozen_head_sha = head_sha WHERE head_repo_id = ? AND head_branch = ? AND head_deleted = 0 AND `+pullIsOpen, repoID, head)
	tx.ExecAll(`UPDATE pulls SET head_deleted = 1 WHERE head_repo_id = ? AND head_branch = ? AND head_deleted = 0`, repoID, head)
	tx.Exec(`DELETE FROM git_branches WHERE repo_id = ? AND name = ?`, repoID, head)
	orgdb.RecordBranchDeleted(tx, repoID, w.At)
}
