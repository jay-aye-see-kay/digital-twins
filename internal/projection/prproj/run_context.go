package prproj

import (
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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
	known := map[string]workflowplan.Value{"sha": text(p.commit.SHA), "ref_type": text("tag")}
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
		known["ref_type"], known["ref_protected"] = text("branch"), workflowplan.Bool(len(layers) > 0)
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
	organization, kind := workflowplan.Null(), kindUser
	if a.OwnerIsOrg {
		organization, kind = workflowplan.Part(field("login", text(a.Owner))), "Organization"
	}
	repository := workflowplan.Part(
		field("id", workflowplan.Number(float64(a.ID))), field("name", text(strings.TrimPrefix(a.FullName, a.Owner+"/"))), field("full_name", text(a.FullName)),
		field("private", workflowplan.Bool(a.Private)), field("fork", workflowplan.Bool(a.Fork)), field("default_branch", text(a.DefaultBranch)),
		field("owner", workflowplan.Part(field("login", text(a.Owner)), field("type", text(kind)))),
	)
	payload = append(payload, field("repository", repository), field("sender", accountValue(db, actor, by)), field("organization", organization))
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
//
// 406: those of every event but a push.
func payloadUnknown(event string) []string {
	if event == workflowfile.EventPush {
		return []string{"after", "base_ref", "before", "commits", "compare", "enterprise", "installation"}
	}
	return []string{"installation", "enterprise"}
}

func accountValue(db projection.DB, login string, by orgproj.Writer) workflowplan.Value {
	kind := kindUser
	if by.Bot {
		kind = "Bot"
	}
	db.Get(`SELECT login FROM actors WHERE id = ?`, []any{by.ID}, &login) // as it is spelled
	out := []workflowplan.Field{field("login", workflowplan.Text(login)), field("type", workflowplan.Text(kind))}
	if by.ID != 0 {
		out = append(out, field("id", workflowplan.Number(float64(by.ID))))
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
