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
// out again from its reviews, what its base branch's layers ask and its reviewers'
// permissions and teams. It runs after what the event type table says, the organisation domain's events too,
// because a reviewer losing write or leaving a team, or an App's installation
// changing, changes what their review counts for.
func runReviews(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	var repo, branch string
	switch p := ev.Payload.(type) {
	case prdomain.BranchMove: // a push, or a branch's ref moved
		repo, branch, _ = prdomain.MovedBranchOf(p)
	case prdomain.MergeGroupMerged:
		repo, branch = p.Repo, p.Branch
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
func dismissStale(ctx context.Context, tx projection.Tx, ev eventlog.Event, repo, branch string) error {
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
		JOIN branch_asks ba ON ba.repo_id = p.repo_id AND ba.branch = p.base_branch
		WHERE r.state = 'approved' AND r.dismissed = 0 AND i.state = 'open' AND p.head_branch = ? AND ba.dismiss_stale = 1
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
		if err := execOne(ctx, tx, `UPDATE reviews SET dismissed = 1, dismissed_at = ?, updated_at = ? WHERE id = ?`, at, ts(ev), rv.review); err != nil {
			return err
		}
		// Card 128b, believed: GitHub shows "dismissed X's stale review via
		// <commit>", so the event's actor is who moved the head, with no
		// message, and the commit it was dismissed by.
		if err := w.add(issueEventRow{issueID: rv.issue, kind: evReviewDismissed, review: rv.review, reason: string(prdomain.Approved), sha: tip, lands: at}); err != nil {
			return err
		}
	}
	return nil
}

// votesOf are the submitted approvals and change requests of a pull request, or with 0 of every
// one, in ID order, with what their author may do now, which Decide needs.
// believed: only a reviewer with write counts (domain-pull-requests.md rules 2
// and 4: the sample's approvals that left it null, and the change request an
// approval outvoted). A bot has its App's ID; one uninstalled has no permission
// row.
func votesOf(ctx context.Context, q projection.Querier, pull int64) (map[int64][]vote, error) {
	votes, where := map[int64][]vote{}, ""
	if pull != 0 {
		where = ` AND r.pull_id = ` + strconv.FormatInt(pull, 10)
	}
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
		return struct{}{}, scanErr(err)
	}, `SELECT r.pull_id, r.author_id, r.state, r.dismissed, r.submitted_seq, r.commit_sha,
			a.login, a.kind = 'Bot', coalesce(rp.permission, ?), coalesce(ip.level, '')
		FROM reviews r
		JOIN pulls p ON p.id = r.pull_id
		JOIN repos rs ON rs.id = p.repo_id
		JOIN actors a ON a.id = r.author_id
		LEFT JOIN repo_permissions rp ON rp.repo_id = p.repo_id AND rp.actor_id = r.author_id
		LEFT JOIN installations i ON i.app_id = r.author_id AND i.org_id = rs.owner_id
			AND (i.selection = 'all' OR EXISTS (SELECT 1 FROM installation_repos ir WHERE ir.installation_id = i.id AND ir.repo_id = p.repo_id))
		LEFT JOIN installation_permissions ip ON ip.installation_id = i.id AND ip.name = 'contents'
		WHERE r.state IN ('approved', 'changes_requested')`+where+`
		ORDER BY r.pull_id, r.id`, string(orgdomain.None))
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

// writeDecisions recomputes reviewDecision for every pull request (brute
// force: the twin runs at test scale) by prdomain.Decide, and writes the ones
// that changed, with whether its base's layers ask for an approval at all and,
// where it isn't known, what it turns on.
func writeDecisions(ctx context.Context, tx projection.Tx) error {
	votes, err := votesOf(ctx, tx, 0)
	if err != nil {
		return err
	}
	type decided struct {
		askedPull

		was prdomain.Decision // as the row has it
	}
	pulls, err := queryAll(ctx, tx, func(r *sql.Rows) (x decided, err error) {
		return x, scanErr(r.Scan(&x.id, &x.repo, &x.org, &x.base, &x.approvals, &x.codeOwners, &x.lastPush, &x.was.Value, &x.was.Asked, &x.was.Unknown))
	}, `SELECT p.id, p.repo_id, r.owner_id, p.base_branch, coalesce(ba.approvals, 0), coalesce(ba.code_owners, 0), coalesce(ba.last_push, 0),
			coalesce(p.review_decision, ''), p.review_asked, p.review_unknown
		FROM pulls p JOIN repos r ON r.id = p.repo_id
		LEFT JOIN branch_asks ba ON ba.repo_id = p.repo_id AND ba.branch = p.base_branch ORDER BY p.id`)
	if err != nil {
		return err
	}
	files := ownersFiles{}
	for _, p := range pulls {
		d, err := p.decide(ctx, tx, votes[p.id], files)
		if err != nil {
			return err
		}
		if d.Value == p.was.Value && d.Asked == p.was.Asked && d.Unknown == p.was.Unknown {
			continue
		}
		// NULL is GraphQL's null.
		if err := exec(ctx, tx, `UPDATE pulls SET review_decision = ?, review_asked = ?, review_unknown = ? WHERE id = ?`,
			null(d.Value), b2i(d.Asked), string(d.Unknown), p.id); err != nil {
			return err
		}
	}
	return nil
}

// decide is prdomain.Decide of what is asked and the reviews of the pull request.
func (p askedPull) decide(ctx context.Context, q projection.Querier, votes []vote, files ownersFiles) (prdomain.Decision, error) {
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
	votes, err := votesOf(ctx, e.db, p.ID)
	if err != nil {
		return prdomain.Decision{}, err
	}
	return decisionTo(ctx, e.db, p.ID, p.RepoID, p.Repository.Owner.ID, p.BaseBranch, votes[p.ID], layers...)
}

// decisionTo is that by the IDs, of these votes.
func decisionTo(ctx context.Context, q projection.Querier, pull, repo, org int64, base string, votes []vote, layers ...prdomain.Layer) (prdomain.Decision, error) {
	a := prdomain.AsksOf(layers)
	return askedPull{id: pull, repo: repo, org: org, base: base, approvals: a.Approvals, codeOwners: a.CodeOwners, lastPush: a.LastPush}.decide(ctx, q, votes, ownersFiles{})
}
