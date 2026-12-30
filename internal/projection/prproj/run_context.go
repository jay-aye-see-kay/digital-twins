package prproj

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What the twin knows of a run that it starts, for the expressions of its file
// (docs/actions.md#what-the-twin-knows-of-a-run): the `github` context, with as much of the
// event's payload as the rows have. What is left out isn't known, and a file whose
// outcome depends on it is refused by name.

// kindUser is a person's account, by its actors.kind.
const kindUser = "User"

const (
	ctxSHA     = "sha"
	ctxRefType = "ref_type"
)

// What github.ref_type says.
const (
	refBranch = "branch"
	refTag    = "tag"
)

func field(name string, v workflowplan.Value) workflowplan.Field {
	return workflowplan.Field{Name: name, Value: v}
}

// known is a push's context.
func (p pushed) known() map[string]workflowplan.Value {
	text := workflowplan.Text
	branch, isBranch := strings.CutPrefix(p.ref, gitmodel.HeadsPrefix)
	payload := []workflowplan.Field{
		field("ref", text(p.ref)), field("created", workflowplan.Bool(p.before == "")), field("deleted", workflowplan.Bool(false)),
		field("head_commit", commitValue(p.commit)), field("pusher", workflowplan.Part(field("name", text(p.actor)))),
	}
	known := map[string]workflowplan.Value{ctxSHA: text(p.commit.SHA), ctxRefType: text(refTag)}
	if p.after == p.commit.SHA { // not an annotated tag (W52)
		before := p.before
		if before == "" {
			before = strings.Repeat("0", len(p.after))
		}
		payload = append(payload, field("before", text(before)), field("after", text(p.after)),
			field("forced", workflowplan.Bool(p.before != "" && !p.store.IsAncestor(p.before, p.after))))
	}
	if isBranch {
		layers, err := layersIn(p.db, p.repo, branch)
		if err != nil {
			panic(err) // as DB's own do
		}
		known[ctxRefType], known["ref_protected"] = text(refBranch), workflowplan.Bool(len(layers) > 0)
		if p.before != "" && len(p.brought()) <= maxCommitsKnown {
			between := p.store.Between(p.before, p.after)
			commits := make([]workflowplan.Value, 0, len(between))
			for _, sha := range between {
				if c, ok := p.store.Commit(sha); ok {
					commits = append(commits, commitValue(c))
				}
			}
			payload = append(payload, field("commits", workflowplan.List(commits...)))
		}
	}
	return withEvent(p.db, p.repo, workflowfile.EventPush, p.actor, known, "", payload...)
}

// withEvent adds to what is known what every trigger has: the repository, the actor and the
// event's payload.
func withEvent(db projection.DB, a orgproj.RepoAccess, event, actor string, known map[string]workflowplan.Value, action string, payload ...workflowplan.Field) map[string]workflowplan.Value {
	text := workflowplan.Text
	for name, v := range map[string]workflowplan.Value{
		"repository": text(a.FullName), "repository_id": text(strconv.FormatInt(a.ID, 10)), "repository_owner": text(a.Owner), "repository_owner_id": text(strconv.FormatInt(a.OwnerID, 10)),
		"repositoryUrl": text("git://github.com/" + a.FullName + ".git"), "server_url": text("https://github.com"),
		"base_ref": text(""), "head_ref": text(""), // "only available when the event … is either pull_request or pull_request_target"
	} {
		if _, ok := known[name]; !ok {
			known[name] = v
		}
	}
	by, err := orgproj.WriterOf(db, eventlog.Event{Actor: actor})
	if err == nil && by.ID != 0 {
		known["actor_id"] = text(strconv.FormatInt(by.ID, 10))
	}
	if action != "" {
		payload = append(payload, field("action", text(action)))
	}
	organization := workflowplan.Null()
	if a.OwnerIsOrg {
		organization = workflowplan.Part(field("login", text(a.Owner)))
	}
	payload = append(payload, field("repository", repoValue(a)), field("sender", accountValue(db, actor)), field("organization", organization))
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
	const changes, reason, enterprise, installation = "changes", "reason", "enterprise", "installation"
	switch event {
	case workflowfile.EventPush:
		return []string{"after", "base_ref", "before", "commits", "compare", enterprise, installation}
	case workflowfile.EventPull:
		return []string{changes, enterprise, installation, reason, "stack"}
	case workflowfile.EventDispatch, workflowfile.EventRepoDispatch:
		return []string{enterprise, installation}
	}
	return append([]string{installation, enterprise}, map[string][]string{
		workflowfile.EventMergeGroup: {reason},
		workflowfile.EventPullTarget: {changes, reason, "stack"},
		workflowfile.EventSchedule:   {"workflow"}, // remembered to be there
		eventIssues:                  {changes, "issue_field", "issue_field_value", "type"},
		eventIssueComment:            {changes},
		eventReview:                  {changes},
		eventReviewComment:           {changes},
		eventLabel:                   {changes},
		eventMilestone:               {changes},
		eventRule:                    {changes},
		eventCheckRun:                {"requested_action"},
		eventCreate:                  {"description", "pusher_type"},
		eventRelease:                 {changes},
		eventDelete:                  {"pusher_type"},
		eventStatus:                  {"avatar_url", "branches", "commit", "created_at", "id", "name", "updated_at"},
	}[event]...)
}

