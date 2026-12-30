package prproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Card 145: the checks merge gate. The gate system works out, in the tick,
// what the checks the base branch's layers require (branch_layer_checks) say of
// each open pull request's head: pulls.checks_gate is "blocked" (a
// required context hasn't passed), "unstable" (a report the rule doesn't
// require isn't passing) or NULL, by prdomain.Gate, the rule the domain's
// merge check reads too. The test merge (mergeable.go) keeps
// pulls.base_in_head, whether the head contains the base's tip. The gate
// combines that with the rule's strictness as pulls.checks_behind. A closed
// pull request keeps both verdicts. Pull.MergeState reads them behind
// mergeable's delay like every merge state. Every rule is believed
// (docs/domain-checks.md C7).
//
// Card 170: beside it, pulls.conversations_open is whether the base's rule
// holds a merge for a review thread left unresolved, by
// prdomain.ConversationsOpen, kept the same way.
//
// Card 174: and pulls.base_locked is whether that rule locks the base, or a
// ruleset lets nobody update it (card 228), and
// pulls.signatures what the pull request's commits are to it, by
// prdomain.SignaturesOf ("" where it asks for none).
//
// Whether a stale run (prdomain.CheckRunStaleAfter) is read as stale
// doesn't change the kind: an incomplete run and a stale one both don't
// pass (prdomain.RunGateState), so a value worked out in the tick holds as
// the clock moves on. The refusal's words, which do differ, are read at the
// merge.

// gateFeature is cards 145's, 170's and 174's: what the checks_gate system keeps on a
// pull request.
func gateFeature() feature {
	return feature{Name: "checks gate", Tables: gateTables()}
}

// gateTables are the pulls columns the gate keeps, with their before_
// columns for the push lag (lag.go).
func gateTables() []string {
	return []string{
		`ALTER TABLE pulls ADD COLUMN checks_gate TEXT CHECK (checks_gate IN ('blocked', 'unstable'))`,
		`ALTER TABLE pulls ADD COLUMN base_in_head INTEGER`,
		`ALTER TABLE pulls ADD COLUMN checks_behind INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE pulls ADD COLUMN before_checks_gate TEXT`,
		`ALTER TABLE pulls ADD COLUMN before_checks_behind INTEGER`,
		`ALTER TABLE pulls ADD COLUMN before_base_in_head INTEGER`,
		`ALTER TABLE pulls ADD COLUMN before_base_branch TEXT`,
		`ALTER TABLE pulls ADD COLUMN conversations_open INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE pulls ADD COLUMN before_conversations_open INTEGER`,
		`ALTER TABLE pulls ADD COLUMN base_locked INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE pulls ADD COLUMN before_base_locked INTEGER`,
		`ALTER TABLE pulls ADD COLUMN signatures TEXT NOT NULL DEFAULT '' CHECK (signatures IN ('', 'unsigned', 'unverifiable'))`,
		`ALTER TABLE pulls ADD COLUMN before_signatures TEXT`,
	}
}

// gateScope is the repository an event can change the gate in, and whether this one does, of
// the types that the event type table (typetable) has the gate run after: a status or
// a run on a commit, or its deletion or re-run, a branch's rule, a ruleset, another default branch, a
// branch moved or renamed, a pull request opened, reopened, retargeted or merged
// (whose merge moves its base), and a review thread published, resolved,
// unresolved or deleted (a pending review's count for nothing until it is
// submitted). The gate is worked out again for the open pull requests of the
// repository and those whose head is in it, or those of them that gatePullsOf
// says it can have changed.
func gateScope(ev eventlog.Event) (string, bool) {
	switch p := ev.Payload.(type) {
	case prdomain.StatusPosted:
		return p.Repo, true
	case prdomain.CheckRunCreated:
		return p.Repo, true
	case prdomain.CheckRunUpdated:
		return p.Repo, true
	case prdomain.WorkflowRunRequested: // whose jobs are to come, and an older run's count no more
		return p.Repo, true
	case prdomain.WorkflowRunRerequested:
		return p.Repo, true
	case prdomain.WorkflowRunDeleted:
		return p.Repo, true
	case prdomain.BranchRenamed:
		return p.Repo, true
	case prdomain.PROpened:
		return p.Repo, true
	case prdomain.PRReopened:
		return p.Repo, true
	case prdomain.PREdited:
		return p.Repo, p.Base != nil
	case prdomain.PRMerged:
		return p.Repo, true
	case prdomain.MergeGroupMerged:
		return p.Repo, true
	case prdomain.HeadRefDeleted:
		return p.Repo, true
	case prdomain.ReviewSubmitted:
		return p.Repo, true
	case prdomain.ReviewCommentDeleted:
		return p.Repo, true
	case prdomain.ReviewThreadResolved:
		return p.Repo, true
	case prdomain.ReviewThreadUnresolved:
		return p.Repo, true
	}
	if repo, _, ok := prdomain.MovedBranchOf(ev.Payload); repo != "" {
		return repo, ok // of a tag there is no branch
	}
	return layerScope(ev)
}

