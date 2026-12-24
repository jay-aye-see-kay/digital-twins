package server

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const signedRule = `{"type":"required_signatures"}`

// TestConsumerRequiresSignedCommits is a repository that takes only signed commits
// on main and its release branches, by a ruleset that lets a release user past. A
// bot reads the rule over both APIs. Its pull request of a file written over the
// contents API is blocked, whatever the method, since that commit isn't signed; one
// of createCommitOnBranch's, which GitHub signs, merges. A push of a local commit is
// refused, to main and to a new release branch, which can still start at what main
// has, and the release user's is taken and told what it bypassed.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets#require-signed-commits.
// Believed: no recording has a ruleset, and the words are a guess
// (docs/rulesets.md#the-words).
func TestConsumerRequiresSignedCommits(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	gittest.Require(t)
	alice := newGitClient(t)
	as := func(login string) lifecycleClient { c := alice; c.token = world.Token(login); return c }
	owner, bob := as(world.Owner), as(world.Bob)
	owner.do(http.MethodDelete, apiProtection, "")
	set := setRuleset(owner, "signed", signedRule)
	owner.object(owner.do(http.MethodPut, set, `{"conditions":{"ref_name":{"include":["refs/heads/main","refs/heads/stable/*"],"exclude":[]}}}`), http.StatusOK)
	letPast(owner, set, bypassActor("User", userID(alice), "always"))

	if rules := bob.list(bob.do(http.MethodGet, doorsRepo+"/rules/branches/main", "")); len(rules) != 1 || rules[0]["type"] != "required_signatures" || rules[0]["parameters"] != nil {
		t.Errorf("main's rules: %v", rules)
	}
	read := `{"query":"{ repository(owner: \"acme\", name: \"api\") { ref(qualifiedName: \"refs/heads/main\") { rules(first: 5) { nodes { type parameters { __typename } } } } } }"}`
	if got := bob.do(http.MethodPost, "/graphql", read).body; !strings.Contains(got, `"nodes":[{"type":"REQUIRED_SIGNATURES","parameters":null}]`) {
		t.Errorf("main's rules over GraphQL: %s", got)
	}
	versions := owner.list(owner.do(http.MethodGet, set+"/history", ""))
	if state := owner.do(http.MethodGet, fmt.Sprintf("%s/history/%.0f", set, versions[0]["version_id"]), "").body; len(versions) != 3 || !strings.Contains(state, `"rules":[`+signedRule+`]`) {
		t.Errorf("of %d versions, the last: %s", len(versions), state)
	}

	open := func(head string) (id, pull string) {
		t.Helper()
		made := bob.object(bob.do(http.MethodPost, doorsRepo+"/pulls", fmt.Sprintf(`{"title":"Change","head":%q,"base":"main"}`, head)), http.StatusCreated)
		return fmt.Sprint(made["node_id"]), linkPath(bob, made)
	}
	newHead(bob, "by-hand")
	id, pull := open("by-hand")
	wantMergeState(bob, pull, "BLOCKED", "")
	for _, c := range []lifecycleClient{bob, owner} { // an admin isn't past it
		for _, method := range []string{"merge", "squash", "rebase"} {
			if got := c.object(c.do(http.MethodPut, pull+"/merge", fmt.Sprintf(`{"merge_method":%q}`, method)), http.StatusMethodNotAllowed)["message"]; got != violations+notSigned {
				t.Errorf("a %s of an unsigned commit: %v", method, got)
			}
		}
	}
	if got := graphqlMerge(bob, id); got != violations+notSigned {
		t.Errorf("over GraphQL: %q", got)
	}
	if got, want := restMerge(bob, pull+"/merge-async"), theirAsync+"Repository rule violations found "+notSigned+")"; got != want {
		t.Errorf("merge-async: %q, want %q", got, want)
	}

	d := &doors{owner: bob, who: bob}
	bob.object(bob.do(http.MethodPost, doorsRepo+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/by-github","sha":%q}`, d.tip("main"))), http.StatusCreated)
	if got := d.graph("createCommitOnBranch", fmt.Sprintf(`branch: {repositoryNameWithOwner: "acme/api", branchName: "by-github"}, expectedHeadOid: %q, message: {headline: "Commit"}, fileChanges: {additions: [{path: "bot.txt", contents: "aGkK"}]}`, d.tip("by-github"))); got != "" {
		t.Fatalf("createCommitOnBranch: %q", got)
	}
	_, pull = open("by-github")
	wantMergeState(bob, pull, "CLEAN", "")
	bob.object(bob.do(http.MethodPut, pull+"/merge", `{"merge_method":"squash"}`), http.StatusOK)

	dir := t.TempDir()
	env := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Bob", "GIT_AUTHOR_EMAIL=bob@example.com", "GIT_AUTHOR_DATE=2026-12-01T02:00:00Z",
		"GIT_COMMITTER_NAME=Bob", "GIT_COMMITTER_EMAIL=bob@example.com", "GIT_COMMITTER_DATE=2026-12-01T02:00:00Z",
	}
	remote := func(c lifecycleClient) string {
		return strings.Replace(alice.srv.URL, "://", "://x-access-token:"+c.token+"@", 1) + "/acme/api.git"
	}
	runGitEnv(t, dir, env, "clone", "--quiet", "--branch", "main", remote(bob), ".")
	runGitEnv(t, dir, env, "push", "--quiet", remote(bob), "main:stable/1.0")
	runGitEnv(t, dir, env, "commit", "--quiet", "--allow-empty", "--message", "Release")
	const line = "remote:\n" + "remote: - " + notSigned // in two, or the dupword linter "fixes" it
	for branch, escaped := range map[string]string{"main": "main", "stable/1.1": "stable%2F1.1"} {
		want := "remote: error: GH013: Repository rule violations found for refs/heads/" + branch + ".\n" +
			"remote: Review all repository rules at https://github.com/acme/api/rules?ref=refs%2Fheads%2F" + escaped + "\n" + line + "\n" +
			"! [remote rejected] main -> " + branch + " (push declined due to repository rule violations)"
		if got := refusedPush(t, dir, env, remote(bob), "main:"+branch); got != want {
			t.Errorf("a push to %s says\n%s\nwant\n%s", branch, got, want)
		}
	}
	if got, want := takenPush(t, dir, env, remote(alice), "main:stable/1.1"), "remote: Bypassed rule violations for refs/heads/stable/1.1:\n"+line; got != want {
		t.Errorf("a bypassing push says\n%s\nwant\n%s", got, want)
	}
}

// TestDoorsUnderASignedRuleset: every way to change a branch over the APIs where a
// ruleset asks for signed commits, for a writer and an admin alike, and beside a
// protection rule that asks too, and what the pull request's fields foretell.
func TestDoorsUnderASignedRuleset(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, login string
		beside      bool
	}{{"a writer", world.Alice, false}, {"an admin", world.Owner, false}, {"protection too", world.Alice, true}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d := openDoors(t, c.login)
			d.behind()
			ruleset(t, d.tw, world.RepoAPI, "keep", "refs/heads/steady", `{"signatures":true}`)
			path := fmt.Sprintf("%s/rulesets/%.0f", doorsRepo, d.owner.list(d.owner.do(http.MethodGet, doorsRepo+"/rulesets", ""))[0]["id"])
			set := func(enforcement string) {
				t.Helper()
				d.owner.object(d.owner.do(http.MethodPut, path, fmt.Sprintf(`{"enforcement":%q}`, enforcement)), http.StatusOK)
				switch {
				case !c.beside:
				case enforcement == "active":
					settingOn(d.owner, "steady", "signatures", true)
				default:
					d.owner.do(http.MethodDelete, doorsRepo+"/branches/steady/protection", "")
				}
			}
			set("active")
			for field, want := range map[string]string{"viewerCanEditFiles": "true", "viewerCanUpdateBranch": "?"} {
				if got := d.says(field); got != want {
					t.Errorf("%s: %s, want %s", field, got, want)
				}
			}
			tried := 0
			for _, door := range updates(d) {
				if strings.HasSuffix(door.name, "forced") {
					continue // which brings no commit
				}
				set("disabled") // to set up
				write := door.try()
				set("active")
				want := violations + notSigned
				switch door.name {
				case "a file created", "a file updated", "a file deleted":
					want = "409 " + want
				case "merges", "update-branch", "updatePullRequestBranch":
					want = "its rule refuses (" + notSigned + ")"
				case "update-ref":
					want = "422 " + want
				case "createCommitOnBranch": // which GitHub signs
					want = ""
				default:
					want = "UNPROCESSABLE " + want
				}
				d.held(door.name, want, write)
				tried++
			}
			if tried != 11 {
				t.Errorf("%d doors", tried)
			}
		})
	}
}

