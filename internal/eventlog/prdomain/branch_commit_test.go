package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// TestBranchCommitted (card 111): createCommitOnBranch's event, a commit
// on feature's tip, and each refusal with its sentinel.
func TestBranchCommitted(t *testing.T) {
	t.Parallel()
	commit := func(tip string) prdomain.BranchCommitted {
		return prdomain.BranchCommitted{Repo: "acme/api", Branch: "feature", ExpectedHeadID: tip, Headline: "Notes",
			Additions: []prdomain.File{{Path: "notes.md", ContentBase64: "aGkK"}}}
	}
	for _, c := range []struct {
		name     string
		actor    string
		p        func(tip string) prdomain.BranchCommitted
		sentinel error
	}{
		{"a writer", "bob", commit, nil},
		{"a reader", "carol", commit, eventlog.ErrNotAllowed},
		{"a head that moved", "bob", func(string) prdomain.BranchCommitted {
			return commit("0000000000000000000000000000000000000000")
		}, prdomain.ErrHeadMoved},
		{"no branch", "bob", func(tip string) prdomain.BranchCommitted { p := commit(tip); p.Branch = "nope"; return p }, prdomain.ErrBranchMissing},
		{"no headline", "bob", func(tip string) prdomain.BranchCommitted { p := commit(tip); p.Headline = ""; return p }, prdomain.ErrContentsUnmodelled},
		{"a path twice", "bob", func(tip string) prdomain.BranchCommitted {
			p := commit(tip)
			p.Deletions = []string{"notes.md"}
			return p
		}, prdomain.ErrContentsUnmodelled},
		{"a deletion of nothing", "bob", func(tip string) prdomain.BranchCommitted {
			p := commit(tip)
			p.Deletions = []string{"missing.txt"}
			return p
		}, prdomain.ErrContentsUnmodelled},
		{"not base64", "bob", func(tip string) prdomain.BranchCommitted {
			p := commit(tip)
			p.Additions[0].ContentBase64 = "!!"
			return p
		}, prdomain.ErrContentsUnmodelled},
	} {
		w := base()
		tip := w.Repo("acme/api").RefSHA("feature")
		w.Do(c.actor, c.p(tip))
		if err := w.Err(); !errors.Is(err, c.sentinel) || (c.sentinel == nil) != (err == nil) {
			t.Errorf("%s: %v, want %v", c.name, err, c.sentinel)
			continue
		}
		if c.sentinel == nil && w.Repo("acme/api").RefSHA("feature") == tip {
			t.Errorf("%s: feature didn't move", c.name)
		}
	}
}
