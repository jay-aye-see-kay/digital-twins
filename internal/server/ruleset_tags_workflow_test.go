package server

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerKeepsReleaseTags is a repository whose version tags are a release
// user's alone, by a ruleset about tags: nobody else makes one, moves one or deletes
// one, an admin included, by git push or over either API, though a branch of the
// name and another tag are anyone's. The release user's push is taken and told. A
// reader finds the rules on the tag, and with the ruleset off a tag is made.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/creating-rulesets-for-a-repository#creating-a-branch-or-tag-ruleset.
// Believed: no recording has a ruleset. The words are from other people's reports
// (docs/rulesets.md#the-words).
func TestConsumerKeepsReleaseTags(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	gittest.Require(t)
	alice, tw := newLifecycleTwin(t, WithGitDir(t.TempDir()))
	as := func(login string) lifecycleClient { c := alice; c.token = world.Token(login); return c }
	owner, bob := as(world.Owner), as(world.Bob)
	set := fmt.Sprintf("%s/rulesets/%.0f", doorsRepo, owner.object(owner.do(http.MethodPost, doorsRepo+"/rulesets", fmt.Sprintf(
		`{"name":"versions","target":"tag","enforcement":"active","conditions":{"ref_name":{"include":["refs/tags/v*"],"exclude":[]}},"bypass_actors":[%s],"rules":[{"type":"deletion"},{"type":"creation"},{"type":"update"}]}`,
		bypassActor("User", userID(alice), "always"))), http.StatusCreated)["id"])

	dir := t.TempDir()
	env := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Alice", "GIT_AUTHOR_EMAIL=alice@example.com", "GIT_AUTHOR_DATE=2026-12-01T02:00:00Z",
		"GIT_COMMITTER_NAME=Alice", "GIT_COMMITTER_EMAIL=alice@example.com", "GIT_COMMITTER_DATE=2026-12-01T02:00:00Z",
	}
	remote := func(c lifecycleClient) string {
		return strings.Replace(alice.srv.URL, "://", "://x-access-token:"+c.token+"@", 1) + "/acme/api.git"
	}
	runGitEnv(t, dir, env, "clone", "--quiet", "--branch", "main", remote(bob), ".")
	tip := runGitEnv(t, dir, env, "rev-parse", "HEAD")
	runGitEnv(t, dir, env, "tag", "--annotate", "--message", "One", "v1.0")
	const update = "Cannot update this protected ref."
	refused := func(c lifecycleClient, words, change string, args ...string) {
		t.Helper()
		want := "remote: error: GH013: Repository rule violations found for refs/tags/v1.0.\n" +
			"remote: Review all repository rules at https://github.com/acme/api/rules?ref=refs%2Ftags%2Fv1.0\n" +
			"remote:\n" + "remote: - " + words + "\n" +
			"! [remote rejected] " + change + " (push declined due to repository rule violations)"
		twintest.WantNothingAppended(t, tw, func() {
			if got := refusedPush(t, dir, env, append([]string{remote(c)}, args...)...); got != want {
				t.Errorf("git push %v says\n%s\nwant\n%s", args, got, want)
			}
		})
	}
	refused(bob, cannotCreate, "v1.0 -> v1.0", "v1.0")
	refused(owner, cannotCreate, "v1.0 -> v1.0", "v1.0")
	if got, want := takenPush(t, dir, env, remote(alice), "v1.0"), "remote: Bypassed rule violations for refs/tags/v1.0:\n"+"remote:\n"+"remote: - "+cannotCreate; got != want {
		t.Errorf("the release push says\n%s\nwant\n%s", got, want)
	}
	refused(bob, update, "main -> v1.0", "--force", "main:refs/tags/v1.0")
	refused(bob, cannotDelete, "v1.0", ":refs/tags/v1.0")
	takenPush(t, dir, env, remote(bob), "main:refs/tags/nightly", "main:refs/heads/v1.0")

	repo := fmt.Sprint(owner.object(owner.do(http.MethodGet, doorsRepo, ""), http.StatusOK)["node_id"])
	const tag, gql = doorsRepo + "/git/refs/tags/v1.0", "UNPROCESSABLE " + violations
	id := fmt.Sprint(owner.object(owner.do(http.MethodGet, doorsRepo+"/git/ref/tags/v1.0", ""), http.StatusOK)["node_id"])
	for _, c := range []lifecycleClient{bob, owner} {
		d := &doors{owner: owner, who: c, tw: tw}
		for _, x := range []struct {
			door, want string
			try        func() string
		}{
			{"create-ref", "422 Reference update failed", func() string {
				return d.restSays(http.MethodPost, doorsRepo+"/git/refs", fmt.Sprintf(`{"ref":"refs/tags/v2.0","sha":%q}`, tip))
			}},
			{"update-ref", "422 " + violations + update, func() string { return d.restSays(http.MethodPatch, tag, fmt.Sprintf(`{"sha":%q,"force":true}`, tip)) }},
			{"delete-ref", "422 " + violations + cannotDelete, func() string { return d.restSays(http.MethodDelete, tag, "") }},
			{"createRef", gql + cannotCreate, func() string {
				return d.graph("createRef", fmt.Sprintf(`repositoryId: %q, name: "refs/tags/v2.0", oid: %q`, repo, tip))
			}},
			{"updateRef", gql + update, func() string { return d.graph("updateRef", fmt.Sprintf(`refId: %q, oid: %q, force: true`, id, tip)) }},
			{"updateRefs", gql + cannotCreate, func() string {
				return d.graph("updateRefs", fmt.Sprintf(`repositoryId: %q, refUpdates: [{name: "refs/tags/free", afterOid: %q}, {name: "refs/tags/v2.0", afterOid: %q}]`, repo, tip, tip))
			}},
			{"deleteRef", gql + cannotDelete, func() string { return d.graph("deleteRef", fmt.Sprintf(`refId: %q`, id)) }},
		} {
			twintest.WantNothingAppended(t, tw, func() {
				if got := x.try(); got != x.want {
					t.Errorf("%s: %q, want %q", x.door, got, x.want)
				}
			})
		}
	}

	if got := bob.list(bob.do(http.MethodGet, doorsRepo+"/rulesets?targets=tag", "")); len(got) != 1 || got[0]["target"] != "tag" {
		t.Errorf("the rulesets about tags: %v", got)
	}
	if got := bob.list(bob.do(http.MethodGet, doorsRepo+"/rules/branches/v1.0", "")); len(got) != 0 {
		t.Errorf("the rules of the branch v1.0: %v", got)
	}
	read := `{"query":"{ repository(owner: \"acme\", name: \"api\") { ref(qualifiedName: \"refs/tags/v1.0\") { rules(first: 5) { nodes { type repositoryRuleset { target } } } } } }"}`
	const tagged = `","repositoryRuleset":{"target":"TAG"}}`
	if got, want := bob.do(http.MethodPost, "/graphql", read).body, `"nodes":[{"type":"DELETION`+tagged+`,{"type":"CREATION`+tagged+`,{"type":"UPDATE`+tagged+`]`; !strings.Contains(got, want) {
		t.Errorf("the tag's rules: %s, want %s", got, want)
	}

	owner.object(owner.do(http.MethodPut, set, `{"enforcement":"disabled"}`), http.StatusOK)
	bob.object(bob.do(http.MethodPost, doorsRepo+"/git/refs", fmt.Sprintf(`{"ref":"refs/tags/v2.0","sha":%q}`, tip)), http.StatusCreated)
}