// layerScope is gateScope for what changes a branch's layers alone.
func layerScope(ev eventlog.Event) (string, bool) {
	switch p := ev.Payload.(type) {
	case prdomain.BranchProtectionRuleCreated:
		return p.Repo, true
	case prdomain.BranchProtectionRuleEdited:
		return p.Repo, true
	case prdomain.BranchProtectionRuleDeleted:
		return p.Repo, true
	case prdomain.RepositoryRulesetCreated:
		return p.Repo, true
	case prdomain.RepositoryRulesetEdited:
		return p.Repo, true
	case prdomain.RepositoryRulesetDeleted:
		return p.Repo, true
	case orgdomain.RepoSettingsChanged: // a ruleset may be the default branch's
		return p.Repo, p.DefaultBranch != nil
	}
	return "", false
}

// gateIn are the pull requests whose gate an event can change, if there are any.
func gateIn(ctx context.Context, tx projection.Tx, ev eventlog.Event) (in gatePulls, ok bool, err error) {
	if everywhere(ctx) {
		return gatePulls{where: `TRUE`}, true, nil
	}
	repo, ok := gateScope(ev)
	if repo == "" {
		return in, false, fmt.Errorf("%w: the event type table has the gate run after %s, and gateScope doesn't say in which repository", ErrPayload, ev.Type())
	}
	if !ok {
		return in, false, nil
	}
	repoID, err := repoIDOf(ctx, tx, repo)
	if err != nil {
		return in, false, err
	}
	in, err = gatePullsOf(ctx, tx, ev, repoID)
	return in, true, err
}

// runChecksGate is the gate system: for each open pull request in the
// event's scope, the gate on its head, and while a push is on its way to it
// (lag.go) the gate on the older test merge's head and base. Rule edits and
// reports can still change either verdict without moving the test merges.
func runChecksGate(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	in, ok, err := gateIn(ctx, tx, ev)
	if err != nil || !ok {
		return err
	}
	type openPull struct {
		id, repoID                   int64
		base                         string
		head, beforeHead, beforeBase sql.NullString
	}
	now := ts(ev)
	pulls, err := queryAll(ctx, tx, func(r *sql.Rows) (openPull, error) {
		var x openPull
		return x, scanErr(r.Scan(&x.id, &x.repoID, &x.base, &x.head, &x.beforeHead, &x.beforeBase))
	}, `SELECT id, repo_id, base_branch, head_sha, CASE WHEN before_visible_at > ?1 THEN before_head_sha END, before_base_branch FROM pulls
		WHERE `+pullIsOpen+` AND `+in.where+` ORDER BY id`, append([]any{now}, in.args...)...)
	if err != nil {
		return err
	}
	for _, p := range pulls {
		if !p.head.Valid {
			return fmt.Errorf("%w: pull request %d has no head commit", projection.ErrFault, p.id)
		}
		is, err := ruleVerdicts(ctx, tx, p.id, p.repoID, p.base, p.head.String, "pull_commits", now)
		if err != nil {
			return err
		}
		if err := execOne(ctx, tx, `UPDATE pulls SET checks_gate = ?, conversations_open = ?, signatures = ?, base_locked = `+
			lockRule("pulls", "base_branch")+`, checks_behind = base_in_head IS 0 AND `+
			strictChecksRule("pulls", "base_branch")+` WHERE id = ?`, append(is, p.id)...); err != nil {
			return err
		}
		if !p.beforeHead.Valid {
			continue
		}
		if !p.beforeBase.Valid {
			return fmt.Errorf("%w: pull request %d has no base branch before its pending push", projection.ErrFault, p.id)
		}
		if is, err = ruleVerdicts(ctx, tx, p.id, p.repoID, p.beforeBase.String, p.beforeHead.String, "pull_commits_before", now); err != nil {
			return err
		}
		if err := execOne(ctx, tx, `UPDATE pulls SET before_checks_gate = ?, before_conversations_open = ?, before_signatures = ?, before_base_locked = `+
			lockRule("pulls", "before_base_branch")+`, before_checks_behind = before_base_in_head IS 0 AND `+
			strictChecksRule("pulls", "before_base_branch")+` WHERE id = ?`, append(is, p.id)...); err != nil {
			return err
		}
	}
	return nil
}

