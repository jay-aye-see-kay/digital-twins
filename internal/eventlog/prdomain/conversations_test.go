package prdomain_test

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The conversations block (card 170), believed throughout.

func TestConversationsOpen(t *testing.T) {
	t.Parallel()
	open, resolved, pending := prdomain.GateThread{}, prdomain.GateThread{Resolved: true}, prdomain.GateThread{Pending: true}
	for _, c := range []struct {
		name     string
		required bool
		threads  []prdomain.GateThread
		want     bool
	}{
		{"no threads", true, nil, false},
		{"one open", true, []prdomain.GateThread{open}, true},
		{"one open, not required", false, []prdomain.GateThread{open}, false},
		{"resolved", true, []prdomain.GateThread{resolved, resolved}, false},
		{"one of two open", true, []prdomain.GateThread{resolved, open}, true},
		{"a pending review's", true, []prdomain.GateThread{pending, resolved}, false},
		{"a pending review's and one open", true, []prdomain.GateThread{pending, open}, true},
	} {
		if got := prdomain.ConversationsOpen(c.required, c.threads); got != c.want {
			t.Errorf("%s: %t, want %t", c.name, got, c.want)
		}
	}
}

// resolving is main asking for resolved conversations, beside what else is on.
func resolving(w *story.World, more prdomain.ProtectionRule) {
	more.Conversations = true
	w.Repo("acme/api").By("alice").Protect("main", more)
}

// threadCase is a TestMergeConversations case: a setup, who merges #1, and
// the refusal, nil for none.
type threadCase struct {
	name  string
	setup func(w *story.World)
	actor string
	err   error
}

func aLine() prdomain.InlineComment { return story.Inline("a.txt", 1, "Why one?") }
func aFile() prdomain.InlineComment { return story.FileComment("a.txt", "All of it?") }

// under is a rule for main beside the conversations one, and then carol's
// comments, a thread each.
func under(more prdomain.ProtectionRule, cs ...prdomain.InlineComment) func(*story.World) {
	return func(w *story.World) {
		resolving(w, more)
		for _, c := range cs {
			w.Repo("acme/api").PR(1).By("carol").ReviewComment("", c)
		}
	}
}

// onThread is the rule, carol's thread on a line, and what happens to it.
func onThread(do func(w *story.World, pr *story.PR, id int64)) func(*story.World) {
	return func(w *story.World) {
		resolving(w, prdomain.ProtectionRule{})
		pr := w.Repo("acme/api").PR(1)
		do(w, pr, pr.By("carol").ReviewComment("", aLine()).Comment(0))
	}
}

// heldThreads: whom an open thread holds, under what rule, and in what order.
func heldThreads() []threadCase {
	asks := prdomain.ProtectionRule{}
	open := prdomain.ErrConversationsOpen
	protected := func(pattern string, r prdomain.ProtectionRule) func(*story.World) {
		return func(w *story.World) {
			w.Repo("acme/api").By("alice").Protect(pattern, r)
			w.Repo("acme/api").PR(1).By("carol").ReviewComment("", aLine())
		}
	}
	return []threadCase{
		{"no rule", func(w *story.World) { w.Repo("acme/api").PR(1).By("carol").ReviewComment("", aLine()) }, "bob", nil},
		{"a rule that doesn't ask", protected("main", asks), "bob", nil},
		{"a wildcard rule", protected("ma*", prdomain.ProtectionRule{Conversations: true}), "bob", open},
		{"no thread", under(asks), "bob", nil},
		{"on a line", under(asks, aLine()), "bob", open},
		{"on a file", under(asks, aFile()), "bob", open},
		{"past an admin", under(asks, aLine()), "alice", nil},
		{"an included admin", under(prdomain.ProtectionRule{EnforceAdmins: true}, aLine()), "alice", open},
		{"after the reviews", under(reviewing(1), aLine()), "bob", prdomain.ErrReviewRequired},
		{"before the checks", under(checking("build"), aLine()), "bob", open},
		{"after a conflict", func(w *story.World) { under(asks, aLine())(w); conflict(w) }, "bob", prdomain.ErrMergeConflicts},
	}
}

// changedThreads: what becomes of a thread, and which others count.
func changedThreads() []threadCase {
	open := prdomain.ErrConversationsOpen
	asked := func(do func(pr *story.PR)) func(*story.World) {
		return func(w *story.World) { resolving(w, prdomain.ProtectionRule{}); do(w.Repo("acme/api").PR(1)) }
	}
	return []threadCase{
		{"an App's", asked(func(pr *story.PR) { pr.By("builder[bot]").ReviewComment("", aLine()) }), "bob", open},
		{"nothing to resolve", asked(func(pr *story.PR) {
			pr.By("carol").Comment("A conversation comment")
			pr.By("carol").ReviewComment("A review's own body")
		}), "bob", nil},
		{"in a pending review", asked(func(pr *story.PR) { pr.By("carol").StartReview("", aLine()) }), "bob", nil},
		{"in a review submitted", asked(func(pr *story.PR) {
			pr.By("carol").StartReview("", aLine()).Submit(prdomain.Commented, "")
		}), "bob", open},
		{"resolved", onThread(func(_ *story.World, pr *story.PR, id int64) { pr.By("bob").Resolve(id) }), "bob", nil},
		{"unresolved again", onThread(func(_ *story.World, pr *story.PR, id int64) {
			pr.By("bob").Resolve(id)
			pr.By("bob").Unresolve(id)
		}), "bob", open},
		{"one of two resolved", onThread(func(_ *story.World, pr *story.PR, id int64) {
			pr.By("alice").ReviewComment("", aFile())
			pr.By("bob").Resolve(id)
		}), "bob", open},
		{"answered, not resolved", onThread(func(_ *story.World, pr *story.PR, id int64) { pr.By("bob").Reply(id, "Because.") }), "bob", open},
		{"deleted", onThread(func(_ *story.World, pr *story.PR, id int64) { pr.By("carol").DeleteReviewComment(id) }), "bob", nil},
		{"outdated by a push", onThread(func(w *story.World, _ *story.PR, _ int64) {
			w.Repo("acme/api").By("bob").Branch("feature").Push(story.Commit("Reword").File("a.txt", "ONE\ntwo\nthree\n"))
		}), "bob", open},
	}
}

// TestMergeConversations: which threads hold a merge of #1, whom, and in what
// order among the rule's other blocks. bob is the author, with write, and
// alice an admin.
func TestMergeConversations(t *testing.T) {
	t.Parallel()
	for _, c := range slices.Concat(heldThreads(), changedThreads()) {
		w := base()
		c.setup(w)
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}
		w.Do(c.actor, prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.MergeCommit})
		err := w.Err()
		if !errors.Is(err, c.err) || c.err == nil && err != nil {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
		if !errors.Is(c.err, prdomain.ErrConversationsOpen) {
			continue
		}
		status, message, ok := prdomain.MergeRefusal(err, gitmodel.MergeCommit, 0)
		if !errors.Is(err, eventlog.ErrNotAllowed) || !ok || status != http.StatusMethodNotAllowed || message != "All comments must be resolved." {
			t.Errorf("%s: %v is answered %d %q (%t)", c.name, err, status, message, ok)
		}
	}
}
