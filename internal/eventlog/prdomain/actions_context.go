package prdomain

import (
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// What the twin knows of a run that it starts, for the expressions of its file (card 324,
// docs/actions.md#what-the-twin-knows-of-a-run): the `github` context, with as much of the
// event's payload as the rules here have. What is left out isn't known, and a file whose
// outcome depends on it is refused by name.

// maxCommitsKnown is how many commits a push may bring for `github.event.commits` to be
// known: the twin's own number.
const maxCommitsKnown = 250

// Names that several contexts and payloads have.
const (
	ctxSHA              = "sha"
	ctxRefType          = "ref_type"
	ctxBaseRef          = "base_ref"
	payloadInstallation = "installation"
	payloadEnterprise   = "enterprise"
	payloadChanges      = "changes"
	payloadReason       = "reason"
	refBranch           = "branch" // as github.ref_type has it
	refTag              = "tag"
)

func field(name string, v workflowplan.Value) workflowplan.Field {
	return workflowplan.Field{Name: name, Value: v}
}

// context is the `github` context of a run of a workflow, by its file, name, ID and number.
// `run_attempt` and `triggering_actor` are left out, as a re-run has the first attempt's plan.
func (t trigger) context(path, name string, run int64, number int) map[string]workflowplan.Value {
	if t.known == nil {
		return nil
	}
	out := t.known()
	text := workflowplan.Text
	out["event_name"], out["ref"], out["actor"] = text(t.event), text(t.ref), text(t.actor)
	short := t.ref
	for _, prefix := range []string{gitmodel.HeadsPrefix, gitmodel.TagsPrefix, "refs/pull/"} {
		short = strings.TrimPrefix(short, prefix)
	}
	out["ref_name"] = text(short)
	out["workflow"], out["workflow_ref"] = text(name), text(t.rs.fullName+"/"+path+"@"+t.ref)
	if sha, ok := out["sha"]; ok {
		out["workflow_sha"] = sha
	}
	out["run_id"], out["run_number"] = text(strconv.FormatInt(run, 10)), text(strconv.Itoa(number))
	return out
}

// withEvent adds to what is known what every trigger has: the repository, the actor and the
// event's payload.
func (d *Domain) withEvent(rs *repoState, event, actor string, known map[string]workflowplan.Value, action string, payload ...workflowplan.Field) map[string]workflowplan.Value {
	info, _ := d.org.Repo(rs.fullName)
	owner, _, _ := orgdomain.SplitRepo(rs.fullName)
	text := workflowplan.Text
	for name, v := range map[string]workflowplan.Value{
		"repository": text(info.FullName), "repository_id": text(strconv.FormatInt(info.ID, 10)), "repository_owner": text(owner),
		"repositoryUrl": text("git://github.com/" + info.FullName + ".git"), "server_url": text("https://github.com"),
		ctxBaseRef: text(""), "head_ref": text(""), // "only available when the event … is either pull_request or pull_request_target"
	} {
		if _, ok := known[name]; !ok {
			known[name] = v
		}
	}
	if id, ok := d.org.AccountID(owner); ok {
		known["repository_owner_id"] = text(strconv.FormatInt(id, 10))
	}
	if id, ok := d.org.AccountID(actor); ok {
		known["actor_id"] = text(strconv.FormatInt(id, 10))
	}
	if action != "" {
		payload = append(payload, field("action", text(action)))
	}
	organization := workflowplan.Null()
	if info.OwnerIsOrg {
		organization = workflowplan.Part(field("login", text(owner)))
	}
	payload = append(payload, field("repository", d.repoValue(rs.fullName)), field("sender", d.accountValue(actor)), field("organization", organization))
	// The payload is whole but for these: of a name that is there twice the first holds, and
	// one that isn't among them is null, as the event has no such thing (its schema).
	for _, name := range payloadUnknown(event) {
		payload = append(payload, workflowplan.Field{Name: name})
	}
	known["event"] = workflowplan.Map(payload...)
	return known
}

// payloadUnknown are the members of an event's payload that the rules here don't have, or not
// always.
func payloadUnknown(event string) []string {
	switch event {
	case workflowfile.EventPush:
		return []string{"after", ctxBaseRef, "before", "commits", "compare", "enterprise", payloadInstallation}
	case workflowfile.EventPull:
		return []string{payloadChanges, "enterprise", payloadInstallation, payloadReason, "stack"}
	case workflowfile.EventDispatch, workflowfile.EventRepoDispatch:
		return []string{payloadEnterprise, payloadInstallation}
	}
	return append([]string{payloadInstallation, payloadEnterprise}, map[string][]string{
		workflowfile.EventMergeGroup: {payloadReason},
		workflowfile.EventPullTarget: {payloadChanges, payloadReason, "stack"},
		workflowfile.EventSchedule:   {"workflow"}, // remembered to be there
		eventIssues:                  {payloadChanges, "issue_field", "issue_field_value", "type"},
		eventIssueComment:            {payloadChanges},
		eventReview:                  {payloadChanges},
		eventReviewComment:           {payloadChanges},
		eventLabel:                   {payloadChanges},
		eventMilestone:               {payloadChanges},
		eventRule:                    {payloadChanges},
		eventCheckRun:                {"requested_action"},
		eventCreate:                  {"description", "pusher_type"},
		eventRelease:                 {payloadChanges},
		eventDelete:                  {"pusher_type"},
		eventStatus:                  {"avatar_url", "branches", "commit", "created_at", "id", "name", "updated_at"},
	}[event]...)
}

func (d *Domain) accountValue(login string) workflowplan.Value {
	kind := "User"
	if u, ok := d.org.OwnerByLogin("", login); ok {
		login = u.Login // as it is spelled
	}
	if d.org.IsBot(login) {
		kind = "Bot"
	}
	out := []workflowplan.Field{field("login", workflowplan.Text(login)), field("type", workflowplan.Text(kind))}
	if id, ok := d.org.AccountID(login); ok {
		out = append(out, field("id", workflowplan.Number(float64(id))))
	}
	return workflowplan.Part(out...)
}

func (d *Domain) repoValue(name string) workflowplan.Value {
	info, ok := d.org.Repo(name)
	if !ok {
		return workflowplan.Null()
	}
	owner, short, _ := orgdomain.SplitRepo(info.FullName)
	kind := "User"
	if info.OwnerIsOrg {
		kind = "Organization"
	}
	return workflowplan.Part(
		field("id", workflowplan.Number(float64(info.ID))), field("name", workflowplan.Text(short)), field("full_name", workflowplan.Text(info.FullName)),
		field("private", workflowplan.Bool(info.Private)), field("fork", workflowplan.Bool(info.Fork)), field("default_branch", workflowplan.Text(info.DefaultBranch)),
		field("owner", workflowplan.Part(field("login", workflowplan.Text(owner)), field("type", workflowplan.Text(kind)))),
	)
}

func commitValue(c *gitmodel.Commit) workflowplan.Value {
	person := func(s gitmodel.Signature) workflowplan.Value {
		return workflowplan.Part(field("name", workflowplan.Text(s.Name)), field("email", workflowplan.Text(s.Email)))
	}
	return workflowplan.Part(field("id", workflowplan.Text(c.SHA)), field("tree_id", workflowplan.Text(c.Tree)),
		field("message", workflowplan.Text(c.Message)), field("author", person(c.Author)), field("committer", person(c.Committer)))
}

func labelValue(rs *repoState, name string) workflowplan.Value {
	if l := rs.labels[fold(name)]; l != nil {
		name = l.name
	}
	return labelNamed(name)
}

func milestoneValue(rs *repoState, number int) workflowplan.Value {
	m := rs.milestones[number]
	if m == nil {
		return workflowplan.Null()
	}
	return workflowplan.Part(field("number", workflowplan.Number(float64(number))), field("title", workflowplan.Text(m.title)))
}

// known is a push's context.
func (p pushed) known() map[string]workflowplan.Value {
	text, zeros := workflowplan.Text, strings.Repeat("0", 40)
	branch, isBranch := strings.CutPrefix(p.ref, gitmodel.HeadsPrefix)
	g := p.d.git(p.rs)
	payload := []workflowplan.Field{
		field("ref", text(p.ref)), field("created", workflowplan.Bool(p.before == "")), field("deleted", workflowplan.Bool(false)),
		field("head_commit", commitValue(p.commit)), field("pusher", workflowplan.Part(field("name", text(p.actor)))),
	}
	known := map[string]workflowplan.Value{ctxSHA: text(p.commit.SHA), ctxRefType: text("tag")}
	if p.after == p.commit.SHA { // not an annotated tag (W52)
		before := p.before
		if before == "" {
			before = zeros
		}
		payload = append(payload, field("before", text(before)), field("after", text(p.after)),
			field("forced", workflowplan.Bool(p.before != "" && !g.IsAncestor(p.before, p.after))))
	}
	if isBranch {
		known[ctxRefType] = text("branch")
		known["ref_protected"] = workflowplan.Bool(len(p.d.layers(p.rs, branch)) > 0)
		if p.before != "" && len(p.brought()) <= maxCommitsKnown {
			between := g.Between(p.before, p.after)
			commits := make([]workflowplan.Value, 0, len(between))
			for _, sha := range between {
				commits = append(commits, commitValue(mustCommit(g, sha)))
			}
			payload = append(payload, field("commits", workflowplan.List(commits...)))
		}
	}
	return p.d.withEvent(p.rs, workflowfile.EventPush, p.actor, known, "", payload...)
}

// pullValue is the pull request of an event's payload.
func (d *Domain) pullValue(rs *repoState, pr *pull, base, head string) workflowplan.Value {
	text := workflowplan.Text
	body := workflowplan.Null()
	if pr.body != "" {
		body = text(pr.body)
	}
	headRepo := rs.fullName
	if pr.cross() {
		headRepo = pr.headRepo
		if _, there := d.headState(pr); !there {
			headRepo = ""
		}
	}
	owner, _, _ := orgdomain.SplitRepo(rs.fullName)
	state := string(Open)
	if pr.state != Open {
		state = string(Closed)
	}
	return workflowplan.Part(
		field("number", workflowplan.Number(float64(pr.number))), field("title", text(pr.title)), field("body", body),
		field("draft", workflowplan.Bool(pr.draft)), field("state", text(state)), field("merged", workflowplan.Bool(pr.state == Merged)),
		field("locked", workflowplan.Bool(pr.locked)), field("user", d.accountValue(pr.author)),
		field("labels", d.labelsValue(rs, pr.issue)), field("assignees", d.assigneesValue(pr.issue)), field("milestone", milestoneValue(rs, pr.milestone)),
		field("html_url", text(webURL(rs, "pull", int64(pr.number)))),
		field("head", workflowplan.Part(field("ref", text(pr.head)), field("sha", text(head)), field("label", text(headOwnerOf(rs, pr)+":"+pr.head)), field("repo", d.repoValue(headRepo)))),
		field("base", workflowplan.Part(field("ref", text(pr.base)), field("sha", text(base)), field("label", text(owner+":"+pr.base)), field("repo", d.repoValue(rs.fullName)))),
	)
}