// ruleVerdicts are what the rule of a base branch makes of a pull request with
// this head and the commits in this table, as its columns hold them: the checks
// gate, whether a conversation holds it, and its commits' signatures.
func ruleVerdicts(ctx context.Context, tx projection.Tx, pullID, repoID int64, base, head, commits, now string) ([]any, error) {
	g, err := gateOf(ctx, tx, repoID, base, head, now)
	if err != nil {
		return nil, err
	}
	open, err := conversationsOpen(ctx, tx, pullID, repoID, base)
	if err != nil {
		return nil, err
	}
	signatures, err := pullSignatures(ctx, tx, pullID, repoID, base, commits)
	return []any{null(g.GateKind()), b2i(open), string(signatures)}, err
}

// strictChecksRule is the strictness of the layers on a pulls row's base,
// with the table alias and the current or before base column named by the caller.
func strictChecksRule(alias, branchCol string) string {
	return `EXISTS (SELECT 1 FROM branch_asks ba WHERE ba.repo_id = ` + alias + `.repo_id AND ba.branch = ` + alias + `.` + branchCol + ` AND ba.strict = 1)`
}

// lockRule is whether a layer on a pulls row's base locks it, or lets nobody
// update it, as strictChecksRule.
func lockRule(alias, branchCol string) string {
	return `EXISTS (SELECT 1 FROM branch_asks ba WHERE ba.repo_id = ` + alias + `.repo_id AND ba.branch = ` + alias + `.` + branchCol + ` AND (ba.lock = 1 OR ba.updates = 1))`
}

// pullSignatures is what a pull request's commits, in table, are to a base
// branch's rule (prdomain.SignaturesOf), verified where it asks for no
// signatures.
func pullSignatures(ctx context.Context, q projection.Querier, pullID, repoID int64, branch, table string) (prdomain.Signatures, error) {
	shas, err := queryAll(ctx, q, func(rows *sql.Rows) (string, error) {
		var sha string
		return sha, scanErr(rows.Scan(&sha))
	}, `SELECT c.sha FROM `+table+` c JOIN branch_asks ba ON ba.repo_id = ? AND ba.branch = ? AND ba.signatures = 1 WHERE c.pull_id = ? ORDER BY c.pos`, repoID, branch, pullID)
	if err != nil || len(shas) == 0 {
		return prdomain.SignaturesVerified, err
	}
	return signaturesOf(ctx, q, repoID, shas)
}

func signaturesOf(ctx context.Context, q projection.Querier, repoID int64, shas []string) (prdomain.Signatures, error) {
	store, err := loadStore(ctx, q, repoID)
	if err != nil {
		return "", err
	}
	return prdomain.SignaturesOf(store, shas), nil
}

// PullSignatures is what the commits of a pull request the viewer can see are,
// now, to a base branch's rule that asks for verified signatures.
func (r *Reader) PullSignatures(ctx context.Context, v Viewer, p Pull) (prdomain.Signatures, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return "", err
	}
	if _, err := e.repo(ctx, p.RepoID); err != nil {
		return "", err
	}
	return pullSignatures(ctx, e.db, p.ID, p.RepoID, p.BaseBranch, "pull_commits")
}

