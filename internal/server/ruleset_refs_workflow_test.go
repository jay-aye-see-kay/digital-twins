package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const (
	violations   = "Repository rule violations found\n\n"
	cannotCreate = "Cannot create ref due to creations being restricted."
	// refRules are the three rules this file is about.
	refRules = `{"creation":true,"deletion":true,"non_fast_forward":true}`
)

// ruleset gives a repository an active ruleset on the refs a pattern names, as a
// harness does.
func ruleset(t *testing.T, tw *twintest.Twin, repo, name, include, rules string) {
	t.Helper()
	if _, line, err := tw.Append(strings.NewReader(eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: repo, Ruleset: prdomain.Ruleset{Name: name, Enforcement: prdomain.EnforcementActive, Include: []string{include}, Rules: RAW(rules)}}))); err != nil {
		t.Fatalf("the ruleset %s (line %d): %v", name, line, err)
	}
}

// TestConsumerRefsUnderARuleset is a release script on a repository whose
// release branches a ruleset keeps: they can't be made, rewound or deleted by
// anyone, an admin included. git push and REST each refuse in a ruleset's words,
// an ordinary push still lands, and with the ruleset gone the branch can be made.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets.
// Believed: no recording has a ruleset. The words are from other people's
// reports (docs/rulesets.md#the-words).
func TestConsumerRefsUnderARuleset(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	gittest.Require(t)
	f, _ := newMarkerWriters(t, WithGitDir(t.TempDir()))
	const repo = "/repos/" + world.RepoShop
	owner := world.Token(world.Owner)
	dir := t.TempDir()
	env := []string{
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Owen", "GIT_AUTHOR_EMAIL=owen@example.com", "GIT_AUTHOR_DATE=2026-12-01T02:00:00Z",
		"GIT_COMMITTER_NAME=Owen", "GIT_COMMITTER_EMAIL=owen@example.com", "GIT_COMMITTER_DATE=2026-12-01T02:00:00Z",
	}
	git := func(args ...string) string { t.Helper(); return runGitEnv(t, dir, env, args...) }
	git("clone", "--quiet", "--branch", "main", strings.Replace(f.srv.URL, "://", "://x-access-token:"+owner+"@", 1)+"/"+world.RepoShop+".git", ".")
	was := git("rev-parse", "HEAD")
	git("push", "--quiet", "origin", "main:stable/1.0")
	var made struct {
		ID    int64
		Rules []struct{ Type string }
	}
	readerDecode(t, f.do(http.MethodPost, repo+"/rulesets", owner,
		`{"name":"releases","enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/stable/*"],"exclude":[]}},"rules":[{"type":"creation"},{"type":"deletion"},{"type":"non_fast_forward"}]}`), http.StatusCreated, &made)
	if len(made.Rules) != 3 {
		t.Errorf("made with %v, want the three rules", made.Rules)
	}

	if err := os.WriteFile(filepath.Join(dir, "NOTES.md"), []byte("1.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "NOTES.md")
	git("commit", "--quiet", "--message", "Release 1.0.1")
	git("push", "--quiet", "origin", "main:stable/1.0") // forward
	refused := func(ref, words, change string, args ...string) {
		t.Helper()
		want := "remote: error: GH013: Repository rule violations found for refs/heads/" + ref + ".\n" +
			"remote: Review all repository rules at https://github.com/" + world.RepoShop + "/rules?ref=refs%2Fheads%2F" + strings.ReplaceAll(ref, "/", "%2F") + "\n" +
			"remote:\n" +
			"remote: - " + words + "\n" +
			"! [remote rejected] " + change + " (push declined due to repository rule violations)"
		twintest.WantNothingAppended(t, f.twin, func() {
			if got := refusedPush(t, dir, env, append([]string{"origin"}, args...)...); got != want {
				t.Errorf("git push %v says\n%s\nwant\n%s", args, got, want)
			}
		})
	}
	refused("stable/1.1", cannotCreate, "main -> stable/1.1", "main:stable/1.1")
	refused("stable/1.0", cannotForce, was+" -> stable/1.0", "--force", was+":refs/heads/stable/1.0")
	refused("stable/1.0", cannotDelete, "stable/1.0", ":stable/1.0")

	says := func(method, path, body string, status int, want string) {
		t.Helper()
		var got struct{ Message string }
		if readerDecode(t, f.do(method, repo+path, owner, body), status, &got); got.Message != want {
			t.Errorf("%s %s: %q, want %q", method, path, got.Message, want)
		}
	}
	create := fmt.Sprintf(`{"ref":"refs/heads/stable/1.1","sha":%q}`, was)
	says(http.MethodPost, "/git/refs", create, http.StatusUnprocessableEntity, "Reference update failed")
	says(http.MethodPatch, "/git/refs/heads/stable/1.0", fmt.Sprintf(`{"sha":%q,"force":true}`, was), http.StatusUnprocessableEntity, violations+cannotForce)
	says(http.MethodDelete, "/git/refs/heads/stable/1.0", "", http.StatusUnprocessableEntity, violations+cannotDelete)

	if r := f.do(http.MethodDelete, fmt.Sprintf("%s/rulesets/%d", repo, made.ID), owner, ""); r.status != http.StatusNoContent {
		t.Fatalf("deleting the ruleset: %d %s", r.status, r.body)
	}
	if r := f.do(http.MethodPost, repo+"/git/refs", owner, create); r.status != http.StatusCreated {
		t.Errorf("made once the ruleset is gone: %d %s", r.status, r.body)
	}
}

// restSays is a REST write's answer to a ruleset: "" when it is made, else its
// status and message. A refusal cites the operation, not protection's article.
func (d *doors) restSays(method, path, body string) string {
	d.who.t.Helper()
	r := d.who.do(method, path, body)
	if r.status < http.StatusMultipleChoices {
		return ""
	}
	var got struct {
		Message string `json:"message"`
		Docs    string `json:"documentation_url"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil {
		d.who.t.Fatal(err)
	}
	if !strings.HasPrefix(got.Docs, "https://docs.github.com/rest/") {
		d.who.t.Errorf("%s %s cites %s", method, path, got.Docs)
	}
	return fmt.Sprintf("%d %s", r.status, got.Message)
}

// TestDoorsUnderARuleset: every way to make, rewind and delete a branch over
// the APIs under the three rules, for a writer and an admin, neither of whom
// gets past.
func TestDoorsUnderARuleset(t *testing.T) { //nolint:funlen // a table, a row per door
	t.Parallel()
	for _, login := range []string{world.Alice, world.Owner} {
		t.Run(login, func(t *testing.T) {
			t.Parallel()
			d := openDoors(t, login)
			repo := fmt.Sprint(d.owner.object(d.owner.do(http.MethodGet, doorsRepo, ""), http.StatusOK)["node_id"])
			// A merged pull request, to revert.
			newHead(d.owner, "done")
			merged := d.owner.object(d.owner.do(http.MethodPost, doorsRepo+"/pulls", `{"title":"Done","head":"done","base":"main"}`), http.StatusCreated)
			d.owner.object(d.owner.do(http.MethodPut, linkPath(d.owner, merged)+"/merge", `{}`), http.StatusOK)
			id := d.refID("steady")
			ruleset(t, d.tw, world.RepoAPI, "keep", "refs/heads/[srn]*", refRules) // steady, revert-… and new
			const gql = "UNPROCESSABLE " + violations
			const steady, renamed = doorsRepo + "/git/refs/heads/steady", `501 not implemented: a ruleset: renaming "steady" to `
			for _, c := range []struct {
				name, want string
				try        func() string
			}{
				{"create-ref", "422 Reference update failed", func() string {
					return d.restSays(http.MethodPost, doorsRepo+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/new","sha":%q}`, d.old))
				}},
				{"update-ref, forced", "422 " + violations + cannotForce, func() string {
					return d.restSays(http.MethodPatch, steady, fmt.Sprintf(`{"sha":%q,"force":true}`, d.old))
				}},
				{"update-ref, not forced", "422 Update is not a fast forward", func() string {
					return d.restSays(http.MethodPatch, steady, fmt.Sprintf(`{"sha":%q}`, d.old))
				}},
				{"delete-ref", "422 " + violations + cannotDelete, func() string { return d.restSays(http.MethodDelete, steady, "") }},
				{"rename-branch", renamed + `"other", where the ruleset "keep" matches "steady" (R9)`, func() string {
					return d.restSays(http.MethodPost, doorsRepo+"/branches/steady/rename", `{"new_name":"other"}`)
				}},
				{"createRef", gql + cannotCreate, func() string {
					return d.graph("createRef", fmt.Sprintf(`repositoryId: %q, name: "refs/heads/new", oid: %q`, repo, d.old))
				}},
				{"updateRef, forced", gql + cannotForce, func() string {
					return d.graph("updateRef", fmt.Sprintf(`refId: %q, oid: %q, force: true`, id, d.old))
				}},
				{"updateRefs, a creation", gql + cannotCreate, func() string {
					return d.graph("updateRefs", fmt.Sprintf(`repositoryId: %q, refUpdates: [{name: "refs/heads/free", afterOid: %q}, {name: "refs/heads/new", afterOid: %q}]`, repo, d.old, d.old))
				}},
				{"updateRefs, forced", gql + cannotForce, func() string {
					return d.graph("updateRefs", fmt.Sprintf(`repositoryId: %q, refUpdates: [{name: "refs/heads/steady", afterOid: %q, force: true}]`, repo, d.old))
				}},
				{"updateRefs, a deletion", gql + cannotDelete, func() string {
					return d.graph("updateRefs", fmt.Sprintf(`repositoryId: %q, refUpdates: [{name: "refs/heads/steady", afterOid: %q}]`, repo, strings.Repeat("0", 40)))
				}},
				{"deleteRef", gql + cannotDelete, func() string { return d.graph("deleteRef", fmt.Sprintf(`refId: %q`, id)) }},
				{"revertPullRequest", gql + cannotCreate, func() string {
					return d.graph("revertPullRequest", fmt.Sprintf(`pullRequestId: %q`, merged["node_id"]))
				}},
				// Forward, which none of the three holds.
				{"a file created", "", func() string {
					return d.restSays(http.MethodPut, doorsRepo+"/contents/made.txt", `{"message":"Make","content":"aGkK","branch":"steady"}`)
				}},
				{"createCommitOnBranch", "", func() string {
					return d.graph("createCommitOnBranch", fmt.Sprintf(`branch: {repositoryNameWithOwner: "acme/api", branchName: "steady"}, expectedHeadOid: %q, message: {headline: "Commit"}, fileChanges: {additions: [{path: "graph.txt", contents: "aGkK"}]}`, d.tip("steady")))
				}},
				{"update-branch", "", func() string { return d.restSays(http.MethodPut, d.pull+"/update-branch", `{}`) }},
			} {
				if c.name == "update-branch" {
					d.behind()
				}
				d.held(c.name, c.want, c.try)
			}
			for field, want := range map[string]string{"viewerCanEditFiles": "true", "viewerCanDeleteHeadRef": "false"} {
				if got := d.says(field); got != want {
					t.Errorf("%s: %s, want %s", field, got, want)
				}
			}
		})
	}
}

