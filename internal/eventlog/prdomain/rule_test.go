package prdomain_test

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// Who may set a branch's required checks, on what (card 144).
func TestBranchChecksRuleSet(t *testing.T) {
	t.Parallel()

	unknownApp := int64(999999)
	cases := []struct {
		name  string
		actor string
		p     prdomain.BranchChecksRuleSet
		err   error
	}{
		{"an admin", "alice", prdomain.BranchChecksRuleSet{Repo: "acme/api", Branch: "main", Checks: []prdomain.RequiredCheck{{Context: "build"}}, Strict: true}, nil},
		{"strict alone", "alice", prdomain.BranchChecksRuleSet{Repo: "acme/api", Branch: "main", Strict: true}, nil},
		{"clearing", "alice", prdomain.BranchChecksRuleSet{Repo: "acme/api", Branch: "main"}, nil},
		{"a writer", "bob", prdomain.BranchChecksRuleSet{Repo: "acme/api", Branch: "main", Checks: []prdomain.RequiredCheck{{Context: "build"}}}, eventlog.ErrNotAllowed},
		{"a pattern", "alice", prdomain.BranchChecksRuleSet{Repo: "acme/api", Branch: "release/*", Checks: []prdomain.RequiredCheck{{Context: "build"}}}, prdomain.ErrBranchRulePattern},
		{"a missing branch", "alice", prdomain.BranchChecksRuleSet{Repo: "acme/api", Branch: "gone", Checks: []prdomain.RequiredCheck{{Context: "build"}}}, eventlog.ErrReference},
		{"an empty context", "alice", prdomain.BranchChecksRuleSet{Repo: "acme/api", Branch: "main", Checks: []prdomain.RequiredCheck{{Context: " "}}}, eventlog.ErrInvalid},
		{"a context twice", "alice", prdomain.BranchChecksRuleSet{Repo: "acme/api", Branch: "main", Checks: []prdomain.RequiredCheck{{Context: "build"}, {Context: "build"}}}, prdomain.ErrBranchRuleUnmodelled},
		{"an unknown App", "alice", prdomain.BranchChecksRuleSet{Repo: "acme/api", Branch: "main", Checks: []prdomain.RequiredCheck{{Context: "build", AppID: &unknownApp}}}, eventlog.ErrReference},
	}
	for _, c := range cases {
		w := base()
		w.Do(c.actor, c.p)
		if err := w.Err(); !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want %v", c.name, err, c.err)
		}
	}
}

// A rename carries the checks rule: the new name's rule can be cleared.
func TestChecksRuleRenames(t *testing.T) {
	t.Parallel()

	w := base()
	api := w.Repo("acme/api").By("alice")
	api.RequireChecks("main", true, prdomain.RequiredCheck{Context: "build"})
	api.RenameBranch("main", "trunk")
	api.RequireChecks("trunk", false)
	if err := w.Err(); err != nil {
		t.Fatalf("clearing the renamed branch's rule: %v", err)
	}
}

func TestDirectBranchMergeRefusesChecksOnlyProtection(t *testing.T) {
	t.Parallel()
	const repo, branch = "acme/api", "main"
	w := base()
	api := w.Repo(repo).By("alice")
	api.RequireChecks(branch, false, prdomain.RequiredCheck{Context: "build"})
	l, err := w.Log()
	if err != nil {
		t.Fatal(err)
	}
	baseSHA := api.RefSHA(branch)
	before := len(l.Events())
	merge := prdomain.BranchesMerged{Repo: repo, Base: branch, Head: "feature"}
	_, err = l.Append(eventlog.Draft{Actor: "alice", At: w.Now(), Payload: merge})
	if !errors.Is(err, prdomain.ErrRefUnmodelled) || !errors.Is(err, eventlog.ErrInvalid) {
		t.Fatalf("merging into a checks-only protected branch: got %v, want an unmodelled ref operation", err)
	}
	if got := len(l.Events()); got != before {
		t.Fatalf("refused merge appended an event: got %d events, want %d", got, before)
	}
	if got := api.RefSHA(branch); got != baseSHA {
		t.Fatalf("refused merge moved base: %s -> %s", baseSHA, got)
	}
	api.RequireChecks(branch, false)
	api.MergeBranch(branch, "feature", "")
	w.Check(t)
}
