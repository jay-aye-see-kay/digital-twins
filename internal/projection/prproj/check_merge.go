package prproj

import (
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What a merge is held to, by hand or by auto-merge, which waits for it; and the deletion of a
// head branch, which comes after one (docs/domain-pull-requests.md#auto-merge).

// pullIn is a pull request of the repository, or a refusal.
func pullIn(db projection.DB, a orgproj.RepoAccess, number int) (mergingPull, error) {
	all := mergingPulls(db, `r.id = ? AND p.number = ?`, a.ID, number)
	if len(all) == 0 {
		return mergingPull{}, fmt.Errorf("%w: pull request #%d in %s", eventlog.ErrReference, number, a.FullName)
	}
	return all[0], nil
}

// pullPushAccess is pushAccess for a write to a pull request.
func pullPushAccess(db projection.DB, ev eventlog.Event, repo string, number int) (orgproj.RepoAccess, mergingPull, error) {
	a, err := pushAccess(db, ev, repo)
	if err != nil {
		return a, mergingPull{}, err
	}
	pr, err := pullIn(db, a, number)
	return a, pr, err
}

func checkPRMerged(db projection.DB, ev eventlog.Event, p prdomain.PRMerged) error {
	a, pr, err := pullPushAccess(db, ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	if err := p.Valid(); err != nil {
		return err
	}
	if p.Auto {
		// It is the one asked for, by who asked. No API makes one.
		if pr.enabler == "" || pr.state != prdomain.Open {
			return fmt.Errorf("%w: %w: #%d", eventlog.ErrInvalid, prdomain.ErrAutoMergeNone, p.Number)
		}
		if key(ev.Actor) != key(pr.enabler) || !sameMerge(p, pr.auto) {
			return fmt.Errorf("%w: #%d's auto-merge isn't the merge %s asked for", eventlog.ErrInvalid, p.Number, pr.enabler)
		}
		if err := autoMergeable(db, a, pr); err != nil {
			return err
		}
	}
	return checkMergeNow(db, ev, a, pr, p)
}

func sameMerge(p, asked prdomain.PRMerged) bool {
	message := func(m *string) string {
		if m == nil {
			return ""
		}
		return "=" + *m
	}
	return p.Method == asked.Method && p.CommitTitle == asked.CommitTitle && message(p.CommitMessage) == message(asked.CommitMessage) && p.SHA == "" && p.Async == nil
}

// checkMergeNow refuses a merge that can't be made now by who may push to the repository, in
// GitHub's order from the method that the settings allow.
func checkMergeNow(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, pr mergingPull, p prdomain.PRMerged) error {
	layers, err := layersIn(db, a, pr.base)
	if err != nil {
		return err
	}
	by, err := ruleActorIn(db, a)
	if err != nil {
		return err
	}
	if !p.Auto { // which waits for them all, whoever enabled it (R160)
		layers, _, _ = prdomain.Evaluated(by, layers)
	}
	if err := p.MethodRefused(a.Settings, by, layers); err != nil {
		return err
	}
	if pr.state == prdomain.Merged {
		return fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, prdomain.ErrAlreadyMerged, pr.number)
	}
	if err := pr.ready(); err != nil {
		return err
	}
	if err := queueHolds(db, a, pr.base); err != nil {
		return err // a merge would move it
	}
	if p.SHA != "" && p.SHA != pr.headSHA {
		return fmt.Errorf("%w: %w: #%d's head is %s, not %s", eventlog.ErrNotAllowed, prdomain.ErrHeadModified, p.Number, pr.headSHA, p.SHA)
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	base, ok := store.Tip(pr.base)
	if !ok || pr.headSHA == "" {
		return fmt.Errorf("%w: head branch %q in %s", eventlog.ErrReference, pr.head, p.Repo)
	}
	if err := checkMerges(store, base.SHA, pr, p.Method); err != nil {
		return err
	}
	m, err := mergingNow(db, ev, a, pr, by, layers)
	if err != nil {
		return err
	}
	m.Method, m.Auto = p.Method, p.Auto
	if err := m.LayersRefuse(layers); err != nil {
		return err
	}
	in := pr.input(p, prdomain.ActorIdentity(a.By.Login, a.By.ID), ev)
	in.Base = base.SHA
	return checkMerged(db, ev, a, store, pr, in)
}

// checkMerged refuses a merge for the commits that it would make on the base.
func checkMerged(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, store *gitmodel.Store, pr mergingPull, in prdomain.MergeInput) error {
	commits, err := prdomain.PlanMerge(store, in)
	if err != nil {
		return err
	}
	tip := commits[len(commits)-1].SHA
	if err := prdomain.CheckJobRef(ev.Job, store, gitmodel.HeadsPrefix+pr.base, tip, commits...); err != nil {
		return err
	}
	return checkHeadOwners(db, a, store, pr.base, tip, commits...) // the base may be the head of another pull request
}

// ready refuses a pull request that isn't open, or is a draft.
func (pr mergingPull) ready() error {
	if pr.state != prdomain.Open {
		return fmt.Errorf("%w: #%d is %s, not open", eventlog.ErrNotAllowed, pr.number, pr.state)
	}
	if pr.draft {
		return fmt.Errorf("%w: #%d is a draft", eventlog.ErrNotAllowed, pr.number)
	}
	return nil
}

// checkMerges refuses a merge that git can't make, by a rebase after it by any other.
func checkMerges(store *gitmodel.Store, base string, pr mergingPull, method gitmodel.MergeMethod) error {
	if pr.conflicting {
		_, conflicts, err := store.TestMerge(base, pr.headSHA) // which, for its words
		if err != nil {
			return fmt.Errorf("test merge of #%d: %w", pr.number, err)
		}
		return fmt.Errorf("%w: %w: #%d: %s", eventlog.ErrNotAllowed, prdomain.ErrMergeConflicts, pr.number, strings.Join(conflicts, ", "))
	}
	if method != gitmodel.Rebase {
		return nil
	}
	// Not the row's, which says what GitHub shows once the base has moved (testRebase).
	switch can, err := store.TestRebase(base, pr.headSHA); {
	case err != nil:
		return fmt.Errorf("test rebase of #%d: %w", pr.number, err)
	case !can:
		return fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, prdomain.ErrNotRebaseable, pr.number)
	}
	return nil
}

// mergingNow is what the layers of a pull request's base are asked of a merge of it by somebody,
// but for the method and whether it is auto-merge's.
func mergingNow(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, pr mergingPull, by prdomain.RuleActor, layers []prdomain.Layer) (prdomain.Merging, error) {
	ctx := db.Context()
	m := prdomain.Merging{
		Repo: a.FullName, Number: pr.number, Base: pr.base, By: by, Queued: pr.queued, Behind: pr.behind,
		Signatures: prdomain.SignaturesVerified, Decisions: map[prdomain.RuleSource]prdomain.Decision{},
	}
	if len(layers) == 0 {
		return m, nil
	}
	threads, err := gateThreads(ctx, db, pr.id)
	if err != nil {
		return m, err
	}
	m.Unresolved = prdomain.ConversationsOpen(true, threads)
	if m.Signatures, err = pullSignatures(ctx, db, pr.id, a.ID, pr.base, "pull_commits"); err != nil {
		return m, err
	}
	if m.Checks, err = layerChecks(ctx, db, a.ID, layers, pr.headSHA, ts(ev)); err != nil {
		return m, err
	}
	votes, err := votesOf(ctx, db, pr.id)
	if err != nil {
		return m, err
	}
	for _, l := range layers {
		if m.Decisions[l.Source], err = decisionTo(ctx, db, pr.id, a.ID, a.OwnerID, pr.base, votes[pr.id], l); err != nil {
			return m, err
		}
	}
	return m, nil
}

// autoMergeable refuses by name what a merge by hand answers or is refused for,
// and the twin can't say of one GitHub makes: a head branch that is gone (GitHub
// closes the pull request, W24), and, where merging deletes it, one that can't be.
func autoMergeable(db projection.DB, a orgproj.RepoAccess, pr mergingPull) error {
	if !pr.live {
		return prdomain.UnmodelledAutoMerge("a pull request whose head branch is gone")
	}
	why, err := undeletableHead(db, a, pr)
	if err == nil && why != "" {
		err = prdomain.UnmodelledAutoMerge(why)
	}
	return err
}

// deletesHead says that merging the pull request deletes its head branch, as
// pullwrite.MergeDeletion does for a merge by hand.
func deletesHead(s orgdomain.RepoSettings, defaultBranch string, pr mergingPull) bool {
	return s.DeleteBranchOnMerge && !pr.cross && !pr.headDeleted && pr.head != defaultBranch
}

// undeletableHead says why merging the pull request couldn't delete its head branch
// as the repository asks, "" where it could or doesn't have to: a rule keeps it, or
// another open pull request needs it.
func undeletableHead(db projection.DB, a orgproj.RepoAccess, pr mergingPull) (why string, err error) {
	if !deletesHead(a.Settings, a.DefaultBranch, pr) {
		return "", nil
	}
	const where = "where head branches are deleted on merge (delete_branch_on_merge), a pull request whose head branch "
	const based = "is the base of an open pull request that can't be retargeted onto its base (GitHub's automatic_base_change_failed)"
	layers, err := layersIn(db, a, pr.head)
	if err != nil {
		return "", err
	}
	by, err := ruleActorIn(db, a)
	if err != nil {
		return "", err
	}
	if prdomain.RefuseChange(by, layers, prdomain.BranchChange{Kind: prdomain.BranchDeletion}, pr.head, a.FullName) != nil {
		return where + "a rule keeps from deletion", nil //nolint:nilerr // which is an answer
	}
	if db.Has(`SELECT 1 FROM pulls p WHERE `+headPullsOf+` AND NOT p.head_deleted AND p.id <> ?`, a.ID, pr.head, pr.id) {
		return where + "another open pull request also heads", nil
	}
	if checkRetarget(db, a, pr.head, pr.base) != nil {
		return where + based, nil //nolint:nilerr // as above
	}
	// Once merged, the new base has all of this head's commits.
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return "", err
	}
	for _, other := range basedOn(db, a, pr.head) {
		if len(store.Between(pr.headSHA, other.headSHA)) == 0 {
			return where + based, nil
		}
	}
	return "", nil
}

