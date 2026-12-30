package rest

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/optable"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/reviewwrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// installed tells an App on every repository of acme with the permissions
// (JSON), and its token, "<slug>-token".
func installed(slug string, permissions map[string]string) []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", URL: "https://acme.test/" + slug, Permissions: permissions}),
		eventlog.By("owen", orgdomain.AppInstalled{App: slug, Org: "acme", Selection: orgdomain.SelectionAll, Permissions: permissions}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: slug + "-token", Login: slug + "[bot]"}),
	}
}

// mainMoves gives acme/shop's main a commit that acme/shop#1's branch hasn't,
// so that there is something to update it with.
func mainMoves() []eventlog.Draft {
	return []eventlog.Draft{eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/shop", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Move on", Files: []prdomain.File{{Path: "NEWS.md", Content: "news\n"}}}}})}
}

// mergeOps are the merge and update operations an App may ask for.
func mergeOps() []operation {
	return slices.DeleteFunc(slices.Clone(operations), func(op operation) bool { return !mergeWrite(op.id) })
}

const noGrant = "Resource not accessible by integration"

// TestAppMergeAccess: which tokens may merge acme/shop#1, or update its
// branch (docs/app-writers.md#merges; believed). A merge needs contents:write
// alone; an update pull_requests:write, and contents:write on the head's
// repository.
func TestAppMergeAccess(t *testing.T) { //nolint:tparallel // its subtests share a world, and each checks what was appended
	t.Parallel()
	f, apps := newAppWriters(t)
	f.append(mainMoves()...)
	f.append(installed("pusher", map[string]string{"contents": "write", "metadata": "read"})...)
	f.append(installed("keeper", map[string]string{"administration": "write", "contents": "read", "metadata": "read", "pull_requests": "write"})...)
	f.append(installed("roamer", map[string]string{"contents": "write", "metadata": "read", "pull_requests": "write"})...)
	f.append(eventlog.By("dave", orgdomain.RepoForked{Source: "acme/api", Owner: "dave", Name: "api"}),
		eventlog.By("dave", prdomain.CommitsPushed{Repo: "dave/api", Branch: "fix", From: "main", Commits: []prdomain.PushedCommit{{Message: "Fix", Files: []prdomain.File{{Path: "fix.txt", Content: "fix\n"}}}}}))
	made := f.send(http.MethodPost, world.Dave, "/repos/acme/api/pulls", `{"title":"Fix","head":"dave:fix","base":"main","maintainer_can_modify":false}`)
	wantStatus(t, made, http.StatusCreated, "")
	fork := num(t, made.object(t), "number")
	token := func(slug string, ask apptest.Ask) string { return "token:" + apps.Token(slug, world.Org, ask).Token }
	gate, mender := token(world.Gate, apptest.Ask{}), token(world.Mender, apptest.Ask{})
	narrowed := func(contents, pulls string) string {
		return token(world.Mender, apptest.Ask{Permissions: map[string]string{"contents": contents, "pull_requests": pulls}})
	}
	const merge, update, both = "merge", "update", "both"

	for _, c := range []struct {
		name, token, repo string
		number            int
		of                string
		status            int
		message           string
	}{
		{"contents read", gate, world.RepoShop, 1, both, http.StatusForbidden, noGrant},
		{"narrowed to contents read", narrowed("read", "write"), world.RepoShop, 1, both, http.StatusForbidden, noGrant},
		{"administration, and contents read", "token:keeper-token", world.RepoShop, 1, both, http.StatusForbidden, noGrant},
		{"contents alone", "token:pusher-token", world.RepoShop, 1, update, http.StatusForbidden, noGrant},
		{"narrowed to pull_requests read", narrowed("write", "read"), world.RepoShop, 1, update, http.StatusForbidden, noGrant},
		{"public, narrowed away", token(world.Mender, apptest.Ask{Repositories: []string{"shop"}}), world.RepoAPI, 7, both, http.StatusForbidden, noGrant},
		{"public, not selected", mender, world.RepoSite, 1, both, http.StatusForbidden, noGrant},
		{"private, not selected", mender, world.RepoVault, 1, both, http.StatusNotFound, "Not Found"},
		{"no such pull request", mender, world.RepoShop, 99, both, http.StatusNotFound, "Not Found"},
		{"a head in a fork", mender, world.RepoAPI, fork, update, http.StatusForbidden, noGrant},
		{"a head in a fork, installed on all of acme", "token:roamer-token", world.RepoAPI, fork, update, http.StatusForbidden, noGrant},
	} {
		for _, op := range mergeOps() {
			if of := map[bool]string{true: update, false: merge}[op.id == opPullsUpdateBranch]; c.of != both && c.of != of {
				continue
			}
			t.Run(c.name+" "+op.id, func(t *testing.T) {
				path := strings.NewReplacer("{owner}/{repo}", c.repo, "{pull_number}", strconv.Itoa(c.number)).Replace(op.path)
				for _, version := range []string{"2022-11-28", "2026-03-10"} {
					var r reply
					twintest.WantNothingAppended(t, f.tw, func() { r = f.send(op.method, c.token, path, "", "X-GitHub-Api-Version", version) })
					wantStatus(t, r, c.status, c.message)
				}
			})
		}
	}

	// A merge is to the base: a fork's gets as far as acme/api's review rule.
	wantStatus(t, f.send(http.MethodPut, mender, fmt.Sprintf("/repos/acme/api/pulls/%d/merge", fork), ""), http.StatusMethodNotAllowed,
		"At least 1 approving review is required by reviewers with write access.")

	wantAppMerges(t, f, mender)
}

