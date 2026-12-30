package server

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The ways to update a pull request: REST's pulls/update and issues/update,
// GraphQL's updatePullRequest, and closePullRequest and reopenPullRequest for a
// state alone. A pull request's own fields and state go through one command
// (pullwrite.Update), so a difference between those answers is one an API's adapter
// makes.
func pullUpdateWays() []updateWay {
	toggle := mutated("closePullRequest", "pullRequestId")
	toggle.name = "toggle"
	return []updateWay{
		patched("pulls/update", "pulls"), patched("issues/update", "issues"),
		mutated("updatePullRequest", "pullRequestId"), toggle,
	}
}

// pullUpdateSeed is an archived acme/api whose main wants an approval, with two more
// pull requests: #15, dana's, with auto-merge on, who has lost write since, and #16,
// from #11's head into release.
func pullUpdateSeed() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{AllowAutoMerge: new(true)}}),
		eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}}}),
		eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dana", Permission: orgdomain.Write}),
		eventlog.By("dana", prdomain.CommitsPushed{Repo: "acme/api", Branch: "danas", From: "main", Commits: []prdomain.PushedCommit{{Message: "Dana's", Files: []prdomain.File{{Path: "d.txt", Content: "d\n"}}}}}),
		eventlog.By("dana", prdomain.PROpened{Repo: "acme/api", Title: "Dana's", Base: "main", Head: "danas"}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Metrics for the release", Base: "release", Head: "rework-routes"}),
		eventlog.By("dana", prdomain.AutoMergeEnabled{Repo: "acme/api", Number: 15, Method: gitmodel.MergeCommit}),
		eventlog.By("owen", orgdomain.CollaboratorRemoved{Repo: "acme/api", User: "dana"}),
		eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}),
	}
}

