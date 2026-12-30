package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// reactor is an App with issues:write and pull_requests:write, on some of acme's repositories.
func reactor(repos ...string) []eventlog.Draft {
	return []eventlog.Draft{
		eventlog.By("owen", orgdomain.AppRegistered{Slug: "reactor", Name: "Reactor", Owner: "acme", URL: "https://acme.test/reactor", Permissions: map[string]string{"issues": "write", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "reactor", Org: "acme", Selection: orgdomain.SelectionSelected, Repos: repos, Permissions: map[string]string{"issues": "write", "metadata": "read", "pull_requests": "write"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "reactor-token", Login: "reactor[bot]"}),
	}
}

// TestAppReactions (card 353): which tokens may react to what on a pull
// request, and take it back (docs/app-writers.md#reactions; the grants
// documented, the rest believed). The pull request's own and a conversation
// comment's take issues, a review comment's pull_requests; a plain issue's
// isn't implemented for an App. An accepted reaction is the bot's, and reads
// back as it was written.
func TestAppReactions(t *testing.T) {
	f, apps := newAppWriters(t)
	f.append(filer()...)
	f.append(reactor("shop")...)
	gate := "token:" + apps.Token(world.Gate, world.Org, apptest.Ask{}).Token
	watcher := "token:" + apps.Token(world.Watcher, world.Org, apptest.Ask{}).Token
	const both, issues = "token:reactor-token", "token:filer-token"
	const noGrant = "Resource not accessible by integration"
	daves := num(t, f.get(world.Owner, "/repos/acme/shop/issues/1/comments").list(t)[0], "id")
	danas := num(t, f.get(world.Owner, "/repos/acme/shop/pulls/1/comments").list(t)[0], "id")
	pull, comment, reviewComment := "/issues/1/reactions", fmt.Sprintf("/issues/comments/%d/reactions", daves), fmt.Sprintf("/pulls/comments/%d/reactions", danas)

	for _, c := range []struct {
		name, token, repo, path string
		actor                   string // who reacted, if it is accepted
		status                  int
		message                 string
	}{
		{"a pull request", both, world.RepoShop, pull, "reactor", 0, ""},
		{"a conversation comment", both, world.RepoShop, comment, "reactor", 0, ""},
		{"a review comment", both, world.RepoShop, reviewComment, "reactor", 0, ""},
		{"a pull request, with issues alone", issues, world.RepoShop, pull, "filer", 0, ""},
		{"a conversation comment, with issues alone", issues, world.RepoShop, comment, "filer", 0, ""},
		{"a review comment, with pull_requests alone", gate, world.RepoShop, reviewComment, world.Gate, 0, ""},

		{"a pull request, with pull_requests alone", gate, world.RepoShop, pull, "", http.StatusForbidden, noGrant},
		{"a conversation comment, with pull_requests alone", gate, world.RepoShop, comment, "", http.StatusForbidden, noGrant},
		{"a review comment, with issues alone", issues, world.RepoShop, reviewComment, "", http.StatusForbidden, noGrant},
		{"a reader", watcher, world.RepoShop, reviewComment, "", http.StatusForbidden, noGrant},
		{"a plain issue, with issues", both, world.RepoShop, "/issues/2/reactions", "", http.StatusNotImplemented, "not implemented: a reaction on a plain issue by an App's installation token"},
		{"a plain issue, with pull_requests", gate, world.RepoShop, "/issues/2/reactions", "", http.StatusForbidden, noGrant},
		{"public, not selected", both, world.RepoSite, pull, "", http.StatusForbidden, noGrant},
		{"private, not selected", both, world.RepoVault, pull, "", http.StatusNotFound, "Not Found"},
		{"a comment that isn't there", both, world.RepoShop, "/issues/comments/999999/reactions", "", http.StatusNotFound, "Not Found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			write := func() reply { return f.send(http.MethodPost, c.token, "/repos/"+c.repo+c.path, `{"content":"eyes"}`) }
			var r reply
			if c.actor == "" {
				twintest.WantNothingAppended(t, f.tw, func() { r = write() })
				wantStatus(t, r, c.status, c.message)
				return
			}
			wantBotReacts(t, f, c.token, "/repos/"+c.repo+c.path, c.actor)
		})
	}
}

// wantBotReacts asserts an accepted reaction: the bot's, the same again the
// first with nothing appended, read back by the owner, and taken back once.
func wantBotReacts(t *testing.T, f *fixture, token, path, actor string) {
	t.Helper()
	write := func() reply { return f.send(http.MethodPost, token, path, `{"content":"eyes"}`) }
	var r reply
	wantBotEvent(t, twintest.Appended(t, f.tw, func() { r = write() }), actor)
	wantStatus(t, r, http.StatusCreated, "")
	got := r.object(t)
	if user := sub(t, got, "user"); user["login"] != actor+"[bot]" || user["type"] != "Bot" || got["content"] != "eyes" {
		t.Errorf("the reaction: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = write() })
	wantStatus(t, r, http.StatusOK, "")
	if again := r.object(t); again["id"] != got["id"] {
		t.Errorf("the same again: %s", r.Raw)
	}
	var mine map[string]any
	for _, it := range f.get(world.Owner, path).list(t) {
		if it["id"] == got["id"] {
			mine = it
		}
	}
	if mine == nil || sub(t, mine, "user")["login"] != actor+"[bot]" {
		t.Errorf("read back: %v", mine)
	}
	del := fmt.Sprintf("%s/%d", path, num(t, got, "id"))
	wantBotEvent(t, twintest.Appended(t, f.tw, func() { r = f.send(http.MethodDelete, token, del, "") }), actor)
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.send(http.MethodDelete, token, del, ""), http.StatusNotFound, "Not Found")
}

// TestAppReactionRefusals: a person's reaction isn't an App's to take back,
// as it isn't another person's, and a locked conversation takes none from an
// App, in an App's own words.
func TestAppReactionRefusals(t *testing.T) {
	f, _ := newAppWriters(t)
	f.append(reactor("shop")...)
	const both = "token:reactor-token"
	daves := num(t, f.get(world.Owner, "/repos/acme/shop/issues/1/comments").list(t)[0], "id")
	danas := num(t, f.get(world.Owner, "/repos/acme/shop/pulls/1/comments").list(t)[0], "id")
	pull, comment, reviewComment := "/issues/1/reactions", fmt.Sprintf("/issues/comments/%d/reactions", daves), fmt.Sprintf("/pulls/comments/%d/reactions", danas)
	daveReacts := f.send(http.MethodPost, world.Dave, "/repos/acme/shop"+pull, `{"content":"heart"}`).object(t)
	var r reply
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodDelete, both, fmt.Sprintf("/repos/acme/shop%s/%d", pull, num(t, daveReacts, "id")), "")
	})
	wantStatus(t, r, http.StatusForbidden, "Must have admin rights to Repository.")

	f.append(eventlog.By("owen", prdomain.IssueLocked{Repo: "acme/shop", Number: 1}))
	for _, path := range []string{pull, comment, reviewComment} {
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, both, "/repos/acme/shop"+path, `{"content":"eyes"}`) })
		wantStatus(t, r, http.StatusNotImplemented, "not implemented: an App's installation token on a locked conversation")
	}
}

// TestAppReactionReach: every reaction write is refused on a public
// repository the App isn't installed on, or its token was narrowed away
// from, before anything is looked up, and answers an installation token
// with the permissions it takes.
func TestAppReactionReach(t *testing.T) {
	f, _ := newAppWriters(t)
	f.append(reactor("shop", "api")...)
	path := strings.NewReplacer("{owner}/{repo}", world.RepoSite, "{issue_number}", "1", "{comment_id}", "1", "{reaction_id}", "1")
	if len(reactionOps()) != 6 {
		t.Fatalf("the reaction writes: %v", opIDs(reactionOps()))
	}
	for _, op := range reactionOps() {
		t.Run(op.id, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(op.method, "token:reactor-token", path.Replace(op.path), gateBody(op)) })
			wantStatus(t, r, http.StatusForbidden, "Resource not accessible by integration")
			want := "issues=write"
			if strings.Contains(op.path, "/pulls/") {
				want = "pull_requests=write"
			}
			if got := r.Header.Get("X-Accepted-Github-Permissions"); got != want {
				t.Errorf("X-Accepted-GitHub-Permissions %q, want %q", got, want)
			}
		})
	}
}
