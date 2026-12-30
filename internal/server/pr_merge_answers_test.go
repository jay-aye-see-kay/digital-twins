package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The three ways to merge a pull request, side by side: every reason a merge
// is refused, in the order they are checked, with each way's whole answer.
// They share one command (pullwrite.Merge), so a difference between two
// columns is one an API's adapter makes. Which answers are captured and which
// believed: docs/rest-pull-requests.md and docs/graphql-pull-requests.md.

// laddered is acme/api#15, alice's, which everything is wrong with: the
// repository is archived, the pull request a closed draft that conflicts
// with main, and main wants two approvals and a check. acme/api deletes head
// branches on merge and allows no rebase; #16 shares #15's head, and #17 is
// based on it and can't move onto main, where #18 already joins its head.
func laddered() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Add words", Files: []prdomain.File{{Path: "words.txt", Content: "one\ntwo\nthree\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "elsewhere", From: "main", Commits: []prdomain.PushedCommit{{Message: "Elsewhere", Files: []prdomain.File{{Path: "e.txt", Content: "e\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "ladder", From: "main", Commits: []prdomain.PushedCommit{{Message: "Shout two", Files: []prdomain.File{{Path: "words.txt", Content: "one\nTWO\nthree\n"}, {Path: "l.txt", Content: "l\n"}}}}}),
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "stacked", From: "ladder", Commits: []prdomain.PushedCommit{{Message: "On top", Files: []prdomain.File{{Path: "s.txt", Content: "s\n"}}}}}),
		eventlog.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Number two", Files: []prdomain.File{{Path: "words.txt", Content: "one\n2\nthree\n"}}}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Ladder", Base: "main", Head: "ladder"}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Sibling", Base: "elsewhere", Head: "ladder"}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Stacked", Base: "ladder", Head: "stacked"}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Stacked on main", Base: "main", Head: "stacked"}),
		eventlog.By("alice", prdomain.PRConvertedToDraft{Repo: "acme/api", Number: 15}),
		eventlog.By("alice", prdomain.PRClosed{Repo: "acme/api", Number: 15}),
		eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{DeleteBranchOnMerge: new(true), AllowRebaseMerge: new(false)}}),
		eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 2}}}),
		eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 2}, Checks: &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: "ci/build"}}}}}),
		eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}),
	}
}

// mergeAnswers are one rung: what is mended first, and what each way then
// answers. The merge asked for is a rebase at a head that is wrong, until
// told otherwise.
type mergeAnswers struct {
	name  string
	mend  []eventlog.Draft // events
	as    string
	ask   mergeAsk
	rest  string
	graph string
	async string
}

// notAsked is a way to merge a rung leaves out, as it would merge.
const notAsked = "not asked"

// The answers' longer words.
const (
	unrecorded      = "501 not implemented: GitHub's answer to "
	graphUnrecorded = "NOT_IMPLEMENTED not implemented: Mutation.mergePullRequest: GitHub's answer to "
	wouldFail       = unrecorded + "an asynchronous merge the background run would fail (a sha that isn't the head, a conflict, the review rule, the checks rule)"
	sharedHead      = "merging, where head branches are deleted on merge (delete_branch_on_merge), a pull request whose head branch another open pull request also heads"
	stackedStays    = "merging, where head branches are deleted on merge (delete_branch_on_merge), a pull request whose head branch is the base of an open pull request that can't be retargeted onto its base (GitHub's automatic_base_change_failed)"
	aboutProtected  = " (https://docs.github.com/articles/about-protected-branches)"
)

// mergeAsk is the merge to ask for: by method, at the head (atHead) or a
// commit that isn't it; the zero value says nothing.
type mergeAsk struct {
	method string
	atHead bool
}

