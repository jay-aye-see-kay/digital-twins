package graphql

import (
	"cmp"
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// commentAsk is a viewerCan* of an issue comment and the write it speaks for,
// whose input names the comment.
type commentAsk struct{ field, mutation, input string }

func commentAsks() []commentAsk {
	return []commentAsk{
		{"viewerCanUpdate", "updateIssueComment", `id: %q, body: "y"`},
		{"viewerCanMinimize", "minimizeComment", `subjectId: %q, classifier: SPAM`},
		{"viewerCanPin", "pinIssueComment", `issueCommentId: %q`},
		{"viewerCanReact", "addReaction", `subjectId: %q, content: EYES`},
		{"viewerCanDelete", "deleteIssueComment", `id: %q`},
	}
}

// commentOutcome is what a field or a write said: "yes", "no" (FORBIDDEN), or
// NOT_IMPLEMENTED and why, without the coordinate.
func commentOutcome(t *testing.T, r reply, yes bool) string {
	t.Helper()
	switch {
	case len(r.Errors) == 0 && yes:
		return "yes"
	case len(r.Errors) == 0, len(r.Errors) == 1 && r.Errors[0]["type"] == typeForbidden:
		return "no"
	case len(r.Errors) == 1 && r.Errors[0]["type"] == typeNotImplemented:
		return str(r.Errors[0]["message"])
	}
	t.Fatalf("unexpected answer: %s", r.Raw)
	return ""
}

// TestAppCommentViewerCan: an issue comment's viewerCan* says to an App what
// the write it speaks for then does: true where it is accepted, false where
// it is refused, and the write's own NOT_IMPLEMENTED where the twin doesn't
// model it. One for a write closed to Apps is never true
// (docs/app-writers.md#who-wrote-it; believed).
func TestAppCommentViewerCan(t *testing.T) {
	t.Parallel()
	const own, others = "gate[bot]", world.Dave
	for _, c := range []struct {
		name, app, author string
		ask               apptest.Ask
		repo              string // acme/shop unless it says
		number            int
		then              string // told after the comment
		update, remove    string // the start of the write's outcome
	}{
		{name: "its own", app: world.Gate, author: own, number: 1, update: "yes", remove: "yes"},
		{name: "its own, narrowed", app: world.Gate, author: own, ask: apptest.Ask{Permissions: map[string]string{"pull_requests": "write"}}, number: 1, update: "yes", remove: "yes"},
		{name: "its own, narrowed to read", app: world.Gate, author: own, ask: apptest.Ask{Permissions: map[string]string{"pull_requests": "read"}}, number: 1, update: "no", remove: "no"},
		{name: "another App's", app: world.Critic, author: own, number: 1, update: "not implemented", remove: "not implemented"},
		{name: "a person's, by an App that can push", app: world.Mender, author: others, number: 1, update: "not implemented", remove: "not implemented"},
		{name: "a reader", app: world.Watcher, author: own, number: 1, update: "no", remove: "no"},
		{name: "public, narrowed away", app: world.Mender, author: "mender[bot]", ask: apptest.Ask{Repositories: []string{"shop"}}, repo: world.RepoAPI, number: 1, update: "no", remove: "no"},
		{name: "its own on a plain issue", app: "filer", author: "filer[bot]", number: 2, update: "not implemented", remove: "not implemented"},
		{name: "locked", app: world.Gate, author: own, number: 1, then: `{"actor":"owen","type":"issue_locked","payload":{"repo":"acme/shop","number":1}}`, update: "not implemented", remove: "not implemented"},
		{name: "archived", app: world.Gate, author: own, number: 1, then: `{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/shop"}}`, update: "no", remove: "no"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, apps := newAppWriters(t)
			f.append(filer)
			repo := cmp.Or(c.repo, world.RepoShop)
			evs := twintest.Appended(t, f.tw, func() {
				f.append(fmt.Sprintf(`{"actor":%q,"type":"issue_comment_posted","payload":{"repo":%q,"number":%d,"body":"x"}}`, c.author, repo, c.number))
			})
			_, repoID, _, err := ids.ParseRepoNode(f.subjectID(world.Owner, repo, 1))
			if err != nil {
				t.Fatal(err)
			}
			id := ids.NodeInRepo(ids.IssueComment, repoID, evs[0].Seq)
			if c.then != "" {
				f.append(c.then)
			}
			token := "token:filer-token"
			if c.app != "filer" {
				token = "token:" + apps.Token(c.app, world.Org, c.ask).Token
			}
			ask := func(field string) reply {
				return f.ask(token, fmt.Sprintf(`{ node(id: %q) { ... on IssueComment { %s } } }`, id, field))
			}
			for _, a := range commentAsks() {
				r := ask(a.field)
				said := commentOutcome(t, r, obj(obj(r.Data)["node"])[a.field] == true)
				did := commentOutcome(t, f.ask(token, fmt.Sprintf(`mutation { %s(input: {`+a.input+`}) { clientMutationId } }`, a.mutation, id)), true)
				if said != did {
					t.Errorf("%s says %q, and %s did %q", a.field, said, a.mutation, did)
				}
				want := map[string]string{"viewerCanUpdate": c.update, "viewerCanDelete": c.remove}[a.field]
				if !strings.HasPrefix(did, want) || (want == "" && did == "yes") {
					t.Errorf("%s did %q, want %q", a.mutation, did, want)
				}
			}
		})
	}
}

// TestAppCommentCannotUpdateReasons: viewerCannotUpdateReasons agrees with
// viewerCanUpdate for an App, and unminimize and unpin promise it nothing.
func TestAppCommentCannotUpdateReasons(t *testing.T) {
	t.Parallel()
	f, apps := newAppWriters(t)
	f.append(`{"actor":"gate[bot]","type":"issue_comment_posted","payload":{"repo":"acme/shop","number":1,"body":"x"}}`)
	const q = `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { comments(last: 1) { nodes { %s } } } } }`
	ask := func(slug, field string) reply {
		return f.ask("token:"+apps.Token(slug, world.Org, apptest.Ask{}).Token, fmt.Sprintf(q, field))
	}
	answer := func(reasons string) string {
		return `{"repository":{"pullRequest":{"comments":{"nodes":[{"viewerCanUpdate":` + reasons + `}]}}}}`
	}
	ask(world.Gate, "viewerCanUpdate viewerCannotUpdateReasons").want(t, answer(`true,"viewerCannotUpdateReasons":[]`))
	ask(world.Watcher, "viewerCanUpdate viewerCannotUpdateReasons").want(t, answer(`false,"viewerCannotUpdateReasons":["INSUFFICIENT_ACCESS"]`))
	for slug, field := range map[string]string{world.Critic: "viewerCannotUpdateReasons", world.Gate: "viewerCanUnminimize"} {
		if r := ask(slug, field); len(r.Errors) != 1 || r.Errors[0]["type"] != typeNotImplemented {
			t.Errorf("%s for %s: %s", field, slug, r.Raw)
		}
	}
	// A pin needs issues:write, which gate hasn't.
	ask(world.Gate, "viewerCanUnpin").want(t, `{"repository":{"pullRequest":{"comments":{"nodes":[{"viewerCanUnpin":false}]}}}}`)
}
