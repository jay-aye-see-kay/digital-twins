package prdb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// What a pull request reads to someone exempt from a ruleset of its base (card
// 237, docs/rulesets.md#exempt): the ruleset isn't there for them. The systems
// keep what all the layers make of it, which is everyone else's answer, so this
// one is worked out by the same rules when it is read.

// baseBranch is a branch of a repository, by the repository's ID.
type baseBranch struct {
	repo int64
	name string
}

// exemption is what prdomain.Evaluated makes of a branch's layers for the viewer.
type exemption struct {
	// some says they are exempt from a layer, or may be.
	some               bool
	evaluated, atLeast []prdomain.Layer
}

// exemptionOf is the viewer's on a branch.
func (e *env) exemptionOf(ctx context.Context, repo orgdb.Repo, branch string) (exemption, error) {
	return kept(&e.exempt, baseBranch{repo.ID, branch}, func() (exemption, error) { return e.readExemption(ctx, repo, branch) })
}

func (e *env) readExemption(ctx context.Context, repo orgdb.Repo, branch string) (exemption, error) {
	var x exemption
	exempts, err := one[bool](ctx, e.db, `SELECT EXISTS (SELECT 1 FROM branch_layers l JOIN ruleset_bypass b ON b.ruleset_id = l.ruleset_id
		WHERE l.repo_id = ? AND l.branch = ? AND b.mode = ?)`, repo.ID, branch, string(prdomain.BypassExempt))
	if err != nil {
		return x, err
	}
	if exempts {
		by, layers, err := e.r.LayersFor(ctx, e.v, repo, branch)
		if err != nil {
			return x, err
		}
		x.evaluated, x.atLeast, _ = prdomain.Evaluated(by, layers)
		x.some = len(x.atLeast) < len(layers)
	}
	return x, nil
}

// viewerState is the merge state for a viewer who is exempt from a layer of the
// base: what the other layers make of the pull request, UNKNOWN where that turns on
// a layer they may be exempt from, and "" for a viewer who isn't, or where no layer
// makes a difference.
func (e *env) viewerState(ctx context.Context, p Pull) (string, error) {
	if known, ok := p.Mergeable(); !known || !ok {
		return "", nil
	}
	if s := p.layersState(); s == MergeStateClean || s == MergeStateUnstable {
		return "", nil // no layer holds it, so fewer don't
	}
	g, err := e.gated(ctx, p)
	if err != nil {
		return "", err
	}
	at, err := e.exemptionOf(ctx, p.Repository, g.base) // for all but the reviews
	if err != nil {
		return "", err
	}
	reviews := at
	if g.base != p.BaseBranch {
		if reviews, err = e.exemptionOf(ctx, p.Repository, p.BaseBranch); err != nil {
			return "", err
		}
	}
	if !at.some && !reviews.some {
		return "", nil
	}
	state, err := e.stateUnder(ctx, p, g, at.evaluated, reviews.evaluated)
	if err != nil {
		return "", err
	}
	least, err := e.stateUnder(ctx, p, g, at.atLeast, reviews.atLeast)
	if state != least {
		state = MergeStateUnknown
	}
	return state, err
}

// gatedPull is what the gate reads of a pull request as a read sees it: before a
// push that is still on its way (lag.go), what was there then.
type gatedPull struct {
	base    string
	commits string // the table
	behind  bool
}

func (e *env) gated(ctx context.Context, p Pull) (gatedPull, error) {
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (gatedPull, error) {
		g := gatedPull{commits: "pull_commits"}
		var pending bool
		err := rows.Scan(&pending, &g.base, &g.behind)
		if pending {
			g.commits = "pull_commits_before"
		}
		return g, err
	}, `SELECT COALESCE(`+lagPending+`, 0), CASE WHEN `+lagPending+` THEN p.before_base_branch ELSE p.base_branch END,
		CASE WHEN `+lagPending+` THEN p.before_base_in_head ELSE p.base_in_head END IS 0 FROM pulls p WHERE p.id = ?`, p.ID)
	if err != nil {
		return gatedPull{}, err
	}
	if len(rows) != 1 {
		return gatedPull{}, fmt.Errorf("%w: pull request %d is gone", ErrInconsistent, p.ID)
	}
	return rows[0], nil
}

// stateUnder is the merge state under these layers, by the rules the checks_gate and
// the reviews systems use for all of them. reviews are those of the base as it is
// now, which only a push on its way makes others than layers.
func (e *env) stateUnder(ctx context.Context, p Pull, g gatedPull, layers, reviews []prdomain.Layer) (string, error) {
	asks := prdomain.AsksOf(layers)
	p.baseLocked, p.behind = asks.Lock || asks.Update, g.behind && asks.Strict
	now, err := one[string](ctx, e.db, `SELECT `+statedb.ReadNow)
	if err != nil {
		return "", err
	}
	reports, err := gateReports(ctx, e.db, p.RepoID, p.HeadSHA, now, nil)
	if err != nil {
		return "", err
	}
	var required []prdomain.GateRequirement
	for _, l := range layers {
		of, err := layerRequires(ctx, e.db, l)
		if err != nil {
			return "", err
		}
		required = append(required, of...)
	}
	p.checksGate = prdomain.Gate(prdomain.RequiredOnce(required), reports).GateKind()
	threads, err := gateThreads(ctx, e.db, p.ID)
	if err != nil {
		return "", err
	}
	p.conversationsOpen = prdomain.ConversationsOpen(asks.Conversations, threads)
	p.signatures = prdomain.SignaturesVerified
	if asks.Signatures {
		shas, err := queryAll(ctx, e.db, statedb.Column[string], `SELECT sha FROM `+g.commits+` WHERE pull_id = ? ORDER BY pos`, p.ID)
		if err != nil {
			return "", err
		}
		if p.signatures, err = signaturesOf(ctx, e.db, p.RepoID, shas); err != nil {
			return "", err
		}
	}
	d, err := e.decisionUnder(ctx, p, reviews)
	p.RequiresReview, p.Decision = d.Asked, d.Value
	return p.layersState(), err
}

// exemptDecision refuses by name the reviewDecision of a pull request, given what
// all the layers make of it, where it would be another without those the viewer is
// exempt from, or may be (R161).
func (e *env) exemptDecision(ctx context.Context, ref PullRef, base, all string) error {
	repo, err := e.repo(ctx, ref.RepoID)
	if err != nil {
		return err
	}
	x, err := e.exemptionOf(ctx, repo, base)
	if err != nil || !x.some {
		return err
	}
	p := Pull{PullRef: ref, Repository: repo, BaseBranch: base}
	for _, layers := range [][]prdomain.Layer{x.evaluated, x.atLeast} {
		d, err := e.decisionUnder(ctx, p, layers)
		if err != nil {
			return err
		}
		if d.Value != all {
			return fmt.Errorf("%w: the review decision someone reads who is, or may be, exempt from one that makes the difference (R161)", prdomain.ErrRulesetUnmodelled)
		}
	}
	return nil
}