// pullUpdateLadder is every refusal, each rung mending what the one before was refused for.
var pullUpdateLadder = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"archived", nil, world.Dana, 1, []updateAsk{
		{`{"base":"frank:main","maintainer_can_modify":true,"title":"","state":"open"}`, `403 Repository was archived so is read-only.`},
		{`{"title":"","state":"open","milestone":9}`, `403 Repository was archived so is read-only.`},
		{`baseRefName: "frank:main", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest in an archived repository`},
		{`reopenPullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.reopenPullRequest in an archived repository`},
	}},
	{"blocked by the owner", []eventlog.Draft{
		eventlog.By("owen", orgdomain.RepoUnarchived{Repo: "acme/api"}),
		eventlog.By("owen", orgdomain.UserBlocked{Blocker: "acme", User: "erin"}),
	}, world.Erin, 1, []updateAsk{
		{`{"base":"frank:main","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a change of base branch of a merged pull request`},
		{`{"title":"","state":"open","milestone":9}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`baseRefName: "frank:main", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest by a viewer blocked by the repository owner`},
		{`reopenPullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.reopenPullRequest by a viewer blocked by the repository owner`},
	}},
	{"a base for a merged one", nil, world.Dana, 1, []updateAsk{
		{`{"base":"frank:main","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a change of base branch of a merged pull request`},
		notSent,
		{`baseRefName: "frank:main", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a change of base branch of a merged pull request`},
		notSent,
	}},
	{"a base for a closed one", nil, world.Dana, 5, []updateAsk{
		{`{"base":"frank:main","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a change of base branch of a closed pull request`},
		notSent,
		{`baseRefName: "frank:main", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a change of base branch of a closed pull request`},
		notSent,
	}},
	{"a base in another repository", nil, world.Dana, 15, []updateAsk{
		{`{"base":"frank:main","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a base branch in another repository`},
		notSent,
		{`baseRefName: "frank:main", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a base branch in another repository`},
		notSent,
	}},
	{"a base that is the head", nil, world.Dana, 15, []updateAsk{
		{`{"base":"danas","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a base branch that is the head branch`},
		notSent,
		{`baseRefName: "danas", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a base branch that is the head branch`},
		notSent,
	}},
	{"a base, without write, under auto-merge", nil, world.Dana, 15, []updateAsk{
		{`{"base":"release","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: a change of base branch, by someone without write, of a pull request with auto-merge enabled`},
		notSent,
		{`baseRefName: "release", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest with a change of base branch, by someone without write, of a pull request with auto-merge enabled`},
		notSent,
	}},
	{"maintainers let in", nil, world.Dana, 1, []updateAsk{
		{`{"maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: a change of maintainer_can_modify`},
		notSent,
		{`maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest with a change of maintainerCanModify`},
		notSent,
	}},
	{"an empty title, on another's", nil, world.Dana, 1, []updateAsk{
		{`{"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a pull request edit by someone who may not edit it`},
		{`{"title":"","state":"open","milestone":9}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a blank title`},
		notSent,
	}},
	{"an empty title", nil, world.Alice, 1, []updateAsk{
		{`{"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a pull request title it refuses`},
		{`{"title":"","state":"open","milestone":9}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a blank title`},
		notSent,
	}},
	{"a blank title", nil, world.Alice, 11, []updateAsk{
		{`{"title":" "}`, `ok
+0 pr_edited {"title":" "}`},
		{`{"title":" "}`, `ok
+0 pr_edited {"title":" "}`},
		{`title: " "`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a blank title`},
		notSent,
	}},
	{"a merged one reopened, on another's", nil, world.Dana, 1, []updateAsk{
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to a pull request edit by someone who may not edit it`},
		{`{"title":"Mine","state":"open","milestone":9}`, `403 Must have admin rights to Repository.`},
		{`title: "Mine", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest reopening a merged pull request`},
		notSent,
	}},
	{"a merged one reopened", nil, world.Alice, 1, []updateAsk{
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen (merged, its head or base branch gone, or by someone who may not)`},
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen`},
		{`title: "Mine", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest reopening a merged pull request`},
		{`reopenPullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.reopenPullRequest of a merged pull request`},
	}},
	{"a facet that isn't there", nil, world.Alice, 11, []updateAsk{
		notSent,
		{`{"title":"Mine","milestone":9,"state":"closed"}`, `422 Validation Failed [{"value":9,"resource":"Issue","field":"milestone","code":"invalid"}]`},
		{`title: "Mine", labelIds: ["LA_none"], state: CLOSED`, `NOT_FOUND Could not resolve to a node with the global id of 'LA_none'`},
		notSent,
	}},
	{"a type", nil, world.Alice, 11, []updateAsk{
		notSent,
		{`{"title":"Mine","type":"Bug","milestone":9,"state":"closed"}`, `501 not implemented: an issue type on a pull request`},
		notSent,
		notSent,
	}},
	{"an assignee who can't be", nil, world.Alice, 11, []updateAsk{
		notSent,
		{`{"title":"Mine","assignees":["erin"],"state":"closed"}`, `422 Validation Failed [{"value":"erin","resource":"Issue","field":"assignees","code":"invalid"}]`},
		{`title: "Mine", assigneeIds: [<user erin>], state: CLOSED`, "FORBIDDEN alice does not have the correct permissions to execute `UpdatePullRequest`"},
		notSent,
	}},
	{"an edit of another's", nil, world.Dana, 11, []updateAsk{
		{`{"title":"Mine","state":"closed"}`, `501 not implemented: GitHub's answer to a pull request edit by someone who may not edit it`},
		{`{"title":"Mine","state":"closed"}`, `403 Must have admin rights to Repository.`},
		{`title: "Mine", state: CLOSED`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		notSent,
	}},
	{"a base for another's", nil, world.Dana, 11, []updateAsk{
		{`{"base":"release","state":"closed"}`, `501 not implemented: GitHub's answer to a change of base branch by someone who may not edit the pull request`},
		notSent,
		{`baseRefName: "release", state: CLOSED`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		notSent,
	}},
	{"a facet of another's", nil, world.Dana, 11, []updateAsk{
		notSent,
		{`{"labels":["docs"],"milestone":1,"assignees":["alice"]}`, `ok`},
		{`labelIds: [<label docs>]`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		notSent,
	}},
	{"a facet of one's own, without triage", nil, world.Dana, 15, []updateAsk{
		notSent,
		{`{"body":"Mine","labels":["docs"],"milestone":1,"assignees":["alice"]}`, `ok
+0 pr_edited {"body":"Mine"}`},
		{`body: "Mine", labelIds: [<label docs>]`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		notSent,
	}},
	{"another's closed", nil, world.Dana, 11, []updateAsk{
		{`{"state":"closed"}`, `501 not implemented: GitHub's answer to closing a pull request by someone who may not close it`},
		{`{"state":"closed"}`, `403 Must have admin rights to Repository.`},
		{`state: CLOSED`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		{`closePullRequest! `, "FORBIDDEN dana does not have the correct permissions to execute `ClosePullRequest`"},
	}},
	{"another's reopened", nil, world.Dana, 5, []updateAsk{
		{`{"state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen (merged, its head or base branch gone, or by someone who may not)`},
		{`{"state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen`},
		{`state: OPEN`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		{`reopenPullRequest! `, "FORBIDDEN dana does not have the correct permissions to execute `ReopenPullRequest`"},
	}},
	{"a base that isn't there", nil, world.Alice, 11, []updateAsk{
		{`{"base":"nowhere","state":"closed"}`, `501 not implemented: GitHub's answer to a base branch that isn't there`},
		notSent,
		{`baseRefName: "nowhere", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a base branch that isn't there`},
		notSent,
	}},
	{"a base with a bad name", nil, world.Alice, 11, []updateAsk{
		{`{"base":"no..where","state":"closed"}`, `501 not implemented: GitHub's answer to a pull request title or a base branch it refuses (a bad name, or one that has every commit of the head)`},
		notSent,
		{`baseRefName: "no..where", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a pull request title or a base branch it refuses (a bad name, or one that has every commit of the head)`},
		notSent,
	}},
	{"a base that has the head's commits", []eventlog.Draft{eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "above", From: "rework-routes", Commits: []prdomain.PushedCommit{{Message: "Above", Files: []prdomain.File{{Path: "a.txt", Content: "a\n"}}}}})}, world.Alice, 11, []updateAsk{
		{`{"base":"above","state":"closed"}`, `501 not implemented: GitHub's answer to a pull request title or a base branch it refuses (a bad name, or one that has every commit of the head)`},
		notSent,
		{`baseRefName: "above", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a pull request title or a base branch it refuses (a bad name, or one that has every commit of the head)`},
		notSent,
	}},
	{"a base another from the head has", nil, world.Alice, 11, []updateAsk{
		{`{"base":"release","state":"closed"}`, `501 not implemented: GitHub's answer to a base an open pull request from the same head already has`},
		notSent,
		{`baseRefName: "release", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a base an open pull request from the same head already has`},
		notSent,
	}},
	{"a base under a stale approval", []eventlog.Draft{
		eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "elsewhere", From: "main", Commits: []prdomain.PushedCommit{{Message: "Elsewhere", Files: []prdomain.File{{Path: "e.txt", Content: "e\n"}}}}}),
		eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}}}),
		eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 11, State: prdomain.Approved}),
	}, world.Alice, 11, []updateAsk{
		{`{"base":"elsewhere","state":"closed"}`, `501 not implemented: a change of base branch of a pull request with an approval a stale-approval rule might dismiss`},
		notSent,
		{`baseRefName: "elsewhere", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest with a change of base branch of a pull request with an approval a stale-approval rule might dismiss`},
		notSent,
	}},
	{"reopened beside another from its head", []eventlog.Draft{eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Again", Base: "main", Head: "drop-v1"})}, world.Alice, 5, []updateAsk{
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request another open one duplicates`},
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request another open one duplicates`},
		{`title: "Mine", state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a pull request joining branches an open one already joins, or a change already made`},
		{`reopenPullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.reopenPullRequest: GitHub's answer to a pull request joining branches an open one already joins, or a change already made`},
	}},
	{"reopened with its head gone", []eventlog.Draft{
		eventlog.By("alice", prdomain.PRClosed{Repo: "acme/api", Number: 17}),
		eventlog.By("alice", prdomain.HeadRefDeleted{Repo: "acme/api", Number: 5}),
	}, world.Alice, 5, []updateAsk{
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen (merged, its head or base branch gone, or by someone who may not)`},
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen`},
		{`title: "Mine", state: OPEN`, "FORBIDDEN alice does not have the correct permissions to execute `UpdatePullRequest`"},
		{`reopenPullRequest! `, "FORBIDDEN alice does not have the correct permissions to execute `ReopenPullRequest`"},
	}},
	{"closed in a merge queue", []eventlog.Draft{
		eventlog.By("dana", prdomain.AutoMergeDisabled{Repo: "acme/api", Number: 15}),
		eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}, MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 2, MinMergeWait: 60, MaxMerge: 5, CheckTimeout: 60}}}),
		eventlog.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Queued", Base: "main", Head: "elsewhere"}),
		eventlog.By("bob", prdomain.ReviewSubmitted{Repo: "acme/api", Number: 18, State: prdomain.Approved}),
		eventlog.By("alice", prdomain.PREnqueued{Repo: "acme/api", Number: 18}),
	}, world.Alice, 18, []updateAsk{
		{`{"title":"Mine","state":"closed"}`, `501 not implemented: merge queue: closing it while it is in a merge queue: #18 (Q13)`},
		{`{"title":"Mine","state":"closed"}`, `501 not implemented: merge queue: closing it while it is in a merge queue: #18 (Q13)`},
		{`title: "Mine", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: merge queue: closing it while it is in a merge queue: #18 (Q13)`},
		{`closePullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.closePullRequest: merge queue: closing it while it is in a merge queue: #18 (Q13)`},
	}},
	{"a base in a merge queue", nil, world.Alice, 18, []updateAsk{
		{`{"title":"Mine","base":"release"}`, `501 not implemented: merge queue: a new base while it is in a merge queue: #18 (Q13)`},
		notSent,
		{`title: "Mine", baseRefName: "release"`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: merge queue: a new base while it is in a merge queue: #18 (Q13)`},
		notSent,
	}},
}

