package prproj

import (
	"cmp"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Who may do what to a pull request itself, and when: opening it, editing it, closing it and
// opening it again, a draft, and whom it asks for a review. A merge is check_merge.go's, and a
// review check_review.go's.

// pullIn is a pull request of the repository, or a refusal.
func pullIn(db projection.DB, a orgproj.RepoAccess, number int) (mergingPull, error) {
	all := mergingPulls(db, `r.id = ? AND p.number = ?`, a.ID, number)
	if len(all) == 0 {
		return mergingPull{}, fmt.Errorf("%w: pull request #%d in %s", eventlog.ErrReference, number, a.FullName)
	}
	return all[0], nil
}

// pullAccess is repoAccess for a write to a pull request.
func pullAccess(db projection.DB, ev eventlog.Event, repo string, number int, need orgdomain.Permission) (orgproj.RepoAccess, mergingPull, error) {
	a, err := repoAccess(db, ev, repo, need)
	if err != nil {
		return a, mergingPull{}, err
	}
	pr, err := pullIn(db, a, number)
	return a, pr, err
}

// changedPull is pullAccess for what its author may do to it, and who has write.
func changedPull(db projection.DB, ev eventlog.Event, repo string, number int, what string) (orgproj.RepoAccess, mergingPull, error) {
	a, pr, err := pullAccess(db, ev, repo, number, orgdomain.Read)
	if err == nil {
		err = authorOrWrite(a, pr.author, number, what)
	}
	return a, pr, err
}

func checkPROpened(db projection.DB, ev eventlog.Event, p prdomain.PROpened) error {
	need := orgdomain.Write // believed: write, because the head is in the repository
	if p.Cross() {
		need = orgdomain.Read
	}
	a, err := repoAccess(db, ev, p.Repo, need)
	if err != nil {
		return err
	}
	if err := p.Valid(); err != nil {
		return err
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	if _, ok := store.Tip(p.Base); !ok {
		return fmt.Errorf("%w: base branch %q in %s", eventlog.ErrReference, p.Base, p.Repo)
	}
	from := a
	if p.Cross() {
		if from, err = forkHead(db, ev, a, p); err != nil {
			return err
		}
	} else if p.MaintainerCanModify {
		return fmt.Errorf("%w: maintainer_can_modify is for a head in a fork", eventlog.ErrInvalid)
	}
	pr := mergingPull{repoID: a.ID, author: a.By.ID, draft: p.Draft, base: p.Base, head: p.Head}
	pr.headRepoID.Int64, pr.headRepoID.Valid = from.ID, true
	pr, mergeBase, err := atHead(db, store, pr, cmp.Or(p.HeadRepo, p.Repo))
	if err != nil {
		return err
	}
	_, err = opens(db, store, pr, mergeBase)
	return err
}

// forkHead refuses a head in a fork that isn't there, or that the actor can't read, as GitHub
// does; one outside the base's fork network; and maintainer_can_modify, but of a user's fork.
func forkHead(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, p prdomain.PROpened) (orgproj.RepoAccess, error) {
	if _, _, err := orgdomain.SplitRepo(p.HeadRepo); err != nil {
		return a, fmt.Errorf("head repository: %w", err)
	}
	fork, err := orgproj.InRepo(db, ev, p.HeadRepo)
	switch {
	case err != nil || !fork.Role.AtLeast(orgdomain.Read):
		return a, fmt.Errorf("%w: head repository %q", eventlog.ErrReference, p.HeadRepo)
	case !db.Has(`SELECT 1 FROM repos f JOIN repos b ON b.network_id = f.network_id WHERE f.id = ? AND b.id = ?`, fork.ID, a.ID):
		return a, fmt.Errorf("%w: %s is not in %s's fork network", eventlog.ErrInvalid, p.HeadRepo, p.Repo)
	case p.MaintainerCanModify && fork.OwnerIsOrg:
		return a, fmt.Errorf("%w: maintainer_can_modify is not for a fork an organisation owns", eventlog.ErrInvalid)
	}
	return fork, nil
}

// atHead is the pull request at its head branch as that is now, whose commits it brings into store,
// its base's, and from where it differs from the base (mergeBaseOf). in names the head's
// repository.
func atHead(db projection.DB, store *gitmodel.Store, pr mergingPull, in string) (at mergingPull, mergeBase string, err error) {
	from := store
	if pr.headRepoID.Int64 != pr.repoID {
		if from, err = loadStore(db.Context(), db, pr.headRepoID.Int64); err != nil {
			return pr, "", err
		}
	}
	head, ok := from.Tip(pr.head)
	if !ok {
		return pr, "", fmt.Errorf("%w: head branch %q in %s", eventlog.ErrReference, pr.head, in)
	}
	store.Fetch(from, head.SHA)
	pr.headSHA = head.SHA
	mergeBase, err = mergeBaseOf(store, pr, pr.base)
	return pr, mergeBase, err
}

// mergeBaseOf is where a pull request's commits start, on a base, or a refusal if it has none that
// the base hasn't.
func mergeBaseOf(store *gitmodel.Store, pr mergingPull, base string) (string, error) {
	tip, _ := store.Tip(base)
	mergeBase, _ := store.MergeBase(tip.SHA, pr.headSHA)
	if len(store.Between(mergeBase, pr.headSHA)) == 0 {
		return "", fmt.Errorf("%w: no commits between %s and %s", eventlog.ErrInvalid, base, pr.head)
	}
	return mergeBase, nil
}

// opens refuses a pull request that is about to be open into its base where another is from the
// same head, or else says which code owners that asks for a review.
func opens(db projection.DB, store *gitmodel.Store, pr mergingPull, mergeBase string) ([]prdomain.CodeOwner, error) {
	var other int
	if db.Get(`SELECT p.number FROM pulls p WHERE `+headPullsOf+` AND p.repo_id = ? AND p.base_branch = ? AND p.id <> ?`, []any{pr.headRepoID, pr.head, pr.repoID, pr.base, pr.id}, &other) {
		return nil, fmt.Errorf("%w: pull request #%d from %s into %s is open", eventlog.ErrExists, other, pr.head, pr.base)
	}
	if pr.draft {
		return nil, nil
	}
	return ownersOf(db, pr, prdomain.ChangedPaths(store.DiffRange(mergeBase, pr.headSHA)))
}

func checkPREdited(db projection.DB, ev eventlog.Event, p prdomain.PREdited) error {
	a, pr, err := changedPull(db, ev, p.Repo, p.Number, "edit it")
	switch {
	case err != nil:
		return err
	case p.Title == nil && p.Body == nil && p.Base == nil:
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	case p.Title != nil && *p.Title == "":
		return fmt.Errorf("%w: a pull request needs a title", eventlog.ErrInvalid)
	case p.Base == nil:
		return nil
	case pr.queued:
		return prdomain.WhileQueued("a new base", p.Number)
	}
	_, err = checkNewBase(db, a, pr, *p.Base)
	return err
}

// checkNewBase refuses a change of a pull request's base branch, or else says which code owners
// that asks for a review.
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
	if _, ok := store.Tip(to); !ok {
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
		if err := noQueueForAutoMerge(layers); err != nil {
			return nil, err
		}
	}
	// The head must still have commits the new base doesn't, as opening
	// needs (believed: GitHub's "There are no new commits between" refusal).
	if pr.headSHA == "" {
		return nil, fmt.Errorf("%w: #%d's head branch %q is gone", eventlog.ErrNotAllowed, pr.number, pr.head)
	}
	mergeBase, err := mergeBaseOf(store, pr, to)
	if err != nil {
		return nil, err
	}
	// Whether a base change dismisses approvals under a rule that dismisses
	// stale ones isn't documented or captured, so the case is refused rather
	// than guessed (card 132).
	if (prdomain.AsksOf(was).DismissStale || prdomain.AsksOf(layers).DismissStale) && db.Has(`SELECT 1 FROM reviews WHERE pull_id = ? AND state = 'approved' AND NOT dismissed`, pr.id) {
		return nil, fmt.Errorf("%w: %w: #%d has an approval a stale-approval rule might dismiss", eventlog.ErrInvalid, prdomain.ErrBaseChangeUnmodelled, pr.number)
	}
	pr.base = to
	return opens(db, store, pr, mergeBase)
}

func checkPRClosed(db projection.DB, ev eventlog.Event, p prdomain.PRClosed) error {
	_, pr, err := changedPull(db, ev, p.Repo, p.Number, "close it")
	switch {
	case err != nil:
		return err
	case pr.state != prdomain.Open:
		return fmt.Errorf("%w: #%d is already %s", eventlog.ErrInvalid, p.Number, pr.state)
	case pr.queued:
		return prdomain.WhileQueued("closing it", p.Number)
	}
	return nil
}

func checkPRReopened(db projection.DB, ev eventlog.Event, p prdomain.PRReopened) error {
	a, pr, err := changedPull(db, ev, p.Repo, p.Number, "reopen it")
	switch {
	case err != nil:
		return err
	case pr.state == prdomain.Merged:
		return fmt.Errorf("%w: #%d is merged and can't be reopened", eventlog.ErrNotAllowed, p.Number)
	case pr.state == prdomain.Open:
		return fmt.Errorf("%w: #%d is already open", eventlog.ErrInvalid, p.Number)
	case pr.headDeleted:
		return fmt.Errorf("%w: #%d's head branch %q was deleted", eventlog.ErrNotAllowed, p.Number, pr.head)
	}
	// A closed pull request keeps its base's name when that branch is
	// deleted (card 133c); with no base to follow it can't be reopened
	// (believed, unrecorded).
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	if _, ok := store.Tip(pr.base); !ok {
		return fmt.Errorf("%w: #%d's base branch %q was deleted", eventlog.ErrNotAllowed, p.Number, pr.base)
	}
	if !pr.headRepoID.Valid {
		return fmt.Errorf("%w: #%d's head repository was deleted", eventlog.ErrNotAllowed, p.Number)
	}
	// One whose commits its base took in while it was closed would be open with nothing to
	// merge (docs/domain-pull-requests.md#merged-another-way).
	pr, mergeBase, err := atHead(db, store, pr, p.Repo)
	if err != nil {
		return err
	}
	_, err = opens(db, store, pr, mergeBase)
	return err
}

func checkPRReadyForReview(db projection.DB, ev eventlog.Event, p prdomain.PRReadyForReview) error {
	_, pr, err := changedPull(db, ev, p.Repo, p.Number, "mark it ready")
	switch {
	case err != nil:
		return err
	case !pr.draft:
		return fmt.Errorf("%w: #%d is not a draft", eventlog.ErrInvalid, p.Number)
	}
	owners, err := readyOwners(db, pr)
	if err == nil && len(owners) > 0 && pr.state != prdomain.Open {
		return prdomain.UnmodelledOwners("#%d marked ready for review while %s", p.Number, pr.state)
	}
	return err
}

// readyOwners are the owners marking a draft ready asks (ownersOf). Whether it asks an owner whose
// request was withdrawn, as a push doesn't, isn't known (B40).
func readyOwners(db projection.DB, pr mergingPull) ([]prdomain.CodeOwner, error) {
	paths, err := changedPaths(db.Context(), db, pr.id)
	if err != nil {
		return nil, err
	}
	owners, err := codeOwnersOf(db.Context(), db, pr.repoID, pr.base)
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		of, err := owners.Of(path)
		if err != nil {
			return nil, err
		}
		for _, o := range of {
			if ownerWithdrawn(db, pr.id, o) {
				return nil, prdomain.UnmodelledOwners("#%d marked ready for review, whose request of the code owner %q was withdrawn", pr.number, o.Name)
			}
		}
	}
	return ownersOf(db, pr, paths)
}