// TestRulesetBesideProtection: a change both refuse is refused in the ruleset's
// shape, with protection's violations first (R10); one that protection alone
// refuses keeps protection's, though the ruleset matches; and what a rule allows,
// the ruleset still forbids.
func TestRulesetBesideProtection(t *testing.T) {
	t.Parallel()
	d := openDoors(t, world.Alice)
	putReviewRule(d.owner, "steady", `{"required_approving_review_count":1}`)
	ruleset(t, d.tw, world.RepoAPI, "keep", "refs/heads/steady", `{"non_fast_forward":true}`)
	const steady = doorsRepo + "/git/refs/heads/steady"
	force := fmt.Sprintf(`{"sha":%q,"force":true}`, d.old)
	want := violations + mustUsePull + "\n\n" + cannotForce
	d.held("both, REST", "422 "+want, func() string { return d.restSays(http.MethodPatch, steady, force) })
	id := d.refID("steady")
	d.held("both, GraphQL", "UNPROCESSABLE "+want, func() string {
		return d.graph("updateRef", fmt.Sprintf(`refId: %q, oid: %q, force: true`, id, d.old))
	})
	d.held("protection's deletion", "422 "+cannotDelete, func() string { return d.rest(http.MethodDelete, steady, "") })
	d.held("protection's update", "409 Could not create file: "+mustUsePull, func() string {
		return d.rest(http.MethodPut, doorsRepo+"/contents/made.txt", `{"message":"Make","content":"aGkK","branch":"steady"}`)
	})
	d.who.token = world.Token(world.Owner) // past the pull request
	d.owner.object(d.owner.do(http.MethodPut, doorsRepo+"/branches/steady/protection",
		`{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":null,"restrictions":null,"allow_force_pushes":true}`), http.StatusOK)
	d.held("allowed by protection", "422 "+violations+cannotForce, func() string { return d.restSays(http.MethodPatch, steady, force) })
}

