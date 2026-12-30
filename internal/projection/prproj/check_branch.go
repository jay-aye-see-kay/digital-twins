package prproj

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/codeowners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What every write that moves or makes a branch is held to (docs/domain-branch-protection.md):
// a push, a merge, a ref written over the API.

// repoAccess is a write's actor in a repository where they have at least a role, or the refusal.
func repoAccess(db projection.DB, ev eventlog.Event, repo string, need orgdomain.Permission) (orgproj.RepoAccess, error) {
	a, err := orgproj.InRepo(db, ev, repo)
	if err != nil {
		return a, err
	}
	return a, a.Require(need)
}

// pushAccess is repoAccess for a write that moves or deletes a branch: write, which an App
// needs as contents (docs/domain-branch-protection.md#an-app-that-merges). Its role won't do:
// administration raises that too.
func pushAccess(db projection.DB, ev eventlog.Event, repo string) (orgproj.RepoAccess, error) {
	a, err := orgproj.InRepo(db, ev, repo)
	if err != nil {
		return a, err
	}
	if a.Role.AtLeast(orgdomain.Read) {
		if err := a.RequireGrant(db, permContents); err != nil {
			return a, err
		}
	}
	return a, a.Require(orgdomain.Write)
}

// ruleActorIn is the writer as the rules of the repository see them.
func ruleActorIn(db projection.DB, a orgproj.RepoAccess) (prdomain.RuleActor, error) {
	return ruleActorOf(db.Context(), db, a.By.Login, a.Role, a.OwnerID)
}

// layersIn is what holds a branch of the repository (layersOf).
func layersIn(db projection.DB, a orgproj.RepoAccess, branch string) ([]prdomain.Layer, error) {
	return layersOf(db.Context(), db, a.ID, a.DefaultBranch, branch)
}

// checkMove refuses a move of a branch to a commit, or its making there, that isn't the
// writer's to make. store is the repository's as it is, with the commit, or made are those that
// the write would make.
func checkMove(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, store *gitmodel.Store, branch, tip string, made ...*gitmodel.Commit) error {
	if err := prdomain.CheckJobRef(ev.Job, store, gitmodel.HeadsPrefix+branch, tip, made...); err != nil {
		return err
	}
	if err := checkUpdate(db, ev, a, store, branch, tip, made...); err != nil {
		return err
	}
	return checkHeadOwners(db, a, store, branch, tip, made...)
}

// checkUpdate is checkMove for what the branch's layers say.
func checkUpdate(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, store *gitmodel.Store, branch, tip string, made ...*gitmodel.Commit) error {
	if err := queueHolds(db, a, branch); err != nil {
		return err
	}
	layers, err := layersIn(db, a, branch)
	if err != nil || len(layers) == 0 {
		return err
	}
	old, there := store.Tip(branch)
	if !there {
		return checkCreation(db, ev, a, store, branch, tip, made...)
	}
	by, err := ruleActorIn(db, a)
	if err != nil {
		return err
	}
	c := prdomain.BranchChange{Kind: prdomain.BranchUpdate, Pulls: map[string]int{}}
	if c.Checks, err = layerChecks(db.Context(), db, a.ID, layers, tip, ts(ev)); err != nil {
		return err
	}
	for _, p := range projection.All(db, func(r *sql.Rows) (p pulledHead, err error) { return p, r.Scan(&p.sha, &p.number) },
		`SELECT head_sha, min(number) FROM pulls WHERE repo_id = ? AND base_branch = ? AND `+pullIsOpen+` GROUP BY head_sha`, a.ID, branch) {
		c.Pulls[p.sha] = p.number
	}
	return prdomain.RefuseChange(by, prdomain.SyncedLayers(ev.Payload, layers), c.Brings(prdomain.WithPlanned(store, made), old.SHA, tip), branch, a.FullName)
}

type pulledHead struct {
	sha    string
	number int
}

// checkCreation refuses the making of a branch at a commit that a layer of its name keeps the
// writer from making, by whatever write makes it. A commit the write itself makes has no reports.
func checkCreation(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, store *gitmodel.Store, branch, tip string, made ...*gitmodel.Commit) error {
	if err := prdomain.QueueBranchRefused(branch); err != nil {
		return err
	}
	layers, err := layersIn(db, a, branch)
	if err != nil {
		return err
	}
	by, err := ruleActorIn(db, a)
	if err != nil {
		return err
	}
	c := prdomain.BranchChange{Kind: prdomain.BranchCreation}
	if c.Checks, err = layerChecks(db.Context(), db, a.ID, layers, tip, ts(ev)); err != nil {
		return err
	}
	if prdomain.AsksOf(layers).Signatures {
		c = c.Starts(prdomain.WithPlanned(store, made), tip, tipsAsked(db, ev, a.ID, store))
	}
	return prdomain.RefuseChange(by, layers, c, branch, a.FullName)
}