// TestNewBranchUnderSignedCommits: a ruleset that asks for signed commits holds the
// making of a branch at a commit no branch had before the write, by each way to make
// one, and none at one that some other branch has. A revert's commit is GitHub's.
func TestNewBranchUnderSignedCommits(t *testing.T) {
	t.Parallel()
	d := openDoors(t, world.Owner)
	d.owner.do(http.MethodDelete, apiProtection, "")
	repo := fmt.Sprint(d.owner.object(d.owner.do(http.MethodGet, doorsRepo, ""), http.StatusOK)["node_id"])
	newHead(d.owner, "done")
	done := d.owner.object(d.owner.do(http.MethodPost, doorsRepo+"/pulls", `{"title":"Done","head":"done","base":"main"}`), http.StatusCreated)
	d.owner.object(d.owner.do(http.MethodPut, linkPath(d.owner, done)+"/merge", `{}`), http.StatusOK)
	ruleset(t, d.tw, world.RepoAPI, "cut", "refs/heads/cut/*", `{"signatures":true}`)
	ruleset(t, d.tw, world.RepoAPI, "reverts", "refs/heads/revert-*", `{"signatures":true}`)
	tip := d.tip("steady")
	tree := asObject(d.owner.object(d.owner.do(http.MethodGet, doorsRepo+"/git/commits/"+tip, ""), http.StatusOK)["tree"])["sha"]
	loose := fmt.Sprint(d.owner.object(d.owner.do(http.MethodPost, doorsRepo+"/git/commits", fmt.Sprintf(`{"message":"Loose","tree":%q,"parents":[%q]}`, tree, tip)), http.StatusCreated)["sha"])
	rest := func(name, sha string) func() string {
		return func() string {
			return d.restSays(http.MethodPost, doorsRepo+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, name, sha))
		}
	}
	graph := func(name, sha string) func() string {
		return func() string {
			return d.graph("createRef", fmt.Sprintf(`repositoryId: %q, name: "refs/heads/%s", oid: %q`, repo, name, sha))
		}
	}
	const gql = "UNPROCESSABLE " + violations + notSigned
	d.held("create-ref", "422 Reference update failed", rest("cut/1", loose))
	d.held("createRef", gql, graph("cut/1", loose))
	d.held("updateRefs, with another branch at it", gql, func() string {
		return d.graph("updateRefs", fmt.Sprintf(`repositoryId: %q, refUpdates: [{name: "refs/heads/free", afterOid: %q}, {name: "refs/heads/cut/1", afterOid: %q}]`, repo, loose, loose))
	})
	for _, c := range []struct {
		door string
		do   func() string
	}{
		{"create-ref, at another's tip", rest("cut/1", tip)},
		{"createRef, at another's tip", graph("cut/2", tip)},
		{"another branch", rest("free", loose)},
		{"create-ref, now that it has it", rest("cut/3", loose)},
		{"revertPullRequest", func() string {
			return d.graph("revertPullRequest", fmt.Sprintf(`pullRequestId: %q`, done["node_id"]))
		}},
	} {
		if got := c.do(); got != "" {
			t.Errorf("%s: %q, want it made", c.door, got)
		}
	}
}