// mergeLadder is every rung, each mending what the one before was refused
// for: the order the checks are made in.
var mergeLadder = []mergeAnswers{ //nolint:gochecknoglobals // a constant table
	{"archived", "", world.Dana, mergeAsk{method: "rebase"},
		`403 Repository was archived so is read-only.`,
		`NOT_IMPLEMENTED not implemented: Mutation.mergePullRequest in an archived repository`,
		`403 Repository was archived so is read-only.`},
	{"without write", []eventlog.Draft{eventlog.By("owen", orgdomain.RepoUnarchived{Repo: "acme/api"})}, world.Dana, mergeAsk{method: "rebase"},
		unrecorded + `merging without write`,
		graphUnrecorded + `merging without write`,
		unrecorded + `an asynchronous merge without write`},
	{"closed", "", world.Alice, mergeAsk{method: "rebase"},
		unrecorded + `merging a closed pull request`,
		graphUnrecorded + `merging a closed pull request`,
		`400 {"status":"failed","details":{"message":"Pull request is closed."}}`},
	{"a draft", []eventlog.Draft{eventlog.By("alice", prdomain.PRReopened{Repo: "acme/api", Number: 15})}, world.Alice, mergeAsk{method: "rebase"},
		unrecorded + `merging a draft`,
		graphUnrecorded + `merging a draft`,
		unrecorded + `an asynchronous merge of a draft`},
	{"a shared head", []eventlog.Draft{eventlog.By("alice", prdomain.PRReadyForReview{Repo: "acme/api", Number: 15})}, world.Alice, mergeAsk{method: "rebase"},
		unrecorded + sharedHead,
		graphUnrecorded + sharedHead,
		unrecorded + sharedHead},
	{"a method turned off", []eventlog.Draft{eventlog.By("alice", prdomain.PRClosed{Repo: "acme/api", Number: 16})}, world.Alice, mergeAsk{method: "rebase"},
		`405 Rebase merges are not allowed on this repository.`,
		`UNPROCESSABLE Rebase merges are not allowed on this repository.`,
		unrecorded + `an asynchronous merge by a method the repository doesn't allow`},
	{"another head", []eventlog.Draft{eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{AllowRebaseMerge: new(true)}})}, world.Alice, mergeAsk{method: "rebase"},
		`409 Head branch was modified. Review and try the merge again.`,
		`UNPROCESSABLE Head branch was modified. Review and try the merge again.`,
		wouldFail},
	{"a conflict", "", world.Alice, mergeAsk{method: "rebase", atHead: true},
		`405 Pull Request has merge conflicts`,
		`UNPROCESSABLE Pull Request is not mergeable`,
		wouldFail},
	{"a rebase that conflicts", []eventlog.Draft{eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "ladder", Commits: []prdomain.PushedCommit{{Message: "Settle two", Files: []prdomain.File{{Path: "words.txt", Content: "one\n2\nthree\n"}}}}})}, world.Alice, mergeAsk{method: "rebase", atHead: true},
		`405 This branch can't be rebased`,
		`UNPROCESSABLE This branch can't be rebased`,
		wouldFail},
	{"reviews missing", "", world.Alice, mergeAsk{method: "merge", atHead: true},
		`405 At least 2 approving reviews are required by reviewers with write access.` + aboutProtected,
		`UNPROCESSABLE At least 2 approving reviews are required by reviewers with write access.`,
		wouldFail},
	{"nothing said", "", world.Alice, mergeAsk{},
		`405 At least 2 approving reviews are required by reviewers with write access.` + aboutProtected,
		`UNPROCESSABLE At least 2 approving reviews are required by reviewers with write access.`,
		wouldFail},
	{"a check missing", []eventlog.Draft{
		eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 15, State: prdomain.Approved}),
		eventlog.By("owen", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 15, State: prdomain.Approved}),
	}, world.Alice, mergeAsk{method: "merge", atHead: true},
		`405 Required status check "ci/build" is expected.` + aboutProtected,
		`UNPROCESSABLE Required status check "ci/build" is expected.`,
		wouldFail},
	{"behind", []eventlog.Draft{eventlog.By("alice", prdomain.StatusPosted{Repo: "acme/api", SHA: "HEAD", State: prdomain.StatusSuccess, Context: "ci/build"})}, world.Alice, mergeAsk{method: "merge", atHead: true},
		`405 Head branch is not up to date with the base branch` + aboutProtected,
		`UNPROCESSABLE Head branch is not up to date with the base branch`,
		wouldFail},
	{"a stacked pull request that can't move", []eventlog.Draft{eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 2}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci/build"}}}}})}, world.Alice, mergeAsk{method: "merge", atHead: true},
		"501 not implemented: " + stackedStays,
		"NOT_IMPLEMENTED not implemented: Mutation.mergePullRequest with " + stackedStays,
		"501 not implemented: " + stackedStays},
	{"an admin past the check", []eventlog.Draft{eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 2}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci/other"}}}}})}, world.Owner, mergeAsk{method: "merge", atHead: true},
		notAsked,
		notAsked,
		unrecorded + `an admin's asynchronous merge past an unmet checks rule without bypass_rules`},
	{"an admin past the reviews", []eventlog.Draft{eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 3}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci/other"}}}}})}, world.Owner, mergeAsk{method: "merge", atHead: true},
		notAsked,
		notAsked,
		unrecorded + `an admin's asynchronous merge past an unmet review rule without bypass_rules`},
	{"merged already", []eventlog.Draft{
		eventlog.By("alice", prdomain.PRClosed{Repo: "acme/api", Number: 18}),
		eventlog.By("owen", prdomain.PRMerged{Repo: "acme/api", Number: 15, Method: gitmodel.MergeCommit}),
	}, world.Alice, mergeAsk{},
		`200 {"sha":"MERGED","merged":true,"message":"Pull Request successfully merged"}`,
		graphUnrecorded + `merging a merged pull request`,
		`200 {"status":"merged","details":{"message":"Pull request is already merged.","sha":"MERGED"}}`},
	{"merged already, at its head", "", world.Alice, mergeAsk{method: "merge", atHead: true},
		unrecorded + `merging a merged pull request again with a sha or a merge_method`,
		graphUnrecorded + `merging a merged pull request`,
		`200 {"status":"merged","details":{"message":"Pull request is already merged.","sha":"MERGED"}}`},
	{"merged already, without write", "", world.Dana, mergeAsk{},
		unrecorded + `merging without write`,
		graphUnrecorded + `merging without write`,
		unrecorded + `an asynchronous merge without write`},
}