// ownerWithdrawn says that the pull request once asked somebody as an owner, that someone withdrew
// the last request of them, and that they haven't reviewed it since.
func ownerWithdrawn(db projection.DB, pull int64, o prdomain.CodeOwner) (last bool) {
	if !db.Has(`SELECT 1 FROM pull_owners_asked WHERE pull_id = ? AND owner_id = ? AND team = ?`, pull, o.ID, b2i(o.Team)) {
		return false
	}
	db.Get(`SELECT e.kind = ?2 FROM issues i JOIN issue_events e ON e.issue_id = i.id
		WHERE i.pull_id = ?1 AND e.kind IN (?2, ?3) AND IIF(?5, e.ref_id, e.user_id) = ?4 ORDER BY e.seq DESC, e.id DESC LIMIT 1`,
		[]any{pull, evReviewRequestRemoved, evReviewRequested, o.ID, b2i(o.Team)}, &last)
	return last && (o.Team || !db.Has(`SELECT 1 FROM reviews WHERE pull_id = ? AND author_id = ? AND submitted_seq IS NOT NULL`, pull, o.ID))
}

func checkPRConvertedToDraft(db projection.DB, ev eventlog.Event, p prdomain.PRConvertedToDraft) error {
	_, pr, err := changedPull(db, ev, p.Repo, p.Number, "convert it to a draft")
	switch {
	case err != nil:
		return err
	case pr.draft:
		return fmt.Errorf("%w: #%d is already a draft", eventlog.ErrInvalid, p.Number)
	case pr.state == prdomain.Merged:
		return fmt.Errorf("%w: #%d is merged", eventlog.ErrNotAllowed, p.Number)
	case pr.queued:
		return prdomain.WhileQueued("making it a draft", p.Number)
	}
	return nil
}