// tipsAsked are the tips of the repository's branches, whose store this is, before the write
// that the event is of. A write of several refs (prdomain.RefsTogether) is an event for each, one
// after another, but one write to GitHub, which looks at the repository as it was before it
// (inferred, R130): a new branch's or tag's commits are new in whatever order the client named the
// refs.
func tipsAsked(db projection.DB, ev eventlog.Event, repo int64, store *gitmodel.Store) []string {
	var first int64
	if write, _, ok := refsWrite(ev); ok && db.Get(`SELECT first_seq FROM refs_writes WHERE repo_id = ? AND write = ? AND to_come > 0`, []any{repo, write}, &first) {
		return projection.All(db, scanOne[string], `SELECT IIF(seq >= ?2, was_sha, sha) AS tip FROM ref_moves WHERE repo_id = ?1 AND name GLOB 'refs/heads/*' AND tip IS NOT NULL`, repo, first)
	}
	branches := store.Branches()
	out := make([]string, 0, len(branches))
	for _, b := range branches {
		if c, ok := store.Tip(b); ok {
			out = append(out, c.SHA)
		}
	}
	return out
}

// queueHolds refuses an update of a branch that is a merge queue's own, or the head of a queued
// pull request, one of the repository itself first.
func queueHolds(db projection.DB, a orgproj.RepoAccess, branch string) error {
	if err := prdomain.QueueBranchRefused(branch); err != nil {
		return err
	}
	var number int
	var fork bool
	if !db.Get(`SELECT p.number, p.repo_id <> ?1 FROM pulls p JOIN merge_queue_entries q ON q.pull_id = p.id
		WHERE p.head_repo_id = ?1 AND p.head_branch = ?2 ORDER BY p.repo_id <> ?1, p.repo_id LIMIT 1`, []any{a.ID, branch}, &number, &fork) {
		return nil
	}
	return prdomain.HeadQueued(number, fork)
}

// queueHoldsDeletion is queueHolds for a branch deleted or renamed, which no source has GitHub's
// answer to.
func queueHoldsDeletion(db projection.DB, a orgproj.RepoAccess, branch, what string) error {
	if err := prdomain.QueueBranchRefused(branch); err != nil {
		return err
	}
	var number int
	var head bool
	if !db.Get(`SELECT p.number, p.head_repo_id IS ?1 AND p.head_branch = ?2 AS head FROM pulls p JOIN merge_queue_entries q ON q.pull_id = p.id
		WHERE p.head_repo_id = ?1 AND p.head_branch = ?2 OR p.repo_id = ?1 AND p.base_branch = ?2 ORDER BY head DESC, p.repo_id <> ?1, p.repo_id, q.seq LIMIT 1`, []any{a.ID, branch}, &number, &head) {
		return nil
	}
	if head {
		return prdomain.WhileQueued(what+" its head", number)
	}
	return prdomain.WhileQueued(what+" its base", number)
}

// checkDeletion refuses the deletion of a branch whose layers don't allow it.
func checkDeletion(db projection.DB, a orgproj.RepoAccess, branch string) error {
	if err := queueHoldsDeletion(db, a, branch, "deleting"); err != nil {
		return err
	}
	layers, err := layersIn(db, a, branch)
	if err != nil {
		return err
	}
	by, err := ruleActorIn(db, a)
	if err != nil {
		return err
	}
	return prdomain.RefuseChange(by, layers, prdomain.BranchChange{Kind: prdomain.BranchDeletion}, branch, a.FullName)
}

// checkRuleQueue is prdomain.QueueFits for the merge queue that a protection rule gives the branch
// it names, nil for none. was is the one the rule gave that branch until now.
func checkRuleQueue(db projection.DB, a orgproj.RepoAccess, branch string, now, was *prdomain.MergeQueueRule) error {
	layers, err := layersIn(db, a, branch)
	if err != nil {
		return err
	}
	entries := db.Has(`SELECT 1 FROM merge_queue_entries q JOIN pulls p ON p.id = q.pull_id WHERE p.repo_id = ? AND p.base_branch = ?`, a.ID, branch)
	return prdomain.QueueFits(branch, layers, now, was, isProtection, awaitsAutoMerge(db, a, branch), entries)
}