// conversationsOpen is whether the rule of a branch holds a merge of a pull
// request into it for its review threads as they are now
// (prdomain.ConversationsOpen).
func conversationsOpen(ctx context.Context, q projection.Querier, pullID, repoID int64, branch string) (bool, error) {
	required, err := queryAll(ctx, q, func(rows *sql.Rows) (bool, error) {
		var on bool
		return on, scanErr(rows.Scan(&on))
	}, `SELECT conversations FROM branch_asks WHERE repo_id = ? AND branch = ?`, repoID, branch)
	if err != nil {
		return false, err
	}
	threads, err := gateThreads(ctx, q, pullID)
	if err != nil {
		return false, err
	}
	return prdomain.ConversationsOpen(slices.Contains(required, true), threads), nil
}

// gateThreads are a pull request's review threads, for the gate.
func gateThreads(ctx context.Context, q projection.Querier, pullID int64) ([]prdomain.GateThread, error) {
	return queryAll(ctx, q, func(rows *sql.Rows) (prdomain.GateThread, error) {
		var x prdomain.GateThread
		return x, scanErr(rows.Scan(&x.Resolved, &x.Pending))
	}, `SELECT t.is_resolved, r.state = '`+pendingState+`' FROM review_threads t JOIN review_comments c ON c.id = t.id JOIN reviews r ON r.id = c.review_id
		WHERE t.pull_id = ? ORDER BY t.id`, pullID)
}

// ConversationsOpen says whether the base branch's rule holds a merge of a
// pull request the viewer can see, now, for a review thread left unresolved,
// to whoever doesn't get past it (prdomain.WhoPasses).
func (r *Reader) ConversationsOpen(ctx context.Context, v Viewer, p Pull) (bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return false, err
	}
	if _, err := e.repo(ctx, p.RepoID); err != nil {
		return false, err
	}
	return conversationsOpen(ctx, e.db, p.ID, p.RepoID, p.BaseBranch)
}

// gateOf is the gate on a commit of a repository under a branch's layers, as
// read at now (a run left incomplete until then reads stale): the layers'
// required contexts, each context's latest status and each suite's latest
// run of each name, as the rollup takes them (read_rollup.go).
func gateOf(ctx context.Context, q projection.Querier, repoID int64, branch, sha, now string) (prdomain.ChecksGate, error) {
	required, err := gateRequired(ctx, q, repoID, branch)
	if err != nil {
		return prdomain.ChecksGate{}, err
	}
	reports, err := gateReports(ctx, q, repoID, sha, now)
	if err != nil {
		return prdomain.ChecksGate{}, err
	}
	return prdomain.Gate(required, reports), nil
}

// gateRequired are the contexts that a branch's layers require, each once.
func gateRequired(ctx context.Context, q projection.Querier, repoID int64, branch string) ([]prdomain.GateRequirement, error) {
	required, err := queryAll(ctx, q, func(rows *sql.Rows) (prdomain.GateRequirement, error) {
		var x prdomain.GateRequirement
		err := rows.Scan(&x.Context, &x.App)
		x.App = strings.ToLower(x.App)
		return x, scanErr(err)
	}, `SELECT c.context, COALESCE(a.slug, '') FROM branch_layer_checks c LEFT JOIN apps a ON a.id = c.app_id
		WHERE c.repo_id = ? AND c.branch = ? ORDER BY c.ruleset_id, c.rule_id, c.position`, repoID, branch)
	return prdomain.RequiredOnce(required), err
}

// gateReports are what has been reported on a commit, for the gate.
func gateReports(ctx context.Context, q projection.Querier, repoID int64, sha, now string) ([]prdomain.GateReport, error) {
	reports, err := gateStatuses(ctx, q, repoID, sha)
	if err != nil {
		return nil, err
	}
	runs, err := gateRuns(ctx, q, repoID, sha, now)
	return append(reports, runs...), err
}

