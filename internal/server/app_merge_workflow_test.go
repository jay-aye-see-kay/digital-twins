package server

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// pullMerger is how a consumer merges acme/shop#1 and updates its branch, over
// one API.
type pullMerger struct {
	name    string
	api     commentAPI // how it words a refusal
	blocked string     // how it refuses what the rule holds
	merge   func(t *testing.T, f *fixture, token string) answer
	update  func(t *testing.T, f *fixture, token string) answer
}

func pullMergers() []pullMerger {
	rest := func(version string) pullMerger {
		put := func(path string, want int) func(*testing.T, *fixture, string) answer {
			return func(t *testing.T, f *fixture, token string) answer {
				t.Helper()
				return restAnswer(t, restComments(version).send(t, f, token, http.MethodPut, shopPull+path, `{}`), want)
			}
		}
		return pullMerger{"rest-" + version, restComments(version), "405", put("/merge", http.StatusOK), put("/update-branch", http.StatusAccepted)}
	}
	graph := func(field string) func(*testing.T, *fixture, string) answer {
		return func(t *testing.T, f *fixture, token string) answer {
			t.Helper()
			var out struct{ PullRequest struct{ State string } }
			return graphComments{}.send(t, f, token, field, fmt.Sprintf(`pullRequestId: %q`, issueNode(t, f, world.RepoShop, 1)), `pullRequest { state }`, &out)
		}
	}
	return []pullMerger{rest(restDefault), rest(restNext), {"graphql", graphComments{}, "UNPROCESSABLE", graph("mergePullRequest"), graph("updatePullRequestBranch")}}
}

// TestAppMergesPull is an App that lands pull requests: mender, with
// contents:write, brings alice's branch up to date, reviews it, reports the
// check main requires, and merges, on its own approval. Until then main's rule
// holds it as it does any writer. gate, which only reads contents, may do
// neither. The bot is who merged, everywhere a consumer looks, a clone
// included. Over each API, on HTTP alone. Offline and believed: no recording
// has an installation token merging.
//
// Sources: "Merge a pull request" and "Update a pull request branch",
// https://docs.github.com/en/rest/pulls/pulls?apiVersion=2022-11-28#merge-a-pull-request;
// the grants,
// https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps.
func TestAppMergesPull(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	for _, m := range pullMergers() {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			f, apps := newMarkerWriters(t, WithGitDir(t.TempDir()))
			gate, mender := apps.Token(world.Gate, world.Org, apptest.Ask{}).Token, apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
			readOnly := apps.Token(world.Mender, world.Org, apptest.Ask{Permissions: map[string]string{"contents": "read", "pull_requests": "write"}}).Token
			// Before the rule, which holds everyone to a pull request.
			f.tell(eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/shop", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Move on", Files: []prdomain.File{{Path: "NEWS.md", Content: "news\n"}}}}}))
			if r := f.do(http.MethodPut, "/repos/acme/shop/branches/main/protection", world.Token(world.Owner),
				`{"required_status_checks":{"strict":true,"contexts":["ci"]},"enforce_admins":true,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null}`); r.status != http.StatusOK {
				t.Fatalf("main's rule: %d %s", r.status, r.body)
			}

			for _, token := range []string{gate, readOnly} {
				wantRefusal(t, f, m.api, kindNoGrant, "", func() answer { return m.merge(t, f, token) })
				wantRefusal(t, f, m.api, kindNoGrant, "", func() answer { return m.update(t, f, token) })
			}
			held := func(why string) {
				t.Helper()
				var a answer
				twintest.WantNothingAppended(t, f.twin, func() { a = m.merge(t, f, mender) })
				if a.refused != m.blocked || !strings.HasPrefix(a.message, why) {
					t.Errorf("mender merges: %+v, want %s %q", a, m.blocked, why)
				}
			}
			held("At least 1 approving review is required")

			old := shopHead(t, f)
			accepted(t, f, world.Mender, mender, func(token string) (struct{}, answer) { return struct{}{}, m.update(t, f, token) })
			head := shopHead(t, f)
			if head == old {
				t.Fatal("the update left the head where it was")
			}
			accepted(t, f, world.Mender, mender, func(token string) (reviewed, answer) {
				return graphReviews{}.review(t, f, token, world.RepoShop, 1, approve, "")
			})
			held(`Required status check "ci" is expected.`)
			run := shopCheck(f, mender, head, "ci")
			held(`Required status check "ci" is in progress.`)
			if r := f.do(http.MethodPatch, fmt.Sprintf("/repos/acme/shop/check-runs/%d", run.ID), mender, `{"status":"completed","conclusion":"success"}`); r.status != http.StatusOK {
				t.Fatalf("the check: %d %s", r.status, r.body)
			}
			accepted(t, f, world.Mender, mender, func(token string) (struct{}, answer) { return struct{}{}, m.merge(t, f, token) })
			wantMergedByMender(t, f, mender, old)
		})
	}
}

