package server

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Who may push to a branch, and make one (card 175,
// docs/domain-branch-protection.md#who-gets-past). Believed: no capture has a
// rule that says.

const mayNotPush = "You're not authorized to push to this branch."

// TestConsumerReleaseBranchesAreRestricted follows a repository whose releases
// only its release App cuts: one wildcard, made over GraphQL, lets nobody else
// make a release branch or push to one. The App does both with git; a writer's
// push, branch, commit and merge are refused. Then the owner gives one release
// a rule of its own and edits who is on its list over REST, and lets a second
// person cut releases over GraphQL, and each push follows.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#restrict-who-can-push-to-matching-branches.
// Offline: the words are a third party's report of a push, the rest documented
// or believed.
func TestConsumerReleaseBranchesAreRestricted(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	gittest.Require(t)
	f, apps := newMarkerWriters(t, WithGitDir(t.TempDir()))
	const repo = "/repos/" + world.RepoShop
	const branch, own = "releases/1.0", repo + "/branches/releases%2F1.0/protection"
	owner := world.Token(world.Owner)
	tokens := map[string]string{"alice": world.Token(world.Alice), "bob": world.Token(world.Bob), "the App": apps.Token(world.Mender, world.Org, apptest.Ask{}).Token}
	send := func(token, method, path, body string, status int) map[string]any {
		t.Helper()
		r := f.do(method, path, token, body)
		if r.status != status {
			t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, status)
		}
		if !strings.HasPrefix(r.body, "{") {
			return nil
		}
		var out map[string]any
		readerDecode(t, r, status, &out)
		return out
	}
	graph := func(query string) map[string]any {
		t.Helper()
		out := send(owner, http.MethodPost, "/graphql", fmt.Sprintf(`{"query":%q}`, query), http.StatusOK)
		if out["errors"] != nil {
			t.Fatalf("%s: %v", query, out["errors"])
		}
		return asObject(out["data"])
	}

	// The rule: the App alone, admins aside.
	app := send(owner, http.MethodGet, "/apps/"+world.Mender, "", http.StatusOK)["node_id"]
	ids := graph(`{ repository(owner: "acme", name: "shop") { id } user(login: "bob") { id } }`)
	made := graph(fmt.Sprintf(`mutation { createBranchProtectionRule(input: {repositoryId: %q, pattern: "releases/*", restrictsPushes: true, blocksCreations: true, pushActorIds: [%q]}) {
		branchProtectionRule { id blocksCreations pushAllowances(first: 5) { nodes { actor { ... on App { slug } } } } } } }`, asObject(ids["repository"])["id"], app))
	rule := asObject(asObject(made["createBranchProtectionRule"])["branchProtectionRule"])
	if rule["blocksCreations"] != true || !strings.Contains(fmt.Sprint(rule["pushAllowances"]), "slug:"+world.Mender) {
		t.Errorf("the rule: %v", rule)
	}

	dir := t.TempDir()
	env := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Release", "GIT_AUTHOR_EMAIL=release@example.com", "GIT_AUTHOR_DATE=2026-12-01T02:00:00Z",
		"GIT_COMMITTER_NAME=Release", "GIT_COMMITTER_EMAIL=release@example.com", "GIT_COMMITTER_DATE=2026-12-01T02:00:00Z",
	}
	git := func(args ...string) string { t.Helper(); return runGitEnv(t, dir, env, args...) }
	remote := func(who string) string {
		return strings.Replace(f.srv.URL, "://", "://x-access-token:"+tokens[who]+"@", 1) + "/" + world.RepoShop + ".git"
	}
	git("clone", "--quiet", "--branch", "main", remote("alice"), ".")
	commit := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", name)
		git("commit", "--quiet", "--message", "Add "+name)
	}
	at := func(branch string) string {
		t.Helper()
		sha, _, _ := strings.Cut(git("ls-remote", "origin", "refs/heads/"+branch), "\t")
		return sha
	}
	pushes := func(who, to string) {
		t.Helper()
		git("push", "--quiet", remote(who), "main:refs/heads/"+to)
		if head := git("rev-parse", "HEAD"); at(to) != head {
			t.Errorf("%s pushed %s, which is at %s, want %s", who, to, at(to), head)
		}
	}
	refused := func(who, to string) {
		t.Helper()
		want := fmt.Sprintf("remote: error: GH006: Protected branch update failed for refs/heads/%s.\nremote: error: %s\n! [remote rejected] main -> %s (protected branch hook declined)", to, mayNotPush, to)
		twintest.WantNothingAppended(t, f.twin, func() {
			if got := refusedPush(t, dir, env, remote(who), "main:refs/heads/"+to); got != want {
				t.Errorf("%s's push of %s says\n%s\nwant\n%s", who, to, got, want)
			}
		})
	}

	// Only the App cuts a release.
	refused("alice", branch)
	head := git("rev-parse", "HEAD")
	if said := send(tokens["alice"], http.MethodPost, repo+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, branch, head), http.StatusNotImplemented)["message"]; !strings.Contains(fmt.Sprint(said), mayNotPush) {
		t.Errorf("alice's branch over REST: %v", said)
	}
	pushes("the App", branch)

	// Only the App adds to it: not a writer's push, commit or merge.
	commit("CHANGES")
	refused("alice", branch)
	write := fmt.Sprintf(`{"message":"Add NOTES","content":"bm90ZXMK","branch":%q}`, branch)
	if said := send(tokens["alice"], http.MethodPut, repo+"/contents/NOTES", write, http.StatusConflict)["message"]; said != "Could not create file: "+mayNotPush {
		t.Errorf("alice's commit: %v", said)
	}
	pushes("alice", "changes")
	pull := send(tokens["alice"], http.MethodPost, repo+"/pulls", fmt.Sprintf(`{"title":"Changes","head":"changes","base":%q}`, branch), http.StatusCreated)
	merge := fmt.Sprintf("%s/pulls/%v/merge", repo, pull["number"])
	if said := send(tokens["alice"], http.MethodPut, merge, `{}`, http.StatusMethodNotAllowed)["message"]; said != mayNotPush {
		t.Errorf("alice's merge: %v", said)
	}
	pushes("the App", branch)

	// This release gets its own rule, whose list the owner edits.
	send(owner, http.MethodPut, own, `{"required_status_checks":null,"enforce_admins":null,"required_pull_request_reviews":null,"restrictions":{"users":[],"teams":[],"apps":["mender"]},"block_creations":true}`, http.StatusOK)
	people := func(method, body string, want ...string) {
		t.Helper()
		for _, r := range []reply{f.do(method, own+"/restrictions/users", owner, body), f.do(http.MethodGet, own+"/restrictions/users", owner, "")} {
			var list []map[string]any
			readerDecode(t, r, http.StatusOK, &list)
			got := make([]string, 0, len(list))
			for _, u := range list {
				got = append(got, fmt.Sprint(u["login"]))
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s %s: %q may push, want %q", method, body, got, want)
			}
		}
	}
	commit("FIXES")
	refused("alice", branch)
	people(http.MethodPost, `["alice"]`, "alice")
	pushes("alice", branch)
	people(http.MethodPut, `{"users":["bob"]}`, "bob")
	commit("MORE")
	refused("alice", branch)
	pushes("bob", branch)
	people(http.MethodDelete, `["bob"]`)
	commit("LAST")
	refused("bob", branch)
	pushes("the App", branch)

	// The other releases are still the App's, until bob is let in.
	refused("bob", "releases/2.0")
	graph(fmt.Sprintf(`mutation { updateBranchProtectionRule(input: {branchProtectionRuleId: %q, pushActorIds: [%q, %q]}) { clientMutationId } }`, rule["id"], app, asObject(ids["user"])["id"]))
	refused("alice", "releases/2.0")
	pushes("bob", "releases/2.0")
}