// wantAppMerges has mender update acme/shop#1's branch, and an App with
// contents:write alone merge it, in a locked conversation: a lock is on
// comments, not on a merge.
func wantAppMerges(t *testing.T, f *fixture, mender string) {
	t.Helper()
	f.append(eventlog.By("owen", prdomain.IssueLocked{Repo: "acme/shop", Number: 1}))
	update1 := prdomain.BranchesMerged{Repo: world.RepoShop, Base: "bulk-discount", Head: "main", CommitMessage: "Merge branch 'main' into bulk-discount"}
	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, mender, "/repos/acme/shop/pulls/1/update-branch", "") },
		twintest.Want{Actor: "mender[bot]", Payload: update1})
	wantStatus(t, r, http.StatusAccepted, msgUpdatingBranch)
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, "token:pusher-token", "/repos/acme/shop/pulls/1/merge", "") },
		twintest.Want{Actor: "pusher[bot]", Payload: prdomain.PRMerged{Repo: world.RepoShop, Number: 1, Method: gitmodel.MergeCommit}})
	wantStatus(t, r, http.StatusOK, msgMerged)
}

// TestAppMergeGrantHeader: X-Accepted-GitHub-Permissions names what GitHub's
// "Permissions required for GitHub Apps" lists each operation under.
func TestAppMergeGrantHeader(t *testing.T) {
	t.Parallel()
	for op, want := range map[string]string{
		opPullsMerge: "contents=write", opPullsMergeAsync: "contents=write", "pulls/get-merge-async-result": "contents=write",
		opPullsUpdateBranch: "pull_requests=write", "pulls/check-if-merged": "pull_requests=read",
	} {
		if got := optable.Must()[op].Permissions.Header; got != want {
			t.Errorf("%s: %q, want %q", op, got, want)
		}
	}
}

// TestAppMergeUnrenderable: an App REST can't serve merges nothing, as it
// comments on nothing (TestAppUnrenderable).
func TestAppMergeUnrenderable(t *testing.T) {
	t.Parallel()
	f, _ := newAppWriters(t)
	grants := map[string]string{"contents": "write", "metadata": "read", "pull_requests": "write"}
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "blank", Name: "blank", Owner: "acme", Permissions: grants}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "blank", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: grants}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "blank-token", Login: "blank[bot]"}))

	for _, op := range mergeOps() {
		path := strings.NewReplacer("{owner}/{repo}", world.RepoShop, "{pull_number}", "1").Replace(op.path)
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(op.method, "token:blank-token", path, "") })
		wantStatus(t, r, http.StatusNotImplemented, "not implemented: an App registered without its homepage or permissions")
	}
}