// refKnown is what `github` has of the branch or the tag that a run is for.
func refKnown(db projection.DB, a orgproj.RepoAccess, sha, name, kind string) map[string]workflowplan.Value {
	known := map[string]workflowplan.Value{ctxSHA: workflowplan.Text(sha), ctxRefType: workflowplan.Text(kind)}
	if kind == refBranch {
		layers, err := layersIn(db, a, name)
		if err != nil {
			panic(err) // as DB's own do
		}
		known["ref_protected"] = workflowplan.Bool(len(layers) > 0)
	}
	return known
}

func repoValue(a orgproj.RepoAccess) workflowplan.Value {
	text, kind := workflowplan.Text, kindUser
	if a.OwnerIsOrg {
		kind = "Organization"
	}
	return workflowplan.Part(
		field("id", workflowplan.Number(float64(a.ID))), field("name", text(strings.TrimPrefix(a.FullName, a.Owner+"/"))), field("full_name", text(a.FullName)),
		field("private", workflowplan.Bool(a.Private)), field("fork", workflowplan.Bool(a.Fork)), field("default_branch", text(a.DefaultBranch)),
		field("owner", workflowplan.Part(field("login", text(a.Owner)), field("type", text(kind)))),
	)
}

func accountValue(db projection.DB, login string) workflowplan.Value {
	var id int64
	kind := kindUser
	there := db.Get(`SELECT id, login, IIF(kind = 'Bot', 'Bot', 'User') FROM actors WHERE login_key = ?`, []any{key(login)}, &id, &login, &kind) // as it is spelled
	out := []workflowplan.Field{field("login", workflowplan.Text(login)), field("type", workflowplan.Text(kind))}
	if there {
		out = append(out, field("id", workflowplan.Number(float64(id))))
	}
	return workflowplan.Part(out...)
}

func labelNamed(name string) workflowplan.Value {
	return workflowplan.Part(field("name", workflowplan.Text(name)))
}

func labelValue(db projection.DB, repo, name string) workflowplan.Value {
	db.Get(`SELECT l.name FROM labels l JOIN repos r ON r.id = l.repo_id WHERE r.full_name_key = ? AND l.name_key = ?`, []any{key(repo), key(name)}, &name)
	return labelNamed(name)
}

func milestoneValue(db projection.DB, repo string, number int) workflowplan.Value {
	var title string
	if !db.Get(`SELECT m.title FROM milestones m JOIN repos r ON r.id = m.repo_id WHERE r.full_name_key = ? AND m.number = ?`, []any{key(repo), number}, &title) {
		return workflowplan.Null()
	}
	return workflowplan.Part(field("number", workflowplan.Number(float64(number))), field("title", workflowplan.Text(title)))
}

func statusValue(s prdomain.PlanningStatus) workflowplan.Value {
	return workflowplan.Part(field("id", workflowplan.Number(float64(s.ID))), field("name", workflowplan.Text(s.Name)), field("category", workflowplan.Text(s.Category)))
}

