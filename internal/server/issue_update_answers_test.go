package server

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The two ways to update a plain issue: REST's issues/update and GraphQL's
// updateIssue. Each decides for itself. REST's events are one batch, all of one second or
// none; GraphQL's are appended one at a time in another order, a second apart on a step
// clock, and those before a refused one stay
// (tasks/backlog/update-issue-differences.md).
func issueUpdateWays() []updateWay {
	return []updateWay{patched("issues/update", "issues"), mutated("updateIssue", "id")}
}

// issueUpdateSeed is an archived acme/api with its issues turned off, and an issue
// type turned off.
const issueUpdateSeed = `{"actor":"owen","type":"issue_type_created","payload":{"org":"acme","name":"Old","enabled":false}}
{"actor":"owen","type":"repo_settings_changed","payload":{"repo":"acme/api","has_issues":false}}
{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/api"}}`

// issueUpdateLadder is every refusal, each rung mending what the one before was refused for.
var issueUpdateLadder = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"issues turned off", "", world.Dana, 14, []updateAsk{
		{`{"title":"","type":"Nope","milestone":9,"labels":["docs"],"assignees":["erin"],"state":"closed","state_reason":"reopened"}`, `410 Issues are disabled for this repo`},
		{`title: "", issueTypeId: "IT_none", milestoneId: "MI_none", labelIds: ["LA_none"], assigneeIds: ["U_none"], state: CLOSED`, `NOT_FOUND Could not resolve to a node with the global id of 'LA_none'`},
	}},
	{"issues turned off, all well", `{"actor":"owen","type":"repo_unarchived","payload":{"repo":"acme/api"}}`, world.Bob, 14, []updateAsk{
		{`{"title":"Mine"}`, `410 Issues are disabled for this repo`},
		{`title: "Mine"`, `ok
+0 issue_edited {"title":"Mine"}`},
	}},
	{"archived", `{"actor":"owen","type":"repo_settings_changed","payload":{"repo":"acme/api","has_issues":true}}
{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/api"}}`, world.Dana, 14, []updateAsk{
		{`{"title":"","type":"Nope","milestone":9,"labels":["docs"],"assignees":["erin"],"state":"closed","state_reason":"reopened"}`, `403 Repository was archived so is read-only.`},
		{`title: "", issueTypeId: "IT_none", milestoneId: "MI_none", labelIds: ["LA_none"], assigneeIds: ["U_none"], state: CLOSED`, `NOT_FOUND Could not resolve to a node with the global id of 'LA_none'`},
	}},
	{"archived, all well", "", world.Bob, 14, []updateAsk{
		{`{"title":"Mine"}`, `403 Repository was archived so is read-only.`},
		{`title: "Mine"`, "FORBIDDEN bob does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"an empty title", `{"actor":"owen","type":"repo_unarchived","payload":{"repo":"acme/api"}}`, world.Dana, 14, []updateAsk{
		{`{"title":"","type":"Nope","milestone":9,"labels":["docs"],"assignees":["erin"],"state":"closed","state_reason":"reopened"}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`title: "", issueTypeId: "IT_none", milestoneId: "MI_none", labelIds: ["LA_none"], assigneeIds: ["U_none"], state: CLOSED`, `NOT_FOUND Could not resolve to a node with the global id of 'LA_none'`},
	}},
	{"an empty title, and nothing named that isn't there", "", world.Bob, 14, []updateAsk{
		{`{"title":"","state":"closed"}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`title: "", state: CLOSED`, `UNPROCESSABLE Title can't be blank beside a payload`},
	}},
	{"an empty title, on another's", "", world.Dana, 13, []updateAsk{
		{`{"title":""}`, `422 Validation Failed [{"resource":"Issue","field":"title","code":"missing_field"}]`},
		{`title: ""`, `UNPROCESSABLE Title can't be blank beside a payload`},
	}},
	{"a blank title", "", world.Dana, 14, []updateAsk{
		{`{"title":" "}`, `ok
+0 issue_edited {"title":" "}`},
		{`title: " "`, `UNPROCESSABLE Title can't be blank beside a payload`},
	}},
	{"an edit of another's", "", world.Dana, 13, []updateAsk{
		{`{"title":"Mine","labels":["docs"],"state":"open"}`, `403 Must have admin rights to Repository.`},
		{`title: "Mine", labelIds: [<label docs>], state: OPEN`, "FORBIDDEN dana does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"another's reopened", "", world.Dana, 13, []updateAsk{
		{`{"state":"open"}`, `403 Must have admin rights to Repository.`},
		{`state: OPEN`, "FORBIDDEN dana does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"another's closed", "", world.Erin, 14, []updateAsk{
		{`{"state":"closed"}`, `403 Must have admin rights to Repository.`},
		{`state: CLOSED`, "FORBIDDEN erin does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"another's reason", "", world.Dana, 13, []updateAsk{
		{`{"state":"closed","state_reason":"not_planned"}`, `403 Must have admin rights to Repository.`},
		notSent,
	}},
	{"a facet of another's", "", world.Dana, 13, []updateAsk{
		{`{"labels":["docs"],"type":"Nope","milestone":9,"assignees":["erin"]}`, `ok`},
		{`labelIds: [<label docs>]`, "FORBIDDEN dana does not have the correct permissions to execute `UpdateIssue`"},
	}},
	{"a facet of one's own, without triage", "", world.Dana, 14, []updateAsk{
		{`{"title":"Mine","labels":["feature"],"type":"Nope","milestone":9,"assignees":["erin"],"state":"closed"}`, `ok
+0 issue_edited {"title":"Mine"}
+0 issue_closed {}`},
		{`title: "Mine", labelIds: [<label feature>], state: CLOSED`, "FORBIDDEN dana does not have the correct permissions to execute `UpdateIssue`\n+0 issue_edited {\"title\":\"Mine\"}"},
	}},
	{"a label that isn't there", "", world.Bob, 14, []updateAsk{
		notSent,
		{`title: "Mine", labelIds: ["LA_none"], assigneeIds: ["U_none"], milestoneId: "MI_none", issueTypeId: "IT_none"`, `NOT_FOUND Could not resolve to a node with the global id of 'LA_none'`},
	}},
	{"an assignee who isn't there", "", world.Bob, 14, []updateAsk{
		notSent,
		{`title: "Mine", labelIds: [<label docs>], assigneeIds: ["U_none"], milestoneId: "MI_none", issueTypeId: "IT_none"`, `NOT_FOUND Could not resolve to a node with the global id of 'U_none'`},
	}},
	{"a milestone that isn't there", "", world.Bob, 14, []updateAsk{
		{`{"title":"Mine","type":"Nope","milestone":9,"labels":[{"color":"ededed"}],"assignees":["erin"]}`, `422 Validation Failed [{"value":9,"resource":"Issue","field":"milestone","code":"invalid"}]`},
		{`title: "Mine", milestoneId: "MI_none", issueTypeId: "IT_none"`, `NOT_FOUND Could not resolve to a node with the global id of 'MI_none'`},
	}},
	{"a label without its name", "", world.Bob, 14, []updateAsk{
		{`{"title":"Mine","type":"Nope","labels":[{"color":"ededed"}],"assignees":["erin"]}`, `501 not implemented: a label given without its name`},
		notSent,
	}},
	{"an assignee who can't be", "", world.Bob, 14, []updateAsk{
		{`{"title":"Mine","type":"Nope","labels":[""],"assignees":["erin"],"state":"closed"}`, `422 Validation Failed [{"value":"erin","resource":"Issue","field":"assignees","code":"invalid"}]`},
		{`title: "Mine", labelIds: [<label feature>], assigneeIds: [<user erin>], state: CLOSED`, "FORBIDDEN bob does not have the correct permissions to execute `UpdateIssue`\n+0 issue_edited {\"title\":\"Mine\"}\n+1 issue_unlabeled {\"label\":\"docs\"}\n+2 issue_labeled {\"label\":\"feature\"}"},
	}},
	{"a type that isn't there", "", world.Bob, 14, []updateAsk{
		{`{"title":"Mine","type":"Nope","labels":[""],"state":"closed","state_reason":"reopened"}`, `501 not implemented: GitHub's answer to an issue type the owner doesn't have`},
		{`title: "Mine", issueTypeId: "IT_none"`, `NOT_FOUND Could not resolve to a node with the global id of 'IT_none'`},
	}},
	{"a type turned off", "", world.Bob, 14, []updateAsk{
		{`{"title":"Mine","type":"Old"}`, `501 not implemented: GitHub's answer to a disabled issue type`},
		{`title: "Mine", issueTypeId: <type Old>, state: CLOSED`, `NOT_IMPLEMENTED not implemented: Mutation.updateIssue with an input the twin refuses
+0 issue_edited {"title":"Mine"}
+1 issue_closed {}`},
	}},
	{"a new label's name refused", "", world.Bob, 14, []updateAsk{
		{`{"title":"Mine","labels":[""],"state":"closed","state_reason":"reopened"}`, `501 not implemented: GitHub's answer to a label name it refuses`},
		notSent,
	}},
	{"closed as reopened", "", world.Bob, 14, []updateAsk{
		{`{"title":"Mine","state":"closed","state_reason":"reopened"}`, `422 Please specify a valid state reason.`},
		notSent,
	}},
}

// issueUpdateChoices is every choice of events.
var issueUpdateChoices = []updateRung{ //nolint:gochecknoglobals // a constant table
	{"as it is", `{"actor":"owen","type":"repo_unarchived","payload":{"repo":"acme/api"}}
{"actor":"owen","type":"repo_settings_changed","payload":{"repo":"acme/api","has_issues":true}}`, world.Bob, 14, []updateAsk{
		{`{"title":"Document the rate limits","body":"What should a client expect before it is throttled?","type":null,"milestone":null,"labels":["Docs"],"assignees":[],"state":"open"}`, `ok`},
		{`title: "Document the rate limits", body: "What should a client expect before it is throttled?", issueTypeId: null, milestoneId: null, labelIds: [<label docs>], assigneeIds: [], state: OPEN`, `ok`},
	}},
	{"nothing said, by anyone", "", world.Erin, 14, []updateAsk{
		{`{}`, `ok`},
		{`clientMutationId: "x"`, `ok`},
	}},
	{"as it is, by anyone", "", world.Erin, 14, []updateAsk{
		{`{"title":"Document the rate limits","labels":["docs"],"state":"open"}`, `ok`},
		{`title: "Document the rate limits", labelIds: [<label docs>], state: OPEN`, `ok`},
	}},
	{"a title", "", world.Dana, 14, []updateAsk{
		{`{"title":"Mine"}`, `ok
+0 issue_edited {"title":"Mine"}`},
		{`title: "Mine"`, `ok
+0 issue_edited {"title":"Mine"}`},
	}},
	{"a title and a body", "", world.Dana, 14, []updateAsk{
		{`{"body":"Now said","title":"Mine"}`, `ok
+0 issue_edited {"title":"Mine","body":"Now said"}`},
		{`body: "Now said", title: "Mine"`, `ok
+0 issue_edited {"title":"Mine","body":"Now said"}`},
	}},
	{"a null body", "", world.Dana, 14, []updateAsk{
		{`{"body":null}`, `ok
+0 issue_edited {"body":""}`},
		{`body: null`, `ok`},
	}},
	{"closed", "", world.Dana, 14, []updateAsk{
		{`{"state":"closed"}`, `ok
+0 issue_closed {}`},
		{`state: CLOSED`, `ok
+0 issue_closed {}`},
	}},
	{"closed as not planned", "", world.Dana, 14, []updateAsk{
		{`{"state":"closed","state_reason":"not_planned"}`, `ok
+0 issue_closed {"reason":"not_planned"}`},
		notSent,
	}},
	{"a reason without a state", "", world.Dana, 14, []updateAsk{
		{`{"state_reason":"not_planned"}`, `ok`},
		notSent,
	}},
	{"closed again", "", world.Bob, 13, []updateAsk{
		{`{"state":"closed"}`, `ok`},
		{`state: CLOSED`, `ok`},
	}},
	{"closed again for the same reason", "", world.Bob, 13, []updateAsk{
		{`{"state":"closed","state_reason":"completed"}`, `ok`},
		notSent,
	}},
	{"closed again for another reason", "", world.Bob, 13, []updateAsk{
		{`{"state":"closed","state_reason":"not_planned"}`, `ok
+0 issue_reason_changed {"reason":"not_planned"}`},
		notSent,
	}},
	{"reopened, retitled", "", world.Erin, 13, []updateAsk{
		{`{"state":"open","title":"Mine"}`, `ok
+0 issue_edited {"title":"Mine"}
+0 issue_reopened {}`},
		{`state: OPEN, title: "Mine"`, `ok
+0 issue_edited {"title":"Mine"}
+1 issue_reopened {}`},
	}},
	{"a type, in any case", "", world.Bob, 14, []updateAsk{
		{`{"type":"bug"}`, `ok
+0 issue_type_changed {"type":"bug"}`},
		{`issueTypeId: <type Bug>`, `ok
+0 issue_type_changed {"type":"Bug"}`},
	}},
	{"sets replaced", "", world.Bob, 13, []updateAsk{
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
+1 issue_labeled {"label":"docs"}
+2 issue_labeled {"label":"feature"}
+3 issue_unassigned {"user":"bob"}
+4 issue_assigned {"user":"alice"}
+5 issue_assigned {"user":"mia"}
+6 issue_milestoned {"milestone":1}`},
	}},
	{"sets emptied", "", world.Bob, 13, []updateAsk{
		{`{"labels":[],"assignees":[],"milestone":null}`, `ok
+0 issue_demilestoned {}
+0 issue_unlabeled {"label":"bug"}
+0 issue_unassigned {"user":"bob"}`},
		{`labelIds: [], assigneeIds: [], milestoneId: null`, `ok
+0 issue_unlabeled {"label":"bug"}
+1 issue_unassigned {"user":"bob"}
+2 issue_demilestoned {}`},
	}},
	{"everything", "", world.Bob, 14, []updateAsk{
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
+1 issue_unlabeled {"label":"docs"}
+2 issue_labeled {"label":"bug"}
+3 issue_assigned {"user":"bob"}
+4 issue_milestoned {"milestone":1}
+5 issue_closed {}
+6 issue_type_changed {"type":"Bug"}`},
	}},
	{"the same type and milestone", `{"actor":"bob","type":"issue_type_changed","payload":{"repo":"acme/api","number":14,"type":"Bug"}}
{"actor":"bob","type":"issue_milestoned","payload":{"repo":"acme/api","number":14,"milestone":1}}`, world.Bob, 14, []updateAsk{
		{`{"type":"BUG","milestone":1,"state":"open"}`, `ok`},
		{`issueTypeId: <type Bug>, milestoneId: <milestone v1.0>, state: OPEN`, `ok`},
	}},
	{"the type taken out", "", world.Bob, 14, []updateAsk{
		{`{"type":null}`, `ok
+0 issue_type_changed {}`},
		{`issueTypeId: null`, `ok
+0 issue_type_changed {}`},
	}},
}

// TestIssueUpdateAnswers climbs issueUpdateLadder.
func TestIssueUpdateAnswers(t *testing.T) {
	t.Parallel()
	climb(t, issueUpdateSeed, issueUpdateWays(), issueUpdateLadder)
}

// TestIssueUpdateChoices makes each of issueUpdateChoices.
func TestIssueUpdateChoices(t *testing.T) {
	t.Parallel()
	climb(t, issueUpdateSeed, issueUpdateWays(), issueUpdateChoices)
}