// wantMergedByMender asserts acme/shop#1 was merged by mender's bot, over each
// API and in a clone made with its own token: main is the merge commit, by the
// bot, of an update that was also its own.
func wantMergedByMender(t *testing.T, f *fixture, token, first string) {
	t.Helper()
	var sha string
	for _, version := range []string{restDefault, restNext} {
		var pull struct {
			Merged   bool
			MergedBy struct{ Login, Type string } `json:"merged_by"`
			Commit   string                       `json:"merge_commit_sha"`
		}
		readerDecode(t, restComments(version).send(t, f, token, http.MethodGet, shopPull, ""), http.StatusOK, &pull)
		if !pull.Merged || pull.MergedBy.Login != "mender[bot]" || pull.MergedBy.Type != "Bot" {
			t.Errorf("REST %s reads %+v", version, pull)
		}
		if version == restDefault { // the later version hasn't it
			sha = pull.Commit
		}
	}
	var data struct {
		Repository struct {
			PullRequest struct {
				MergedBy              struct{ Typename, Login string }
				MergeCommit           struct{ Oid string }
				ViewerCanMergeAsAdmin bool
				TimelineItems         struct {
					Nodes []struct{ Actor struct{ Login string } }
				}
			}
		}
	}
	syncQueryAs(t, f, token, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { mergedBy { typename: __typename login } mergeCommit { oid }
		viewerCanMergeAsAdmin timelineItems(last: 5, itemTypes: [MERGED_EVENT]) { nodes { ... on MergedEvent { actor { login } } } } } } }`, nil, &data)
	pr := data.Repository.PullRequest
	if pr.MergedBy.Typename != "Bot" || pr.MergedBy.Login != world.Mender || pr.MergeCommit.Oid != sha || pr.ViewerCanMergeAsAdmin ||
		len(pr.TimelineItems.Nodes) != 1 || pr.TimelineItems.Nodes[0].Actor.Login != world.Mender {
		t.Errorf("GraphQL reads %+v, want %s by mender", pr, sha)
	}

	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		return runGitEnv(t, dir, []string{"GIT_CONFIG_GLOBAL=" + os.DevNull}, args...)
	}
	git("clone", "--quiet", "--branch", "main", strings.Replace(f.srv.URL, "://", "://x-access-token:"+token+"@", 1)+"/acme/shop.git", ".")
	if at := git("rev-parse", "HEAD"); at != sha {
		t.Errorf("the clone's main is %s, want the merge commit %s", at, sha)
	}
	var bot struct{ ID int64 }
	readerDecode(t, f.do(http.MethodGet, "/users/mender[bot]", token, ""), http.StatusOK, &bot)
	by := fmt.Sprintf("mender[bot] <%d+mender[bot]@users.noreply.github.com>, GitHub", bot.ID)
	for _, commit := range []string{"HEAD", "HEAD^2"} { // the merge, and the update it merged
		if got := git("log", "-1", "--format=%an <%ae>, %cn", commit); got != by {
			t.Errorf("%s is by %s, want %s", commit, got, by)
		}
	}
	if got := git("rev-parse", "HEAD^2^1"); got != first {
		t.Errorf("the update was of %s, want %s", got, first)
	}
}
