package prdb

import (
	"context"
	"database/sql"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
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
// approvals it makes stale; then the reviewDecision of the pull requests that the write can
// matter to is worked out again (decidedPulls). It runs after what the write type table says, the organisation domain's writes too,
// because a reviewer losing write or leaving a team, or an App's installation
// changing, changes what their review counts for.
func runReviews(tx statedb.Tx, w write.Write, everywhere bool) {
	if repo, branch, ok := landedOn(tx, w); ok { // the base that a merge moves may be another's head
		dismissStale(tx, w, repo, branch)
	}
	if everywhere {
		writeDecisions(tx, everyPull())
		return
	}
	writeDecisions(tx, decidedPulls(tx, w))
}

// dismissStale is rule 7: under a layer that dismisses stale approvals, a move
// of an open pull request's head dismisses its approvals (captured for a
// push: their updatedAt becomes the moment the push reached the pull request,
// the push's time plus the push lag, and submittedAt stays). The dismissal shows
// at once, and until that moment its times read as the push's. A change request
// and a comment are untouched (captured). believed: a merge of another pull
// request into the head moves it as a push does, so it dismisses them too, as
// the mergeable system makes the test merge again for it (mergeMoves); a merge
// isn't lagged (pushLag is 0 for it). believed: a push to the base branch
// dismisses nothing, nor does a push to the head of a closed pull request.
// A later review_dismissed of one is refused.
func dismissStale(tx statedb.Tx, wr write.Write, repo int64, branch string) {
	lag := pushLag(tx, wr)
	at := statedb.FormatTime(movedAt(wr, lag))
	type stale struct{ review, issue int64 }
	reviews := statedb.All(tx.DB, func(r *sql.Rows) (stale, error) {
		var x stale
		return x, r.Scan(&x.review, &x.issue)
	}, `SELECT r.id, i.id FROM reviews r JOIN pulls p ON p.id = r.pull_id JOIN issues i ON i.pull_id = p.id
		JOIN branch_asks ba ON ba.repo_id = p.repo_id AND ba.branch = p.base_branch
		WHERE r.state = 'approved' AND r.dismissed = 0 AND i.state = 'open' AND ba.dismiss_stale = 1 AND p.head_repo_id = ? AND p.head_branch = ?
		ORDER BY r.id`, repo, branch)
	if len(reviews) == 0 {
		return
	}
	tip := statedb.One[string](tx.DB, `SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, repo, branch)
	// The writes go after those the cause made already.
	made := statedb.One[int](tx.DB, `SELECT count(*) FROM issue_events WHERE seq = ?`, wr.Seq)
	w := &eventWriter{tx: tx, write: wr, n: made}
	for _, rv := range reviews {
		tx.Exec(`UPDATE reviews SET dismissed = 1, dismissed_at = ?, updated_at = ? WHERE id = ?`, at, ts(wr), rv.review)
		// Card 128b, believed: GitHub shows "dismissed X's stale review via
		// <commit>", so the write's actor is who moved the head, with no
		// message, and the commit it was dismissed by.
		w.add(issueEventRow{issueID: rv.issue, kind: evReviewDismissed, review: rv.review, reason: string(prdomain.Approved), sha: tip, lands: at})
	}
}

// votesOf are the submitted approvals and change requests of some pull requests, by those, in ID
// order, with what their author may do now, which Decide needs.
// believed: only a reviewer with write counts (domain-pull-requests.md rules 2
// and 4: the sample's approvals that left it null, and the change request an
// approval outvoted). A bot has its App's ID; one uninstalled has no permission
// row.
func votesOf(ctx context.Context, q statedb.Querier, in scope) (map[int64][]vote, error) {
	votes := map[int64][]vote{}
	_, err := queryAll(ctx, q, func(r *sql.Rows) (struct{}, error) {
		var (
			x                     vote
			pull                  int64
			state, role, contents string
			bot                   bool
		)
		err := r.Scan(&pull, &x.ID, &state, &x.Dismissed, &x.Seq, &x.Commit, &x.login, &bot, &role, &contents)
		x.Reviewer, x.State = reviewerKey(x.ID), prdomain.ReviewState(state)
		x.By = prdomain.VoterOf(x.login, bot, orgdomain.Permission(role), contents)
		votes[pull] = append(votes[pull], x)
		return struct{}{}, err
	}, `SELECT r.pull_id, r.author_id, r.state, r.dismissed, r.submitted_seq, r.commit_sha,
			a.login, a.kind = 'Bot', coalesce(rp.permission, 'none'), coalesce(ip.level, '')
		FROM reviews r
		JOIN pulls p ON p.id = r.pull_id
		JOIN repos rs ON rs.id = p.repo_id
		JOIN actors a ON a.id = r.author_id
		LEFT JOIN repo_permissions rp ON rp.repo_id = p.repo_id AND rp.actor_id = r.author_id
		LEFT JOIN installations i ON i.app_id = r.author_id AND i.org_id = rs.owner_id
			AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = p.repo_id))
		LEFT JOIN installation_permissions ip ON ip.installation_id = i.id AND ip.name = 'contents'
		WHERE r.state IN ('approved', 'changes_requested') AND r.pull_id IN (SELECT id FROM pulls WHERE `+in.where+`)
		ORDER BY r.pull_id, r.id`, in.args...)
	return votes, err
}

// vote is a prdomain.Vote and its author's login.
type vote struct {
	prdomain.Vote

	login string
}

// reviewerKey tells reviewers and pushers apart (prdomain.Vote.Reviewer,
// HeadMove.By).
func reviewerKey(actor int64) string { return strconv.FormatInt(actor, 10) }

// writeDecisions works the reviewDecision of these pull requests out again by
// prdomain.Decide, and writes the ones that changed, with whether its base's layers ask for an approval at all and,
// where it isn't known, what it turns on.
func writeDecisions(tx statedb.Tx, in scope) {
	votes := statedb.Must(votesOf(tx.Context(), tx, in))
	type decided struct {
		askedPull

		was prdomain.Decision // as the row has it
	}
	pulls := statedb.All(tx.DB, func(r *sql.Rows) (x decided, err error) {
		return x, r.Scan(&x.id, &x.repo, &x.org, &x.base, &x.approvals, &x.codeOwners, &x.lastPush, &x.was.Value, &x.was.Asked, &x.was.Unknown)
	}, `SELECT p.id, p.repo_id, r.owner_id, p.base_branch, coalesce(ba.approvals, 0), coalesce(ba.code_owners, 0), coalesce(ba.last_push, 0),
			coalesce(p.review_decision, ''), p.review_asked, p.review_unknown
		FROM pulls p JOIN repos r ON r.id = p.repo_id
		LEFT JOIN branch_asks ba ON ba.repo_id = p.repo_id AND ba.branch = p.base_branch
		WHERE p.id IN (SELECT id FROM pulls WHERE `+in.where+`) ORDER BY p.id`, in.args...)
	files := ownersFiles{}
	for _, p := range pulls {
		d := statedb.Must(p.decide(tx.Context(), tx, votes[p.id], files))
		if d.Value == p.was.Value && d.Asked == p.was.Asked && d.Unknown == p.was.Unknown {
			continue
		}
		// NULL is GraphQL's null.
		tx.ExecAll(`UPDATE pulls SET review_decision = ?, review_asked = ?, review_unknown = ? WHERE id = ?`,
			null(d.Value), b2i(d.Asked), string(d.Unknown), p.id)
	}
}

// decide is prdomain.Decide of what is asked and the reviews of the pull request.
func (p askedPull) decide(ctx context.Context, q statedb.Querier, votes []vote, files ownersFiles) (prdomain.Decision, error) {
	asks, err := p.asks(ctx, q, files)
	if err != nil {
		return prdomain.Decision{}, err
	}
	cast := make([]prdomain.Vote, len(votes))
	for i, v := range votes {
		if len(asks.Owned) > 0 {
			if v.Teams, err = teamsOf(ctx, q, p.org, key(v.login)); err != nil {
				return prdomain.Decision{}, err
			}
		}
		cast[i] = v.Vote
	}
	return prdomain.Decide(asks, cast), nil
}

// LayerDecision is what the reviews of a pull request the viewer has read are to
// one of its base's layers, as the domain's merge asks each. Pull.Decision is what
// they are to all of them.
func (r *Reader) LayerDecision(ctx context.Context, v Viewer, p Pull, l prdomain.Layer) (prdomain.Decision, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return prdomain.Decision{}, err
	}
	return e.decisionUnder(ctx, p, []prdomain.Layer{l})
}

// decisionUnder is what the reviews of a pull request are to these layers of its
// base.
func (e *env) decisionUnder(ctx context.Context, p Pull, layers []prdomain.Layer) (prdomain.Decision, error) {
	votes, err := votesOf(ctx, e.db, scope{`id = ?1`, []any{p.ID}})
	if err != nil {
		return prdomain.Decision{}, err
	}
	return decisionTo(ctx, e.db, p.ID, p.RepoID, p.Repository.Owner.ID, p.BaseBranch, votes[p.ID], layers...)
}

// decisionTo is that by the IDs, of these votes.
func decisionTo(ctx context.Context, q statedb.Querier, pull, repo, org int64, base string, votes []vote, layers ...prdomain.Layer) (prdomain.Decision, error) {
	a := prdomain.AsksOf(layers)
	return askedPull{id: pull, repo: repo, org: org, base: base, approvals: a.Approvals, codeOwners: a.CodeOwners, lastPush: a.LastPush}.decide(ctx, q, votes, ownersFiles{})
}
