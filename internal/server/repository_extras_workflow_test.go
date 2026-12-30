package server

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

// TestConsumerSyncsFork is an ordinary client workflow over the real HTTP server
// (not a fidelity recording): a bot keeps acme's fork of frank/dotfiles up to
// date with octokit's repos.mergeUpstream
// (https://docs.github.com/en/rest/branches/branches#sync-a-fork-branch-with-the-upstream-repository).
// A sync is a push to the fork, which its webhook hears of; a locked branch takes
// it only once its rule allows fork syncing; and what the twin can't answer as
// GitHub does is refused by name and moves nothing. Believed, not captured.
func TestConsumerSyncsFork(t *testing.T) {
	t.Parallel()
	h := newForkSync(t)
	h.refused("nothing to sync", http.StatusNotImplemented, "not behind its upstream")

	// Behind: the fork takes the upstream's commits as they are.
	h.write(world.Frank, dotfilesAPI, "one", "b25lCg==")
	before, seq := h.main(forkAPI), h.f.twin.Status().Seq
	synced := h.sync()
	if synced["merge_type"] != "fast-forward" || synced["base_branch"] != "frank:main" || synced["message"] != "Successfully fetched and fast-forwarded from upstream frank:main" {
		t.Errorf("synced: %v", synced)
	}
	h.told(seq, before)

	// Locked: only a rule that allows fork syncing lets it through.
	h.write(world.Frank, dotfilesAPI, "two", "dHdvCg==")
	h.lock(false)
	h.refused("a lock", http.StatusNotImplemented, "syncing a branch its rule refuses")
	h.lock(true)
	h.sync()
	h.rest(world.Owner, http.MethodDelete, forkAPI+"/branches/main/protection", "")

	// Who may, and what there is to sync.
	if r := h.ask(world.Carol, forkAPI, "main"); r.status < http.StatusBadRequest {
		t.Errorf("someone with no write: %d %s", r.status, r.body)
	}
	if r := h.ask(world.Owner, forkAPI, "no-such"); r.status != http.StatusUnprocessableEntity {
		t.Errorf("a branch the upstream hasn't got: %d %s", r.status, r.body)
	}
	if r := h.ask(world.Frank, dotfilesAPI, "main"); r.status != http.StatusUnprocessableEntity {
		t.Errorf("no fork: %d %s", r.status, r.body)
	}

	// Both moved: GitHub makes a merge commit whose message isn't documented.
	h.write(world.Frank, dotfilesAPI, "three", "dGhyZWUK")
	h.write(world.Owner, forkAPI, "ours", "b3Vycwo=")
	h.refused("both moved", http.StatusNotImplemented, "other than a fast-forward")
	h.write(world.Owner, forkAPI, "clash", "b3Vycwo=")
	h.write(world.Frank, dotfilesAPI, "clash", "dGhlaXJzCg==")
	h.refused("a conflict", http.StatusConflict, "merge conflict")
}

const forkAPI, dotfilesAPI = "/repos/acme/dotfiles", "/repos/frank/dotfiles"

// forkSync is acme's fork of frank/dotfiles, with a webhook told of pushes.
type forkSync struct{ *pullHooks }

func newForkSync(t *testing.T) forkSync {
	t.Helper()
	h := forkSync{newPullHooks(t, world.ReviewerHookURL)}
	h.f.tell(eventlog.By("owen", orgdomain.RepoForked{Source: "frank/dotfiles", Owner: "acme", Name: "dotfiles"}))
	h.rest(world.Owner, http.MethodPost, forkAPI+"/hooks", `{"config":{"url":"http://127.0.0.1:9/fork","content_type":"json"},"events":["push"]}`)
	return h
}

func (h forkSync) write(login, repo, path, content string) {
	h.t.Helper()
	h.rest(login, http.MethodPut, repo+"/contents/"+path, fmt.Sprintf(`{"message":"Add %s","content":%q}`, path, content))
}

// main is the commit a repository's main is at.
func (h forkSync) main(repo string) any {
	h.t.Helper()
	return asObject(h.rest(world.Owner, http.MethodGet, repo+"/git/ref/heads/main", "")["object"])["sha"]
}

func (h forkSync) ask(login, repo, branch string) reply {
	h.t.Helper()
	return h.f.do(http.MethodPost, repo+"/merge-upstream", world.Token(login), fmt.Sprintf(`{"branch":%q}`, branch))
}