// TestMergeAnswers climbs mergeLadder; no rung appends anything.
func TestMergeAnswers(t *testing.T) {
	t.Parallel()
	c, tw := newLifecycleTwin(t)
	appendTo(t, tw, laddered())
	for _, r := range mergeLadder {
		sha := func() string {
			pull := c.object(c.do(http.MethodGet, "/repos/acme/api/pulls/15", ""), http.StatusOK)
			return fmt.Sprint(asObject(pull["head"])["sha"])
		}
		merged := func() string {
			pull := c.object(c.do(http.MethodGet, "/repos/acme/api/pulls/15", ""), http.StatusOK)
			if sha, ok := pull["merge_commit_sha"].(string); ok && pull["merged"] == true {
				return sha
			}
			return "not merged"
		}
		if r.mend != nil {
			appendTo(t, tw, strings.ReplaceAll(r.mend, `"HEAD"`, `"`+sha()+`"`))
		}
		as := c
		as.token = world.Token(r.as)
		head := strings.Repeat("0", 40)
		if r.ask.atHead {
			head = sha()
		}
		twintest.WantNothingAppended(t, tw, func() {
			for _, way := range []struct {
				name, want string
				merge      func() string
			}{
				{"pulls/merge", r.rest, func() string { return mergeOverREST(as, "merge", head, r.ask) }},
				{"mergePullRequest", r.graph, func() string { return mergeOverGraphQL(as, head, r.ask) }},
				{"pulls/merge-async", r.async, func() string { return mergeOverREST(as, "merge-async", head, r.ask) }},
			} {
				if way.want == notAsked {
					continue
				}
				if got := strings.ReplaceAll(way.merge(), merged(), "MERGED"); got != way.want {
					t.Errorf("%s: %s\n got %s\nwant %s", r.name, way.name, got, way.want)
				}
			}
		})
	}
}

func appendTo(t *testing.T, tw *twintest.Twin, jsonl []eventlog.Draft) {
	t.Helper()
	if _, line, err := tw.Append(strings.NewReader(jsonl)); err != nil {
		t.Fatalf("append (line %d): %v", line, err)
	}
}

// mergeOverREST is acme/api#15's PUT to the merge operation op: the status,
// the message and the documentation_url if it isn't the operation's, or the
// whole body when it isn't an error.
func mergeOverREST(c lifecycleClient, op, head string, ask mergeAsk) string {
	body := `{}`
	if ask.method != "" {
		body = fmt.Sprintf(`{"merge_method":%q,"sha":%q}`, ask.method, head)
	}
	r := c.do(http.MethodPut, "/repos/acme/api/pulls/15/"+op, body)
	var got struct {
		Message string `json:"message"`
		Docs    string `json:"documentation_url"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		c.t.Fatal(err)
	}
	if got.Docs == "" {
		return fmt.Sprintf("%d %s", r.status, r.body)
	}
	if strings.HasPrefix(got.Docs, "https://docs.github.com/rest/pulls/pulls#merge-a-pull-request") {
		return fmt.Sprintf("%d %s", r.status, got.Message)
	}
	return fmt.Sprintf("%d %s (%s)", r.status, got.Message, got.Docs)
}

// mergeOverGraphQL is acme/api#15's mergePullRequest: its one error's type
// and message.
func mergeOverGraphQL(c lifecycleClient, head string, ask mergeAsk) string {
	var node struct {
		Repository struct{ PullRequest struct{ ID string } }
	}
	c.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: 15) { id } } }`, &node)
	input := fmt.Sprintf(`pullRequestId: %q`, node.Repository.PullRequest.ID)
	if ask.method != "" {
		input += fmt.Sprintf(`, mergeMethod: %s, expectedHeadOid: %q`, strings.ToUpper(ask.method), head)
	}
	query, err := json.Marshal(map[string]string{"query": `mutation { mergePullRequest(input: {` + input + `}) { clientMutationId } }`})
	if err != nil {
		c.t.Fatal(err)
	}
	r := c.do(http.MethodPost, "/graphql", string(query))
	var got struct {
		Errors []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		c.t.Fatal(err)
	}
	if r.status != http.StatusOK || len(got.Errors) != 1 {
		return fmt.Sprintf("%d %s", r.status, r.body)
	}
	return got.Errors[0].Type + " " + got.Errors[0].Message
}

