package server

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The two ways to update a plain issue: REST's issues/update and GraphQL's
// updateIssue. Each decides for itself. Both append their events as one batch, all of one
// second or none, each in an order of its own
// (tasks/backlog/update-issue-differences.md).
func issueUpdateWays() []updateWay {
	return []updateWay{patched("issues/update", "issues"), mutated("updateIssue", "id")}
}

// issueUpdateSeed is an archived acme/api with its issues turned off, and an issue
// type turned off.
func issueUpdateSeed() []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.IssueTypeCreated{Org: "acme", Name: "Old"}),
		eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", HasIssues: new(false)}),
		eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}),
	}
}

// issueUpdateLadder is every refusal, each rung mending what the one before was refused for.
var issueUpdateLadder = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"issues turned off", nil, world.Dana, 14, []updateAsk{
		{`{"title":"","type":"Nope","milestone":9,"labels":["docs"],"assignees":["erin"],"state":"closed","state_reason":"reopened"}`, `410 Issues are disabled for this repo`},
		{`title: "", issueTypeId: "IT_none", milestoneId: "MI_none", labelIds: ["LA_none"], assigneeIds: ["U_none"], state: CLOSED`, `NOT_FOUND Could not resolve to a node with the global id of 'LA_none'`},
	}},
	{"issues turned off, all well", []eventlog.Draft{eventlog.By("owen", orgdomain.RepoUnarchived{Repo: "acme/api"})}, world.Bob, 14, []updateAsk{
		{`{"title":"Mine"}`, `410 Issues are disabled for this repo`},
		{`title: "Mine"`, `ok
+0 issue_edited {"title":"Mine"}`},
	}},
	{"archived", []eventlog.Draft{
		eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", HasIssues: new(true)}),
		eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}),
	}, world.Dana, 14, []updateAsk{
		{`{"title":"","type":"Nope","milestone":9,"labels":["docs"],"assignees":["erin"],"state":"closed","state_reason":"reopened"}`, `403 Repository was archived so is read-only.`},
		{`title: "", issueTypeId: "IT_none", milestoneId: "MI_none", labelIds: ["LA_none"], assigneeIds: ["U_none"], state: CLOSED`, `NOT_FOUND Could not resolve to a node with the global id of 'LA_none'`},
	}},
	{"archived, all well", nil, world.Bob, 14, []updateAsk{
		{`{"title":"Mine"}`, `403 Repository was archived so is read-only.`},
		{`title: "Mine"`, "FORBIDDEN bob does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"an empty title", []eventlog.Draft{eventlog.By("owen", orgdomain.RepoUnarchived{Repo: "acme/api"})}, world.Dana, 14, []updateAsk{
		{`{"title":"","type":"Nope","milestone":9,"labels":["docs"],"assignees":["erin"],"state":"closed","state_reason":"reopened"}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`title: "", issueTypeId: "IT_none", milestoneId: "MI_none", labelIds: ["LA_none"], assigneeIds: ["U_none"], state: CLOSED`, `NOT_FOUND Could not resolve to a node with the global id of 'LA_none'`},
	}},
	{"an empty title, and nothing named that isn't there", nil, world.Bob, 14, []updateAsk{
		{`{"title":"","state":"closed"}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`title: "", state: CLOSED`, `UNPROCESSABLE Title can't be blank beside a payload`},
	}},
	{"an empty title, on another's", nil, world.Dana, 13, []updateAsk{
		{`{"title":""}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`title: ""`, `UNPROCESSABLE Title can't be blank beside a payload`},
	}},
	{"a blank title", nil, world.Dana, 14, []updateAsk{
		{`{"title":" "}`, `ok
+0 issue_edited {"title":" "}`},
		{`title: " "`, `UNPROCESSABLE Title can't be blank beside a payload`},
	}},
	{"an edit of another's", nil, world.Dana, 13, []updateAsk{
		{`{"title":"Mine","labels":["docs"],"state":"open"}`, `403 Must have admin rights to Repository.`},
		{`title: "Mine", labelIds: [<label docs>], state: OPEN`, "FORBIDDEN dana does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"another's reopened", nil, world.Dana, 13, []updateAsk{
		{`{"state":"open"}`, `403 Must have admin rights to Repository.`},
		{`state: OPEN`, "FORBIDDEN dana does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"another's closed", nil, world.Erin, 14, []updateAsk{
		{`{"state":"closed"}`, `403 Must have admin rights to Repository.`},
		{`state: CLOSED`, "FORBIDDEN erin does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"another's reason", nil, world.Dana, 13, []updateAsk{
		{`{"state":"closed","state_reason":"not_planned"}`, `403 Must have admin rights to Repository.`},
		notSent,
	}},
	{"a facet of another's", nil, world.Dana, 13, []updateAsk{
		{`{"labels":["docs"],"type":"Nope","milestone":9,"assignees":["erin"]}`, `ok`},
		{`labelIds: [<label docs>]`, "FORBIDDEN dana does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"a facet of one's own, without triage", nil, world.Dana, 14, []updateAsk{
		{`{"title":"Mine","labels":["feature"],"type":"Nope","milestone":9,"assignees":["erin"],"state":"closed"}`, `ok
+0 issue_edited {"title":"Mine"}
+0 issue_closed {}`},
		{`title: "Mine", labelIds: [<label feature>], state: CLOSED`, "FORBIDDEN dana does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"a label that isn't there", nil, world.Bob, 14, []updateAsk{
		notSent,
		{`title: "Mine", labelIds: ["LA_none"], assigneeIds: ["U_none"], milestoneId: "MI_none", issueTypeId: "IT_none"`, `NOT_FOUND Could not resolve to a node with the global id of 'LA_none'`},
	}},
	{"an assignee who isn't there", nil, world.Bob, 14, []updateAsk{
		notSent,
		{`title: "Mine", labelIds: [<label docs>], assigneeIds: ["U_none"], milestoneId: "MI_none", issueTypeId: "IT_none"`, `NOT_FOUND Could not resolve to a node with the global id of 'U_none'`},
	}},
	{"a milestone that isn't there", nil, world.Bob, 14, []updateAsk{
		{`{"title":"Mine","type":"Nope","milestone":9,"labels":[{"color":"ededed"}],"assignees":["erin"]}`, `422 Validation Failed [{"value":9,"resource":"Issue","field":"milestone","code":"invalid"}]`},
		{`title: "Mine", milestoneId: "MI_none", issueTypeId: "IT_none"`, `NOT_FOUND Could not resolve to a node with the global id of 'MI_none'`},
	}},
	{"a label without its name", nil, world.Bob, 14, []updateAsk{
		{`{"title":"Mine","type":"Nope","labels":[{"color":"ededed"}],"assignees":["erin"]}`, `501 not implemented: a label given without its name`},
		notSent,
	}},
	{"an assignee who can't be", nil, world.Bob, 14, []updateAsk{
		{`{"title":"Mine","type":"Nope","labels":[""],"assignees":["erin"],"state":"closed"}`, `422 Validation Failed [{"value":"erin","resource":"Issue","field":"assignees","code":"invalid"}]`},
		{`title: "Mine", labelIds: [<label feature>], assigneeIds: [<user erin>], state: CLOSED`, "FORBIDDEN bob does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"a type that isn't there", nil, world.Bob, 14, []updateAsk{
		{`{"title":"Mine","type":"Nope","labels":[""],"state":"closed","state_reason":"reopened"}`, `501 not implemented: GitHub's answer to an issue type the owner doesn't have`},
		{`title: "Mine", issueTypeId: "IT_none"`, `NOT_FOUND Could not resolve to a node with the global id of 'IT_none'`},
	}},
	{"a type turned off", nil, world.Bob, 14, []updateAsk{
		{`{"title":"Mine","type":"Old"}`, `501 not implemented: GitHub's answer to a disabled issue type`},
		{`title: "Mine", issueTypeId: <type Old>, state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updateIssue with an input the twin refuses`},
	}},
	{"a new label's name refused", nil, world.Bob, 14, []updateAsk{
		{`{"title":"Mine","labels":[""],"state":"closed","state_reason":"reopened"}`, `501 not implemented: GitHub's answer to a label name it refuses`},
		notSent,
	}},
	{"closed as reopened", nil, world.Bob, 14, []updateAsk{
		{`{"title":"Mine","state":"closed","state_reason":"reopened"}`, `422 Please specify a valid state reason.`},
		notSent,
	}},
}

// issueUpdateChoices is every choice of events.
var issueUpdateChoices = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"as it is", []eventlog.Draft{
		eventlog.By("owen", orgdomain.RepoUnarchived{Repo: "acme/api"}),
		eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", HasIssues: new(true)}),
	}, world.Bob, 14, []updateAsk{
		{`{"title":"Document the rate limits","body":"What should a client expect before it is throttled?","type":null,"milestone":null,"labels":["Docs"],"assignees":[],"state":"open"}`, `ok`},
		{`title: "Document the rate limits", body: "What should a client expect before it is throttled?", issueTypeId: null, milestoneId: null, labelIds: [<label docs>], assigneeIds: [], state: OPEN`, `ok`},
	}},
	{"nothing said, by anyone", nil, world.Erin, 14, []updateAsk{
		{`{}`, `ok`},
		{`clientMutationId: "x"`, `ok`},
	}},
	{"as it is, by anyone", nil, world.Erin, 14, []updateAsk{
		{`{"title":"Document the rate limits","labels":["docs"],"state":"open"}`, `ok`},
		{`title: "Document the rate limits", labelIds: [<label docs>], state: OPEN`, `ok`},
	}},
	{"a title", nil, world.Dana, 14, []updateAsk{
		{`{"title":"Mine"}`, `ok
+0 issue_edited {"title":"Mine"}`},
		{`title: "Mine"`, `ok
+0 issue_edited {"title":"Mine"}`},
	}},
	{"a title and a body", nil, world.Dana, 14, []updateAsk{
		{`{"body":"Now said","title":"Mine"}`, `ok
+0 issue_edited {"title":"Mine","body":"Now said"}`},
		{`body: "Now said", title: "Mine"`, `ok
+0 issue_edited {"title":"Mine","body":"Now said"}`},
	}},
	{"a null body", nil, world.Dana, 14, []updateAsk{
		{`{"body":null}`, `ok
+0 issue_edited {"body":""}`},
		{`body: null`, `ok`},
	}},
	{"closed", nil, world.Dana, 14, []updateAsk{
		{`{"state":"closed"}`, `ok
+0 issue_closed {}`},
		{`state: CLOSED`, `ok
+0 issue_closed {}`},
	}},
	{"closed as not planned", nil, world.Dana, 14, []updateAsk{
		{`{"state":"closed","state_reason":"not_planned"}`, `ok
+0 issue_closed {"reason":"not_planned"}`},
		notSent,
	}},
	{"a reason without a state", nil, world.Dana, 14, []updateAsk{
		{`{"state_reason":"not_planned"}`, `ok`},
		notSent,
	}},
	{"closed again", nil, world.Bob, 13, []updateAsk{
		{`{"state":"closed"}`, `ok`},
		{`state: CLOSED`, `ok`},
	}},
	{"closed again for the same reason", nil, world.Bob, 13, []updateAsk{
		{`{"state":"closed","state_reason":"completed"}`, `ok`},
		notSent,
	}},
	{"closed again for another reason", nil, world.Bob, 13, []updateAsk{
		{`{"state":"closed","state_reason":"not_planned"}`, `ok
+0 issue_reason_changed {"reason":"not_planned"}`},
		notSent,
	}},
	{"reopened, retitled", nil, world.Erin, 13, []updateAsk{
		{`{"state":"open","title":"Mine"}`, `ok
+0 issue_edited {"title":"Mine"}
+0 issue_reopened {}`},
		{`state: OPEN, title: "Mine"`, `ok
+0 issue_edited {"title":"Mine"}
+0 issue_reopened {}`},
	}},
	{"a type, in any case", nil, world.Bob, 14, []updateAsk{
		{`{"type":"bug"}`, `ok
+0 issue_type_changed {"type":"bug"}`},
		{`issueTypeId: <type Bug>`, `ok
+0 issue_type_changed {"type":"Bug"}`},
	}},
	{"sets replaced", nil, world.Bob, 13, []updateAsk{
		{`{"labels":["docs","fresh","feature"],"assignees":["alice","mia"],"milestone":1}`, `ok
+0 issue_milestoned {"milestone":1}
+0 issue_unlabeled {"label":"bug"}
+0 label_created {"name":"fresh","color":"ededed"}
+0 issue_labeled {"label":"docs"}
+0 issue_labeled {"label":"fresh"}
+0 issue_labeled {"label":"feature"}
+0 issue_unassigned {"user":"bob"}
+0 issue_assigned {"user":"alice"}
+0 issue_assigned {"user":"mia"}`},
		{`labelIds: [<label docs>, <label feature>], assigneeIds: [<user alice>, <user mia>], milestoneId: <milestone v1.0>`, `ok
+0 issue_unlabeled {"label":"bug"}
+0 issue_labeled {"label":"docs"}
+0 issue_labeled {"label":"feature"}
+0 issue_unassigned {"user":"bob"}
+0 issue_assigned {"user":"alice"}
+0 issue_assigned {"user":"mia"}
+0 issue_milestoned {"milestone":1}`},
	}},
	{"sets emptied", nil, world.Bob, 13, []updateAsk{
		{`{"labels":[],"assignees":[],"milestone":null}`, `ok
+0 issue_demilestoned {}
+0 issue_unlabeled {"label":"bug"}
+0 issue_unassigned {"user":"bob"}`},
		{`labelIds: [], assigneeIds: [], milestoneId: null`, `ok
+0 issue_unlabeled {"label":"bug"}
+0 issue_unassigned {"user":"bob"}
+0 issue_demilestoned {}`},
	}},
	{"everything", nil, world.Bob, 14, []updateAsk{
		{`{"title":"Mine","body":"Now said","state":"closed","assignees":["bob"],"labels":["bug"],"milestone":1,"type":"Bug"}`, `ok
+0 issue_edited {"title":"Mine","body":"Now said"}
+0 issue_type_changed {"type":"Bug"}
+0 issue_milestoned {"milestone":1}
+0 issue_unlabeled {"label":"docs"}
+0 issue_labeled {"label":"bug"}
+0 issue_assigned {"user":"bob"}
+0 issue_closed {}`},
		{`title: "Mine", body: "Now said", state: CLOSED, assigneeIds: [<user bob>], labelIds: [<label bug>], milestoneId: <milestone v1.0>, issueTypeId: <type Bug>`, `ok
+0 issue_edited {"title":"Mine","body":"Now said"}
+0 issue_unlabeled {"label":"docs"}
+0 issue_labeled {"label":"bug"}
+0 issue_assigned {"user":"bob"}
+0 issue_milestoned {"milestone":1}
+0 issue_closed {}
+0 issue_type_changed {"type":"Bug"}`},
	}},
	{"the same type and milestone", []eventlog.Draft{
		eventlog.By("bob", prdomain.IssueTypeChanged{Repo: "acme/api", Number: 14, Type: "Bug"}),
		eventlog.By("bob", prdomain.IssueMilestoned{Repo: "acme/api", Number: 14, Milestone: 1}),
	}, world.Bob, 14, []updateAsk{
		{`{"type":"BUG","milestone":1,"state":"open"}`, `ok`},
		{`issueTypeId: <type Bug>, milestoneId: <milestone v1.0>, state: OPEN`, `ok`},
	}},
	{"the type taken out", nil, world.Bob, 14, []updateAsk{
		{`{"type":null}`, `ok
+0 issue_type_changed {}`},
		{`issueTypeId: null`, `ok
+0 issue_type_changed {}`},
	}},
}

// TestIssueUpdateAnswers climbs issueUpdateLadder.
func TestIssueUpdateAnswers(t *testing.T) {
	t.Parallel()
	climb(t, issueUpdateSeed(), issueUpdateWays(), issueUpdateLadder)
}

// TestIssueUpdateChoices makes each of issueUpdateChoices.
func TestIssueUpdateChoices(t *testing.T) {
	t.Parallel()
	climb(t, issueUpdateSeed(), issueUpdateWays(), issueUpdateChoices)
}