// restrict lets only bob push to a branch of acme/api, or make it, admins aside.
func restrict(owner lifecycleClient, branch string) {
	owner.t.Helper()
	owner.object(owner.do(http.MethodPut, doorsRepo+"/branches/"+branch+"/protection",
		`{"required_status_checks":null,"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":{"users":["bob"],"teams":[],"apps":[]},"block_creations":true}`), http.StatusOK)
}

// TestDoorsUnderARestriction: every way to change a branch over the APIs, for a
// writer the rule doesn't name, one it does, and an admin it includes, whom a
// restriction never holds.
func TestDoorsUnderARestriction(t *testing.T) {
	t.Parallel()
	for login, words := range map[string][2]string{
		world.Alice: {mayNotPush, mayNotPush + " " + cannotForce},
		world.Bob:   {"", cannotForce},
		world.Owner: {"", cannotForce},
	} {
		t.Run(login, func(t *testing.T) {
			t.Parallel()
			d := openDoors(t, login)
			restrict(d.owner, "steady")
			d.behind()
			d.foretold(words[0])
			for _, door := range d.all(words[0], words[1]) {
				d.held(door.name, door.want, door.try())
			}
		})
	}
}

// TestMergesUnderARestriction: a merge into a restricted branch over both APIs
// and asynchronously, by the same three. It is no part of the pull request's
// merge state (B6).
func TestMergesUnderARestriction(t *testing.T) {
	t.Parallel()
	for login, words := range map[string]string{world.Alice: mayNotPush, world.Bob: "", world.Owner: ""} {
		t.Run(login, func(t *testing.T) {
			t.Parallel()
			client, tw := newLifecycleTwin(t)
			owner, as := client, client
			owner.token, as.token = world.Token(world.Owner), world.Token(login)
			restrict(owner, "main")
			// The merge, and what it says to someone who may not.
			for i, c := range []struct {
				merge func(id, pull string) string
				words string
			}{
				{func(_, pull string) string { return restMerge(as, pull+"/merge") }, words},
				{func(id, _ string) string { return graphqlMerge(as, id) }, words},
				{func(_, pull string) string { return restMerge(as, pull+"/merge-async") }, theirAsync + words + ")"},
			} {
				head := fmt.Sprintf("change-%d", i)
				newHead(owner, head)
				made := client.object(client.do(http.MethodPost, doorsRepo+"/pulls", fmt.Sprintf(`{"title":"Change","head":%q,"base":"main"}`, head)), http.StatusCreated)
				wantMergeState(as, linkPath(client, made), "CLEAN", "")
				var got string
				do := func() { got = c.merge(fmt.Sprint(made["node_id"]), linkPath(client, made)) }
				if words == "" {
					if do(); got != "" {
						t.Errorf("merge %d: %q", i, got)
					}
					continue
				}
				if twintest.WantNothingAppended(t, tw, do); got != c.words {
					t.Errorf("merge %d: %q, want %q", i, got, c.words)
				}
			}
		})
	}
}

