package prproj_test

import (
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

func TestBranchRuleIdentityAfterClearingChecks(t *testing.T) {
	t.Parallel()
	const repo, branch = "acme/api", "main"
	for _, withReview := range []bool{false, true} {
		t.Run("with review="+strconv.FormatBool(withReview), func(t *testing.T) {
			t.Parallel()
			w := acmeAPI()
			events, err := w.Events()
			if err != nil {
				t.Fatal(err)
			}
			tw := newTwin(t)
			tw.replay(events, nil)
			appendRule := func(p eventlog.Payload) string {
				t.Helper()
				ev, err := tw.log.Append(eventlog.Draft{Actor: "alice", At: w.Now(), Payload: p})
				if err != nil {
					t.Fatal(err)
				}
				return strconv.FormatInt(ev.Seq, 10)
			}
			wantIDs := func(want ...string) {
				t.Helper()
				if got := tw.strings(`SELECT id FROM branch_rules WHERE branch = ?`, branch); !slices.Equal(got, want) {
					t.Fatalf("branch rule IDs: got %v, want %v", got, want)
				}
			}
			checks := prdomain.BranchChecksRuleSet{Repo: repo, Branch: branch, Checks: []prdomain.RequiredCheck{{Context: "build"}}}
			firstID := appendRule(checks)
			wantIDs(firstID)
			if withReview {
				appendRule(prdomain.ReviewRuleSet{Repo: repo, Branch: branch, RequiredApprovals: 1})
			}
			appendRule(prdomain.BranchChecksRuleSet{Repo: repo, Branch: branch})
			if withReview {
				wantIDs(firstID)
			} else {
				wantIDs()
			}
			newID := appendRule(checks)
			if withReview {
				wantIDs(firstID)
			} else {
				wantIDs(newID)
			}
		})
	}
}

func TestBranchRenameOntoDeletedNameWithRule(t *testing.T) {
	t.Parallel()
	const repo, from, to = "acme/api", "source", "target"
	checks := prdomain.BranchChecksRuleSet{Repo: repo, Branch: to, Checks: []prdomain.RequiredCheck{{Context: "build"}}}
	for _, tc := range []struct {
		name       string
		targetRule eventlog.Payload
		sourceRule bool
		clear      bool
	}{
		{"would combine checks and reviews", prdomain.ReviewRuleSet{Repo: repo, Branch: to, RequiredApprovals: 1}, true, false},
		{"would collide with another checks rule", checks, true, false},
		{"would inherit a rule", checks, false, false},
		{"can move a rule onto a cleared name", checks, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := acmeAPI()
			api := w.Repo(repo).By("alice")
			api.CreateRef(gitmodel.HeadsPrefix+from, "main").CreateRef(gitmodel.HeadsPrefix+to, "main")
			if tc.sourceRule {
				api.RequireChecks(from, false, prdomain.RequiredCheck{Context: "test"})
			}
			w.Do("alice", tc.targetRule)
			if tc.clear {
				api.RequireChecks(to, false)
			}
			api.DeleteRef(gitmodel.HeadsPrefix + to)
			events, err := w.Events()
			if err != nil {
				t.Fatal(err)
			}
			tw := newTwin(t)
			tw.replay(events, nil)
			before := tw.dump()
			_, err = tw.log.Append(eventlog.Draft{Actor: "alice", At: w.Now(), Payload: prdomain.BranchRenamed{Repo: repo, Branch: from, NewName: to}})
			if tc.clear {
				if err != nil {
					t.Fatalf("rename onto cleared name: %v", err)
				}
				if got := tw.strings(`SELECT branch || ':' || context FROM required_checks`); !slices.Equal(got, []string{to + ":test"}) {
					t.Fatalf("renamed checks: %v", got)
				}
				return
			}
			assertBranchRenameRefused(t, tw, err, len(events), before)
		})
	}
}

func assertBranchRenameRefused(t *testing.T, tw *twin, err error, eventCount int, before string) {
	t.Helper()
	if !errors.Is(err, prdomain.ErrRefUnmodelled) || !errors.Is(err, eventlog.ErrInvalid) {
		t.Fatalf("rename onto a name with a surviving rule: got %v, want an unmodelled ref operation", err)
	}
	if got := len(tw.log.Events()); got != eventCount {
		t.Fatalf("refused rename appended an event: got %d events, want %d", got, eventCount)
	}
	if tw.dump() != before {
		t.Fatal("refused rename changed the projection")
	}
}
