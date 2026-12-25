package server

import (
	"testing"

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
const pullUpdateSeed = `{"actor":"owen","type":"repo_settings_changed","payload":{"repo":"acme/api","allow_auto_merge":true}}
{"actor":"owen","type":"branch_protection_rule_edited","payload":{"repo":"acme/api","pattern":"main","rule":{"reviews":{"approvals":1}}}}
{"actor":"owen","type":"collaborator_added","payload":{"repo":"acme/api","user":"dana","permission":"write"}}
{"actor":"dana","type":"commits_pushed","payload":{"repo":"acme/api","branch":"danas","from":"main","commits":[{"message":"Dana's","files":[{"path":"d.txt","content":"d\n"}]}]}}
{"actor":"dana","type":"pr_opened","payload":{"repo":"acme/api","title":"Dana's","base":"main","head":"danas"}}
{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"Metrics for the release","base":"release","head":"rework-routes"}}
{"actor":"dana","type":"auto_merge_enabled","payload":{"repo":"acme/api","number":15,"method":"merge"}}
{"actor":"owen","type":"collaborator_removed","payload":{"repo":"acme/api","user":"dana"}}
{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/api"}}`

// pullUpdateLadder is every refusal, each rung mending what the one before was refused for.
var pullUpdateLadder = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"archived", "", world.Dana, 1, []updateAsk{
		{`{"base":"frank:main","maintainer_can_modify":true,"title":"","state":"open"}`, `403 Repository was archived so is read-only.`},
		{`{"title":"","state":"open","milestone":9}`, `403 Repository was archived so is read-only.`},
		{`baseRefName: "frank:main", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest in an archived repository`},
		{`reopenPullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.reopenPullRequest in an archived repository`},
	}},
	{"blocked by the owner", `{"actor":"owen","type":"repo_unarchived","payload":{"repo":"acme/api"}}
{"actor":"owen","type":"user_blocked","payload":{"blocker":"acme","user":"erin"}}`, world.Erin, 1, []updateAsk{
		{`{"base":"frank:main","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a change of base branch of a merged pull request`},
		{`{"title":"","state":"open","milestone":9}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`baseRefName: "frank:main", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest by a viewer blocked by the repository owner`},
		{`reopenPullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.reopenPullRequest by a viewer blocked by the repository owner`},
	}},
	{"a base for a merged one", "", world.Dana, 1, []updateAsk{
		{`{"base":"frank:main","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a change of base branch of a merged pull request`},
		notSent,
		{`baseRefName: "frank:main", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a change of base branch of a merged pull request`},
		notSent,
	}},
	{"a base for a closed one", "", world.Dana, 5, []updateAsk{
		{`{"base":"frank:main","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a change of base branch of a closed pull request`},
		notSent,
		{`baseRefName: "frank:main", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a change of base branch of a closed pull request`},
		notSent,
	}},
	{"a base in another repository", "", world.Dana, 15, []updateAsk{
		{`{"base":"frank:main","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a base branch in another repository`},
		notSent,
		{`baseRefName: "frank:main", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a base branch in another repository`},
		notSent,
	}},
	{"a base that is the head", "", world.Dana, 15, []updateAsk{
		{`{"base":"danas","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a base branch that is the head branch`},
		notSent,
		{`baseRefName: "danas", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a base branch that is the head branch`},
		notSent,
	}},
	{"a base, without write, under auto-merge", "", world.Dana, 15, []updateAsk{
		{`{"base":"release","maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: a change of base branch, by someone without write, of a pull request with auto-merge enabled`},
		notSent,
		{`baseRefName: "release", maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest with a change of base branch, by someone without write, of a pull request with auto-merge enabled`},
		notSent,
	}},
	{"maintainers let in", "", world.Dana, 1, []updateAsk{
		{`{"maintainer_can_modify":true,"title":"","state":"open"}`, `501 not implemented: a change of maintainer_can_modify`},
		notSent,
		{`maintainerCanModify: true, title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest with a change of maintainerCanModify`},
		notSent,
	}},
	{"an empty title, on another's", "", world.Dana, 1, []updateAsk{
		{`{"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a pull request edit by someone who may not edit it`},
		{`{"title":"","state":"open","milestone":9}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a blank title`},
		notSent,
	}},
	{"an empty title", "", world.Alice, 1, []updateAsk{
		{`{"title":"","state":"open"}`, `501 not implemented: GitHub's answer to a pull request title it refuses`},
		{`{"title":"","state":"open","milestone":9}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`title: "", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a blank title`},
		notSent,
	}},
	{"a blank title", "", world.Alice, 11, []updateAsk{
		{`{"title":" "}`, `ok
+0 pr_edited {"title":" "}`},
		{`{"title":" "}`, `ok
+0 pr_edited {"title":" "}`},
		{`title: " "`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a blank title`},
		notSent,
	}},
	{"a merged one reopened, on another's", "", world.Dana, 1, []updateAsk{
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to a pull request edit by someone who may not edit it`},
		{`{"title":"Mine","state":"open","milestone":9}`, `403 Must have admin rights to Repository.`},
		{`title: "Mine", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest reopening a merged pull request`},
		notSent,
	}},
	{"a merged one reopened", "", world.Alice, 1, []updateAsk{
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen (merged, its head or base branch gone, or by someone who may not)`},
		{`{"title":"Mine","state":"open"}`, `ok
+0 pr_edited {"title":"Mine"}`},
		{`title: "Mine", labelIds: ["LA_none"], state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest reopening a merged pull request`},
		{`reopenPullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.reopenPullRequest of a merged pull request`},
	}},
	{"a facet that isn't there", "", world.Alice, 11, []updateAsk{
		notSent,
		{`{"title":"Mine","milestone":9,"state":"closed"}`, `422 Validation Failed [{"value":9,"resource":"Issue","field":"milestone","code":"invalid"}]`},
		{`title: "Mine", labelIds: ["LA_none"], state: CLOSED`, `NOT_FOUND Could not resolve to a node with the global id of 'LA_none'`},
		notSent,
	}},
	{"a type", "", world.Alice, 11, []updateAsk{
		notSent,
		{`{"title":"Mine","type":"Bug","milestone":9,"state":"closed"}`, `501 not implemented: an issue type on a pull request`},
		notSent,
		notSent,
	}},
	{"an assignee who can't be", "", world.Alice, 11, []updateAsk{
		notSent,
		{`{"title":"Mine","assignees":["erin"],"state":"closed"}`, `422 Validation Failed [{"value":"erin","resource":"Issue","field":"assignees","code":"invalid"}]`},
		{`title: "Mine", assigneeIds: [<user erin>], state: CLOSED`, "FORBIDDEN alice does not have the correct permissions to execute `UpdatePullRequest`"},
		notSent,
	}},
	{"an edit of another's", "", world.Dana, 11, []updateAsk{
		{`{"title":"Mine","state":"closed"}`, `501 not implemented: GitHub's answer to a pull request edit by someone who may not edit it`},
		{`{"title":"Mine","state":"closed"}`, `403 Must have admin rights to Repository.`},
		{`title: "Mine", state: CLOSED`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		notSent,
	}},
	{"a base for another's", "", world.Dana, 11, []updateAsk{
		{`{"base":"release","state":"closed"}`, `501 not implemented: GitHub's answer to a change of base branch by someone who may not edit the pull request`},
		notSent,
		{`baseRefName: "release", state: CLOSED`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		notSent,
	}},
	{"a facet of another's", "", world.Dana, 11, []updateAsk{
		notSent,
		{`{"labels":["docs"],"milestone":1,"assignees":["alice"]}`, `ok`},
		{`labelIds: [<label docs>]`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		notSent,
	}},
	{"a facet of one's own, without triage", "", world.Dana, 15, []updateAsk{
		notSent,
		{`{"body":"Mine","labels":["docs"],"milestone":1,"assignees":["alice"]}`, `ok
+0 pr_edited {"body":"Mine"}`},
		{`body: "Mine", labelIds: [<label docs>]`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		notSent,
	}},
	{"another's closed", "", world.Dana, 11, []updateAsk{
		{`{"state":"closed"}`, `501 not implemented: GitHub's answer to closing a pull request by someone who may not close it`},
		{`{"state":"closed"}`, `403 Must have admin rights to Repository.`},
		{`state: CLOSED`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		{`closePullRequest! `, "FORBIDDEN dana does not have the correct permissions to execute `ClosePullRequest`"},
	}},
	{"another's reopened", "", world.Dana, 5, []updateAsk{
		{`{"state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen (merged, its head or base branch gone, or by someone who may not)`},
		{`{"state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen`},
		{`state: OPEN`, "FORBIDDEN dana does not have the correct permissions to execute `UpdatePullRequest`"},
		{`reopenPullRequest! `, "FORBIDDEN dana does not have the correct permissions to execute `ReopenPullRequest`"},
	}},
	{"a base that isn't there", "", world.Alice, 11, []updateAsk{
		{`{"base":"nowhere","state":"closed"}`, `501 not implemented: GitHub's answer to a base branch that isn't there`},
		notSent,
		{`baseRefName: "nowhere", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a base branch that isn't there`},
		notSent,
	}},
	{"a base with a bad name", "", world.Alice, 11, []updateAsk{
		{`{"base":"no..where","state":"closed"}`, `501 not implemented: GitHub's answer to a pull request title or a base branch it refuses (a bad name, or one that has every commit of the head)`},
		notSent,
		{`baseRefName: "no..where", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a pull request title or a base branch it refuses (a bad name, or one that has every commit of the head)`},
		notSent,
	}},
	{"a base that has the head's commits", `{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"above","from":"rework-routes","commits":[{"message":"Above","files":[{"path":"a.txt","content":"a\n"}]}]}}`, world.Alice, 11, []updateAsk{
		{`{"base":"above","state":"closed"}`, `501 not implemented: GitHub's answer to a pull request title or a base branch it refuses (a bad name, or one that has every commit of the head)`},
		notSent,
		{`baseRefName: "above", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a pull request title or a base branch it refuses (a bad name, or one that has every commit of the head)`},
		notSent,
	}},
	{"a base another from the head has", "", world.Alice, 11, []updateAsk{
		{`{"base":"release","state":"closed"}`, `501 not implemented: GitHub's answer to a base an open pull request from the same head already has`},
		notSent,
		{`baseRefName: "release", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a base an open pull request from the same head already has`},
		notSent,
	}},
	{"a base under a stale approval", `{"actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"elsewhere","from":"main","commits":[{"message":"Elsewhere","files":[{"path":"e.txt","content":"e\n"}]}]}}
{"actor":"owen","type":"branch_protection_rule_edited","payload":{"repo":"acme/api","pattern":"main","rule":{"reviews":{"approvals":1,"dismiss_stale":true}}}}
{"actor":"bob","type":"review_submitted","payload":{"repo":"acme/api","number":11,"state":"approved"}}`, world.Alice, 11, []updateAsk{
		{`{"base":"elsewhere","state":"closed"}`, `501 not implemented: a change of base branch of a pull request with an approval a stale-approval rule might dismiss`},
		notSent,
		{`baseRefName: "elsewhere", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest with a change of base branch of a pull request with an approval a stale-approval rule might dismiss`},
		notSent,
	}},
	{"reopened beside another from its head", `{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"Again","base":"main","head":"drop-v1"}}`, world.Alice, 5, []updateAsk{
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request another open one duplicates`},
		{`{"title":"Mine","state":"open"}`, `500 twin error: the domain refused a write its operation doesn't map: issues/update: append 2 events: event 316 (pr_reopened): already exists: pull request #17 from drop-v1 into main is open`},
		{`title: "Mine", state: OPEN`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: GitHub's answer to a pull request joining branches an open one already joins, or a change already made`},
		{`reopenPullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.reopenPullRequest: GitHub's answer to a pull request joining branches an open one already joins, or a change already made`},
	}},
	{"reopened with its head gone", `{"actor":"alice","type":"pr_closed","payload":{"repo":"acme/api","number":17}}
{"actor":"alice","type":"head_ref_deleted","payload":{"repo":"acme/api","number":5}}`, world.Alice, 5, []updateAsk{
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen (merged, its head or base branch gone, or by someone who may not)`},
		{`{"title":"Mine","state":"open"}`, `501 not implemented: GitHub's answer to reopening a pull request it can't reopen`},
		{`title: "Mine", state: OPEN`, "FORBIDDEN alice does not have the correct permissions to execute `UpdatePullRequest`"},
		{`reopenPullRequest! `, "FORBIDDEN alice does not have the correct permissions to execute `ReopenPullRequest`"},
	}},
	{"closed in a merge queue", `{"actor":"dana","type":"auto_merge_disabled","payload":{"repo":"acme/api","number":15}}
{"actor":"owen","type":"branch_protection_rule_edited","payload":{"repo":"acme/api","pattern":"main","rule":{"reviews":{"approvals":1},"merge_queue":{"method":"squash","grouping":"ALLGREEN","max_build":5,"min_merge":2,"min_merge_wait":60,"max_merge":5,"check_timeout":60}}}}
{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"Queued","base":"main","head":"elsewhere"}}
{"actor":"bob","type":"review_submitted","payload":{"repo":"acme/api","number":18,"state":"approved"}}
{"actor":"alice","type":"pr_enqueued","payload":{"repo":"acme/api","number":18}}`, world.Alice, 18, []updateAsk{
		{`{"title":"Mine","state":"closed"}`, `501 not implemented: merge queue: closing it while it is in a merge queue: #18 (Q13)`},
		{`{"title":"Mine","state":"closed"}`, `501 not implemented: merge queue: closing it while it is in a merge queue: #18 (Q13)`},
		{`title: "Mine", state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: merge queue: closing it while it is in a merge queue: #18 (Q13)`},
		{`closePullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.closePullRequest: merge queue: closing it while it is in a merge queue: #18 (Q13)`},
	}},
	{"a base in a merge queue", "", world.Alice, 18, []updateAsk{
		{`{"title":"Mine","base":"release"}`, `501 not implemented: merge queue: a new base while it is in a merge queue: #18 (Q13)`},
		notSent,
		{`title: "Mine", baseRefName: "release"`, `NOT_IMPLEMENTED not implemented: Mutation.updatePullRequest: merge queue: a new base while it is in a merge queue: #18 (Q13)`},
		notSent,
	}},
}

// pullUpdateChoices is every choice of events, each made of the pull request as the seed
// left it.
var pullUpdateChoices = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"as it is", `{"actor":"owen","type":"repo_unarchived","payload":{"repo":"acme/api"}}`, world.Alice, 11, []updateAsk{
		{`{"title":"Serve /metrics from the router","body":"","base":"main","maintainer_can_modify":false,"state":"open"}`, `ok`},
		{`{"title":"Serve /metrics from the router","body":"","labels":[],"assignees":[],"milestone":null,"type":null,"state":"open"}`, `ok`},
		{`title: "Serve /metrics from the router", body: "", baseRefName: "main", maintainerCanModify: false, labelIds: [], assigneeIds: [], milestoneId: null, state: OPEN`, `ok`},
		{`reopenPullRequest! `, `ok`},
	}},
	{"nothing said, by anyone", "", world.Dana, 11, []updateAsk{
		{`{}`, `ok`},
		{`{}`, `ok`},
		{`clientMutationId: "x"`, `ok`},
		notSent,
	}},
	{"as it is, by anyone", "", world.Dana, 11, []updateAsk{
		{`{"title":"Serve /metrics from the router","state":"open"}`, `ok`},
		{`{"title":"Serve /metrics from the router","state":"open"}`, `ok`},
		{`title: "Serve /metrics from the router", state: OPEN`, `ok`},
		{`reopenPullRequest! `, `ok`},
	}},
	{"a title", "", world.Alice, 11, []updateAsk{
		{`{"title":"Mine"}`, `ok
+0 pr_edited {"title":"Mine"}`},
		{`{"title":"Mine"}`, `ok
+0 pr_edited {"title":"Mine"}`},
		{`title: "Mine"`, `ok
+0 pr_edited {"title":"Mine"}`},
		notSent,
	}},
	{"a body, and the title as it is", "", world.Alice, 11, []updateAsk{
		{`{"title":"Serve /metrics from the router","body":"Now said"}`, `ok
+0 pr_edited {"body":"Now said"}`},
		{`{"title":"Serve /metrics from the router","body":"Now said"}`, `ok
+0 pr_edited {"body":"Now said"}`},
		{`title: "Serve /metrics from the router", body: "Now said"`, `ok
+0 pr_edited {"body":"Now said"}`},
		notSent,
	}},
	{"a body taken out", "", world.Alice, 3, []updateAsk{
		{`{"body":""}`, `ok
+0 pr_edited {"body":""}`},
		{`{"body":""}`, `ok
+0 pr_edited {"body":""}`},
		{`body: ""`, `ok
+0 pr_edited {"body":""}`},
		notSent,
	}},
	{"a null body", "", world.Alice, 3, []updateAsk{
		{`{"body":null}`, `501 not implemented: GitHub's answer to this body (decode application/json: decode PullsUpdateReq: callback: decode field "body": unexpected byte 110 'n' at 8)`},
		{`{"body":null}`, `ok
+0 pr_edited {"body":""}`},
		{`body: null`, `ok`},
		notSent,
	}},
	{"a base", "", world.Alice, 16, []updateAsk{
		{`{"base":"danas"}`, `ok
+0 pr_edited {"base":"danas"}`},
		notSent,
		{`baseRefName: "danas"`, `ok
+0 pr_edited {"base":"danas"}`},
		notSent,
	}},
	{"everything of its own", "", world.Alice, 16, []updateAsk{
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
	{"closed", "", world.Alice, 11, []updateAsk{
		{`{"state":"closed"}`, `ok
+0 pr_closed {}`},
		{`{"state":"closed"}`, `ok
+0 pr_closed {}`},
		{`state: CLOSED`, `ok
+0 pr_closed {}`},
		{`closePullRequest! `, `ok
+0 pr_closed {}`},
	}},
	{"closed with a reason", "", world.Alice, 11, []updateAsk{
		notSent,
		{`{"state":"closed","state_reason":"not_planned"}`, `ok
+0 pr_closed {}`},
		notSent,
		notSent,
	}},
	{"closed again", "", world.Alice, 5, []updateAsk{
		{`{"state":"closed"}`, `ok`},
		{`{"state":"closed"}`, `ok`},
		{`state: CLOSED`, `ok`},
		{`closePullRequest! `, `ok`},
	}},
	{"closed when merged", "", world.Alice, 1, []updateAsk{
		{`{"state":"closed"}`, `ok`},
		{`{"state":"closed"}`, `ok`},
		{`state: CLOSED`, `ok`},
		{`closePullRequest! `, `NOT_IMPLEMENTED not implemented: Mutation.closePullRequest of a merged pull request`},
	}},
	{"reopened, retitled", "", world.Alice, 5, []updateAsk{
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
	{"reopened", "", world.Alice, 5, []updateAsk{
		{`{"state":"open"}`, `ok
+0 pr_reopened {}`},
		{`{"state":"open"}`, `ok
+0 pr_reopened {}`},
		{`state: OPEN`, `ok
+0 pr_reopened {}`},
		{`reopenPullRequest! `, `ok
+0 pr_reopened {}`},
	}},
	{"with its facets", "", world.Bob, 3, []updateAsk{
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
	{"its facets taken out", "", world.Bob, 3, []updateAsk{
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
	climb(t, pullUpdateSeed, pullUpdateWays(), pullUpdateLadder)
}

// TestPullUpdateChoices makes each of pullUpdateChoices.
func TestPullUpdateChoices(t *testing.T) {
	t.Parallel()
	climb(t, pullUpdateSeed, pullUpdateWays(), pullUpdateChoices)
}