func isProtection(s prdomain.RuleSource) bool { return s.Kind == prdomain.SourceProtection }

// awaitsAutoMerge says that a pull request into the branch has auto-merge enabled.
func awaitsAutoMerge(db projection.DB, a orgproj.RepoAccess, branch string) bool {
	return db.Has(`SELECT 1 FROM pulls JOIN auto_merges am ON am.pull_id = pulls.id WHERE repo_id = ? AND base_branch = ? AND `+pullIsOpen, a.ID, branch)
}

// noQueueForAutoMerge refuses by name to bring a pull request that has auto-merge enabled to a
// branch with these layers if one has a merge queue. One enabled there is added to the queue;
// whether one enabled before is too isn't known.
func noQueueForAutoMerge(layers []prdomain.Layer) error {
	if q, err := prdomain.QueueOf(layers); err != nil || q != nil {
		return prdomain.UnmodelledAutoMerge("moving a pull request that has it enabled onto a branch with a merge queue (Q52)")
	}
	return nil
}

// checkHeadOwners refuses a move of a branch that is the head of a pull request where whom it
// asks to review isn't known (ownersOf).
func checkHeadOwners(db projection.DB, a orgproj.RepoAccess, store *gitmodel.Store, branch, tip string, made ...*gitmodel.Commit) error {
	type head struct {
		pull, repo int64
		base       string
	}
	places := codeowners.Paths()
	heads := projection.All(db, func(r *sql.Rows) (h head, err error) { return h, r.Scan(&h.pull, &h.repo, &h.base) },
		`SELECT p.id, p.repo_id, p.base_branch FROM pulls p JOIN git_branches b ON b.repo_id = p.repo_id AND b.name = p.base_branch
		WHERE p.head_repo_id = ? AND p.head_branch = ? AND NOT p.is_draft AND NOT p.head_deleted AND EXISTS (SELECT 1 FROM issues i WHERE i.pull_id = p.id AND i.state = 'open')
			AND EXISTS (SELECT 1 FROM git_files f WHERE f.repo_id = p.repo_id AND f.sha = b.tip_sha AND f.path IN (?, ?, ?))
		ORDER BY p.repo_id, p.number`, a.ID, branch, places[0], places[1], places[2])
	store = prdomain.WithPlanned(store, made)
	for _, h := range heads {
		in := store
		if h.repo != a.ID { // a fork's branch, into the upstream repository
			var err error
			if in, err = loadStore(db.Context(), db, h.repo); err != nil {
				return err
			}
			in.Fetch(store, tip)
		}
		base, _ := in.Tip(h.base)
		mergeBase, _ := in.MergeBase(base.SHA, tip)
		if _, _, err := ownersOf(db.Context(), db, h.pull, "", prdomain.ChangedPaths(in.DiffRange(mergeBase, tip))); err != nil {
			return err
		}
	}
	return nil
}

// maintains says that somebody may push to a branch of a fork as a maintainer: an open pull
// request has it as its head and allows maintainers to modify it, and they have write on its base
// (believed, from GitHub's docs on allowing changes to a pull request branch created from a fork).
func maintains(db projection.DB, a orgproj.RepoAccess, branch string) bool {
	return db.Has(`SELECT 1 FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repo_permissions r ON r.repo_id = p.repo_id AND r.actor_id = ?
		WHERE p.head_repo_id = ? AND p.head_branch = ? AND p.repo_id <> p.head_repo_id AND p.maintainer_can_modify AND i.state = 'open' AND r.rank >= ?`,
		a.By.ID, a.ID, branch, orgdomain.Write.Rank())
}

// checkCommitsPushed: the writer has write, or maintains the pull request whose head it is; the
// push is one that git takes (prdomain.CommitsPushed.Lands), and that the branch's rules let them
// make; and GitHub has set the repository up.
func checkCommitsPushed(db projection.DB, ev eventlog.Event, p prdomain.CommitsPushed) error {
	a, err := orgproj.InRepo(db, ev, p.Repo)
	if err != nil {
		return err
	}
	need := orgdomain.Write
	if !a.Role.AtLeast(need) && maintains(db, a, p.Branch) {
		need = orgdomain.Read
	}
	if err := a.Require(need); err != nil {
		return err
	}
	if err := p.Valid(); err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	empty := store.Empty()
	tip, made, err := p.Lands(store, prdomain.ActorIdentity(ev.Actor, a.By.ID), ev.At)
	if err != nil {
		return err
	}
	if err := checkMove(db, ev, a, store, p.Branch, tip, made...); err != nil {
		return err
	}
	return prdomain.CheckPushTime(a.RepoInfo, p.Repo, p.Branch, ev.At, empty)
}

