package prdb

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// objects is what a repository's branches, rules and pull requests have against a change to it, or
// to its organisation's plan, that orgdb would take.
func objects(db statedb.DB, w write.Write) error {
	switch p := w.Payload.(type) {
	case orgdomain.RepoSettingsChanged:
		return checkSettingsKept(db, w, p)
	case orgdomain.RepoVisibilityChanged:
		if p.Visibility != orgdomain.Private {
			return nil
		}
		a, err := orgdb.InRepo(db, w, p.Repo)
		if err != nil {
			return err
		}
		return checkRulesKept(db, a.Plan, `r.id = ?`, a.ID)
	case orgdomain.OrgPlanSet:
		return checkRulesKept(db, p.Name, `o.kind = 'Organization' AND r.visibility = 'private' AND o.login_key = ?`, key(p.Org))
	}
	return nil
}

// checkSettingsKept refuses a default branch that isn't there (believed: GitHub's 422 on PATCH
// /repos/{owner}/{repo}) or that would strand a merge queue, then settings that no repository
// has, and then those that its auto-merges and rules can't live under. The second is here for
// the order alone, in which a consumer hears of them.
func checkSettingsKept(db statedb.DB, w write.Write, p orgdomain.RepoSettingsChanged) error {
	a, err := orgdb.InRepo(db, w, p.Repo)
	if err != nil {
		return err
	}
	if p.DefaultBranch != nil {
		if err := checkNewDefault(db, a, *p.DefaultBranch); err != nil {
			return err
		}
	}
	to := a.Settings
	p.Change(&to)
	if err := to.Valid(); err != nil {
		return err
	}
	// A merge queue has its own method, so an auto-merge that waits for it may have asked for
	// one that is off already.
	for _, method := range statedb.All(db, statedb.Column[gitmodel.MergeMethod], waitingMethods, a.ID) {
		if !to.AllowAutoMerge || prdomain.MethodAllowed(a.Settings, nil, method) && !prdomain.MethodAllowed(to, nil, method) {
			return fmt.Errorf("%w: %w: %s", write.ErrInvalid, orgdomain.ErrAutoMergeStranded, a.FullName)
		}
	}
	if !to.AllowSquashMerge && !to.AllowRebaseMerge && db.Has(`SELECT 1 FROM branch_rules WHERE repo_id = ?1 AND linear_history UNION ALL SELECT 1 FROM rulesets WHERE repo_id = ?1 AND linear_history`, a.ID) {
		return fmt.Errorf("%w: %w: %s", write.ErrInvalid, orgdomain.ErrLinearHistoryStranded, a.FullName)
	}
	return nil
}

// waitingMethods are the methods of the auto-merges of a repository's open pull requests.
const waitingMethods = `SELECT am.method FROM auto_merges am JOIN issues i ON i.pull_id = am.pull_id WHERE i.repo_id = ? AND i.state = 'open'`

// checkNewDefault refuses a default branch that isn't there, and another one that would strand a
// pull request which is in a merge queue or, with auto-merge enabled, could come to wait beside
// a ruleset's, or that would have two queues.
func checkNewDefault(db statedb.DB, a orgdb.RepoAccess, branch string) error {
	if !db.Has(`SELECT 1 FROM git_branches WHERE repo_id = ? AND name = ?`, a.ID, branch) {
		return fmt.Errorf("%w: %s has no branch %q", write.ErrReference, a.FullName, branch)
	}
	if branch == a.DefaultBranch {
		return nil
	}
	layers, err := layersOf(db.Context(), db, a.ID, branch, branch)
	if err != nil {
		return err
	}
	if _, two := prdomain.QueueOf(layers); two != nil ||
		db.Has(`SELECT 1 FROM merge_queue_entries e JOIN issues i ON i.pull_id = e.pull_id WHERE i.repo_id = ?`, a.ID) ||
		db.Has(`SELECT 1 FROM rulesets WHERE repo_id = ? AND queue_method IS NOT NULL`, a.ID) && db.Has(waitingMethods, a.ID) {
		return fmt.Errorf("%w: %w: %s", write.ErrInvalid, orgdomain.ErrQueueStranded, a.FullName)
	}
	return nil
}

// checkRulesKept refuses a plan without the rules, or the merge queue, that a private
// repository has. of are the repositories, r, of owners, o.
func checkRulesKept(db statedb.DB, plan, of string, arg any) error {
	var repo string
	if !db.Get(`SELECT o.login || '/' || r.name FROM repos r JOIN actors o ON o.id = r.owner_id WHERE `+of+` AND (
			?2 AND (EXISTS (SELECT 1 FROM branch_rules b WHERE b.repo_id = r.id) OR EXISTS (SELECT 1 FROM rulesets s WHERE s.repo_id = r.id))
			OR ?3 AND (EXISTS (SELECT 1 FROM branch_rules b WHERE b.repo_id = r.id AND b.queue_method IS NOT NULL) OR EXISTS (SELECT 1 FROM rulesets s WHERE s.repo_id = r.id AND s.queue_method IS NOT NULL)))
		ORDER BY r.full_name_key LIMIT 1`, []any{arg, !orgdomain.PlanProtectsPrivate(plan), !orgdomain.PlanQueuesPrivate(plan)}, &repo) {
		return nil
	}
	return fmt.Errorf("%w: %w: %s, on plan %q", write.ErrInvalid, orgdomain.ErrRulesStranded, repo, plan)
}