// TestReadsUnderARuleset: what GitHub shows of a branch that only a ruleset
// holds isn't known, so a read that turns on it is refused by name (R18), and
// the rest are as they were.
func TestReadsUnderARuleset(t *testing.T) {
	t.Parallel()
	d := openDoors(t, world.Owner)
	d.owner.object(d.owner.do(http.MethodPatch, doorsRepo, `{"allow_auto_merge":true}`), http.StatusOK)
	d.owner.pushBranch("trunk")
	newHead(d.owner, "change")
	made := d.owner.object(d.owner.do(http.MethodPost, doorsRepo+"/pulls", `{"title":"Change","head":"change","base":"trunk"}`), http.StatusCreated)
	ruleset(t, d.tw, world.RepoAPI, "keep", "refs/heads/trunk", refRules)
	putReviewRule(d.owner, "main", `{"required_approving_review_count":1}`)
	ruleset(t, d.tw, world.RepoAPI, "main too", "refs/heads/main", refRules)
	const unknown = "501 not implemented: whether GitHub calls a branch protected that only a ruleset holds (trunk, R18)"
	for path, want := range map[string]string{
		"/branches/trunk":                                      unknown,
		"/branches?per_page=100":                               unknown,
		"/branches?protected=true":                             unknown,
		"/commits/" + d.tip("trunk") + "/branches-where-head":  unknown,
		"/branches/steady":                                     "",
		"/branches/main":                                       "",
		"/branches/trunk/protection":                           "404 Branch not protected",
		"/commits/" + d.tip("steady") + "/branches-where-head": "",
		"/git/ref/heads/trunk":                                 "",
	} {
		if got := d.restSays(http.MethodGet, doorsRepo+path, ""); got != want {
			t.Errorf("GET %s: %q, want %q", path, got, want)
		}
	}
	rule := func(branch string) string {
		return d.owner.do(http.MethodPost, "/graphql", fmt.Sprintf(`{"query":"{ repository(owner: \"acme\", name: \"api\") { ref(qualifiedName: \"refs/heads/%s\") { refUpdateRule { pattern } branchProtectionRule { pattern } } } }"}`, branch)).body
	}
	if got := rule("trunk"); !strings.Contains(got, "Ref.refUpdateRule of a branch that only a ruleset holds (R18)") || !strings.Contains(got, `"branchProtectionRule":null`) {
		t.Errorf("trunk's rules: %s", got)
	}
	if got := rule("main"); !strings.Contains(got, `"refUpdateRule":{"pattern":"main"}`) {
		t.Errorf("main's rules: %s", got)
	}
	// Neither ruleset asks anything of a merge.
	if got := d.says("viewerCanMergeAsAdmin"); got != "true" {
		t.Errorf("viewerCanMergeAsAdmin into main: %s, want true: only protection holds it", got)
	}
	d.node = fmt.Sprint(made["node_id"])
	if got := d.says("viewerCanEnableAutoMerge"); got != "false" {
		t.Errorf("viewerCanEnableAutoMerge into trunk: %s", got)
	}
	if got := d.graph("enablePullRequestAutoMerge", fmt.Sprintf(`pullRequestId: %q`, d.node)); !strings.HasPrefix(got, "NOT_IMPLEMENTED ") || !strings.Contains(got, "(R51)") {
		t.Errorf("auto-merge into trunk: %q", got)
	}
	if got := restMerge(d.owner, linkPath(d.owner, made)+"/merge"); got != "" {
		t.Errorf("a merge into trunk: %q", got)
	}
}

