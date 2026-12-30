package rest

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The checks merge gate over REST (card 145, believed: C7). acme/api#7 is
// alice's, approved by bob so the review rule passes; the owner then
// requires ci/build on main. A merge is refused while ci/build is missing,
// pending or failing, 405 naming it with the protected branches article;
// mergeable_state reads blocked, then clean once it passes, unstable with
// an optional failure, behind under a strict rule once main moves, which
// refuses the merge too; the owner, an admin, merges past it.
func TestPullRequestMergeGateOnChecks(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPost, world.Bob, reviews7, `{"event":"APPROVE"}`), http.StatusOK, "")
	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci/build"}}}}}))
	head, _ := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)["head"].(map[string]any)
	sha := str(t, head, "sha")
	state := func(want string) {
		t.Helper()
		if got := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t)["mergeable_state"]; got != want {
			t.Errorf("mergeable_state %v, want %s", got, want)
		}
	}
	refused := func(message string) {
		t.Helper()
		r := f.refused(t, http.MethodPut, world.Alice, pull7Merge, `{}`, http.StatusMethodNotAllowed)
		if got := r.object(t); got["message"] != message || got["documentation_url"] != docsProtectedBranches {
			t.Errorf("refused: %s, want %q", r.Raw, message)
		}
	}
	post := func(state, context string) {
		t.Helper()
		wantStatus(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/statuses/"+sha, `{"state":"`+state+`","context":"`+context+`"}`), http.StatusCreated, "")
	}

	state("blocked")
	refused(`Required status check "ci/build" is expected.`)
	post("pending", "ci/build")
	state("blocked")
	refused(`Required status check "ci/build" is in progress.`)
	post("error", "CI/Build")
	refused(`Required status check "ci/build" has failed.`)
	post("success", "ci/build")
	state("clean")
	post("failure", "ci/lint")
	state("unstable")

	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: "ci/build"}}}}}),
		eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Elsewhere", Files: []prdomain.File{{Path: "elsewhere.txt", Content: "e\n"}}}}}))
	state("behind")
	refused("Head branch is not up to date with the base branch")

	r := f.send(http.MethodPut, world.Owner, pull7Merge, `{"merge_method":"squash"}`)
	wantStatus(t, r, http.StatusOK, "")
	if p := f.get(world.Alice, "/repos/acme/api/pulls/7").object(t); p["merged"] != true || p["mergeable_state"] != "unknown" {
		t.Errorf("after the admin's merge: merged %v, mergeable_state %v", p["merged"], p["mergeable_state"])
	}
}

// A check can pass between the append refusal and response mapping. The
// response must still describe the gate that refused the merge.
func TestPullRequestMergeKeepsRefusedChecksMessage(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPost, world.Bob, reviews7, `{"event":"APPROVE"}`), http.StatusOK, "")
	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci/build"}}}}}))
	const pull7 = "/repos/acme/api/pulls/7"
	head, _ := f.get(world.Alice, pull7).object(t)["head"].(map[string]any)
	pass := prdomain.StatusPosted{Repo: "acme/api", SHA: str(t, head, "sha"), Context: "ci/build", State: prdomain.StatusSuccess}
	writer := f.tw.Writer()
	w := mergeCheckWriter{Writer: writer, afterRefusal: func() {
		if _, err := writer.Append(auth.Credential{Viewer: world.Bob}, pass); err != nil {
			t.Fatal(err)
		}
	}}
	h, err := New(f.h.clock, f.h.random, f.h.authn, f.h.meters, f.h.reader, f.h.pulls, w, "")
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, world.Alice, pull7Merge, `{}`)
	}, twintest.Want{Actor: world.Bob, Payload: pass})
	wantStatus(t, r, http.StatusMethodNotAllowed, "")
	if r.object(t)["message"] != `Required status check "ci/build" is expected.` {
		t.Errorf("refusal lost the original check state: %s", r.Raw)
	}
	if p := f.get(world.Alice, pull7).object(t); p["merged"] != false || p["mergeable_state"] != "clean" {
		t.Errorf("expected the new check to pass without merging: %v", p)
	}
}

type mergeCheckWriter struct {
	Writer
	afterRefusal func()
}

func (w mergeCheckWriter) AppendAll(c auth.Credential, ps ...eventlog.Payload) ([]eventlog.Event, int, error) {
	evs, failed, err := w.Writer.AppendAll(c, ps...)
	if errors.Is(err, prdomain.ErrChecksRequired) {
		w.afterRefusal()
	}
	if err != nil {
		return evs, failed, fmt.Errorf("merge attempt: %w", err)
	}
	return evs, failed, nil
}

// TestPullRequestMergeAsyncPastChecks: an admin's asynchronous merge past
// an unmet checks rule without bypass_rules is not implemented, as past
// the review rule: whether GitHub's background run merges it isn't known.
func TestPullRequestMergeAsyncPastChecks(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.send(http.MethodPost, world.Bob, reviews7, `{"event":"APPROVE"}`), http.StatusOK, "")
	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci/build"}}}}}))
	f.refused(t, http.MethodPut, world.Owner, "/repos/acme/api/pulls/7/merge-async", `{}`, http.StatusNotImplemented)
	f.refused(t, http.MethodPut, world.Alice, "/repos/acme/api/pulls/7/merge-async", `{}`, http.StatusNotImplemented)
}
