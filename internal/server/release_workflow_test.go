package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReleasesByAJobsToken is a workflow's job that releases its repository with
// nothing but its GITHUB_TOKEN, as softprops/action-gh-release or `gh release create` in a
// step does: it makes the release, whose tag a clone then has, as github-actions[bot]; a
// job without `contents: write` is refused. Then a person drafts the next one, which
// nobody else sees until it is published.
//
// Documented: the operations, who may call them ("Contents" at write, push access), what a
// draft is and who sees it. Believed: a job's 403, the tag as a lightweight tag at the
// target. No recording.
// https://docs.github.com/en/rest/releases/releases
// https://docs.github.com/en/repositories/releasing-projects-on-github/managing-releases-in-a-repository
func TestConsumerReleasesByAJobsToken(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart(), WithGitDir(t.TempDir()))
	const api = "/repos/" + world.RepoAPI
	main := j.head(world.RepoAPI, "main")

	reader := j.starts(world.RepoAPI, j.run(world.Alice, world.RepoAPI, "push", main, "main", `,"permissions":{"contents":"read"}`))
	twintest.WantNothingAppended(t, j.f.twin, func() {
		j.call(reader.Token, http.MethodPost, api+"/releases", `{"tag_name":"v0.9.0"}`, http.StatusForbidden)
	})
	writer := j.starts(world.RepoAPI, j.run(world.Alice, world.RepoAPI, "push", main, "main", `,"permissions":{"contents":"write"}`))
	made := j.call(writer.Token, http.MethodPost, api+"/releases", `{"tag_name":"v1.0.0","name":"v1.0.0","body":"The first."}`, http.StatusCreated)
	if by, _ := made["author"].(map[string]any); by["login"] != actionsBot || made["draft"] != false || made["tag_name"] != "v1.0.0" || made["target_commitish"] != "main" {
		t.Errorf("the job's release: %v", made)
	}
	dir := t.TempDir()
	remote := strings.Replace(j.f.srv.URL, "://", "://x-access-token:"+reader.Token+"@", 1) + "/" + world.RepoAPI + ".git"
	if tag := runGit(t, dir, "ls-remote", remote, "refs/tags/v1.0.0"); !strings.HasPrefix(tag, main) {
		t.Errorf("the tag in a clone: %q, want it at %s", tag, main)
	}
	if latest := j.call("", http.MethodGet, api+"/releases/latest", "", http.StatusOK); latest["id"] != made["id"] {
		t.Errorf("the latest: %v", latest)
	}

	// The next one is drafted, and published once it is ready.
	draft := j.call(world.Token(world.Alice), http.MethodPost, api+"/releases", `{"tag_name":"v1.1.0","draft":true}`, http.StatusCreated)
	one := fmt.Sprintf("%s/releases/%.0f", api, draft["id"])
	j.call("", http.MethodGet, one, "", http.StatusNotFound)
	j.call(reader.Token, http.MethodGet, one, "", http.StatusNotFound)
	j.call(writer.Token, http.MethodGet, one, "", http.StatusOK)
	if tag := runGit(t, dir, "ls-remote", remote, "refs/tags/v1.1.0"); tag != "" {
		t.Errorf("a draft's tag: %q", tag)
	}
	published := j.call(writer.Token, http.MethodPatch, one, `{"draft":false}`, http.StatusOK)
	if by, _ := published["author"].(map[string]any); by["login"] != world.Alice || published["draft"] != false {
		t.Errorf("published: %v", published)
	}
	if tag := runGit(t, dir, "ls-remote", remote, "refs/tags/v1.1.0"); !strings.HasPrefix(tag, main) {
		t.Errorf("the published draft's tag: %q", tag)
	}
	if latest := j.call("", http.MethodGet, api+"/releases/latest", "", http.StatusOK); latest["id"] != draft["id"] {
		t.Errorf("the latest: %v", latest)
	}
	// Once its job is over a token releases nothing.
	j.report(world.RepoAPI, writer.Job, `"status":"completed","conclusion":"success"`)
	j.call(writer.Token, http.MethodDelete, one, "", http.StatusUnauthorized)
}
