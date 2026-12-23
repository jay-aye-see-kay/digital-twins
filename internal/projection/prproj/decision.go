package prproj

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The values of pulls.review_decision, which are GraphQL's
// PullRequestReviewDecision.
const (
	DecisionApproved         = prdomain.DecisionApproved
	DecisionChangesRequested = prdomain.DecisionChangesRequested
	DecisionReviewRequired   = prdomain.DecisionReviewRequired
	// DecisionUnmodelled and DecisionUnmodelledUnmet are the twin's own, never
	// served.
	DecisionUnmodelled      = prdomain.DecisionUnmodelled
	DecisionUnmodelledUnmet = prdomain.DecisionUnmodelledUnmet
)

// runReviews is the reviews system (card 014), by the rules of
// docs/domain-pull-requests.md "Review decision". A push first dismisses the
// approvals it makes stale; then every pull request's reviewDecision is worked
// out again from its reviews, its base branch's rule and its reviewers'
// permissions. It runs for every event, the organisation domain's too,
// because a reviewer losing write, or an App's installation changing, changes
// what their review counts for.
func runReviews(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	var repo, branch string
	switch p := ev.Payload.(type) {
	case prdomain.BranchMove: // a push, or a branch's ref moved
		repo, branch, _ = prdomain.MovedBranchOf(p)
	case prdomain.PRMerged: // the base it moves may be another pull request's head
		base, err := one[string](ctx, tx, `SELECT base_branch FROM pulls WHERE number = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`, p.Number, key(p.Repo))
		if err != nil {
			return err
		}
		repo, branch = p.Repo, base
	}
	if branch != "" {
		if err := dismissStale(ctx, tx, ev, repo, branch); err != nil {
			return err
		}
	}
	return writeDecisions(ctx, tx)
}

// dismissStale is rule 7: under a rule that dismisses stale approvals, a move
// of an open pull request's head dismisses its approvals (captured for a
// push: their updatedAt becomes the moment the push reached the pull request,
// the push's time plus the push lag, and submittedAt stays). A change request
// and a comment are untouched (captured). believed: a merge of another pull
// request into the head moves it as a push does, so it dismisses them too, as
// the mergeable system makes the test merge again for it (mergeMoves); a merge
// isn't lagged (pushLag is 0 for it). believed: a push to the base branch
// dismisses nothing, nor does a push to the head of a closed pull request.
// prdomain marks the same reviews dismissed in the validation index
// (Domain.moveHead), so a later review_dismissed of one is refused.
func dismissStale(ctx context.Context, tx *sql.Tx, ev eventlog.Event, repo, branch string) error {
	lag, err := pushLag(ctx, tx, ev)
	if err != nil {
		return err
	}
	at := projection.FormatTime(movedAt(ev, lag))
	type stale struct{ review, issue int64 }
	reviews, err := queryAll(ctx, tx, func(r *sql.Rows) (stale, error) {
		var x stale
		return x, scanErr(r.Scan(&x.review, &x.issue))
	}, `SELECT r.id, i.id FROM reviews r JOIN pulls p ON p.id = r.pull_id JOIN issues i ON i.pull_id = p.id
		JOIN branch_protection bp ON bp.repo_id = p.repo_id AND bp.branch = p.base_branch
		WHERE r.state = 'approved' AND r.dismissed = 0 AND i.state = 'open' AND p.head_branch = ? AND bp.dismiss_stale = 1
			AND p.head_repo_id = (SELECT id FROM repos WHERE full_name_key = ?)
		ORDER BY r.id`, branch, key(repo))
	if err != nil || len(reviews) == 0 {
		return err
	}
	tip, err := one[string](ctx, tx, `SELECT tip_sha FROM git_branches WHERE name = ? AND repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`, branch, key(repo))
	if err != nil {
		return err
	}
	// The events go after those the cause made already.
	made, err := one[int](ctx, tx, `SELECT count(*) FROM issue_events WHERE seq = ?`, ev.Seq)
	if err != nil {
		return err
	}
	w := &eventWriter{ctx: ctx, tx: tx, ev: ev, n: made}
	for _, rv := range reviews {
		if err := execOne(ctx, tx, `UPDATE reviews SET dismissed = 1, dismissed_at = ?, updated_at = ? WHERE id = ?`, at, at, rv.review); err != nil {
			return err
		}
		// Card 128b, believed: GitHub shows "dismissed X's stale review via
		// <commit>", so the event's actor is who moved the head, with no
		// message, and the commit it was dismissed by.
		if err := w.add(issueEventRow{issueID: rv.issue, kind: evReviewDismissed, review: rv.review, reason: string(prdomain.Approved), sha: tip, at: at}); err != nil {
			return err
		}
	}
	return nil
}