// sync is a sync that goes through, which leaves the fork at its upstream's commit.
func (h forkSync) sync() map[string]any {
	h.t.Helper()
	var out map[string]any
	readerDecode(h.t, h.ask(world.Owner, forkAPI, "main"), http.StatusOK, &out)
	if got, want := h.main(forkAPI), h.main(dotfilesAPI); got != want {
		h.t.Errorf("synced, the fork is at %v, its upstream at %v", got, want)
	}
	return out
}

// refused is a sync refused, which appends nothing.
func (h forkSync) refused(step string, status int, words string) {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	if r := h.ask(world.Owner, forkAPI, "main"); r.status != status || !strings.Contains(r.body, words) {
		h.t.Errorf("%s: %d %s, want %d %q", step, r.status, r.body, status, words)
	}
	if h.f.twin.Status().Seq != seq {
		h.t.Errorf("%s: the refusal appended an event", step)
	}
}

func (h forkSync) lock(syncing bool) {
	h.t.Helper()
	h.rest(world.Owner, http.MethodPut, forkAPI+"/branches/main/protection", fmt.Sprintf(`{"required_status_checks":null,"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null,"lock_branch":true,"allow_fork_syncing":%t}`, syncing))
}

// told checks the one push since seq, from before, in the webhook and the feed.
func (h forkSync) told(seq int64, before any) {
	h.t.Helper()
	pushes := slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool { return d.Event != "push" })
	if len(pushes) != 1 {
		h.t.Fatalf("%d pushes told of, want 1", len(pushes))
	}
	if body := decodeBody(h.t, pushes[0]); body["ref"] != "refs/heads/main" || body["before"] != before || body["after"] != h.main(forkAPI) || body["forced"] != false {
		h.t.Errorf("the push: %v %v to %v, forced %v", body["ref"], body["before"], body["after"], body["forced"])
	}
	var feed []map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, forkAPI+"/events", world.Token(world.Owner), ""), http.StatusOK, &feed)
	if len(feed) == 0 || feed[0]["type"] != "PushEvent" || asObject(feed[0]["payload"])["head"] != h.main(forkAPI) || asObject(feed[0]["payload"])["before"] != before {
		h.t.Errorf("the events feed: %v", feed)
	}
}