// TestMergeAnswersToUnmodelledInput: input the twin doesn't model is refused
// by the API that takes it: authorEmail before anything else, and an
// asynchronous merge for a queue the branch hasn't got after a caller without
// write and the pull request's state, which are answered as for any action.
func TestMergeAnswersToUnmodelledInput(t *testing.T) {
	t.Parallel()
	c, tw := newLifecycleTwin(t)
	for _, ask := range []struct {
		as, path string
		status   int
		want     string
	}{
		{world.Dana, "/repos/acme/api/pulls/7/merge-async", http.StatusNotImplemented, "GitHub's answer to an asynchronous merge without write"},
		{world.Alice, "/repos/acme/api/pulls/7/merge-async", http.StatusNotImplemented, "into a branch without a merge queue (docs/merge-queue.md Q18)"},
		{world.Alice, "/repos/acme/api/pulls/5/merge-async", http.StatusBadRequest, "Pull request is closed."},
		{world.Alice, "/repos/acme/api/pulls/1/merge-async", http.StatusOK, "Pull request is already merged."},
	} {
		as := c
		as.token = world.Token(ask.as)
		twintest.WantNothingAppended(t, tw, func() {
			if r := as.do(http.MethodPut, ask.path, `{"merge_action":"merge_queue"}`); r.status != ask.status || !strings.Contains(r.body, ask.want) {
				t.Errorf("%s asks %s for a queue: %d %s, want %d %s", ask.as, ask.path, r.status, r.body, ask.status, ask.want)
			}
		})
	}
	twintest.WantNothingAppended(t, tw, func() {
		r := c.do(http.MethodPost, "/graphql", `{"query":"mutation { mergePullRequest(input: {pullRequestId: \"PR_none\", authorEmail: \"a@example.com\"}) { clientMutationId } }"}`)
		if !strings.Contains(r.body, `"message":"not implemented: Mutation.mergePullRequest with an authorEmail"`) {
			t.Errorf("an authorEmail: %s", r.body)
		}
	})
}

// TestMergeAnswersToUnclearVerdict: each way's words for a merge that turns
// on an App's verdict whose effect isn't known, a writer's and an admin's.
func TestMergeAnswersToUnclearVerdict(t *testing.T) {
	t.Parallel()
	f, apps := newMarkerWriters(t)
	w := &verdictWorld{f: f, apps: apps, api: restReviews{restDefault}}
	for _, s := range []step{ruled(1), by(world.Mender, requestChanges), by(world.Owner, approve), granted(world.Mender, world.Org, "read", "shop")} {
		s(t, w)
	}
	const unclear = " while it depends on what an App's review without contents:write counts for (dismiss that review, or review again)"
	bob, owner := world.Token(world.Bob), world.Token(world.Owner)
	twintest.WantNothingAppended(t, f.twin, func() {
		for _, ask := range []struct{ token, path, want string }{
			{bob, "/merge", "a merge"},
			{bob, "/merge-async", "an asynchronous merge"},
			{owner, "/merge-async", "an admin's asynchronous merge"},
		} {
			if r := f.do(http.MethodPut, shopPull+ask.path, ask.token, `{}`); r.status != http.StatusNotImplemented || !strings.HasPrefix(r.body, `{"message":"not implemented: `+ask.want+unclear+`"`) {
				t.Errorf("%s: %d %s", ask.want, r.status, r.body)
			}
		}
		if got := mergeAs(t, f, bob, true); got.message != "not implemented: Mutation.mergePullRequest"+unclear {
			t.Errorf("mergePullRequest: %+v", got)
		}
	})
}