// headPullsOf are the open pull requests p whose head is a branch of a repository, by its ID.
const headPullsOf = `EXISTS (SELECT 1 FROM issues i WHERE i.pull_id = p.id AND i.state = 'open') AND p.head_repo_id = ? AND p.head_branch = ?`

// basedOn are the open pull requests of the repository into a branch.
func basedOn(db projection.DB, a orgproj.RepoAccess, branch string) []mergingPull {
	return mergingPulls(db, `r.id = ? AND p.base_branch = ? AND i.state = 'open'`, a.ID, branch)
}

func checkAutoMergeEnabled(db projection.DB, ev eventlog.Event, p prdomain.AutoMergeEnabled) error {
	a, pr, err := pullPushAccess(db, ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	switch {
	case a.By.Bot:
		return prdomain.UnmodelledAutoMerge("enabling it as an App")
	case !p.Method.Valid():
		return p.Merge().Valid()
	case !a.Settings.AllowAutoMerge:
		return fmt.Errorf("%w: %w: %s", eventlog.ErrNotAllowed, prdomain.ErrAutoMergeOff, p.Repo)
	}
	if err := pr.ready(); err != nil {
		return err
	}
	if pr.enabler != "" {
		return fmt.Errorf("%w: %w: #%d, by %s", eventlog.ErrExists, prdomain.ErrAutoMergeOn, p.Number, pr.enabler)
	}
	layers, err := layersIn(db, a, pr.base)
	if err != nil {
		return err
	}
	if len(layers) == 0 {
		return fmt.Errorf("%w: %w: %q", eventlog.ErrNotAllowed, prdomain.ErrAutoMergeNoRule, pr.base)
	}
	by, err := ruleActorIn(db, a)
	if err != nil {
		return err
	}
	if err := (prdomain.Merging{Number: pr.number, Base: pr.base, By: by}).PushersRefuse(layers); err != nil {
		return err
	}
	if prdomain.ExemptFromMerge(by, layers) {
		return prdomain.UnmodelledAutoMerge(prdomain.AutoMergeExempt)
	}
	switch queue, err := prdomain.QueueOf(layers); {
	case err != nil:
		return err
	case queue != nil:
		return checkWaitsToQueue(db, ev, a, pr, layers, queue.Method)
	}
	if p.Method == gitmodel.MergeCommit && prdomain.AsksOf(layers).LinearHistory {
		return prdomain.UnmodelledAutoMerge("a merge commit where the rule asks for a linear history")
	}
	if err := autoMergeable(db, a, pr); err != nil {
		return err
	}
	return somethingToWaitFor(pr, checkMergeNow(db, ev, a, pr, p.Merge()))
}

// checkWaitsToQueue refuses auto-merge on a branch with a merge queue where there is nothing
// to wait for, or what is waited for wouldn't let the queue take the pull request.
func checkWaitsToQueue(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, pr mergingPull, layers []prdomain.Layer, method gitmodel.MergeMethod) error {
	if pr.queued {
		return prdomain.UnmodelledAutoMerge("enabling it on a pull request in a merge queue (Q82)")
	}
	if err := landable(db, a, pr, layers, method); err != nil {
		return err
	}
	return somethingToWaitFor(pr, readyToQueue(db, ev, a, pr, layers, method))
}

// somethingToWaitFor refuses auto-merge unless what refuses the merge now is something that it
// waits for.
func somethingToWaitFor(pr mergingPull, refused error) error {
	switch {
	case refused == nil:
		return fmt.Errorf("%w: %w: #%d", eventlog.ErrNotAllowed, prdomain.ErrAutoMergeReady, pr.number)
	case !prdomain.CanWait(refused):
		return refused
	}
	return nil
}

func checkAutoMergeDisabled(db projection.DB, ev eventlog.Event, p prdomain.AutoMergeDisabled) error {
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Read)
	if err != nil {
		return err
	}
	pr, err := pullIn(db, a, p.Number)
	switch {
	case err != nil:
		return err
	case pr.author != a.By.ID && !a.Role.AtLeast(orgdomain.Write):
		return fmt.Errorf("%w: %q is neither the author of #%d nor has write, so can't disable its auto-merge", eventlog.ErrNotAllowed, ev.Actor, p.Number)
	case a.By.Bot:
		return prdomain.UnmodelledAutoMerge("disabling it as an App")
	case pr.enabler == "" || pr.state != prdomain.Open:
		return fmt.Errorf("%w: %w: #%d", eventlog.ErrInvalid, prdomain.ErrAutoMergeNone, p.Number)
	}
	return nil
}