// TestAppMerged: what a merge by an App leaves, by each method, in both
// versions, in a repository that deletes merged branches: its bot merged the
// pull request and deleted its head (believed). The bot is named in git where
// a person who merges is: a merge commit's author and a rebase's committer. A
// squash stays its pull request's author's (captured: merge-ok).
func TestAppMerged(t *testing.T) {
	t.Parallel()
	for _, method := range []gitmodel.MergeMethod{gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase} {
		for _, version := range []string{"2022-11-28", "2026-03-10"} {
			t.Run(string(method)+" "+version, func(t *testing.T) {
				t.Parallel()
				f, apps := newAppWriters(t)
				f.append(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/shop", RepoSettingsChange: orgdomain.RepoSettingsChange{DeleteBranchOnMerge: new(true)}}))
				token := "token:" + apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
				var r reply
				twintest.WantAppended(t, f.tw, func() {
					r = f.send(http.MethodPut, token, "/repos/acme/shop/pulls/1/merge", fmt.Sprintf(`{"merge_method":%q}`, method), "X-GitHub-Api-Version", version)
				},
					twintest.Want{Actor: "mender[bot]", Payload: prdomain.PRMerged{Repo: world.RepoShop, Number: 1, Method: method}},
					twintest.Want{Actor: "mender[bot]", Payload: prdomain.HeadRefDeleted{Repo: world.RepoShop, Number: 1}})
				wantStatus(t, r, http.StatusOK, msgMerged)
				wantMergedBy(t, f, str(t, r.object(t), "sha"), method, version)
			})
		}
	}
}

// wantMergedBy asserts who merged acme/shop#1, everywhere REST says so.
func wantMergedBy(t *testing.T, f *fixture, sha string, method gitmodel.MergeMethod, version string) {
	t.Helper()
	const bot, person, github = "mender[bot]", world.Alice, "GitHub"
	read := func(path string) reply {
		r := f.get(world.Owner, "/repos/acme/shop"+path, "X-GitHub-Api-Version", version)
		wantStatus(t, r, http.StatusOK, "")
		return r
	}
	by := sub(t, read("/pulls/1").object(t), "merged_by")
	if by["login"] != bot || by["type"] != "Bot" {
		t.Errorf("merged by %v", by)
	}
	events := read("/issues/1/events").list(t)
	got := make([]string, 0, 3)
	for _, e := range events[len(events)-3:] {
		got = append(got, str(t, e, "event")+" "+str(t, sub(t, e, "actor"), "login"))
	}
	if want := []string{"merged " + bot, "closed " + bot, "head_ref_deleted " + bot}; !slices.Equal(got, want) {
		t.Errorf("the events end %q, want %q", got, want)
	}
	want := map[gitmodel.MergeMethod][2]string{gitmodel.MergeCommit: {bot, github}, gitmodel.Squash: {person, github}, gitmodel.Rebase: {person, bot}}[method]
	commit := sub(t, read("/commits/"+sha).object(t), "commit")
	author, committer := sub(t, commit, "author"), sub(t, commit, "committer")
	if got := [2]string{str(t, author, "name"), str(t, committer, "name")}; got != want {
		t.Errorf("the commit's author and committer: %q, want %q", got, want)
	}
	if noreply := fmt.Sprintf("%d+%s@users.noreply.github.com", num(t, by, "id"), bot); method == gitmodel.MergeCommit && author["email"] != noreply {
		t.Errorf("the merge commit's author: %v, want %s", author, noreply)
	}
}

// TestAppMergeAsync: an App asks for a merge and reads its own request's
// result, each of which GitHub lists under contents:write; a token with less
// reads no result, and another App's isn't known.
func TestAppMergeAsync(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	f.append(installed("pusher", map[string]string{"contents": "write", "metadata": "read"})...)
	const path = "/repos/acme/shop/pulls/1/merge-async"
	token := "token:" + apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
	r := f.send(http.MethodPut, token, path, "")
	wantStatus(t, r, http.StatusAccepted, "")
	if got := r.Header.Get("X-Accepted-Github-Permissions"); got != "contents=write" {
		t.Errorf("X-Accepted-GitHub-Permissions %q", got)
	}
	result := path + "/" + str(t, sub(t, r.object(t), "details"), "uuid")
	read := f.get(token, result)
	wantStatus(t, read, http.StatusOK, "")
	if read.object(t)["status"] != "merged" {
		t.Errorf("the result: %s", read.Raw)
	}
	wantStatus(t, f.get("token:"+apps.Token(world.Gate, world.Org, apptest.Ask{}).Token, result), http.StatusForbidden, noGrant)
	wantStatus(t, f.get("token:pusher-token", result), http.StatusNotImplemented, "not implemented: GitHub's answer to another caller's asynchronous merge result")
}

// TestAppMergesPastARule: a rule holds an App as it does a writer, in the same
// words, until its own approval counts; one that has administration:write too
// is refused by name where that would matter (B13), as whether it merges as an
// admin does isn't known. Its token narrowed off administration is refused the
// same: the domain sees the installation.
func TestAppMergesPastARule(t *testing.T) {
	t.Parallel()
	f, _ := newAppWriters(t)
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "ruler", Name: "ruler", Owner: "acme", URL: "https://acme.test/ruler", Permissions: map[string]string{"administration": "write", "contents": "write", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "ruler", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "contents": "write", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "ruler-token", Login: "ruler[bot]"}),
		eventlog.By("owen", orgdomain.AppRegistered{Slug: "roamer", Name: "roamer", Owner: "acme", URL: "https://acme.test/roamer", Permissions: map[string]string{"contents": "write", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "roamer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "write", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "roamer-token", Login: "roamer[bot]"}),
		eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/shop", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}}}))
	merge := func(slug string, status int, message string) {
		t.Helper()
		var r reply
		do := func() { r = f.send(http.MethodPut, "token:"+slug+"-token", "/repos/acme/shop/pulls/1/merge", "") }
		if status == http.StatusOK {
			do()
		} else {
			twintest.WantNothingAppended(t, f.tw, do)
		}
		wantStatus(t, r, status, message)
	}
	merge("ruler", http.StatusNotImplemented, "not implemented: branch protection: getting past a rule as an App with administration:write (reviews)")
	merge("roamer", http.StatusMethodNotAllowed, "At least 1 approving review is required by reviewers with write access.")
	wantStatus(t, f.send(http.MethodPost, "token:roamer-token", "/repos/acme/shop/pulls/1/reviews", `{"event":"APPROVE"}`), http.StatusOK, "")
	// gate's request for changes counts for nobody knows what, until dismissed.
	gates := f.appended(eventlog.By("gate[bot]", prdomain.ReviewSubmitted{Repo: "acme/shop", Number: 1, State: prdomain.ChangesRequested, Body: "x"}))
	merge("roamer", http.StatusNotImplemented, "not implemented: a merge "+reviewwrite.UnknownDecision)
	f.append(eventlog.By("owen", prdomain.ReviewDismissed{Repo: "acme/shop", Number: 1, Review: gates, Message: "x"}))
	merge("roamer", http.StatusOK, msgMerged)
}
