package prproj

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Who may write a repository's branch protection rules and its rulesets, and what each may say
// (docs/domain-branch-protection.md#causes, docs/rulesets.md#the-ruleset). A ruleset asks what
// a rule does, and says a refusal by name as its own (prdomain.AsRuleset).

// ruleAccess is a write's actor in a repository whose rules it may change: an admin, where the
// plan has protected branches.
func ruleAccess(db projection.DB, ev eventlog.Event, repo string) (orgproj.RepoAccess, error) {
	a, err := repoAccess(db, ev, repo, orgdomain.Admin)
	if err != nil {
		return a, err
	}
	return a, prdomain.CheckPlan(a.RepoInfo)
}

func checkRuleCreated(db projection.DB, ev eventlog.Event, p prdomain.BranchProtectionRuleCreated) error {
	a, err := ruleAccess(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if err := checkNewPattern(db, a, p.Pattern); err != nil {
		return err
	}
	if err := checkRule(db, a, p.Rule, 0); err != nil {
		return err
	}
	return checkRuleQueue(db, a, p.Pattern, p.Rule.MergeQueue, nil)
}

func checkRuleEdited(db projection.DB, ev eventlog.Event, p prdomain.BranchProtectionRuleEdited) error {
	a, was, err := ruleIn(db, ev, p.Repo, p.Pattern)
	if err != nil {
		return err
	}
	if p.NewPattern != "" {
		if err := checkNewPattern(db, a, p.NewPattern); err != nil {
			return err
		}
	}
	if err := checkRule(db, a, p.Rule, was.ID); err != nil {
		return err
	}
	if p.NewPattern != "" { // the queue it had was another branch's
		return checkRuleQueue(db, a, p.NewPattern, p.Rule.MergeQueue, nil)
	}
	return checkRuleQueue(db, a, p.Pattern, p.Rule.MergeQueue, was.Rule.MergeQueue)
}

func checkRuleDeleted(db projection.DB, ev eventlog.Event, p prdomain.BranchProtectionRuleDeleted) error {
	_, _, err := ruleIn(db, ev, p.Repo, p.Pattern)
	return err
}

// ruleIn is ruleAccess and the repository's rule with exactly this pattern, or a refusal. Case
// counts (B2).
func ruleIn(db projection.DB, ev eventlog.Event, repo, pattern string) (orgproj.RepoAccess, Protection, error) {
	a, err := ruleAccess(db, ev, repo)
	if err != nil {
		return a, Protection{}, err
	}
	was, ok, err := protectionOf(db.Context(), db, a.ID, `branch_rules WHERE repo_id = ? AND pattern = ?`, pattern)
	if err == nil && !ok {
		err = fmt.Errorf("%w: a rule for %q in %s", eventlog.ErrReference, pattern, a.FullName)
	}
	return a, was, err
}

// checkNewPattern refuses a pattern that no branch's name could match, or that a rule has.
func checkNewPattern(db projection.DB, a orgproj.RepoAccess, pattern string) error {
	if err := prdomain.ValidPattern(pattern); err != nil {
		return err
	}
	if db.Has(`SELECT 1 FROM branch_rules WHERE repo_id = ? AND pattern = ?`, a.ID, pattern) {
		return fmt.Errorf("%w: a rule for %q in %s", eventlog.ErrExists, pattern, a.FullName)
	}
	return nil
}

// checkRule refuses a rule's settings where what it names isn't there, or may not be named. The
// twin builds every setting, so none is refused for itself. was is the rule it changes, 0 for a
// new one.
func checkRule(db projection.DB, a orgproj.RepoAccess, r prdomain.ProtectionRule, was int64) error {
	if n := orZero(r.Reviews).Approvals; n < 0 || n > prdomain.MaxRequiredApprovals {
		return fmt.Errorf("%w: required approving reviews %d (want 0 to %d)", eventlog.ErrInvalid, n, prdomain.MaxRequiredApprovals)
	}
	if err := checkRequired(db, orZero(r.Checks).Required); err != nil {
		return err
	}
	for _, l := range r.ActorLists() {
		if l.Who == nil {
			continue
		}
		if !a.OwnerIsOrg {
			return prdomain.UnmodelledRule("%s on %s, which isn't an organisation's", l.Name, a.FullName)
		}
		who, err := listedBy(db, a, l.Name, *l.Who)
		if err != nil {
			return err
		}
		if l.Name != prdomain.ListPushers && l.Name != prdomain.ListDismissers {
			continue
		}
		had := projection.All(db, scanOne[int64], `SELECT COALESCE(actor_id, team_id) FROM branch_rule_actors WHERE rule_id = ? AND list = ?`, was, l.Name)
		if err := checkListed(db, a, l.Name, who, had); err != nil {
			return err
		}
	}
	if r.MergeQueue != nil {
		if err := r.MergeQueue.Valid(a.RepoInfo); err != nil {
			return err
		}
	}
	if r.LinearHistory && !allowsLinear(a.Settings) {
		return prdomain.UnmodelledRule("linear_history where %s allows neither squash nor rebase merges", a.FullName) // B3
	}
	return nil
}

// allowsLinear says the repository allows a merge method that makes no merge commit, which a
// rule for a linear history needs.
func allowsLinear(s orgdomain.RepoSettings) bool { return s.AllowSquashMerge || s.AllowRebaseMerge }

func checkRequired(db projection.DB, required []prdomain.RequiredCheck) error {
	if len(required) > prdomain.MaxRequiredChecks {
		return prdomain.UnmodelledRule("%d required checks (the twin allows %d)", len(required), prdomain.MaxRequiredChecks)
	}
	seen := map[string]bool{}
	for _, c := range required {
		if strings.TrimSpace(c.Context) == "" || utf8.RuneCountInString(c.Context) > prdomain.MaxRequiredContext {
			return fmt.Errorf("%w: required check context %q", eventlog.ErrInvalid, c.Context)
		}
		if c.AppID != nil && !db.Has(`SELECT 1 FROM apps WHERE id = ?`, *c.AppID) {
			return fmt.Errorf("%w: App %d", eventlog.ErrReference, *c.AppID)
		}
		if seen[c.Context] {
			return prdomain.UnmodelledRule("context %q required twice", c.Context)
		}
		seen[c.Context] = true
	}
	return nil
}

// listed is somebody whom a rule or a ruleset names.
type listed struct {
	prdomain.BypassActor // one of a user, a team and an App

	kind, name string
	id         int64
}

// listedBy are who a list names, users, then teams, then Apps, refusing one who isn't there and
// one named twice.
func listedBy(db projection.DB, a orgproj.RepoAccess, list string, who prdomain.ActorList) ([]listed, error) {
	out := make([]listed, 0, len(who.Users)+len(who.Teams)+len(who.Apps))
	for _, name := range who.Users {
		out = append(out, listed{prdomain.BypassActor{User: name}, "user", name, 0})
	}
	for _, slug := range who.Teams {
		out = append(out, listed{prdomain.BypassActor{Team: slug}, "team", slug, 0})
	}
	for _, slug := range who.Apps {
		out = append(out, listed{prdomain.BypassActor{App: slug}, "App", slug, 0})
	}
	for i, x := range out {
		id := cmp.Or(namedIDs(db, a.Owner, x.BypassActor))
		if id == nil {
			return nil, fmt.Errorf("%s: %w: %s %q", list, eventlog.ErrReference, x.kind, x.name)
		}
		if slices.ContainsFunc(out[:i], func(other listed) bool { return other.id == *id }) {
			return nil, fmt.Errorf("%s: %w", list, prdomain.UnmodelledRule("%s %q listed twice", x.kind, x.name))
		}
		out[i].id = *id
	}
	return out, nil
}

// checkListed refuses by name a list of who may push that GitHub wouldn't
// take: too long, or naming someone new who can't write to the repository. Only
// "users, teams, or installed GitHub Apps with write access" can be let push
// ("About protected branches"), and what GitHub answers to another, or whether
// it leaves them out, isn't documented (B31). Someone listed who has lost write
// since stays (inferred), and still can't push. The list of who may dismiss
// reviews is held to the same, as dismissing one takes write: the description
// says nothing of someone without it (B52). had are who was on it.
func checkListed(db projection.DB, a orgproj.RepoAccess, list string, who []listed, had []int64) error {
	if len(who) > prdomain.MaxPushers {
		return prdomain.UnmodelledRule("%s naming %d users, teams and Apps (GitHub allows %d)", list, len(who), prdomain.MaxPushers)
	}
	for _, x := range who {
		if !slices.Contains(had, x.id) && !x.writes(db, a) {
			return prdomain.UnmodelledRule("%s naming %s %q, who can't write to %s", list, x.kind, x.name, a.FullName)
		}
	}
	return nil
}

// writes says that the one listed may write to the repository: an App by its contents, and a team
// by what it, or one above it, was given.
func (x listed) writes(db projection.DB, a orgproj.RepoAccess) bool {
	switch {
	case x.App != "":
		a.By = orgproj.Writer{ID: x.id, Bot: true}
		return orgdomain.LevelRank(a.Grant(db, permContents)) >= orgdomain.LevelRank("write")
	case x.Team != "":
		return slices.ContainsFunc(projection.All(db, scanOne[orgdomain.Permission], `WITH RECURSIVE up (id) AS (
				SELECT ?1 UNION SELECT t.parent_id FROM teams t JOIN up ON t.id = up.id WHERE t.parent_id IS NOT NULL
			) SELECT permission FROM team_repos WHERE repo_id = ?2 AND team_id IN (SELECT id FROM up)`, x.id, a.ID),
			func(p orgdomain.Permission) bool { return p.AtLeast(orgdomain.Write) })
	}
	return db.Has(`SELECT 1 FROM repo_permissions WHERE actor_id = ? AND repo_id = ? AND rank >= ?`, x.id, a.ID, orgdomain.Write.Rank())
}

// checkRuleQueue refuses the merge queue that a protection rule gives the branch its pattern
// names, nil for none: a pattern that could name several has none. was is the queue the rule gave
// that branch until now.
func checkRuleQueue(db projection.DB, a orgproj.RepoAccess, pattern string, now, was *prdomain.MergeQueueRule) error {
	if now == nil {
		return nil
	}
	if err := prdomain.ValidQueuePattern(pattern); err != nil {
		return err
	}
	// The one rule of the branch is this one, whichever it was.
	return checkQueue(db, a, pattern, now, was, func(s prdomain.RuleSource) bool { return s.Kind == prdomain.SourceProtection })
}

// checkQueue is prdomain.QueueFits of the branch as it is.
func checkQueue(db projection.DB, a orgproj.RepoAccess, branch string, now, was *prdomain.MergeQueueRule, mine func(prdomain.RuleSource) bool) error {
	layers, err := layersIn(db, a, branch)
	if err != nil {
		return err
	}
	awaited := db.Has(`SELECT 1 FROM auto_merges am JOIN pulls p ON p.id = am.pull_id JOIN issues i ON i.pull_id = p.id WHERE p.repo_id = ? AND p.base_branch = ? AND i.state = 'open'`, a.ID, branch)
	entries := db.Has(`SELECT 1 FROM merge_queue_entries e JOIN pulls p ON p.id = e.pull_id WHERE p.repo_id = ? AND p.base_branch = ?`, a.ID, branch)
	return prdomain.QueueFits(branch, layers, now, was, mine, awaited, entries)
}

func checkRulesetCreated(db projection.DB, ev eventlog.Event, p prdomain.RepositoryRulesetCreated) error {
	a, err := rulesetAccess(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if err := checkRuleset(db, a, p.Ruleset, Ruleset{}); err != nil {
		return err
	}
	var has int
	if db.Get(`SELECT count(*) FROM rulesets WHERE repo_id = ?`, []any{a.ID}, &has); has >= prdomain.MaxRulesets {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, prdomain.ErrTooManyRulesets, a.FullName)
	}
	return nil
}

func checkRulesetEdited(db projection.DB, ev eventlog.Event, p prdomain.RepositoryRulesetEdited) error {
	a, was, err := rulesetIn(db, ev, p.Repo, p.ID)
	if err != nil {
		return err
	}
	return checkRuleset(db, a, p.Ruleset, was)
}

func checkRulesetDeleted(db projection.DB, ev eventlog.Event, p prdomain.RepositoryRulesetDeleted) error {
	_, _, err := rulesetIn(db, ev, p.Repo, p.ID)
	return err
}

// rulesetAccess is ruleAccess for a ruleset: the same role and the same plans.
func rulesetAccess(db projection.DB, ev eventlog.Event, repo string) (orgproj.RepoAccess, error) {
	a, err := ruleAccess(db, ev, repo)
	return a, prdomain.AsRuleset(err)
}

// rulesetIn is rulesetAccess and the repository's ruleset with the ID, or a refusal.
func rulesetIn(db projection.DB, ev eventlog.Event, repo string, id int64) (orgproj.RepoAccess, Ruleset, error) {
	a, err := rulesetAccess(db, ev, repo)
	if err != nil {
		return a, Ruleset{}, err
	}
	all, err := rulesetsOf(db.Context(), db, `repo_id = ? AND id = ?`, a.ID, id)
	if err != nil {
		return a, Ruleset{}, err
	}
	if len(all) == 0 {
		return a, Ruleset{}, fmt.Errorf("%w: ruleset %d in %s", eventlog.ErrReference, id, a.FullName)
	}
	return a, all[0], nil
}

// checkRuleset refuses a ruleset as it is to stand: what it says, a name that another has, and
// what the twin doesn't model. was is the one it changes, zero for a new one.
func checkRuleset(db projection.DB, a orgproj.RepoAccess, r prdomain.Ruleset, was Ruleset) error {
	if err := r.Valid(); err != nil {
		return err
	}
	if err := checkRulesetRules(db, a, r.Rules, was.ID); err != nil {
		return err
	}
	if err := r.ValidQueue(a.RepoInfo); err != nil {
		return err
	}
	if err := checkBypass(db, a, r.Bypass, was); err != nil {
		return err
	}
	for _, name := range projection.All(db, scanOne[string], `SELECT name FROM rulesets WHERE repo_id = ? AND id <> ? ORDER BY id`, a.ID, was.ID) {
		switch {
		case key(name) != key(r.Name):
		case name == r.Name:
			return fmt.Errorf("%w: a ruleset called %q in %s", eventlog.ErrExists, r.Name, a.FullName)
		default:
			return prdomain.UnmodelledRuleset("the names %q and %q, which differ only in case (R21)", name, r.Name)
		}
	}
	r = r.Kept()
	if err := r.Refused(); err != nil {
		return err
	}
	return checkRulesetQueues(db, a, r, was)
}

func checkRulesetRules(db projection.DB, a orgproj.RepoAccess, r prdomain.RulesetRules, was int64) error {
	pull := orZero(r.PullRequest)
	if err := pull.Valid(); err != nil {
		return err
	}
	if may := pull.Reviews.Dismissers; may != nil {
		if !a.OwnerIsOrg {
			return prdomain.UnmodelledRuleset("who may dismiss reviews of %s, which isn't an organisation's (R5)", a.FullName)
		}
		who, err := listedBy(db, a, prdomain.ListDismissers, *may)
		if err == nil {
			had := projection.All(db, scanOne[int64], `SELECT COALESCE(actor_id, team_id) FROM ruleset_dismissers WHERE ruleset_id = ?`, was)
			err = checkListed(db, a, prdomain.ListDismissers, who, had)
		}
		if err != nil {
			return prdomain.AsRuleset(err)
		}
	}
	if err := checkRequired(db, orZero(r.Checks).Required); err != nil {
		return prdomain.AsRuleset(err)
	}
	if r.LinearHistory && !allowsLinear(a.Settings) {
		return prdomain.UnmodelledRuleset("required_linear_history where %s allows neither squash nor rebase merges (R20)", a.FullName)
	}
	return nil
}

// checkRulesetQueues is checkQueue for each branch a ruleset names. A queue's condition names each
// of its branches, for a wildcard is refused.
func checkRulesetQueues(db projection.DB, a orgproj.RepoAccess, r prdomain.Ruleset, was Ruleset) error {
	queue := func(set prdomain.Ruleset, branch string) *prdomain.MergeQueueRule {
		if !set.Holds(a.DefaultBranch, gitmodel.HeadsPrefix+branch) {
			return nil
		}
		return set.Rules.MergeQueue
	}
	mine := func(s prdomain.RuleSource) bool { return s.Kind == prdomain.SourceRuleset && s.ID == was.ID }
	for _, name := range r.Include {
		branch := strings.TrimPrefix(name, gitmodel.HeadsPrefix)
		if name == prdomain.RefDefaultBranch {
			branch = a.DefaultBranch
		}
		now := queue(r, branch)
		if now == nil {
			continue
		}
		if err := checkQueue(db, a, branch, now, queue(was.Says, branch), mine); err != nil {
			return prdomain.AsRuleset(err)
		}
	}
	return nil
}

// bypasser is who a bypass actor is, whatever they are called: one field set.
type bypasser struct {
	role                  orgdomain.Permission
	id                    int64
	orgAdmins, deployKeys bool
}

// checkBypass refuses who a ruleset lets past where one isn't there, can't be listed, or is listed
// twice. Someone already on it stays whatever they have lost since, as on a protection rule's
// lists (inferred).
func checkBypass(db projection.DB, a orgproj.RepoAccess, actors []prdomain.BypassActor, was Ruleset) error {
	had, seen := map[bypasser]bool{}, map[bypasser]bool{}
	for i, b := range was.Says.Bypass {
		had[bypasser{b.Role, was.BypassIDs[i], b.OrgAdmins, b.DeployKeys}] = true
	}
	for _, b := range actors {
		if err := b.Valid(); err != nil {
			return err
		}
		who := bypasser{b.Role, 0, b.OrgAdmins, b.DeployKeys}
		if name := b.Team + b.App + b.User; name != "" { // one of them
			id := cmp.Or(namedIDs(db, a.Owner, b))
			if id == nil {
				return fmt.Errorf("%w: bypass actor %q", eventlog.ErrReference, name)
			}
			who.id = *id
		}
		if seen[who] {
			return prdomain.UnmodelledRuleset("the same bypass actor twice (R5)")
		}
		if seen[who] = true; had[who] {
			continue
		}
		if err := mayBypass(db, a, b, who.id); err != nil {
			return err
		}
	}
	return nil
}

// mayBypass refuses someone GitHub wouldn't list, by name where its answer
// isn't known (R5).
func mayBypass(db projection.DB, a orgproj.RepoAccess, b prdomain.BypassActor, id int64) error {
	switch {
	case b.Role != "" && b.Role != orgdomain.Admin && b.Role != orgdomain.Maintain && b.Role != orgdomain.Write:
		return prdomain.UnmodelledRuleset("the role %q as a bypass actor (R5)", b.Role)
	case b.OrgAdmins && !a.OwnerIsOrg:
		return prdomain.UnmodelledRuleset("organisation owners as bypass actors of %s, which isn't an organisation's (R5)", a.FullName)
	case b.Team != "" && !db.Has(`SELECT 1 FROM teams WHERE id = ? AND privacy = ?`, id, string(orgdomain.TeamClosed)):
		return prdomain.UnmodelledRuleset("the secret team %q as a bypass actor (R5)", b.Team)
	case b.App != "" && !db.Has(`SELECT 1 FROM installations WHERE app_id = ? AND org_id = ?`, id, a.OwnerID):
		return fmt.Errorf("%w: %w: %q on %s", eventlog.ErrInvalid, prdomain.ErrBypassAppNotInstalled, b.App, a.Owner)
	case b.User != "" && !db.Has(`SELECT 1 FROM repo_permissions WHERE actor_id = ? AND repo_id = ? AND granted <> 'none'`, id, a.ID):
		return prdomain.UnmodelledRuleset("the user %q, who has been given nothing on %s, as a bypass actor (R5)", b.User, a.FullName)
	}
	return nil
}