// gateReports is the same with the workflow runs that couldn't be started on the commit
// (prdomain.WithMissing), as the domain has it. A tick can't: the domain says which those are
// after it. So what a tick kept of the gate is asked again where one is missing (missingGate).
func (e *env) gateReports(ctx context.Context, repoID int64, sha, now string) ([]prdomain.GateReport, error) {
	reports, err := gateReports(ctx, e.db, repoID, sha, now)
	if err != nil {
		return nil, err
	}
	missing, err := e.missingOn(ctx, repoID, sha)
	return prdomain.WithMissing(reports, missing), err
}

// missingGate is the gate on a commit where a run is missing. ok is false where none is.
func (e *env) missingGate(ctx context.Context, repoID int64, branch, sha string) (g prdomain.ChecksGate, ok bool, err error) {
	missing, err := e.missingOn(ctx, repoID, sha)
	if err != nil || len(missing) == 0 {
		return g, false, err
	}
	now, err := one[string](ctx, e.db, `SELECT `+projection.ReadNow)
	if err != nil {
		return g, false, err
	}
	required, err := gateRequired(ctx, e.db, repoID, branch)
	if err != nil {
		return g, false, err
	}
	reports, err := gateReports(ctx, e.db, repoID, sha, now)
	return prdomain.Gate(required, prdomain.WithMissing(reports, missing)), true, err
}

// gateStatuses are each context's latest status on a commit, for the gate.
func gateStatuses(ctx context.Context, q projection.Querier, repoID int64, sha string) ([]prdomain.GateReport, error) {
	type status struct {
		context, state, kind, login string
	}
	statuses, err := queryAll(ctx, q, func(rows *sql.Rows) (status, error) {
		var x status
		return x, scanErr(rows.Scan(&x.context, &x.state, &x.kind, &x.login))
	}, `SELECT s.context, s.state, a.kind, a.login FROM commit_statuses s JOIN actors a ON a.id = s.creator_id
		WHERE s.repo_id = ? AND s.sha = ? ORDER BY s.id DESC`, repoID, sha)
	if err != nil {
		return nil, err
	}
	var reports []prdomain.GateReport
	seen := map[string]bool{}
	for _, s := range statuses {
		k := strings.ToLower(s.context)
		if seen[k] {
			continue
		}
		seen[k] = true
		r := prdomain.GateReport{Context: s.context, State: prdomain.StatusGateState(prdomain.StatusState(s.state))}
		if s.kind == "Bot" {
			r.App = strings.ToLower(strings.TrimSuffix(s.login, orgdomain.BotSuffix))
		}
		reports = append(reports, r)
	}
	return reports, nil
}

// gateRuns are each suite's latest run of each name on a commit, as read
// at now, for the gate, and whether it is of a workflow run that has a newer one of its
// workflow beside it, or its job is run again (GateReport.Older). A job and a check run that
// a job made can share a name, and both are read.
func gateRuns(ctx context.Context, q projection.Querier, repoID int64, sha, now string) ([]prdomain.GateReport, error) {
	type run struct {
		id, suite          int64
		name, status, slug string
		conclusion         sql.NullString
		job, older         bool
		workflow           string // of what is in a workflow run's suite
	}
	events, err := json.Marshal(prdomain.EventsOfChecks())
	if err != nil {
		return nil, fmt.Errorf("events of checks: %w", err)
	}
	runs, err := queryAll(ctx, q, func(rows *sql.Rows) (run, error) {
		var x run
		return x, scanErr(rows.Scan(&x.id, &x.suite, &x.name, &x.status, &x.conclusion, &x.slug, &x.job, &x.older, &x.workflow))
	}, `SELECT c.id, c.suite_id, c.name,
			CASE WHEN c.status != 'completed' AND c.stale_at <= ?1 THEN 'completed' ELSE c.status END,
			CASE WHEN c.status != 'completed' AND c.stale_at <= ?1 THEN 'stale' ELSE c.conclusion END,
			a.slug,
			c.job IS NOT NULL,
			c.replaced = 1 OR c.suite_id NOT IN (SELECT max(s.id) FROM check_suites s JOIN workflow_runs wr ON wr.suite_id = s.id
				WHERE s.repo_id = ?2 AND s.head_sha = ?3 AND wr.event IN (SELECT value FROM json_each(?4)) GROUP BY wr.workflow_id),
			COALESCE((SELECT w.path FROM workflow_runs wr JOIN workflows w ON w.id = wr.workflow_id WHERE wr.suite_id = c.suite_id), '')
		FROM check_runs c JOIN apps a ON a.id = c.app_id WHERE c.repo_id = ?2 AND c.head_sha = ?3 AND c.superseded = 0 ORDER BY c.id DESC`, now, repoID, sha, string(events))
	if err != nil {
		return nil, err
	}
	type key struct {
		suite int64
		name  string
		job   bool
	}
	latest := map[key]bool{}
	var reports []prdomain.GateReport
	for _, x := range runs {
		k := key{x.suite, x.name, x.job}
		if latest[k] {
			continue
		}
		latest[k] = true
		reports = append(reports, prdomain.GateReport{
			Context: x.name, Run: true, App: strings.ToLower(x.slug),
			State: prdomain.RunGateState(prdomain.CheckStatus(x.status), prdomain.CheckConclusion(x.conclusion.String)), Older: x.workflow != "" && x.older, Workflow: x.workflow, Suite: x.suite, ID: x.id,
		})
	}
	return reports, nil
}

