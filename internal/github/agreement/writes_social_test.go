package agreement

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// socialWriter sends a stars, watching or follows test's writes and
// compares the entities they change.
type socialWriter struct {
	t  *testing.T
	en *env
	cl *client
}

func (w socialWriter) send(method, path, login, body string, status int) {
	w.t.Helper()
	if r := w.cl.send(method, path, viewerNamed(login).Token, "", body); r.status != status {
		w.t.Fatalf("REST %s %s as %s: %d %s", method, path, login, r.status, r.raw)
	}
}

func (w socialWriter) mutate(login, query string) {
	w.t.Helper()
	v := viewerNamed(login)
	if strings.Contains(query, "updateSubscription") {
		// It needs notifications alone (captured: org-writes-graphql 027),
		// which the base world's tokens lack: the test issues one.
		v = world.Viewer{Kind: login + " with notifications", Login: login, Token: login + "-notifications"}
	}
	if g := w.cl.graphql(v, query); len(g.errors) > 0 {
		w.t.Fatalf("%s as %s: %s", query, login, g.raw)
	}
}

// id is the node ID at root (repository, user or organization) of a query.
func (w socialWriter) id(query, root string) string {
	return str(obj(w.cl.graphql(viewerNamed("owen"), query).data[root])["id"])
}

// agree compares each entity named, of all, on subject as each viewer.
func (w socialWriter) agree(all []entity, subject string, names []string, logins ...string) {
	w.t.Helper()
	n := 0
	for _, e := range all {
		if slices.Contains(names, e.name) {
			entityAgrees(w.t, w.en, e, subject, logins...)
			n++
		}
	}
	if n != len(names) {
		w.t.Fatalf("%d of the entities %q exist", n, names)
	}
}

// repo compares a repository's stars and watchers, and the viewers' own
// starred and watched lists.
func (w socialWriter) repo(full string, logins ...string) {
	w.t.Helper()
	all := slices.Concat(starEntities(), watchEntities())
	w.agree(all, full, []string{"stargazers", "stargazer count", "viewer's star", "watchers", "viewer's subscription"}, logins...)
	w.agree(all, "", []string{"viewer's starred repositories", "viewer's watched repositories"}, logins...)
	entityAgrees(w.t, w.en, repository(), full, logins...)
}

// TestSocialWritesReadBackAcrossAPIs (card 079): each star, subscription
// and follow write, through REST and through GraphQL, reads back the same
// through both APIs, as the star, watch and follow entities compare it.
func TestSocialWritesReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	en := newEnv(t)
	for _, login := range []string{"bob", "erin"} {
		en.appendEvents(eventlog.By(login, orgdomain.TokenIssued{Token: login + "-notifications", Login: login, Scopes: []string{"gist", "notifications", "read:org", "repo", "user"}}))
	}
	w := socialWriter{t: t, en: en, cl: en.client(t, "", 100)}
	who := []string{"erin", "bob", "owen"}

	w.send(http.MethodPut, "/user/starred/acme/ops", "bob", "", http.StatusNoContent)
	w.send(http.MethodPut, "/repos/acme/ops/subscription", "bob", `{"subscribed":true}`, http.StatusOK)
	w.repo("acme/ops", who...)
	w.send(http.MethodPut, "/repos/acme/api/subscription", "erin", `{"ignored":true}`, http.StatusOK)
	w.send(http.MethodDelete, "/user/starred/acme/api", "erin", "", http.StatusNoContent)
	w.repo("acme/api", who...)
	w.send(http.MethodDelete, "/repos/acme/api/subscription", "erin", "", http.StatusNoContent)
	w.repo("acme/api", who...)

	ops := w.id(`{ repository(owner: "acme", name: "ops") { id } }`, "repository")
	w.mutate("bob", fmt.Sprintf(`mutation { removeStar(input: {starrableId: %q}) { clientMutationId } }`, ops))
	w.mutate("bob", fmt.Sprintf(`mutation { updateSubscription(input: {subscribableId: %q, state: IGNORED}) { clientMutationId } }`, ops))
	w.repo("acme/ops", who...)
	api := w.id(`{ repository(owner: "acme", name: "api") { id } }`, "repository")
	w.mutate("erin", fmt.Sprintf(`mutation { addStar(input: {starrableId: %q}) { clientMutationId } }`, api))
	w.mutate("erin", fmt.Sprintf(`mutation { updateSubscription(input: {subscribableId: %q, state: SUBSCRIBED}) { clientMutationId } }`, api))
	w.repo("acme/api", who...)

	// Card 274: a repository made private loses its stars and watchers.
	const dotfiles = "frank/dotfiles"
	w.send(http.MethodPatch, "/repos/"+dotfiles, "frank", `{"private":true}`, http.StatusOK)
	if n := obj(w.cl.get(viewerNamed("frank"), "/repos/"+dotfiles).body)["stargazers_count"]; fmt.Sprint(n) != "0" {
		t.Errorf("%s, made private, has %v stars", dotfiles, n)
	}
	w.repo(dotfiles, "frank", "alice", "erin")

	socialFollowsReadBack(w, who)
}

// socialFollowsReadBack: erin follows frank and acme through REST and
// GraphQL, and bob unfollows alice.
func socialFollowsReadBack(w socialWriter, who []string) {
	w.t.Helper()
	all := socialEntities()
	users := func() {
		w.t.Helper()
		for _, login := range []string{"frank", "alice", "erin", "bob"} {
			w.agree(all, login, []string{"user followers", "user following", "viewer follows user", "user follows viewer"}, who...)
		}
		w.agree(all, "", []string{"viewer's followers", "viewer's following"}, who...)
		w.agree(all, "erin/frank", []string{"follow check"}, "erin")
		w.agree(all, "bob/alice", []string{"follow check"}, "erin")
	}
	w.send(http.MethodPut, "/user/following/frank", "erin", "", http.StatusNoContent)
	w.send(http.MethodDelete, "/user/following/alice", "bob", "", http.StatusNoContent)
	users()
	frank := w.id(`{ user(login: "frank") { id } }`, "user")
	acme := w.id(`{ organization(login: "acme") { id } }`, "organization")
	w.mutate("erin", fmt.Sprintf(`mutation { unfollowUser(input: {userId: %q}) { clientMutationId } }`, frank))
	w.mutate("bob", fmt.Sprintf(`mutation { followUser(input: {userId: %q}) { clientMutationId } }`, frank))
	w.mutate("erin", fmt.Sprintf(`mutation { followOrganization(input: {organizationId: %q}) { clientMutationId } }`, acme))
	users()
	w.agree(all, "acme", []string{"viewer follows organization"}, who...)
	w.mutate("erin", fmt.Sprintf(`mutation { unfollowOrganization(input: {organizationId: %q}) { clientMutationId } }`, acme))
	w.agree(all, "acme", []string{"viewer follows organization"}, who...)
}
