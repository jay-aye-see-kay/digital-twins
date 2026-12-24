package prdomain_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// conflict moves main so that pull request 1 (which adds a.txt) conflicts:
// main adds a.txt too, differently (an add/add conflict, as merge-gate's).
func conflict(w *story.World) {
	w.Repo("acme/api").By("alice").Branch("main").Push(story.Commit("Clash").File("a.txt", "one\nTWO\nthree\n"))
}

// requireOne is main requiring one approval, as merge-gate's protection.
func requireOne(w *story.World) { w.Repo("acme/api").By("alice").RequireReviews("main", 1, false) }

// The merge's refusals, as captured in merge-gate (2026-12-02): which one a
// merge gets when several apply (GitHub's order), and GitHub's status and
// message for it (MergeRefusal). The capture's refusals are writes, which
// the replay skips, so they are tested here. bob is the author and has
// write; alice is an owner (admin).
func TestMergeRefusals(t *testing.T) {
	t.Parallel()

	merge := func(m gitmodel.MergeMethod) prdomain.PRMerged {
		return prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: m}
	}
	for _, c := range []struct {
		name     string
		setup    func(w *story.World)
		actor    string
		p        func(w *story.World) prdomain.PRMerged
		required int
		sentinel error
		status   int
		message  string
	}{
		{"no approval (merge-gate 037 and 039)", requireOne, "bob", func(*story.World) prdomain.PRMerged { return merge(gitmodel.MergeCommit) }, 1,
			prdomain.ErrReviewRequired, http.StatusMethodNotAllowed, "At least 1 approving review is required by reviewers with write access."},
		{"two approvals required (believed)", func(w *story.World) { w.Repo("acme/api").By("alice").RequireReviews("main", 2, false) }, "bob",
			func(*story.World) prdomain.PRMerged { return merge(gitmodel.Squash) }, 2,
			prdomain.ErrReviewRequired, http.StatusMethodNotAllowed, "At least 2 approving reviews are required by reviewers with write access."},
		{"a wrong sha before the review gate (041)", requireOne, "bob", func(*story.World) prdomain.PRMerged {
			p := merge(gitmodel.MergeCommit)
			p.SHA = "0000000000000000000000000000000000000000"
			return p
		}, 1, prdomain.ErrHeadModified, http.StatusConflict, "Head branch was modified. Review and try the merge again."},
		{"a bad method before everything (043 and 152)", func(w *story.World) { requireOne(w); conflict(w) }, "bob",
			func(*story.World) prdomain.PRMerged { return merge("nope") }, 1,
			prdomain.ErrMergeMethod, http.StatusUnprocessableEntity, "Invalid request.\n\nnope is not a member of [\"merge\", \"squash\", \"rebase\"]."},
		{"a conflict before the review gate (109)", func(w *story.World) { requireOne(w); conflict(w) }, "bob",
			func(*story.World) prdomain.PRMerged { return merge(gitmodel.MergeCommit) }, 1,
			prdomain.ErrMergeConflicts, http.StatusMethodNotAllowed, "Pull Request has merge conflicts"},
		{"a conflict, approved (117)", func(w *story.World) {
			requireOne(w)
			conflict(w)
			w.Repo("acme/api").PR(1).By("alice").Approve("")
		}, "bob", func(*story.World) prdomain.PRMerged { return merge(gitmodel.MergeCommit) }, 1,
			prdomain.ErrMergeConflicts, http.StatusMethodNotAllowed, "Pull Request has merge conflicts"},
		{"a conflict refuses an admin (119)", func(w *story.World) { requireOne(w); conflict(w) }, "alice",
			func(*story.World) prdomain.PRMerged { return merge(gitmodel.Squash) }, 1,
			prdomain.ErrMergeConflicts, http.StatusMethodNotAllowed, "Pull Request has merge conflicts"},
	} {
		w := base()
		c.setup(w)
		w.Do(c.actor, c.p(w))
		err := w.Err()
		if !errors.Is(err, c.sentinel) {
			t.Errorf("%s: %v, want %v", c.name, err, c.sentinel)
			continue
		}
		if !errors.Is(err, eventlog.ErrInvalid) && !errors.Is(err, eventlog.ErrNotAllowed) {
			t.Errorf("%s: %v is neither invalid nor not allowed", c.name, err)
		}
		status, message, ok := prdomain.MergeRefusal(err, c.p(w).Method, c.required)
		if !ok || status != c.status || message != c.message {
			t.Errorf("%s: %d %q (%t), want %d %q", c.name, status, message, ok, c.status, c.message)
		}
	}
}