// TestBranchesMadeUnderARestriction: a writer's ways to make a branch the rule
// lets only bob make, over the APIs. GitHub's status isn't known, so each is
// refused by name (B15), and bob makes them.
func TestBranchesMadeUnderARestriction(t *testing.T) {
	t.Parallel()
	d := openDoors(t, world.Alice)
	repo := fmt.Sprint(d.owner.object(d.owner.do(http.MethodGet, doorsRepo, ""), http.StatusOK)["node_id"])
	d.owner.object(d.owner.do(http.MethodPut, d.pull+"/merge", `{}`), http.StatusOK)
	restrictName := func(branch string) { // it isn't there, so REST can't
		t.Helper()
		if _, line, err := d.tw.Append(strings.NewReader(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: branch, Rule: prdomain.ProtectionRule{Pushers: &prdomain.ActorList{Users: []string{"bob"}}, BlockCreations: true}}))); err != nil {
			t.Fatalf("the rule (line %d): %v", line, err)
		}
	}
	const refuses = " its rule refuses (" + mayNotPush + ")"
	for i, door := range []struct {
		name, want string
		try        func(branch string) string
	}{
		{"create-ref", "501 not implemented: GitHub's answer to making a branch" + refuses, func(b string) string {
			return d.rest(http.MethodPost, doorsRepo+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, b, d.old))
		}},
		{"rename-branch", "501 not implemented: GitHub's answer to renaming a branch to a name" + refuses, func(b string) string {
			return d.rest(http.MethodPost, doorsRepo+"/branches/steady/rename", fmt.Sprintf(`{"new_name":%q}`, b))
		}},
		{"createRef", "NOT_IMPLEMENTED not implemented: GitHub's answer to making a branch" + refuses, func(b string) string {
			return d.graph("createRef", fmt.Sprintf(`repositoryId: %q, name: "refs/heads/%s", oid: %q`, repo, b, d.old))
		}},
		{"updateRefs", "NOT_IMPLEMENTED not implemented: GitHub's answer to making a branch" + refuses, func(b string) string {
			return d.graph("updateRefs", fmt.Sprintf(`repositoryId: %q, refUpdates: [{name: "refs/heads/%s", afterOid: %q}]`, repo, b, d.old))
		}},
	} {
		branch := fmt.Sprintf("cut-%d", i)
		restrictName(branch + "*") // a rename onto a name with its own rule is refused before
		var got string
		if twintest.WantNothingAppended(t, d.tw, func() { got = door.try(branch) }); got != door.want {
			t.Errorf("%s: %q, want %q", door.name, got, door.want)
		}
		alice := d.who
		d.who.token = world.Token(world.Bob)
		if got := door.try(branch); got != "" {
			t.Errorf("%s by bob: %q", door.name, got)
		}
		d.who = alice
	}
	// A revert names its own branch.
	n := d.pull[strings.LastIndex(d.pull, "/")+1:]
	restrictName("revert-" + n + "-steady")
	revert := func() string { return d.graph("revertPullRequest", fmt.Sprintf(`pullRequestId: %q`, d.node)) }
	var got string
	if twintest.WantNothingAppended(t, d.tw, func() { got = revert() }); !strings.HasPrefix(got, "NOT_IMPLEMENTED") || !strings.Contains(got, mayNotPush) {
		t.Errorf("revertPullRequest: %q", got)
	}
	d.who.token = world.Token(world.Bob)
	if got := revert(); got != "" {
		t.Errorf("revertPullRequest by bob: %q", got)
	}
}