// TestFirstFileUnderARuleset: a contents write to an empty repository makes its
// branch, and what GitHub answers there isn't known (R50).
func TestFirstFileUnderARuleset(t *testing.T) {
	t.Parallel()
	c, tw := newLifecycleTwin(t)
	c.token = world.Token(world.Owner)
	for name, held := range map[string]struct{ rules, words string }{
		"bare": {refRules, cannotCreate}, "checked": {`{"checks":{"required":[{"context":"build"}]}}`, `Required status check \"build\" is expected.`},
		"signed": {`{"signatures":true}`, notSigned},
	} {
		if _, _, err := tw.Append(strings.NewReader(eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: name, Visibility: orgdomain.Public}))); err != nil {
			t.Fatal(err)
		}
		ruleset(t, tw, "acme/"+name, "keep", "~DEFAULT_BRANCH", held.rules)
		twintest.WantNothingAppended(t, tw, func() {
			r := c.do(http.MethodPut, "/repos/acme/"+name+"/contents/README.md", `{"message":"Begin","content":"aGkK"}`)
			if want := "GitHub's answer to making a branch its rule refuses (" + held.words + ")"; r.status != http.StatusNotImplemented || !strings.Contains(r.body, want) {
				t.Errorf("the first file: %d %s, want %q", r.status, r.body, want)
			}
		})
	}
}

