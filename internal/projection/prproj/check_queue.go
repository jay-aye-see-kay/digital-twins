package prproj

import (
	"cmp"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Getting into a merge queue and out of it, and what the queue does by itself: it lands what is
// ready, throws out what may not be merged any more, and gives up on checks that never report
// (docs/merge-queue.md). The rows are apply_queue.go's.

func checkPREnqueued(db projection.DB, ev eventlog.Event, p prdomain.PREnqueued) error {
	a, pr, err := pullPushAccess(db, ev, p.Repo, p.Number)
	if err != nil {
		return err
	}
	switch {
	case pr.queued:
		return fmt.Errorf("%w: %w: #%d", eventlog.ErrInvalid, prdomain.ErrAlreadyQueued, p.Number)
	case pr.state != prdomain.Open:
		return prdomain.UnmodelledQueue("enqueuing a %s pull request (Q17)", pr.state)
	case pr.draft:
		return prdomain.UnmodelledQueue("enqueuing a draft (Q17)")
	case p.Jump && a.By.Bot:
		return prdomain.UnmodelledQueue("an App jumping the queue (Q92)")
	case p.Jump && !a.Role.AtLeast(orgdomain.Admin):
		return prdomain.UnmodelledQueue("jumping the queue without being an admin (Q7)")
	case p.Auto && (pr.enabler == "" || key(ev.Actor) != key(pr.enabler) || p.SHA != "" || p.Jump || p.Async != nil):
		return fmt.Errorf("%w: %w: #%d isn't waiting to be enqueued by %s", eventlog.ErrInvalid, prdomain.ErrAutoMergeNone, p.Number, ev.Actor)
	}
	if err := p.Async.Enqueues(); err != nil {
		return err
	}
	layers, err := layersIn(db, a, pr.base)
	if err != nil {
		return err
	}
	rule, err := prdomain.QueueOf(layers)
	switch {
	case err != nil:
		return err
	case rule == nil:
		return prdomain.UnmodelledQueue("enqueuing into %q, a branch without a queue (Q17)", pr.base)
	}
	if err := landable(db, a, pr, layers, rule.Method); err != nil {
		return err
	}
	if p.SHA != "" && p.SHA != pr.headSHA {
		return fmt.Errorf("%w: %w: #%d's is %s, not %s", eventlog.ErrInvalid, prdomain.ErrQueueHead, p.Number, pr.headSHA, p.SHA)
	}
	if err := readyToQueue(db, ev, a, pr, layers, rule.Method); err != nil {
		return err
	}
	if pr.enabler != "" && !p.Auto { // ready, and still waiting: its enabler can't enqueue it
		return prdomain.UnmodelledQueue("enqueuing a pull request that has auto-merge enabled (Q42)")
	}
	return nil
}

// landable refuses by name a pull request that the queue could take and then not land,
// or whose landing would do what the twin can't say the effect of: move a branch that
// is itself held by a queue, or delete a head that can't be (undeletableHead).
func landable(db projection.DB, a orgproj.RepoAccess, pr mergingPull, layers []prdomain.Layer, method gitmodel.MergeMethod) error {
	const queued = `SELECT 1 FROM merge_queue_entries q JOIN pulls p ON p.id = q.pull_id WHERE `
	switch {
	case !prdomain.MethodAllowed(a.Settings, layers, method):
		return prdomain.UnmodelledQueue("a queue that merges by a method (%s) the repository or a ruleset doesn't allow (Q43)", method)
	case !pr.live:
		return prdomain.UnmodelledQueue("enqueuing a pull request whose head branch is gone (Q17)")
	case db.Has(queued+`p.head_repo_id = ? AND p.head_branch = ?`, a.ID, pr.base):
		return prdomain.UnmodelledQueue("enqueuing into %q, the head of a pull request in a merge queue (Q50)", pr.base)
	case db.Has(queued+`p.repo_id = ? AND p.base_branch = ?`, pr.headRepoID, pr.head):
		return prdomain.UnmodelledQueue("enqueuing a pull request whose head %q has pull requests in its own merge queue (Q50)", pr.head)
	}
	why, err := undeletableHead(db, a, pr)
	if err == nil && why != "" {
		err = prdomain.UnmodelledQueue("%s (Q51)", why)
	}
	return err
}

// readyToQueue refuses a pull request the queue's method couldn't merge into its base as that is
// now, or for all that the base's layers hold a merge for (prdomain.Merging.QueueRefuses), in the
// merge's order.
func readyToQueue(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, pr mergingPull, layers []prdomain.Layer, method gitmodel.MergeMethod) error {
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	base, ok := store.Tip(pr.base)
	if !ok {
		return fmt.Errorf("%w: base branch %q in %s", eventlog.ErrReference, pr.base, a.FullName)
	}
	switch err := checkMerges(store, base.SHA, pr, method); {
	case errors.Is(err, prdomain.ErrNotRebaseable):
		return prdomain.UnmodelledQueue("enqueuing a pull request the queue can't rebase (Q41)")
	case err != nil:
		return err
	}
	if ev.Job != 0 { // what its token would have the queue land is the queue's doing then, and no job's
		in := pr.input(prdomain.PRMerged{Method: method}, prdomain.ActorIdentity(a.By.Login, a.By.ID), ev)
		in.Base = base.SHA
		commits, err := prdomain.PlanMerge(store, in)
		if err == nil {
			err = prdomain.CheckJobRef(ev.Job, store, gitmodel.HeadsPrefix+pr.base, commits[len(commits)-1].SHA, commits...)
		}
		if err != nil {
			return err
		}
	}
	by, err := ruleActorIn(db, a)
	if err != nil {
		return err
	}
	m, err := mergingNow(db, ev, a, pr, by, layers)
	if err != nil {
		return err
	}
	m.Method = method
	return m.QueueRefuses(layers)
}

func checkPRDequeued(db projection.DB, ev eventlog.Event, p prdomain.PRDequeued) error {
	_, pr, err := pullPushAccess(db, ev, p.Repo, p.Number)
	if errors.Is(err, eventlog.ErrNotAllowed) {
		if a, readErr := repoAccess(db, ev, p.Repo, orgdomain.Read); readErr == nil {
			if own, readErr := pullIn(db, a, p.Number); readErr == nil && own.author == a.By.ID {
				return prdomain.UnmodelledQueue("dequeuing one's own pull request without write (Q15)")
			}
		}
	}
	if err == nil && !pr.queued {
		err = prdomain.UnmodelledQueue("dequeuing a pull request that isn't in a queue (Q15)")
	}
	return err
}

// queueNow is a merge queue with entries as it is now, of a repository that isn't archived, which
// stops it.
type queueNow struct {
	repo, base string
	rule       prdomain.MergeQueueRule
	pulls      []queuedPull            // in the queue's order
	entries    []prdomain.PlannedEntry // theirs
}

// queuesNow are those that meet a condition on a repository, r, and a pull request of its, p: the
// oldest repository's first, and in one the queue whose first entry is oldest.
//
//nolint:contextcheck,nolintlint // contextcheck reads it here: the DB has the context
func queuesNow(db projection.DB, where string, args ...any) []queueNow {
	type at struct {
		repo       int64
		name, base string
	}
	var out []queueNow
	for _, x := range projection.All(db, func(r *sql.Rows) (x at, err error) { return x, r.Scan(&x.repo, &x.name, &x.base) },
		`SELECT r.id, o.login || '/' || r.name, p.base_branch FROM merge_queue_entries e CROSS JOIN pulls p ON p.id = e.pull_id JOIN repos r ON r.id = p.repo_id JOIN actors o ON o.id = r.owner_id
			WHERE NOT r.archived AND `+where+` GROUP BY r.id, p.base_branch ORDER BY r.id, min(e.seq)`, args...) {
		rule, err := queueRule(db.Context(), db, x.repo, x.base)
		if err != nil || rule == nil {
			continue // neither happens: a second queue is refused, and one whose rule goes is emptied
		}
		q := queueNow{repo: x.name, base: x.base, rule: *rule}
		if q.pulls, err = queuedPulls(db.Context(), db, `p.repo_id = ? AND p.base_branch = ?`, x.repo, x.base); err != nil {
			panic(err) // as DB's own do
		}
		slices.SortFunc(q.pulls, func(a, b queuedPull) int { return cmp.Compare(a.Position, b.Position) })
		for _, e := range q.pulls {
			q.entries = append(q.entries, e.PlannedEntry)
		}
		out = append(out, q)
	}
	return out
}

// landing is what the queue does with the entries that are ready, and from when
// (prdomain.ReadyToLand): it lands those in front whose requirements are still met, or, where
// that leaves none the checks let land, throws out the one whose own aren't (Q91). ok is
// false when none is ready, or whether that one may land isn't known (stillMet): the
// queue then stands still.
func (q queueNow) landing(db projection.DB) (next eventlog.Payload, from time.Time, ok bool) {
	n, from := prdomain.ReadyToLand(q.rule, q.entries)
	if n == 0 {
		return nil, from, false
	}
	a, err := orgproj.InRepo(db, eventlog.Event{Actor: orgdomain.HarnessActor}, q.repo)
	if err != nil {
		return nil, from, false
	}
	layers, err := layersIn(db, a, q.base)
	if err != nil {
		return nil, from, false
	}
	for i, e := range q.pulls[:n] {
		met, known := q.stillMet(db, a, e, layers)
		if known && met {
			continue
		}
		if n = q.rule.Ready(q.entries[:i]); n == 0 {
			return prdomain.MergeGroupRefused{Repo: q.repo, Number: e.Number}, from, known
		}
		break
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil || checkHeadOwners(db, a, store, q.base, q.entries[n-1].Group.Commit) != nil {
		return nil, from, false // the base is another's head, and whom that asks isn't known
	}
	numbers := make([]int, n)
	for i, e := range q.entries[:n] {
		numbers[i] = e.Number
	}
	return prdomain.MergeGroupMerged{Repo: q.repo, Branch: q.base, Numbers: numbers}, from, true
}

// stillMet is prdomain.Merging.StillMet of an entry, and that whoever enqueued it can still delete
// its head, where landing it does. known is false where the answer isn't.
func (q queueNow) stillMet(db projection.DB, a orgproj.RepoAccess, e queuedPull, layers []prdomain.Layer) (met, known bool) {
	pr := mergingPulls(db, `p.id = ?`, e.id)[0]
	m, err := mergingNow(db, eventlog.Event{}, a, pr, prdomain.RuleActor{}, layers)
	if err != nil {
		return false, false
	}
	m.Method = q.rule.Method
	if met, known := m.StillMet(layers); !met {
		return met, known
	}
	if !prdomain.MethodAllowed(a.Settings, layers, m.Method) {
		return false, false
	}
	if !deletesHead(a.Settings, a.DefaultBranch, pr) {
		return true, true
	}
	by, err := pushAccess(db, eventlog.Event{Actor: e.login}, q.repo)
	if err != nil {
		return true, false
	}
	why, err := undeletableHead(db, by, pr)
	return true, err == nil && why == ""
}

// ownOfQueue is what a queue calls for by itself, and from when: a landing, or a timeout.
type ownOfQueue func(q queueNow, db projection.DB) (next eventlog.Payload, from time.Time, ok bool)

// queueDraft is a write by the queue's bot.
func queueDraft(p eventlog.Payload) eventlog.Draft {
	return eventlog.Draft{Actor: orgdomain.MergeQueueBot, Payload: p}
}

// followQueues offers what the merge queues do now. A wait that ends at this very second isn't
// over: more may come in it (landingsDue).
func followQueues(db projection.DB, offer func(eventlog.Draft) (goOn bool)) {
	_, now := db.LastWrite()
	for _, q := range queuesNow(db, `TRUE`) {
		if next, from, ok := q.landing(db); ok && now.After(from) && !offer(queueDraft(next)) {
			return
		}
	}
}

// landingsDue offers the ends of the queues' waits for their minimum.
func landingsDue(db projection.DB, _ time.Time, offer func(time.Time, func() eventlog.Draft) (goOn bool)) {
	queuesDue(db, offer, queueNow.landing)
}

// groupsDue offers the ends of the time that the checks of groups have.
func groupsDue(db projection.DB, _ time.Time, offer func(time.Time, func() eventlog.Draft) (goOn bool)) {
	queuesDue(db, offer, queueNow.timeout)
}

func queuesDue(db projection.DB, offer func(time.Time, func() eventlog.Draft) (goOn bool), of ownOfQueue) {
	type due struct {
		at   time.Time
		does eventlog.Payload
	}
	var all []due
	for _, q := range queuesNow(db, `TRUE`) {
		if p, at, ok := of(q, db); ok {
			all = append(all, due{at, p})
		}
	}
	slices.SortStableFunc(all, func(a, b due) int { return a.at.Compare(b.at) })
	for _, d := range all {
		if !offer(d.at, func() eventlog.Draft { return queueDraft(d.does) }) {
			return
		}
	}
}

// timeout is the end of the time that the checks of the queue's groups have, the first's.
func (q queueNow) timeout(projection.DB) (next eventlog.Payload, at time.Time, ok bool) {
	number, at, ok := prdomain.TimesOut(q.rule, q.entries)
	return prdomain.MergeGroupTimedOut{Repo: q.repo, Number: number}, at, ok
}

func checkMergeGroupMerged(db projection.DB, ev eventlog.Event, p prdomain.MergeGroupMerged) error {
	return checkQueueOwn(db, ev, queuesNow(db, `r.full_name_key = ? AND p.base_branch = ?`, key(p.Repo), p.Branch), queueNow.landing)
}

func checkMergeGroupRefused(db projection.DB, ev eventlog.Event, p prdomain.MergeGroupRefused) error {
	return checkQueueOwn(db, ev, queueWith(db, p.Repo, p.Number), queueNow.landing)
}

func checkMergeGroupTimedOut(db projection.DB, ev eventlog.Event, p prdomain.MergeGroupTimedOut) error {
	return checkQueueOwn(db, ev, queueWith(db, p.Repo, p.Number), queueNow.timeout)
}

// queueWith is the queue a pull request is in, if it is in one.
func queueWith(db projection.DB, repo string, number int) []queueNow {
	return queuesNow(db, `r.full_name_key = ?1 AND p.base_branch = (SELECT base_branch FROM pulls WHERE repo_id = r.id AND number = ?2)
		AND EXISTS (SELECT 1 FROM merge_queue_entries q JOIN pulls x ON x.id = q.pull_id WHERE x.repo_id = r.id AND x.number = ?2)`, key(repo), number)
}

// checkQueueOwn refuses a write that the twin makes itself, but for the queue's bot's and the very
// one that it calls for then.
func checkQueueOwn(db projection.DB, ev eventlog.Event, queue []queueNow, calls ownOfQueue) error {
	if !orgdomain.IsMergeQueue(ev.Actor) {
		return fmt.Errorf("%w: a %s by %q: only %s makes one", eventlog.ErrNotAllowed, ev.Type(), ev.Actor, orgdomain.MergeQueueBot)
	}
	for _, q := range queue {
		switch next, from, ok := calls(q, db); {
		case !ok || !reflect.DeepEqual(next, ev.Payload):
		case ev.At.Before(from):
			return fmt.Errorf("%w: a %s before %s", eventlog.ErrInvalid, ev.Type(), from.Format(time.RFC3339))
		default:
			return nil
		}
	}
	return fmt.Errorf("%w: a %s the merge queue doesn't call for now", eventlog.ErrInvalid, ev.Type())
}