// writeDecisions recomputes reviewDecision for every pull request (brute
// force: the twin runs at test scale) by prdomain.Decide, and writes the ones
// that changed.
func writeDecisions(ctx context.Context, tx *sql.Tx) error {
	type row struct {
		pull, author int64
		state        string
		dismissed    bool
		login        string
		bot          bool
		role         string
		contents     string
	}
	// The submitted approvals and change requests, in ID order, with what
	// their author may do now, which Decide needs. believed: only a reviewer
	// with write counts (domain-pull-requests.md rules 2 and 4: the sample's
	// approvals that left it null, and the change request an approval
	// outvoted). A bot has its App's ID; one uninstalled has no permission row.
	reviews, err := queryAll(ctx, tx, func(r *sql.Rows) (row, error) {
		var x row
		return x, scanErr(r.Scan(&x.pull, &x.author, &x.state, &x.dismissed, &x.login, &x.bot, &x.role, &x.contents))
	}, `SELECT r.pull_id, r.author_id, r.state, r.dismissed, a.login, a.kind = 'Bot', coalesce(rp.permission, ?), coalesce(ip.level, '')
		FROM reviews r
		JOIN pulls p ON p.id = r.pull_id
		JOIN repos rs ON rs.id = p.repo_id
		JOIN actors a ON a.id = r.author_id
		LEFT JOIN repo_permissions rp ON rp.repo_id = p.repo_id AND rp.actor_id = r.author_id
		LEFT JOIN installations i ON i.app_id = r.author_id AND i.org_id = rs.owner_id
			AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = p.repo_id))
		LEFT JOIN installation_permissions ip ON ip.installation_id = i.id AND ip.name = 'contents'
		WHERE r.state IN ('approved', 'changes_requested')
		ORDER BY r.pull_id, r.id`, string(orgdomain.None))
	if err != nil {
		return err
	}
	votes := map[int64][]prdomain.Vote{}
	for _, r := range reviews {
		votes[r.pull] = append(votes[r.pull], prdomain.Vote{
			Reviewer: strconv.FormatInt(r.author, 10), State: prdomain.ReviewState(r.state), Dismissed: r.dismissed,
			By: prdomain.VoterOf(r.login, r.bot, orgdomain.Permission(r.role), r.contents),
		})
	}

	type pullRule struct {
		id       int64
		required int
	}
	pulls, err := queryAll(ctx, tx, func(r *sql.Rows) (pullRule, error) {
		var x pullRule
		return x, scanErr(r.Scan(&x.id, &x.required))
	}, `SELECT p.id, coalesce(bp.approvals, 0) FROM pulls p
		LEFT JOIN branch_protection bp ON bp.repo_id = p.repo_id AND bp.branch = p.base_branch ORDER BY p.id`)
	if err != nil {
		return err
	}
	for _, p := range pulls {
		var decision any // nil is GraphQL's null
		if d := prdomain.Decide(p.required, votes[p.id]); d != "" {
			decision = d
		}
		if err := exec(ctx, tx, `UPDATE pulls SET review_decision = ? WHERE id = ? AND review_decision IS NOT ?`,
			decision, p.id, decision); err != nil {
			return err
		}
	}
	return nil
}
