package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// linkWorld is issueWorld (issue #2 in acme/api, bob's) with plain issues #3
// to #5 beside it, #2 in acme/web, and #2 in acme2/api.
func linkWorld() *story.World {
	w := issueWorld()
	api := w.Repo("acme/api")
	for _, title := range []string{"Three", "Four", "Five"} {
		api.OpenIssue("bob", title)
	}
	w.Repo("acme/web").OpenIssue("bob", "Web issue")
	w.Repo("acme2/api").By("alice").OpenIssue("alice", "Elsewhere")
	return w
}

// sub is #n making #subN of acme/api its sub-issue.
func sub(n, subN int) prdomain.SubIssueAdded {
	return prdomain.SubIssueAdded{Repo: "acme/api", Number: n, SubRepo: "acme/api", SubNumber: subN}
}

func blocks(n, blocker int) prdomain.BlockedByAdded {
	return prdomain.BlockedByAdded{Repo: "acme/api", Number: n, BlockerRepo: "acme/api", BlockerNumber: blocker}
}

func ref(n int) *prdomain.IssueKey { return &prdomain.IssueKey{Repo: "acme/api", Number: n} }

// linkRejection is a write that must be refused, in linkWorld after setup.
type linkRejection struct {
	name  string
	setup func(w *story.World)
	actor string
	p     write.Payload
	err   error
}

func subIssueRejections() []linkRejection {
	return []linkRejection{
		{"a sub-issue without triage", nil, "carol", sub(2, 3), write.ErrNotAllowed},
		{"an issue as its own sub-issue", nil, "bob", sub(2, 2), write.ErrInvalid},
		{"a sub-issue that doesn't exist", nil, "bob", sub(2, 99), write.ErrReference},
		{"a sub-issue that is a pull request", nil, "bob", sub(2, 1), write.ErrInvalid},
		{"a sub-issue of another owner", nil, "alice", prdomain.SubIssueAdded{Repo: "acme/api", Number: 2, SubRepo: "acme2/api", SubNumber: 2}, write.ErrInvalid},
		{"a sub-issue of a repository the actor can't read", nil, "bob", prdomain.SubIssueAdded{Repo: "acme/api", Number: 2, SubRepo: "acme/secret", SubNumber: 1}, write.ErrReference},
		{"the same sub-issue twice", func(w *story.World) { w.Do("bob", sub(2, 3)) }, "bob", sub(2, 3), write.ErrExists},
		{"a sub-issue that has a parent", func(w *story.World) { w.Do("bob", sub(4, 3)) }, "bob", sub(2, 3), write.ErrExists},
		{"a cycle", func(w *story.World) { w.Do("bob", sub(2, 3)) }, "bob", sub(3, 2), write.ErrInvalid},
		{"a longer cycle", func(w *story.World) {
			w.Do("bob", sub(2, 3))
			w.Do("bob", sub(3, 4))
		}, "bob", sub(4, 2), write.ErrInvalid},
		{"removing what isn't a sub-issue", nil, "bob", prdomain.SubIssueRemoved{Repo: "acme/api", Number: 2, SubRepo: "acme/api", SubNumber: 3}, write.ErrReference},
		{"removing without triage", func(w *story.World) { w.Do("bob", sub(2, 3)) }, "carol", prdomain.SubIssueRemoved{Repo: "acme/api", Number: 2, SubRepo: "acme/api", SubNumber: 3}, write.ErrNotAllowed},
		{"reprioritising with no anchor", func(w *story.World) { w.Do("bob", sub(2, 3)) }, "bob", prdomain.SubIssueReprioritized{Repo: "acme/api", Number: 2, SubRepo: "acme/api", SubNumber: 3}, write.ErrInvalid},
		{"reprioritising with two anchors", func(w *story.World) {
			w.Do("bob", sub(2, 3))
			w.Do("bob", sub(2, 4))
		}, "bob", prdomain.SubIssueReprioritized{Repo: "acme/api", Number: 2, SubRepo: "acme/api", SubNumber: 3, Before: ref(4), After: ref(4)}, write.ErrInvalid},
		{"reprioritising against what isn't a sub-issue", func(w *story.World) { w.Do("bob", sub(2, 3)) }, "bob", prdomain.SubIssueReprioritized{Repo: "acme/api", Number: 2, SubRepo: "acme/api", SubNumber: 3, Before: ref(4)}, write.ErrReference},
	}
}