func statusFields(p prdomain.StatusPosted) []workflowplan.Field {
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

// textOrNull is a text that a payload has as null if it is empty.
func textOrNull(s string) workflowplan.Value {
	if s == "" {
		return workflowplan.Null()
	}
	return workflowplan.Text(s)
}

// openOrClosed is the state of an issue in REST's words, which a merged pull request has too.
func (is checkedIssue) openOrClosed() workflowplan.Value {
	if is.state == prdomain.Open {
		return workflowplan.Text(string(prdomain.Open))
	}
	return workflowplan.Text(string(prdomain.Closed))
}

func (is checkedIssue) labels(db projection.DB) workflowplan.Value {
	return valuesOf(db, labelNamed, `SELECT l.name FROM issue_labels s JOIN labels l ON l.id = s.label_id WHERE s.issue_id = ? ORDER BY l.name_key`, is.id)
}

func (is checkedIssue) assigned(db projection.DB) workflowplan.Value {
	return valuesOf(db, func(login string) workflowplan.Value { return accountValue(db, login) },
		`SELECT a.login FROM issue_assignees s JOIN actors a ON a.id = s.user_id WHERE s.issue_id = ? ORDER BY a.login_key`, is.id)
}

func (is checkedIssue) page(kind string) string {
	return fmt.Sprintf("https://github.com/%s/%s/%d", is.fullName, kind, is.number)
}

// issueValue is the issue of an event's payload, a pull request's facet too, which has a
// `pull_request` where a plain issue has null.
func issueValue(db projection.DB, is checkedIssue) workflowplan.Value {
	text := workflowplan.Text
	pull, kind := workflowplan.Null(), "issues"
	if is.pull != 0 {
		kind = "pull"
		pull = workflowplan.Part(field("html_url", text(is.page(kind))))
	}
	return workflowplan.Part(
		field("number", workflowplan.Number(float64(is.number))), field("title", text(is.title)), field("body", textOrNull(is.body)), field("state", is.openOrClosed()),
		field("state_reason", textOrNull(string(is.reason))), field("locked", workflowplan.Bool(is.locked)), field("user", accountValue(db, is.login)),
		field("labels", is.labels(db)), field("assignees", is.assigned(db)), field("milestone", milestoneValue(db, is.fullName, is.milestone)),
		field("html_url", text(is.page(kind))), field("pull_request", pull), field("status", statusValue(is.planning())),
	)
}

// pullValue is the pull request of an event's payload, whose base is at a commit.
func pullValue(db projection.DB, repo orgproj.RepoAccess, pr pullNow, base string) workflowplan.Value {
	text := workflowplan.Text
	from := workflowplan.Null() // of a fork that is gone
	if !pr.cross {
		from = repoValue(repo)
	} else if fork, err := repoAt(db, pr.headRepo); err == nil {
		from = repoValue(fork)
	}
	return workflowplan.Part(
		field("number", workflowplan.Number(float64(pr.number))), field("title", text(pr.title)), field("body", textOrNull(pr.body)),
		field("draft", workflowplan.Bool(pr.draft)), field("state", pr.openOrClosed()), field("merged", workflowplan.Bool(pr.state == prdomain.Merged)),
		field("locked", workflowplan.Bool(pr.locked)), field("user", accountValue(db, pr.login)),
		field("labels", pr.labels(db)), field("assignees", pr.assigned(db)), field("milestone", milestoneValue(db, pr.fullName, pr.milestone)),
		field("html_url", text(pr.page("pull"))),
		field("head", workflowplan.Part(field("ref", text(pr.head)), field("sha", text(pr.headSHA)), field("label", text(pr.headOwner+":"+pr.head)), field("repo", from))),
		field("base", workflowplan.Part(field("ref", text(pr.base)), field("sha", text(base)), field("label", text(repo.Owner+":"+pr.base)), field("repo", repoValue(repo)))),
	)
}

// reviewValue is a review as a write left it. The webhook has its state in lowercase, as the
// rows do. body is nil where the payload hasn't it.
func reviewValue(db projection.DB, id int64, body *string) workflowplan.Value {
	out := []workflowplan.Field{field("id", workflowplan.Number(float64(id)))}
	var state, author, commit string
	if db.Get(`SELECT IIF(r.dismissed, 'dismissed', r.state), a.login, r.commit_sha FROM reviews r JOIN actors a ON a.id = r.author_id WHERE r.id = ?`, []any{id}, &state, &author, &commit) {
		out = append(out, field("state", workflowplan.Text(state)), field("user", accountValue(db, author)), field("commit_id", workflowplan.Text(commit)))
	}
	if body != nil {
		out = append(out, field("body", textOrNull(*body)))
	}
	return workflowplan.Part(out...)
}

func commitValue(c *gitmodel.Commit) workflowplan.Value {
	person := func(s gitmodel.Signature) workflowplan.Value {
		return workflowplan.Part(field("name", workflowplan.Text(s.Name)), field("email", workflowplan.Text(s.Email)))
	}
	return workflowplan.Part(field("id", workflowplan.Text(c.SHA)), field("tree_id", workflowplan.Text(c.Tree)),
		field("message", workflowplan.Text(c.Message)), field("author", person(c.Author)), field("committer", person(c.Committer)))
}