// What the gate lets through: an approval from someone with write, an admin
// without one (enforce_admins off: merge-ok's admin merge), no rule at all,
// and a main that moved without a conflict. A merged one is refused again
// with ErrAlreadyMerged. A dismissed approval counts for nothing.
func TestMergeGateAllows(t *testing.T) {
	t.Parallel()

	merge := prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.MergeCommit}
	for _, c := range []struct {
		name  string
		setup func(w *story.World)
		actor string
		err   error
	}{
		{"no rule", nil, "bob", nil},
		{"approved", func(w *story.World) { requireOne(w); w.Repo("acme/api").PR(1).By("alice").Approve("") }, "bob", nil},
		{"an admin without approval", requireOne, "alice", nil},
		{"main moved cleanly", func(w *story.World) {
			w.Repo("acme/api").By("alice").Branch("main").Push(story.Commit("Elsewhere").File("b.txt", "b\n"))
		}, "bob", nil},
		{"the approval dismissed", func(w *story.World) {
			requireOne(w)
			r := w.Repo("acme/api").PR(1).By("alice").Approve("")
			r.By("alice").Dismiss("No.")
		}, "bob", prdomain.ErrReviewRequired},
		{"changes requested after an approval", func(w *story.World) {
			requireOne(w)
			w.Repo("acme/api").PR(1).By("alice").Approve("")
			w.Repo("acme/api").PR(1).By("alice").RequestChanges("Wait.")
		}, "bob", prdomain.ErrReviewRequired},
		{"merged before", func(w *story.World) { w.Repo("acme/api").PR(1).By("bob").Merge(gitmodel.Squash) }, "bob", prdomain.ErrAlreadyMerged},
	} {
		w := base()
		if c.setup != nil {
			c.setup(w)
		}
		w.Do(c.actor, merge)
		if err := w.Err(); !errors.Is(err, c.err) || (c.err == nil && err != nil) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// An asynchronous merge (card 121) carries what was asked: an action of
// default or direct_merge (a merge queue is a pr_enqueued), and a method of
// "default" (a merge commit) or the merge's own; anything else is invalid.
func TestAsyncMergeChecks(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		method gitmodel.MergeMethod
		async  prdomain.AsyncMerge
		ok     bool
	}{
		{"default", gitmodel.MergeCommit, prdomain.AsyncMerge{Method: prdomain.AsyncDefault, Action: prdomain.AsyncDefault}, true},
		{"a direct squash", gitmodel.Squash, prdomain.AsyncMerge{Method: "squash", Action: prdomain.AsyncActionDirect, BypassRules: true}, true},
		{"a merge queue", gitmodel.MergeCommit, prdomain.AsyncMerge{Method: prdomain.AsyncDefault, Action: "merge_queue"}, false},
		{"a method that isn't the merge's", gitmodel.Squash, prdomain.AsyncMerge{Method: "rebase", Action: prdomain.AsyncDefault}, false},
		{"no method sent but a squash", gitmodel.Squash, prdomain.AsyncMerge{Method: prdomain.AsyncDefault, Action: prdomain.AsyncDefault}, false},
	} {
		w := base()
		a := c.async
		w.Do("alice", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: c.method, Async: &a})
		err := w.Err()
		if c.ok && err != nil || !c.ok && !errors.Is(err, eventlog.ErrInvalid) {
			t.Errorf("%s: %v, want ok %t", c.name, err, c.ok)
		}
	}
}