func checkPRReviewRequested(db projection.DB, ev eventlog.Event, p prdomain.PRReviewRequested) error {
	a, pr, err := pullAccess(db, ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	if err := prdomain.OneReviewer(p.Reviewer, p.Team); err != nil {
		return err
	}
	if p.Team != "" {
		return checkTeamAsked(db, a, pr, p.Team)
	}
	reviewer, err := personIn(db, a, p.Reviewer)
	switch {
	case err != nil:
		return err
	case reviewer == pr.author:
		return fmt.Errorf("%w: %q wrote #%d", eventlog.ErrInvalid, p.Reviewer, p.Number)
	case asksUser(db, pr, p.Reviewer):
		return fmt.Errorf("%w: %q is already asked to review #%d", eventlog.ErrExists, p.Reviewer, p.Number)
	}
	return nil
}

func asksUser(db projection.DB, pr mergingPull, login string) bool {
	return db.Has(`SELECT 1 FROM pull_review_requests rr JOIN actors a ON a.id = rr.user_id WHERE rr.pull_id = ? AND a.login_key = ?`, pr.id, key(login))
}

func asksTeam(db projection.DB, a orgproj.RepoAccess, pr mergingPull, slug string) bool {
	return db.Has(`SELECT 1 FROM pull_team_review_requests rr JOIN teams t ON t.id = rr.team_id WHERE rr.pull_id = ? AND t.org_id = ? AND t.slug_key = ?`, pr.id, a.OwnerID, key(slug))
}

// reviewTeam refuses as a reviewer a team that isn't the repository's organisation's, or that the
// actor may not see, and one that neither itself nor through a team above it was given the repository
// (believed: GitHub's docs ask a team with access to the repository, and a child team inherits its
// parent's). assigns is that it has members asked in its place.
func reviewTeam(db projection.DB, a orgproj.RepoAccess, slug string) (assigns bool, err error) {
	if !a.OwnerIsOrg {
		return false, fmt.Errorf("%w: team %q: %s isn't an organisation's", eventlog.ErrReference, slug, a.FullName)
	}
	var id int64
	var name string
	var seen bool
	if !db.Get(`SELECT t.id, t.slug, `+orgproj.TeamVisible+`, t.review_enabled FROM teams t WHERE t.org_id = ? AND t.slug_key = ?`,
		[]any{key(a.By.Login), "", a.OwnerID, key(slug)}, &id, &name, &seen, &assigns) { // "", as no App sees one here
		return false, fmt.Errorf("%w: team %q of %s", eventlog.ErrReference, slug, a.Owner)
	}
	role, err := teamRole(db.Context(), db, id, a.ID)
	switch {
	case err != nil:
		return false, err
	case !seen:
		return false, fmt.Errorf("%w: team %q of %s, which %q can't see", eventlog.ErrReference, slug, a.Owner, a.By.Login)
	case !role.AtLeast(orgdomain.Read):
		return false, fmt.Errorf("%w: team %q has no access to %s", eventlog.ErrNotAllowed, name, a.FullName)
	}
	return assigns, nil
}

func checkTeamAsked(db projection.DB, a orgproj.RepoAccess, pr mergingPull, slug string) error {
	switch assigns, err := reviewTeam(db, a, slug); {
	case err != nil:
		return fmt.Errorf("review team: %w", err)
	case asksTeam(db, a, pr, slug):
		return fmt.Errorf("%w: team %q is already asked to review #%d", eventlog.ErrExists, slug, pr.number)
	case assigns: // GitHub asks members in the team's place, and which isn't modelled (P24).
		return fmt.Errorf("%w: team %q has review assignment on", eventlog.ErrInvalid, slug)
	}
	return nil
}

func checkPRReviewRequestRemoved(db projection.DB, ev eventlog.Event, p prdomain.PRReviewRequestRemoved) error {
	a, pr, err := pullAccess(db, ev, p.Repo, p.Number, orgdomain.Write)
	if err != nil {
		return err
	}
	if err := prdomain.OneReviewer(p.Reviewer, p.Team); err != nil {
		return err
	}
	switch {
	case p.Team != "" && !asksTeam(db, a, pr, p.Team):
		return fmt.Errorf("%w: team %q is not asked to review #%d", eventlog.ErrReference, p.Team, p.Number)
	case p.Team == "" && !asksUser(db, pr, p.Reviewer):
		return fmt.Errorf("%w: %q is not asked to review #%d", eventlog.ErrReference, p.Reviewer, p.Number)
	}
	return nil
}