// checkRefCreated, checkRefUpdated and checkRefDeleted are what git's own push is held to, and a
// ref written over the API.
func checkRefCreated(db projection.DB, ev eventlog.Event, p prdomain.RefCreated) error {
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	if store, err = p.Lands(store); err != nil {
		return err
	}
	if err := prdomain.CheckJobRef(ev.Job, store, p.Ref, p.SHA); err != nil {
		return err
	}
	branch, ok := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix)
	if !ok {
		return checkTag(db, ev, a, store, p.Ref, "", p.SHA)
	}
	if err := checkCreation(db, ev, a, store, branch, p.SHA); err != nil {
		return err
	}
	return checkNoPullOf(db, a, branch)
}

// checkNoPullOf refuses a branch made or deleted directly that a pull request names: what GitHub
// does to that then (a head_ref_restored event, closing it) isn't modelled.
func checkNoPullOf(db projection.DB, a orgproj.RepoAccess, branch string) error {
	if db.Has(`SELECT 1 FROM pulls WHERE head_repo_id = ? AND head_branch = ?`, a.ID, branch) {
		return fmt.Errorf("%w: %w: branch %q heads a pull request", eventlog.ErrInvalid, prdomain.ErrRefUnmodelled, branch)
	}
	var number int
	if db.Get(`SELECT number FROM pulls WHERE repo_id = ? AND base_branch = ? ORDER BY number LIMIT 1`, []any{a.ID, branch}, &number) {
		return fmt.Errorf("%w: %w: branch %q is #%d's base", eventlog.ErrInvalid, prdomain.ErrRefUnmodelled, branch, number)
	}
	return nil
}

func checkRefUpdated(db projection.DB, ev eventlog.Event, p prdomain.RefUpdated) error {
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	store, old, err := p.Lands(store)
	if err != nil {
		return err
	}
	if branch, ok := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix); ok {
		return checkMove(db, ev, a, store, branch, p.SHA)
	}
	if err := prdomain.CheckJobRef(ev.Job, store, p.Ref, p.SHA); err != nil {
		return err
	}
	return checkTag(db, ev, a, store, p.Ref, old, p.SHA)
}

func checkRefDeleted(db projection.DB, ev eventlog.Event, p prdomain.RefDeleted) error {
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Write)
	if err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	old, err := p.Goes(store)
	if err != nil {
		return err
	}
	branch, ok := strings.CutPrefix(p.Ref, gitmodel.HeadsPrefix)
	if !ok {
		if tag := strings.TrimPrefix(p.Ref, gitmodel.TagsPrefix); db.Has(`SELECT 1 FROM releases WHERE repo_id = ? AND tag_name = ? AND NOT draft`, a.ID, tag) && tag != p.Ref {
			// What GitHub makes of the release then no page says.
			return fmt.Errorf("%w: %w: deleting the tag %q, which a published release is of", eventlog.ErrInvalid, prdomain.ErrReleaseUnmodelled, tag)
		}
		return checkTag(db, ev, a, store, p.Ref, old, "")
	}
	if branch == a.DefaultBranch {
		return fmt.Errorf("%w: %w: deleting the default branch %q", eventlog.ErrInvalid, prdomain.ErrRefUnmodelled, branch)
	}
	// Before what a deletion would do to a pull request: a branch that can't be deleted does
	// nothing to one.
	if err := checkDeletion(db, a, branch); err != nil {
		return err
	}
	return checkNoPullOf(db, a, branch)
}

// checkTag refuses the making, the move or the deletion of a tag that a ruleset keeps the writer
// from. from and to are prdomain.TagChange's, and store has the objects that the write brings. Any
// other ref is nobody's to hold.
func checkTag(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, store *gitmodel.Store, ref, from, to string) error {
	if !strings.HasPrefix(ref, gitmodel.TagsPrefix) {
		return nil
	}
	layers, err := rulesetLayers(db.Context(), db, a.ID, a.DefaultBranch, ref)
	if err != nil || len(layers) == 0 {
		return err
	}
	by, err := ruleActorIn(db, a)
	if err != nil {
		return err
	}
	return prdomain.RefuseChange(by, layers, prdomain.TagChange(store, from, to, tipsAsked(db, ev, a.ID, store)), ref, a.FullName)
}