// TestStatusWebhookUnderARuleset: a status's payload says whether each branch
// with the commit is protected, so where only a ruleset holds one it is withheld,
// by the same name (R18).
func TestStatusWebhookUnderARuleset(t *testing.T) {
	t.Parallel()
	h := newPushHooks(t, "http://127.0.0.1:9/webhook")
	ruleset(t, h.f.twin, world.RepoLedger, "keep", "refs/heads/kept", refRules)
	// The identity is given: a machine without one can't commit, as the release gate's runner.
	h.git("-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "--quiet", "--allow-empty", "--message", "Kept")
	h.git("push", "--quiet", "origin", "HEAD:refs/heads/fix-9")
	sha := h.git("rev-parse", "HEAD")
	post := func() []deliveryJSON {
		return h.owed(func() {
			h.f.do(http.MethodPost, ledgerAPI+"/statuses/"+sha, h.token, `{"state":"success","context":"ci/build"}`)
		})
	}
	if got := post(); len(got) != 1 || got[0].Event != "status" || got[0].State == "withheld" {
		t.Errorf("a status under no ruleset: %+v", got)
	}
	ruleset(t, h.f.twin, world.RepoLedger, "fixes", "refs/heads/fix-9", refRules)
	if got := post(); len(got) != 1 || got[0].State != "withheld" || !strings.Contains(got[0].Reason, "(fix-9, R18)") {
		t.Errorf("a status under a ruleset: %+v", got)
	}
}
