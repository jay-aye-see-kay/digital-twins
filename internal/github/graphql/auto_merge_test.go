package graphql

import (
	"fmt"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 222: auto-merge over GraphQL (docs/domain-pull-requests.md#auto-merge).
// Nothing is captured: the words are those people quote GitHub in.

const (
	enableMut  = `mutation { enablePullRequestAutoMerge(input: {pullRequestId: %q%s, clientMutationId: "e"}) { clientMutationId actor { login } pullRequest { number state autoMergeRequest { ` + autoFields + ` } } } }`
	disableMut = `mutation { disablePullRequestAutoMerge(input: {pullRequestId: %q%s, clientMutationId: "d"}) { clientMutationId actor { login } pullRequest { number autoMergeRequest { enabledAt } } } }`
	autoFields = `authorEmail commitBody commitHeadline enabledBy { __typename login } mergeMethod pullRequest { number }`
)

// autoWorld: alice owns acme/api, which allows auto-merge; bob has write, rita
// read. main needs an approval and the check build. Into it, all bob's: #1 waits
// for both, #2 conflicts, #3 is a draft, #5 can be merged, and #6 could but for
// lint failing. #4 is into plain, which has no rule, and #7 rita's, from her fork.
func autoWorld(t *testing.T) *fixture {
	t.Helper()
	w := story.New(time.Date(2025, 1, 5, 9, 0, 0, 0, time.UTC))
	for _, u := range []string{"alice", "bob", "rita"} {
		w.User(u).Token(u+"-token", "repo", "read:org")
	}
	acme := w.Org("acme", "alice")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write).Collaborator("rita", orgdomain.Read)
	w.Wait(orgdomain.SetupTime)
	w.Do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", AllowAutoMerge: new(true)})
	w.Do("rita", orgdomain.RepoForked{Source: "acme/api", Owner: "rita", Name: "api"})
	w.Wait(orgdomain.SetupTime)
	api := w.Repo("acme/api")
	api.Branch("plain").From("main").By("alice").Push(story.Commit("Plain").File("plain.txt", "p\n"))
	pull := func(branch, base, file string) *story.PR {
		api.Branch(branch).From(base).By("bob").Push(story.Commit(branch).File(file, branch+"\n"))
		return api.OpenPR("bob", branch).Head(branch).Base(base)
	}
	pull("waits", "main", "waits.txt")
	pull("clash", "main", "clash.txt")
	pull("draft", "main", "draft.txt").AsDraft()
	pull("free", "plain", "free.txt")
	clean, unstable := pull("clean", "main", "clean.txt"), pull("unstable", "main", "unstable.txt")
	w.Repo("rita/api").Branch("theirs").From("main").By("rita").Push(story.Commit("theirs").File("theirs.txt", "t\n"))
	api.OpenPR("rita", "theirs").Head("theirs").HeadIn("rita/api")
	api.Branch("main").By("alice").Push(story.Commit("Main moves").File("clash.txt", "main\n"))
	api.By("alice").RequireReviews("main", 1, false).RequireChecks("main", false, prdomain.RequiredCheck{Context: "build"})
	for _, p := range []struct {
		pr     *story.PR
		branch string
	}{{clean, "clean"}, {unstable, "unstable"}} {
		p.pr.By("alice").Approve("")
		api.Status(api.RefSHA(p.branch), "build").By("bob").Success()
	}
	api.Status(api.RefSHA("unstable"), "lint").By("bob").Failure()
	seed := twintest.Of(t, w)
	return newSeeded(t, ratelimit.New(ratelimit.Raised(1<<30)...), seed)
}

// TestEnablePullRequestAutoMergeGraphQL: enabled on a pull request its base's rule
// holds, by whom and as they asked; again, it changes nothing.
func TestEnablePullRequestAutoMergeGraphQL(t *testing.T) {
	t.Parallel()
	f := autoWorld(t)
	id := mergeNodeID(f, 1)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(bobTok, fmt.Sprintf(enableMut, id, `, mergeMethod: SQUASH, commitHeadline: "Waited", commitBody: ""`))
	}, twintest.Want{Actor: "bob", Payload: prdomain.AutoMergeEnabled{Repo: "acme/api", Number: 1, Method: gitmodel.Squash, CommitTitle: "Waited", CommitMessage: new("")}})
	r.want(t, `{"enablePullRequestAutoMerge":{"clientMutationId":"e","actor":{"login":"bob"},"pullRequest":{"number":1,"state":"OPEN","autoMergeRequest":{
		"authorEmail":null,"commitBody":"","commitHeadline":"Waited","enabledBy":{"__typename":"User","login":"bob"},"mergeMethod":"SQUASH","pullRequest":{"number":1}}}}}`)
	twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(aliTok, fmt.Sprintf(enableMut, id, `, mergeMethod: REBASE`)) })
	if by := str(lookup(r.Data, "enablePullRequestAutoMerge", "pullRequest", "autoMergeRequest", "enabledBy", "login")); by != "bob" || len(r.Errors) != 0 {
		t.Errorf("enabled again: %s", r.Raw)
	}

	// Withdrawn, and with nothing but the defaults: a merge commit, no texts.
	twintest.WantAppended(t, f.tw, func() { r = f.ask(aliTok, fmt.Sprintf(disableMut, id, "")) },
		twintest.Want{Actor: "alice", Payload: prdomain.AutoMergeDisabled{Repo: "acme/api", Number: 1}})
	r.want(t, `{"disablePullRequestAutoMerge":{"clientMutationId":"d","actor":{"login":"alice"},"pullRequest":{"number":1,"autoMergeRequest":null}}}`)
	f.ask(aliTok, fmt.Sprintf(enableMut, id, "")).
		want(t, `{"enablePullRequestAutoMerge":{"clientMutationId":"e","actor":{"login":"alice"},"pullRequest":{"number":1,"state":"OPEN","autoMergeRequest":{
		"authorEmail":null,"commitBody":null,"commitHeadline":null,"enabledBy":{"__typename":"User","login":"alice"},"mergeMethod":"MERGE","pullRequest":{"number":1}}}}}`)
	// The timeline has each, by who did it.
	f.ask(ritaTok, `{ repository(owner: "acme", name: "api") { pullRequest(number: 1) { timelineItems(first: 9, itemTypes: [AUTO_MERGE_ENABLED_EVENT, AUTO_SQUASH_ENABLED_EVENT, AUTO_REBASE_ENABLED_EVENT, AUTO_MERGE_DISABLED_EVENT]) { nodes { __typename
		... on AutoSquashEnabledEvent { actor { login } enabler { login } pullRequest { number } }
		... on AutoMergeEnabledEvent { actor { login } enabler { login } pullRequest { number } }
		... on AutoMergeDisabledEvent { actor { login } disabler { login } pullRequest { number } reason reasonCode } } } } } }`).
		want(t, `{"repository":{"pullRequest":{"timelineItems":{"nodes":[
			{"__typename":"AutoSquashEnabledEvent","actor":{"login":"bob"},"enabler":{"login":"bob"},"pullRequest":{"number":1}},
			{"__typename":"AutoMergeDisabledEvent","actor":{"login":"alice"},"disabler":{"login":"alice"},"pullRequest":{"number":1},"reason":"Manually disabled by user","reasonCode":"manually_disabled"},
			{"__typename":"AutoMergeEnabledEvent","actor":{"login":"alice"},"enabler":{"login":"alice"},"pullRequest":{"number":1}}]}}}}`)
}