// followAutoMerges offers the merges that auto-merge waited for, of the pull requests that nothing
// holds any more, by who enabled each, the first enabled first; where the base has a merge queue,
// the pull request is added to that instead. Who can, and what holds it, is the check's to say,
// asked of the enabler: whoever wrote last doesn't matter.
func followAutoMerges(db projection.DB, offer func(eventlog.Draft) (goOn bool)) {
	// The gate says cheaply of most that they still wait.
	waiting := projection.All(db, scanOne[int64], `SELECT am.pull_id FROM auto_merges am JOIN pulls p ON p.id = am.pull_id JOIN issues i ON i.pull_id = p.id
		WHERE i.state = 'open' AND p.checks_gate IS NOT 'blocked' ORDER BY am.enabled_seq`)
	if len(waiting) == 0 {
		return
	}
	_, now := db.LastWrite()
	for _, id := range waiting {
		pr := mergingPulls(db, `p.id = ?`, id)[0]
		next := eventlog.Draft{Actor: pr.enabler, Payload: pr.auto}
		ev := eventlog.Event{At: now, Actor: pr.enabler}
		var held error
		if db.Has(`SELECT 1 FROM branch_layer_queues WHERE repo_id = ? AND branch = ?`, pr.repoID, pr.base) {
			enqueued := prdomain.PREnqueued{Repo: pr.auto.Repo, Number: pr.number, Auto: true}
			next.Payload, held = enqueued, checkPREnqueued(db, ev, enqueued)
		} else {
			held = checkPRMerged(db, ev, pr.auto)
		}
		if held == nil && !offer(next) {
			return
		}
	}
}

