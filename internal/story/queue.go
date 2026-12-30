package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// QueueRef is a branch's merge queue (card 255):
// w.Repo("acme/api").Queue("main").By("alice").Enqueue(4).Report(4, "ci",
// prdomain.StatusSuccess). A ruleset with the merge_queue rule makes it.
type QueueRef struct {
	repo   *RepoRef
	actor  string
	branch string
}

// Queue is the merge queue of a branch. The repository's actor uses it unless By
// says otherwise.
func (r *RepoRef) Queue(branch string) *QueueRef {
	return &QueueRef{repo: r, actor: r.actor, branch: branch}
}

// By sets who does the next steps.
func (q *QueueRef) By(actor string) *QueueRef {
	q.actor = actor
	return q
}

// Enqueue adds pull requests to the queue, one after another.
func (q *QueueRef) Enqueue(numbers ...int) *QueueRef {
	q.repo.w.settle()
	for _, n := range numbers {
		q.repo.w.emit(q.actor, prdomain.PREnqueued{Repo: q.repo.name, Number: n})
	}
	return q
}

// Jump adds a pull request in front of all that are in the queue.
func (q *QueueRef) Jump(number int) *QueueRef {
	q.repo.w.settle()
	q.repo.w.emit(q.actor, prdomain.PREnqueued{Repo: q.repo.name, Number: number, Jump: true})
	return q
}

// Dequeue takes a pull request out of the queue.
func (q *QueueRef) Dequeue(number int) *QueueRef {
	q.repo.w.settle()
	q.repo.w.emit(q.actor, prdomain.PRDequeued{Repo: q.repo.name, Number: number})
	return q
}

// Report posts a commit status on the group an entry has now, as its CI would. An
// entry without a group fails the story.
func (q *QueueRef) Report(number int, context string, state prdomain.StatusState) *QueueRef {
	if sha, ok := q.Group(number); ok {
		q.repo.w.emit(q.actor, prdomain.StatusPosted{Repo: q.repo.name, SHA: sha, State: state, Context: context})
	}
	return q
}

// Group is the commit of the group an entry has now, for a step that needs it. An
// entry without one fails the story, and ok is false.
func (q *QueueRef) Group(number int) (sha string, ok bool) {
	ok = q.repo.w.ask(func(db projection.DB) error {
		if !db.Get(`SELECT e.group_sha FROM merge_queue_entries e JOIN pulls p ON p.id = e.pull_id JOIN repos r ON r.id = p.repo_id
			WHERE r.full_name_key = ? AND p.number = ? AND p.base_branch = ? AND e.group_sha IS NOT NULL`, []any{orgdomain.Fold(q.repo.name), number, q.branch}, &sha) {
			return missing("#%d has no group in the merge queue of %s in %s", number, q.branch, q.repo.name)
		}
		return nil
	})
	return sha, ok
}