// pullUpdateChoices is every choice of events, each made of the pull request as the seed
// left it.
var pullUpdateChoices = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"as it is", []eventlog.Draft{eventlog.By("owen", orgdomain.RepoUnarchived{Repo: "acme/api"})}, world.Alice, 11, []updateAsk{
		{`{"title":"Serve /metrics from the router","body":"","base":"main","maintainer_can_modify":false,"state":"open"}`, `ok`},
		{`{"title":"Serve /metrics from the router","body":"","labels":[],"assignees":[],"milestone":null,"type":null,"state":"open"}`, `ok`},
		{`title: "Serve /metrics from the router", body: "", baseRefName: "main", maintainerCanModify: false, labelIds: [], assigneeIds: [], milestoneId: null, state: OPEN`, `ok`},
		{`reopenPullRequest! `, `ok`},
	}},
	{"nothing said, by anyone", nil, world.Dana, 11, []updateAsk{
		{`{}`, `ok`},
		{`{}`, `ok`},
		{`clientMutationId: "x"`, `ok`},
		notSent,
	}},
	{"as it is, by anyone", nil, world.Dana, 11, []updateAsk{
		{`{"title":"Serve /metrics from the router","state":"open"}`, `ok`},
		{`{"title":"Serve /metrics from the router","state":"open"}`, `ok`},
		{`title: "Serve /metrics from the router", state: OPEN`, `ok`},
		{`reopenPullRequest! `, `ok`},
	}},
	{"a title", nil, world.Alice, 11, []updateAsk{
		{`{"title":"Mine"}`, `ok
+0 pr_edited {"title":"Mine"}`},
		{`{"title":"Mine"}`, `ok
+0 pr_edited {"title":"Mine"}`},
		{`title: "Mine"`, `ok
+0 pr_edited {"title":"Mine"}`},
		notSent,
	}},
	{"a body, and the title as it is", nil, world.Alice, 11, []updateAsk{
		{`{"title":"Serve /metrics from the router","body":"Now said"}`, `ok
+0 pr_edited {"body":"Now said"}`},
		{`{"title":"Serve /metrics from the router","body":"Now said"}`, `ok
+0 pr_edited {"body":"Now said"}`},
		{`title: "Serve /metrics from the router", body: "Now said"`, `ok
+0 pr_edited {"body":"Now said"}`},
		notSent,
	}},
	{"a body taken out", nil, world.Alice, 3, []updateAsk{
		{`{"body":""}`, `ok
+0 pr_edited {"body":""}`},
		{`{"body":""}`, `ok
+0 pr_edited {"body":""}`},
		{`body: ""`, `ok
+0 pr_edited {"body":""}`},
		notSent,
	}},
	{"a null body", nil, world.Alice, 3, []updateAsk{
		{`{"body":null}`, `501 not implemented: GitHub's answer to this body (decode application/json: decode PullsUpdateReq: callback: decode field "body": unexpected byte 110 'n' at 8)`},
		{`{"body":null}`, `ok
+0 pr_edited {"body":""}`},
		{`body: null`, `ok`},
		notSent,
	}},
	{"a base", nil, world.Alice, 16, []updateAsk{
		{`{"base":"danas"}`, `ok
+0 pr_edited {"base":"danas"}`},
		notSent,
		{`baseRefName: "danas"`, `ok
+0 pr_edited {"base":"danas"}`},
		notSent,
	}},
	{"everything of its own", nil, world.Alice, 16, []updateAsk{
		{`{"state":"closed","base":"danas","body":"Now said","title":"Mine"}`, `ok
+0 pr_edited {"title":"Mine","body":"Now said","base":"danas"}
+0 pr_closed {}`},
		{`{"state":"closed","body":"Now said","title":"Mine"}`, `ok
+0 pr_edited {"title":"Mine","body":"Now said"}
+0 pr_closed {}`},
		{`state: CLOSED, baseRefName: "danas", body: "Now said", title: "Mine"`, `ok
+0 pr_edited {"title":"Mine","body":"Now said","base":"danas"}
+0 pr_closed {}`},
		notSent,
	}},
	{"closed", nil, world.Alice, 11, []updateAsk{
		{`{"state":"closed"}`, `ok
+0 pr_closed {}`},
		{`{"state":"closed"}`, `ok
+0 pr_closed {}`},
		{`state: CLOSED`, `ok
+0 pr_closed {}`},
		{`closePullRequest! `, `ok
+0 pr_closed {}`},
	}},
	{"closed with a reason", nil, world.Alice, 11, []updateAsk{
		notSent,
		{`{"state":"closed","state_reason":"not_planned"}`, `ok
+0 pr_closed {}`},
		notSent,
		notSent,
	}},
	{"closed again", nil, world.Alice, 5, []updateAsk{
		{`{"state":"closed"}`, `ok`},
		{`{"state":"closed"}`, `ok`},
		{`state: CLOSED`, `ok`},
		{`closePullRequest! `, `ok`},
	}},
	{"closed when merged", nil, world.Alice, 1, []updateAsk{
		{`{"state":"closed"}`, `ok`},
		{`{"state":"closed"}`, `ok`},
		{`state: CLOSED`, `ok`},
		{`closePullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.closePullRequest of a merged pull request`},
	}},
	{"reopened, retitled", nil, world.Alice, 5, []updateAsk{
		{`{"state":"open","title":"Mine"}`, `ok
+0 pr_edited {"title":"Mine"}
+0 pr_reopened {}`},
		{`{"state":"open","title":"Mine"}`, `ok
+0 pr_edited {"title":"Mine"}
+0 pr_reopened {}`},
		{`state: OPEN, title: "Mine"`, `ok
+0 pr_edited {"title":"Mine"}
+0 pr_reopened {}`},
		notSent,
	}},
	{"reopened", nil, world.Alice, 5, []updateAsk{
		{`{"state":"open"}`, `ok
+0 pr_reopened {}`},
		{`{"state":"open"}`, `ok
+0 pr_reopened {}`},
		{`state: OPEN`, `ok
+0 pr_reopened {}`},
		{`reopenPullRequest! `, `ok
+0 pr_reopened {}`},
	}},
	{"with its facets", nil, world.Bob, 3, []updateAsk{
		notSent,
		{`{"title":"Mine","state":"closed","labels":["docs","Feature","fresh"],"assignees":["bob"],"milestone":1}`, `ok
+0 pr_edited {"title":"Mine"}
+0 issue_milestoned {"milestone":1}
+0 label_created {"name":"fresh","color":"ededed"}
+0 issue_labeled {"label":"docs"}
+0 issue_labeled {"label":"fresh"}
+0 issue_unassigned {"user":"alice"}
+0 issue_assigned {"user":"bob"}
+0 pr_closed {}`},
		{`title: "Mine", state: CLOSED, labelIds: [<label docs>, <label feature>], assigneeIds: [<user bob>], milestoneId: <milestone v1.0>`, `ok
+0 pr_edited {"title":"Mine"}
+0 issue_labeled {"label":"docs"}
+0 issue_unassigned {"user":"alice"}
+0 issue_assigned {"user":"bob"}
+0 issue_milestoned {"milestone":1}
+0 pr_closed {}`},
		notSent,
	}},
	{"its facets taken out", nil, world.Bob, 3, []updateAsk{
		notSent,
		{`{"labels":[],"assignees":[],"milestone":null}`, `ok
+0 issue_demilestoned {}
+0 issue_unlabeled {"label":"feature"}
+0 issue_unassigned {"user":"alice"}`},
		{`labelIds: [], assigneeIds: [], milestoneId: null`, `ok
+0 issue_unlabeled {"label":"feature"}
+0 issue_unassigned {"user":"alice"}
+0 issue_demilestoned {}`},
		notSent,
	}},
}

// TestPullUpdateAnswers climbs pullUpdateLadder.
func TestPullUpdateAnswers(t *testing.T) {
	t.Parallel()
	climb(t, pullUpdateSeed(), pullUpdateWays(), pullUpdateLadder)
}

// TestPullUpdateChoices makes each of pullUpdateChoices.
func TestPullUpdateChoices(t *testing.T) {
	t.Parallel()
	climb(t, pullUpdateSeed(), pullUpdateWays(), pullUpdateChoices)
}