// layerChecks are what each layer's required checks make of a commit now, as the
// domain's layerChecks.
func (e *env) layerChecks(ctx context.Context, repoID int64, layers []prdomain.Layer, sha string) (map[prdomain.RuleSource]prdomain.ChecksGate, error) {
	now, err := one[string](ctx, e.db, `SELECT `+projection.ReadNow)
	if err != nil {
		return nil, err
	}
	reports, err := e.gateReports(ctx, repoID, sha, now)
	if err != nil {
		return nil, err
	}
	out := map[prdomain.RuleSource]prdomain.ChecksGate{}
	for _, l := range layers {
		required, err := e.layerRequires(ctx, l)
		if err != nil {
			return nil, err
		}
		out[l.Source] = prdomain.Gate(required, reports)
	}
	return out, nil
}

// layerRequires are the contexts a layer requires, for the gate.
func (e *env) layerRequires(ctx context.Context, l prdomain.Layer) ([]prdomain.GateRequirement, error) {
	if l.Rule.Checks == nil {
		return nil, nil
	}
	required := make([]prdomain.GateRequirement, len(l.Rule.Checks.Required))
	for i, x := range l.Rule.Checks.Required {
		required[i].Context = x.Context
		if x.AppID == nil {
			continue
		}
		var err error
		if required[i].App, err = one[string](ctx, e.db, `SELECT lower(slug) FROM apps WHERE id = ?`, *x.AppID); err != nil {
			return nil, err
		}
	}
	return required, nil
}

// MergeChecks is what a merge of a pull request meets of the checks its base
// branch's layers require now, as the domain's merge check does
// (prdomain.PRMerged): on its head as the domain has it, not the one a push
// still on its way leaves showing, and with a run left incomplete too long read
// stale.
type MergeChecks struct {
	// Gates is each layer's required checks.
	Gates map[prdomain.RuleSource]prdomain.ChecksGate
	// Behind says the head doesn't have the base's tip, which only a strict
	// layer minds.
	Behind bool
}

// MergeChecks reads it for these layers and a pull request the viewer can see.
func (r *Reader) MergeChecks(ctx context.Context, v Viewer, p Pull, layers []prdomain.Layer) (MergeChecks, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return MergeChecks{}, err
	}
	if _, err := e.repo(ctx, p.RepoID); err != nil {
		return MergeChecks{}, err
	}
	var (
		head   sql.NullString
		inHead sql.NullInt64
	)
	if err := e.db.QueryRowContext(ctx, `SELECT head_sha, base_in_head FROM pulls WHERE id = ?`, p.ID).Scan(&head, &inHead); err != nil {
		return MergeChecks{}, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	if !head.Valid {
		return MergeChecks{}, fmt.Errorf("%w: pull request %d has no head commit", ErrInconsistent, p.ID)
	}
	r.NoteMissing(ctx, e.repos[p.RepoID], head.String)
	gates, err := e.layerChecks(ctx, p.RepoID, layers, head.String)
	return MergeChecks{Gates: gates, Behind: inHead.Valid && inHead.Int64 == 0}, err
}