// TestAutoMergeRefusalsGraphQL: refused in GitHub's words where someone has quoted
// them, and by name where nobody has, with nothing appended.
func TestAutoMergeRefusalsGraphQL(t *testing.T) {
	t.Parallel()
	f := autoWorld(t)
	refused := func(login string, number int, more, message string) {
		t.Helper()
		id := mergeNodeID(f, number)
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(login, fmt.Sprintf(enableMut, id, more)) })
		r.wantError(t, typeUnprocessable, `["enablePullRequestAutoMerge"]`, message)
	}
	set := func(settings orgdomain.RepoSettingsChanged) {
		settings.Repo = world.RepoAPI
		f.append(eventlog.By("alice", settings))
	}
	refused(bobTok, 5, "", "Pull request Pull request is in clean status")
	refused(aliTok, 6, "", "Pull request Pull request is in unstable status")
	refused(bobTok, 4, "", "Pull request Protected branch rules not configured for this branch")
	waits := mergeNodeID(f, 1)
	for _, c := range []struct {
		login, id, more, why string
	}{
		{bobTok, mergeNodeID(f, 2), "", "a conflict"},
		{bobTok, mergeNodeID(f, 3), "", "a draft"},
		{ritaTok, waits, "", "a reader"},
		{ritaTok, mergeNodeID(f, 7), "", "an author without write"},
		{bobTok, waits, `, authorEmail: "bob@example.com"`, "authorEmail"},
		{bobTok, waits, `, includeStack: true`, "includeStack"},
		{bobTok, waits, `, expectedHeadOid: "` + fmt.Sprintf("%040d", 1) + `"`, "another head"},
	} {
		wantNI(t, f, c.login, fmt.Sprintf(enableMut, c.id, c.more), "enablePullRequestAutoMerge", c.why)
	}
	wantNI(t, f, bobTok, fmt.Sprintf(disableMut, waits, ""), "disablePullRequestAutoMerge", "nothing to disable")
	wantNI(t, f, bobTok, fmt.Sprintf(disableMut, waits, ", includeStack: true"), "disablePullRequestAutoMerge", "includeStack")

	set(orgdomain.RepoSettingsChanged{AllowMergeCommit: new(false), AllowSquashMerge: new(false)})
	refused(bobTok, 1, "", "Merge method merge commits are not allowed on this repository")
	wantNI(t, f, bobTok, fmt.Sprintf(enableMut, waits, ", mergeMethod: SQUASH"), "enablePullRequestAutoMerge", "a squash that isn't allowed")
	set(orgdomain.RepoSettingsChanged{AllowAutoMerge: new(false)})
	refused(bobTok, 1, "", "Auto merge is not allowed for this repository")
	set(orgdomain.RepoSettingsChanged{AllowAutoMerge: new(true), AllowMergeCommit: new(true)})

	f.append(eventlog.By("alice", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}, LinearHistory: true, Pushers: &prdomain.ActorList{}}}))
	refused(bobTok, 1, "", "Pull request User is not authorized for this protected branch")
	wantNI(t, f, aliTok, fmt.Sprintf(enableMut, waits, ""), "enablePullRequestAutoMerge", "a merge commit under a linear history")

	// Someone else's, without write; and a reader's own.
	f.append(eventlog.By("alice", prdomain.AutoMergeEnabled{Repo: "acme/api", Number: 1, Method: gitmodel.Rebase}),
		eventlog.By("alice", prdomain.AutoMergeEnabled{Repo: "acme/api", Number: 7, Method: gitmodel.Rebase}))
	wantNI(t, f, ritaTok, fmt.Sprintf(disableMut, waits, ""), "disablePullRequestAutoMerge", "a reader")
	wantNI(t, f, ritaTok, `mutation { updatePullRequest(input: {pullRequestId: "`+mergeNodeID(f, 7)+`", baseRefName: "plain"}) { clientMutationId } }`, "updatePullRequest", "a new base without write")
	twintest.WantAppended(t, f.tw, func() { f.ask(ritaTok, fmt.Sprintf(disableMut, mergeNodeID(f, 7), "")) },
		twintest.Want{Actor: "rita", Payload: prdomain.AutoMergeDisabled{Repo: "acme/api", Number: 7}})
}