func dependencyAndPinRejections() []linkRejection {
	pin := func(n int) prdomain.IssuePinned { return prdomain.IssuePinned{Repo: "acme/api", Number: n} }
	return []linkRejection{
		{"a blocker without triage", nil, "carol", blocks(2, 3), write.ErrNotAllowed},
		{"an issue blocking itself", nil, "bob", blocks(2, 2), write.ErrInvalid},
		{"the same blocker twice", func(w *story.World) { w.Do("bob", blocks(2, 3)) }, "bob", blocks(2, 3), write.ErrExists},
		{"a blocking cycle", func(w *story.World) { w.Do("bob", blocks(2, 3)) }, "bob", blocks(3, 2), write.ErrInvalid},
		{"a blocker of another owner", nil, "alice", prdomain.BlockedByAdded{Repo: "acme/api", Number: 2, BlockerRepo: "acme2/api", BlockerNumber: 2}, write.ErrInvalid},
		{"removing a blocker that isn't one", nil, "bob", prdomain.BlockedByRemoved{Repo: "acme/api", Number: 2, BlockerRepo: "acme/api", BlockerNumber: 3}, write.ErrReference},
		{"pinning without write", nil, "carol", pin(2), write.ErrNotAllowed},
		{"pinning a pull request", nil, "bob", pin(1), write.ErrInvalid},
		{"pinning twice", func(w *story.World) { w.Do("bob", pin(2)) }, "bob", pin(2), write.ErrExists},
		{"a fourth pin", func(w *story.World) {
			for n := 2; n <= 4; n++ {
				w.Do("bob", pin(n))
			}
		}, "bob", pin(5), write.ErrInvalid},
		{"unpinning what isn't pinned", nil, "bob", prdomain.IssueUnpinned{Repo: "acme/api", Number: 2}, write.ErrInvalid},
	}
}

// Card 097's rules: what makes a sub-issue, a dependency or a pin refused.
func TestIssueLinkRules(t *testing.T) {
	t.Parallel()

	for _, c := range append(subIssueRejections(), dependencyAndPinRejections()...) {
		w := linkWorld()
		if c.setup != nil {
			c.setup(w)
		}
		if err := w.Err(); err != nil {
			t.Fatalf("%s: setup: %v", c.name, err)
		}
		w.Do(c.actor, c.p)
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// The limits and the shapes the table doesn't reach: depth, fan-out, replacing
// a parent, links across repositories, and what a delete, a transfer and a
// reprioritise leave.
func TestIssueLinksAllowed(t *testing.T) {
	t.Parallel()

	// A sub-issue in another repository of the same owner, put first, moved
	// to a new parent with replace_parent, and taken out.
	w := linkWorld()
	w.Do("bob", prdomain.SubIssueAdded{Repo: "acme/api", Number: 2, SubRepo: "acme/web", SubNumber: 1})
	w.Do("bob", prdomain.SubIssueAdded{Repo: "acme/api", Number: 2, SubRepo: "acme/api", SubNumber: 3})
	w.Do("bob", prdomain.SubIssueReprioritized{Repo: "acme/api", Number: 2, SubRepo: "acme/api", SubNumber: 3, Before: &prdomain.IssueKey{Repo: "acme/web", Number: 1}})
	w.Do("bob", prdomain.SubIssueAdded{Repo: "acme/api", Number: 4, SubRepo: "acme/web", SubNumber: 1, ReplaceParent: true})
	w.Do("bob", prdomain.SubIssueRemoved{Repo: "acme/api", Number: 4, SubRepo: "acme/web", SubNumber: 1})
	// Taken out, it can be added to the first parent again.
	w.Do("bob", prdomain.SubIssueAdded{Repo: "acme/api", Number: 2, SubRepo: "acme/web", SubNumber: 1})
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}

	// A deleted parent frees its sub-issues, a deleted sub-issue its parent's
	// room, and a transferred issue leaves its links and its pin.
	w = linkWorld()
	w.Do("bob", sub(2, 3))
	w.Do("bob", blocks(4, 3))
	w.Do("bob", prdomain.IssuePinned{Repo: "acme/api", Number: 4})
	w.Do("alice", prdomain.IssueDeleted{Repo: "acme/api", Number: 2})
	w.Do("bob", sub(5, 3))
	w.Do("alice", prdomain.IssueTransferred{Repo: "acme/api", Number: 4, To: "acme/web"})
	w.Do("bob", prdomain.BlockedByAdded{Repo: "acme/web", Number: 2, BlockerRepo: "acme/api", BlockerNumber: 3})
	w.Do("bob", prdomain.IssuePinned{Repo: "acme/web", Number: 2})
	if err := w.Err(); err != nil {
		t.Fatal(err)
	}
}

// Sub-issues go at most eight levels deep.
func TestSubIssueDepth(t *testing.T) {
	t.Parallel()

	w := linkWorld()
	api := w.Repo("acme/api")
	for range 7 {
		api.OpenIssue("bob", "Level").Number()
	}
	// Issues 2 to 5 exist, and 6 to 12 are new: 2 > 3 > 4 > 5 > 6 > 7 > 8 > 9 is eight levels.
	for n := 2; n < 9; n++ {
		w.Do("bob", sub(n, n+1))
	}
	if err := w.Err(); err != nil {
		t.Fatalf("eight levels: %v", err)
	}
	w.Do("bob", sub(9, 10))
	if err := w.Err(); !errors.Is(err, write.ErrInvalid) {
		t.Errorf("a ninth level: %v, want ErrInvalid", err)
	}
}