// TestConsumerSeesWhoCommitted is an ordinary client workflow over the real HTTP
// server (not a fidelity recording): a changelog tool asks who committed a merge
// made over the API, and gets GitHub's web-flow account over both APIs
// (https://docs.github.com/en/rest/commits/commits#get-a-commit), as it can filter
// the list by it. REST's account is captured (new-repos 019), GraphQL's believed
// from its schema; the rest of the account is refused by name, never made up.
func TestConsumerSeesWhoCommitted(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	c.token = world.Token(world.Frank)
	const dotfiles = "/repos/frank/dotfiles"
	main := asObject(c.object(c.do(http.MethodGet, dotfiles+"/git/ref/heads/main", ""), http.StatusOK)["object"])["sha"]
	c.object(c.do(http.MethodPost, dotfiles+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/side","sha":%q}`, main)), http.StatusCreated)
	c.object(c.do(http.MethodPut, dotfiles+"/contents/SIDE.md", `{"message":"By frank himself","content":"c2lkZQo=","branch":"side"}`), http.StatusCreated)
	sha := fmt.Sprint(c.object(c.do(http.MethodPost, dotfiles+"/merges", `{"base":"main","head":"side"}`), http.StatusCreated)["sha"])
	by := asObject(c.object(c.do(http.MethodGet, dotfiles+"/commits/"+sha, ""), http.StatusOK)["committer"])
	if by["login"] != "web-flow" || fmt.Sprintf("%.0f", by["id"]) != "19864447" || by["type"] != "User" || by["node_id"] != "MDQ6VXNlcjE5ODY0NDQ3" {
		t.Errorf("REST's committer: %v", by)
	}
	if l := c.list(c.do(http.MethodGet, dotfiles+"/commits?committer=web-flow&per_page=1", "")); len(l) != 1 || l[0]["sha"] != sha {
		t.Errorf("the commits web-flow made: %v", l)
	}
	var data struct {
		Repository struct {
			Object struct {
				Committer struct {
					User struct {
						ID, Login, URL string
						DatabaseID     int64
					}
				}
			}
		}
		User struct{ Login string }
	}
	commit := func(fields string) string {
		return fmt.Sprintf(`{ repository(owner: "frank", name: "dotfiles") { object(oid: %q) { ... on Commit { committer { user { %s } } } } } user(login: "web-flow") { login } }`, sha, fields)
	}
	c.graphql(commit("id login databaseId url"), &data)
	if u := data.Repository.Object.Committer.User; u.ID != by["node_id"] || u.Login != "web-flow" || u.DatabaseID != 19864447 || u.URL != by["html_url"] || data.User.Login != "web-flow" {
		t.Errorf("GraphQL's committer: %+v", data)
	}
	if _, errs := c.graphqlVars(commit("createdAt"), nil); len(errs) != 1 || !strings.Contains(errs[0], "User.createdAt of GitHub's web-flow account") {
		t.Errorf("its profile: %q", errs)
	}
	for _, path := range []string{"/users/web-flow", "/users/web-flow/repos", "/user/19864447"} {
		c.object(c.do(http.MethodGet, path, ""), http.StatusNotImplemented)
	}
}

// TestConsumerReadsInvitationInItsZone is an ordinary client workflow over the
// real HTTP server (not a fidelity recording): two owners read one pending
// invitation (https://docs.github.com/en/rest/orgs/members#list-pending-organization-invitations),
// and each has its time in their own zone, the same instant. The format is
// captured (org-users 001); whose zone it is, and UTC for an account with none, is
// believed.
func TestConsumerReadsInvitationInItsZone(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	h.f.tell(eventlog.By("zed", orgdomain.UserCreated{Login: "zed", TimeZone: "America/New_York"}))
	h.f.tell(eventlog.By("zed", orgdomain.TokenIssued{Token: "zed-token", Login: "zed", Scopes: []string{"admin:org"}}))
	h.f.tell(eventlog.By("owen", orgdomain.MemberInvited{Org: "acme", Invitee: "zed", Role: orgdomain.RoleAdmin}))
	h.f.tell(eventlog.By("zed", orgdomain.InvitationAccepted{Org: "acme", Invitee: "zed"}))
	read := func(token string) string {
		t.Helper()
		var list []map[string]any
		readerDecode(t, h.f.do(http.MethodGet, "/orgs/acme/invitations", token, ""), http.StatusOK, &list)
		return fmt.Sprint(list[0]["created_at"])
	}
	if got, want := [2]string{read(world.Token(world.Owner)), read("zed-token")}, [2]string{"2025-04-07T10:00:11.000Z", "2025-04-07T06:00:11.000-04:00"}; got != want {
		t.Errorf("created_at: %q, want %q", got, want)
	}
}

// TestConsumerLosesStarsGoingPrivate is an ordinary client workflow over the real
// HTTP server (not a fidelity recording): a dashboard counts a repository's stars
// over both APIs before and after its owner makes it private, which erases them
// (https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/managing-repository-settings/setting-repository-visibility,
// from memory, believed).
func TestConsumerLosesStarsGoingPrivate(t *testing.T) {
	t.Parallel()
	c := newLifecycleClient(t)
	c.token = world.Token(world.Frank)
	stars := func(step string, want int) {
		t.Helper()
		var data struct {
			Repository struct {
				StargazerCount   int
				ViewerHasStarred bool
				Watchers         struct{ TotalCount int }
			}
		}
		c.graphql(`{ repository(owner: "frank", name: "dotfiles") { stargazerCount viewerHasStarred watchers { totalCount } } }`, &data)
		rest := c.object(c.do(http.MethodGet, "/repos/frank/dotfiles", ""), http.StatusOK)
		if r := data.Repository; r.StargazerCount != want || r.ViewerHasStarred != (want > 0) || rest["stargazers_count"] != float64(want) || rest["subscribers_count"] != float64(r.Watchers.TotalCount) {
			t.Errorf("%s: GraphQL has %+v, REST %v stars and %v watchers; want %d stars", step, r, rest["stargazers_count"], rest["subscribers_count"], want)
		}
	}
	c.do(http.MethodPut, "/user/starred/frank/dotfiles", "")
	stars("starred", 3) // with alice's and erin's
	c.object(c.do(http.MethodPatch, "/repos/frank/dotfiles", `{"visibility":"private"}`), http.StatusOK)
	stars("private", 0)
	c.object(c.do(http.MethodPatch, "/repos/frank/dotfiles", `{"visibility":"public"}`), http.StatusOK)
	stars("public again", 0)
}