// TestAutoMergeViewerFields: each says what its mutation would do for the viewer.
func TestAutoMergeViewerFields(t *testing.T) {
	t.Parallel()
	f := autoWorld(t)
	can := func(login string, number int, enable, disable bool) {
		t.Helper()
		f.ask(login, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %d) { viewerCanEnableAutoMerge viewerCanDisableAutoMerge } } }`, number)).
			want(t, fmt.Sprintf(`{"repository":{"pullRequest":{"viewerCanEnableAutoMerge":%v,"viewerCanDisableAutoMerge":%v}}}`, enable, disable))
	}
	can(bobTok, 1, true, false)
	can(aliTok, 1, true, false)
	can(ritaTok, 7, false, false)
	for n := 2; n <= 6; n++ {
		can(bobTok, n, false, false)
	}
	f.append(eventlog.By("bob", prdomain.AutoMergeEnabled{Repo: "acme/api", Number: 1, Method: gitmodel.MergeCommit}),
		eventlog.By("bob", prdomain.AutoMergeEnabled{Repo: "acme/api", Number: 7, Method: gitmodel.Squash}))
	can(aliTok, 1, false, true)
	can(ritaTok, 1, false, false)
	can(ritaTok, 7, false, true)

	// Rita's push disables it, and only the reason's words are known; a merged
	// pull request keeps its request, with nothing to disable.
	f.append(eventlog.By("rita", prdomain.CommitsPushed{Repo: "rita/api", Branch: "theirs", Commits: []prdomain.PushedCommit{{Message: "More", Files: []prdomain.File{{Path: "more.txt", Content: "m\n"}}}}}),
		eventlog.By("alice", prdomain.PRMerged{Repo: "acme/api", Number: 1, Method: gitmodel.MergeCommit}))
	can(aliTok, 1, false, false)
	r := f.ask(bobTok, `{ repository(owner: "acme", name: "api") { merged: pullRequest(number: 1) { autoMergeRequest { mergeMethod } } pullRequest(number: 7) { autoMergeRequest { mergeMethod } timelineItems(last: 1, itemTypes: [AUTO_MERGE_DISABLED_EVENT]) { nodes { ... on AutoMergeDisabledEvent { disabler { login } reason reasonCode } } } } } }`)
	r.wantData(t, `{"repository":{"merged":{"autoMergeRequest":{"mergeMethod":"MERGE"}},"pullRequest":{"autoMergeRequest":null,"timelineItems":{"nodes":[{"disabler":{"login":"bob"},"reason":"Head branch was pushed to by a user without write access","reasonCode":null}]}}}}`)
	r.wantError(t, typeNotImplemented, `["repository","pullRequest","timelineItems","nodes",0,"reasonCode"]`,
		`not implemented: AutoMergeDisabledEvent.reasonCode where the reason is "Head branch was pushed to by a user without write access"`)
}