// runLandedHeads is the landed_heads system: after a merge by auto-merge or by a merge queue,
// whose head branch the repository wants deleted, it owes that, by its merger, after the runs that
// the merge starts. A merge by hand has it in the request's own writes (pullwrite.MergeDeletion).
func runLandedHeads(tx projection.Tx, ev eventlog.Event) error {
	var repo string
	var numbers []int
	switch p := ev.Payload.(type) {
	case prdomain.PRMerged:
		if p.Auto {
			repo, numbers = p.Repo, []int{p.Number}
		}
	case prdomain.MergeGroupMerged:
		repo, numbers = p.Repo, p.Numbers
	}
	for _, n := range numbers {
		pr, err := mergingPullBy(tx, `r.full_name_key = ? AND p.number = ?`, key(repo), n)
		if err != nil {
			return err
		}
		var main string
		if tx.Get(`SELECT default_branch FROM repos WHERE id = ?`, []any{pr.repoID}, &main); deletesHead(pr.settings, main, pr) {
			oweDeletion(tx, pr.id)
		}
	}
	return nil
}

func checkHeadRefDeleted(db projection.DB, ev eventlog.Event, p prdomain.HeadRefDeleted) error {
	a, pr, err := pullPushAccess(db, ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	switch {
	case pr.cross:
		return fmt.Errorf("%w: #%d's head is in a fork; deleting it is not modelled", eventlog.ErrInvalid, p.Number)
	case !pr.live:
		return fmt.Errorf("%w: head branch %q of #%d is already gone", eventlog.ErrInvalid, pr.head, p.Number)
	case pr.head == a.DefaultBranch:
		return fmt.Errorf("%w: %q is the default branch", eventlog.ErrNotAllowed, pr.head)
	}
	if err := checkDeletion(db, a, pr.head); err != nil {
		return err
	}
	// The head branch of a merged pull request deleted moves every open
	// pull request based on it onto the merged one's base (card 133c,
	// believed: GitHub's docs, "Managing the automatic deletion of
	// branches"). Of any other pull request's head, what GitHub does to an
	// open pull request based on it (closing it, base_ref_deleted) isn't
	// modelled. A closed or merged pull request based on it keeps the name
	// (believed).
	if pr.state == prdomain.Merged {
		return checkRetarget(db, a, pr.head, pr.base)
	}
	if based := basedOn(db, a, pr.head); len(based) > 0 {
		return fmt.Errorf("%w: %w: branch %q is #%d's base", eventlog.ErrInvalid, prdomain.ErrRefUnmodelled, pr.head, based[0].number)
	}
	return nil
}

// checkRetarget refuses what takes a branch away from under the open pull requests based on it
// if one of them can't move onto another, as GitHub moves them: what it does then
// (automatic_base_change_failed) isn't modelled.
func checkRetarget(db projection.DB, a orgproj.RepoAccess, from, to string) error {
	for _, pr := range basedOn(db, a, from) {
		if pr.queued {
			return prdomain.WhileQueued("a new base", pr.number)
		}
		owners, err := checkNewBase(db, a, pr, to)
		if err == nil && len(owners) > 0 { // whether GitHub asks them, and who does, isn't known (B19)
			err = prdomain.UnmodelledOwners("a retarget that brings in %q, a code owner #%d of %s didn't ask", owners[0].Name, pr.number, a.FullName)
		}
		if err != nil {
			return fmt.Errorf("%w: %w: #%d can't be retargeted from %q to %q (%s)", eventlog.ErrInvalid, prdomain.ErrRefUnmodelled, pr.number, from, to, err.Error())
		}
	}
	return nil
}

// checkNewBase refuses a change of a pull request's base branch, or else says which code owners
// that asks for a review.
//
// 403: a pull request edited asks it too.
func checkNewBase(db projection.DB, a orgproj.RepoAccess, pr mergingPull, to string) ([]prdomain.CodeOwner, error) {
	if pr.state == prdomain.Merged {
		return nil, fmt.Errorf("%w: #%d is merged, so its base can't change", eventlog.ErrNotAllowed, pr.number)
	}
	if err := prdomain.ValidBase(to); err != nil {
		return nil, err
	}
	if to == pr.head && !pr.cross {
		return nil, fmt.Errorf("%w: the base can't be the head %q", eventlog.ErrInvalid, pr.head)
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return nil, err
	}
	base, ok := store.Tip(to)
	if !ok {
		return nil, fmt.Errorf("%w: base branch %q in %s", eventlog.ErrReference, to, a.FullName)
	}
	if pr.state != prdomain.Open {
		return nil, nil
	}
	was, err := layersIn(db, a, pr.base)
	if err != nil {
		return nil, err
	}
	layers, err := layersIn(db, a, to)
	if err != nil {
		return nil, err
	}
	if pr.enabler != "" {
		if !a.Role.AtLeast(orgdomain.Write) {
			// GitHub's docs say it disables auto-merge; the reason it gives isn't
			// known.
			return nil, prdomain.UnmodelledAutoMerge("a new base, by someone without write, for a pull request with it enabled")
		}
		if q, err := prdomain.QueueOf(layers); err != nil || q != nil {
			return nil, prdomain.UnmodelledAutoMerge("moving a pull request that has it enabled onto a branch with a merge queue (Q52)")
		}
	}
	// The head must still have commits the new base doesn't, as opening
	// needs (believed: GitHub's "There are no new commits between" refusal).
	if pr.headSHA == "" {
		return nil, fmt.Errorf("%w: #%d's head branch %q is gone", eventlog.ErrNotAllowed, pr.number, pr.head)
	}
	mergeBase, _ := store.MergeBase(base.SHA, pr.headSHA)
	if len(store.Between(mergeBase, pr.headSHA)) == 0 {
		return nil, fmt.Errorf("%w: no commits between %s and %s", eventlog.ErrInvalid, to, pr.head)
	}
	// Whether a base change dismisses approvals under a rule that dismisses
	// stale ones isn't documented or captured, so the case is refused rather
	// than guessed (card 132).
	if (prdomain.AsksOf(was).DismissStale || prdomain.AsksOf(layers).DismissStale) && db.Has(`SELECT 1 FROM reviews WHERE pull_id = ? AND state = 'approved' AND NOT dismissed`, pr.id) {
		return nil, fmt.Errorf("%w: %w: #%d has an approval a stale-approval rule might dismiss", eventlog.ErrInvalid, prdomain.ErrBaseChangeUnmodelled, pr.number)
	}
	if err := checkNoOpenPull(db, a.ID, to, pr); err != nil || pr.draft {
		return nil, err
	}
	owners, _, err := ownersOf(db.Context(), db, pr.id, to, prdomain.ChangedPaths(store.DiffRange(mergeBase, pr.headSHA)))
	return owners, err
}

// checkNoOpenPull refuses a second open pull request from a head into a base.
func checkNoOpenPull(db projection.DB, repo int64, base string, pr mergingPull) error {
	var number int
	if !db.Get(`SELECT p.number FROM pulls p WHERE `+headPullsOf+` AND p.repo_id = ? AND p.base_branch = ? AND p.id <> ? ORDER BY p.number LIMIT 1`, []any{pr.headRepoID, pr.head, repo, base, pr.id}, &number) {
		return nil
	}
	return fmt.Errorf("%w: pull request #%d from %s into %s is open", eventlog.ErrExists, number, pr.head, base)
}
