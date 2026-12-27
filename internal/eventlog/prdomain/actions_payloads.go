package prdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
)

// What `github.event` has of the events beside a push and a pull request (card 346), each a
// part of the webhook's payload: a member that isn't here is unknown, and not null.

// PlanningStatus is a planning status of an issue, one of an organisation's
// defaults.
type PlanningStatus struct {
	ID             int
	Name, Category string
}

// PlanningOf is a plain issue's planning status, the organisation's default
// statuses as the lab's Free-plan organisation has them (captured 2026-12-03,
// issues-rest and new-repos). Closed, it follows the state reason: Done,
// Not planned or Duplicate. Open, it is Todo with an assignee and Backlog
// without: every capture fits that, but which change moves it is believed,
// not known (GitHub may set Todo on the first assignment and leave it).
func PlanningOf(state State, reason StateReason, assignees int) PlanningStatus {
	switch {
	case state != Open && reason == NotPlanned:
		return PlanningStatus{6, "Not planned", "not_planned"}
	case state != Open && reason == Duplicate:
		return PlanningStatus{7, "Duplicate", "duplicate"}
	case state != Open:
		return PlanningStatus{5, "Done", "completed"}
	case assignees > 0:
		return PlanningStatus{3, "Todo", "planned"}
	}
	return PlanningStatus{2, "Backlog", "backlog"}
}

func planningOf(is *issue) PlanningStatus { return PlanningOf(is.state, is.reason, len(is.assignees)) }

func (s PlanningStatus) value() workflowplan.Value {
	return workflowplan.Part(field("id", workflowplan.Number(float64(s.ID))), field("name", workflowplan.Text(s.Name)), field("category", workflowplan.Text(s.Category)))
}

func labelNamed(name string) workflowplan.Value {
	return workflowplan.Part(field("name", workflowplan.Text(name)))
}

// issueValue is the issue of an event's payload, a pull request's facet too, which has a
// `pull_request` where a plain issue has null.
func (d *Domain) issueValue(rs *repoState, is *issue) workflowplan.Value {
	text := workflowplan.Text
	body, reason, pull := workflowplan.Null(), workflowplan.Null(), workflowplan.Null()
	if is.body != "" {
		body = text(is.body)
	}
	if is.reason != "" {
		reason = text(string(is.reason))
	}
	kind := "issues"
	if is.pull != nil {
		kind = "pull"
		pull = workflowplan.Part(field("html_url", text(webURL(rs, kind, int64(is.number)))))
	}
	state := string(Open)
	if is.state != Open {
		state = string(Closed)
	}
	return workflowplan.Part(
		field("number", workflowplan.Number(float64(is.number))), field("title", text(is.title)), field("body", body), field("state", text(state)),
		field("state_reason", reason), field("locked", workflowplan.Bool(is.locked)), field("user", d.accountValue(is.author)),
		field("labels", d.labelsValue(rs, is)), field("assignees", d.assigneesValue(is)), field("milestone", milestoneValue(rs, is.milestone)),
		field("html_url", text(webURL(rs, kind, int64(is.number)))), field("pull_request", pull), field("status", planningOf(is).value()),
	)
}

func (*Domain) labelsValue(rs *repoState, is *issue) workflowplan.Value {
	labels := make([]workflowplan.Value, 0, len(is.labels))
	for _, name := range sortedKeys(is.labels) {
		labels = append(labels, labelValue(rs, name))
	}
	return workflowplan.List(labels...)
}

func (d *Domain) assigneesValue(is *issue) workflowplan.Value {
	assignees := make([]workflowplan.Value, 0, len(is.assignees))
	for _, login := range sortedKeys(is.assignees) {
		assignees = append(assignees, d.accountValue(login))
	}
	return workflowplan.List(assignees...)
}

func statusFields(p StatusPosted) []workflowplan.Field {
	text := workflowplan.Text
	or := func(s *string) workflowplan.Value {
		if s == nil {
			return workflowplan.Null()
		}
		return text(*s)
	}
	return []workflowplan.Field{
		field(ctxSHA, text(p.SHA)), field("state", text(string(p.State))), field("context", text(p.Context)),
		field("description", or(p.Description)), field("target_url", or(p.TargetURL)),
	}
}

func checkRunValue(id int64, run *checkRun, suite *checkSuite) workflowplan.Value {
	text := workflowplan.Text
	conclusion := workflowplan.Null()
	if run.conclusion != "" {
		conclusion = text(string(run.conclusion))
	}
	return workflowplan.Part(
		field("id", workflowplan.Number(float64(id))), field("name", text(run.name)), field("status", text(string(run.status))),
		field("conclusion", conclusion), field("head_sha", text(suite.sha)), field("app", workflowplan.Part(field("slug", text(run.app)))),
	)
}

// reviewValue is a review as an event left it. The webhook has its state in lowercase, as the
// events here do.
func (d *Domain) reviewValue(p eventlog.Payload, id int64, body *string) workflowplan.Value {
	out := []workflowplan.Field{field("id", workflowplan.Number(float64(id)))}
	if named, ok := p.(IssueEvent); ok {
		repo, number := named.Issue()
		if r := d.state(repo).prs[number].reviews[id]; r != nil {
			state := string(r.state)
			if r.dismissed {
				state = "dismissed"
			}
			out = append(out, field("state", workflowplan.Text(state)), field("user", d.accountValue(r.author)), field("commit_id", workflowplan.Text(r.commit)))
		}
	}
	if body != nil {
		value := workflowplan.Null()
		if *body != "" {
			value = workflowplan.Text(*body)
		}
		out = append(out, field("body", value))
	}
	return workflowplan.Part(out...)
}

// runFields are the workflow run of a workflow_run, and its workflow.
func (d *Domain) runFields(rs *repoState, suite int64) []workflowplan.Field {
	text, number := workflowplan.Text, func(n int64) workflowplan.Value { return workflowplan.Number(float64(n)) }
	cs := rs.checks()
	s := cs.suite[suite]
	status, end := s.state(cs.jobs(s))
	conclusion := workflowplan.Null()
	if end != "" {
		conclusion = text(string(end))
	}
	run := []workflowplan.Field{
		field("id", number(s.run)), field("check_suite_id", number(suite)), field("name", text(s.name)), field("path", text(s.workflow)),
		field("event", text(s.event)), field("status", text(string(status))), field("conclusion", conclusion),
		field("head_branch", text(s.branch)), field("head_sha", text(s.sha)), field("run_attempt", number(int64(s.attempt))), field("run_number", number(int64(s.number))),
		field("display_title", text(s.title)), field("html_url", text(webURL(rs, "actions/runs", s.run))),
		field("actor", d.accountValue(d.spelled(s.triggerActor))), field("triggering_actor", d.accountValue(s.by)), field("repository", d.repoValue(rs.fullName)),
	}
	if c, ok := d.git(rs).Commit(s.sha); ok {
		run = append(run, field("head_commit", commitValue(c)))
	}
	return []workflowplan.Field{
		field("workflow_run", workflowplan.Part(run...)),
		field("workflow", workflowplan.Part(field("name", text(s.name)), field("path", text(s.workflow)))),
	}
}

// webURL is the page of something numbered in a repository.
func webURL(rs *repoState, kind string, number int64) string {
	return fmt.Sprintf("https://github.com/%s/%s/%d", rs.fullName, kind, number)
}
