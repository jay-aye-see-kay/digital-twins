package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// ownersFile is a CODEOWNERS file for acme/api. mia has maintain and the
// engineering team write; the platform team, secret, can't own, and neither can
// tom, who only reads.
const ownersFile = `# Who reviews what
*.go        @mia @tom
/docs/      @acme/engineering
/generated/
***/*.rb    @mia
*.txt       docs@
`

// TestConsumerRoutesReviewsToOwners is a team that lets a CODEOWNERS file ask
// for its reviews: an owner puts the file on main, reads what is wrong with it
// and mends it, and a pull request opened over REST asks the owners of what it
// changes, a user and a team, as both APIs say; a draft asks nobody until it is
// ready. Offline and believed, not a recording:
// https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners
// https://docs.github.com/en/rest/repos/repos#list-codeowners-errors
func TestConsumerRoutesReviewsToOwners(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	alice := newLifecycleClient(t)
	owner := alice
	owner.token = world.Token(world.Owner)
	const (
		api    = "/repos/acme/api"
		errors = api + "/codeowners/errors"
	)
	put := func(c lifecycleClient, branch, path, content string) map[string]any {
		t.Helper()
		sha := ""
		if r := c.do(http.MethodGet, api+"/contents/"+path+"?ref="+branch, ""); r.status == http.StatusOK {
			sha = fmt.Sprintf(`,"sha":%q`, c.object(r, http.StatusOK)["sha"])
		}
		r := c.do(http.MethodPut, api+"/contents/"+path, fmt.Sprintf(`{"message":"Write %s","content":%q,"branch":%q%s}`,
			path, base64.StdEncoding.EncodeToString([]byte(content)), branch, sha))
		if r.status >= http.StatusBadRequest {
			t.Fatalf("write %s: %d %s", path, r.status, r.body)
		}
		return asObject(c.object(r, r.status)["commit"])
	}
	branch := func(name string, files ...string) {
		t.Helper()
		tip := asObject(alice.object(alice.do(http.MethodGet, api+"/git/ref/heads/main", ""), http.StatusOK)["object"])["sha"]
		alice.object(alice.do(http.MethodPost, api+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/%s","sha":%q}`, name, tip)), http.StatusCreated)
		for _, f := range files {
			put(alice, name, f, f+"\n")
		}
	}

	// No file, then one with mistakes in it, and one without.
	alice.object(alice.do(http.MethodGet, errors, ""), http.StatusNotFound)
	first := put(owner, "main", ".github/CODEOWNERS", ownersFile)
	found := list(alice.object(alice.do(http.MethodGet, errors, ""), http.StatusOK)["errors"])
	want := []map[string]any{
		{
			"line": 2.0, "column": 18.0, "kind": "Unknown owner", "source": "*.go        @mia @tom", "path": ".github/CODEOWNERS",
			"suggestion": "make sure @tom exists and has write access to the repository",
			"message":    "Unknown owner on line 2: make sure @tom exists and has write access to the repository\n\n  *.go        @mia @tom\n                   ^",
		},
		{
			"line": 5.0, "column": 1.0, "kind": "Invalid pattern", "source": "***/*.rb    @mia", "path": ".github/CODEOWNERS",
			"suggestion": "Did you mean `**/*.rb`?",
			"message":    "Invalid pattern on line 5: Did you mean `**/*.rb`?\n\n  ***/*.rb    @mia\n  ^",
		},
		{
			"line": 6.0, "column": 13.0, "kind": "Invalid owner", "source": "*.txt       docs@", "path": ".github/CODEOWNERS",
			"suggestion": nil, "message": "Invalid owner on line 6:\n\n  *.txt       docs@\n              ^",
		},
	}
	if !reflect.DeepEqual(found, want) {
		t.Errorf("errors\n%v\nwant\n%v", found, want)
	}
	put(owner, "main", ".github/CODEOWNERS", strings.NewReplacer(" @tom", "", "***/", "**/", "docs@", "@mia").Replace(ownersFile))
	if e := alice.object(alice.do(http.MethodGet, errors, ""), http.StatusOK)["errors"]; len(list(e)) != 0 {
		t.Errorf("mended: %v", e)
	}
	if e := alice.object(alice.do(http.MethodGet, errors+"?ref="+fmt.Sprint(first["sha"]), ""), http.StatusOK)["errors"]; len(list(e)) != 3 {
		t.Errorf("at the first commit: %v", e)
	}
	alice.object(alice.do(http.MethodGet, errors+"?ref=nowhere", ""), http.StatusNotFound)

	// Opened: the two owners, a team as a team, and no others.
	branch("routed", "cmd/run.go", "docs/run.md", "generated/api.go", "LICENCE")
	opened := alice.object(alice.do(http.MethodPost, api+"/pulls", `{"title":"Run","head":"routed","base":"main"}`), http.StatusCreated)
	if u, ts := logins(opened["requested_reviewers"]), slugs(opened["requested_teams"]); !slices.Equal(u, []string{"mia"}) || !slices.Equal(ts, []string{"engineering"}) {
		t.Errorf("the 201 asks %v and %v", u, ts)
	}
	if opened["updated_at"] != opened["created_at"] {
		t.Errorf("created %v, updated %v", opened["created_at"], opened["updated_at"])
	}
	checkOwnersAsked(t, alice, "acme/api", opened["number"], []string{"mia as owner", "engineering as owner"}, []string{"alice asks mia", "alice asks engineering"})
	// Someone asked by hand is no owner, and comes after them.
	alice.object(alice.do(http.MethodPost, fmt.Sprintf("%s/pulls/%v/requested_reviewers", api, opened["number"]), `{"reviewers":["bob"]}`), http.StatusCreated)
	checkOwnersAsked(t, alice, "acme/api", opened["number"], []string{"mia as owner", "engineering as owner", "bob"}, []string{"alice asks mia", "alice asks engineering", "alice asks bob"})

	// A push that brings in nobody new, and one that does.
	put(alice, "routed", "cmd/stop.go", "stop\n")
	checkOwnersAsked(t, alice, "acme/api", opened["number"], []string{"mia as owner", "engineering as owner", "bob"}, []string{"alice asks mia", "alice asks engineering", "alice asks bob"})
	branch("plain", "LICENCE")
	plain := alice.object(alice.do(http.MethodPost, api+"/pulls", `{"title":"Licence","head":"plain","base":"main"}`), http.StatusCreated)
	checkOwnersAsked(t, alice, "acme/api", plain["number"], nil, nil)
	put(alice, "plain", "late.go", "late\n")
	checkOwnersAsked(t, alice, "acme/api", plain["number"], []string{"mia as owner"}, []string{"alice asks mia"})

	// A draft asks nobody until it is ready.
	branch("sketch", "docs/sketch.md")
	draft := alice.object(alice.do(http.MethodPost, api+"/pulls", `{"title":"Sketch","head":"sketch","base":"main","draft":true}`), http.StatusCreated)
	checkOwnersAsked(t, alice, "acme/api", draft["number"], nil, nil)
	alice.graphql(fmt.Sprintf(`mutation { markPullRequestReadyForReview(input: {pullRequestId: %q}) { clientMutationId } }`, draft["node_id"]), &struct{}{})
	checkOwnersAsked(t, alice, "acme/api", draft["number"], []string{"engineering as owner"}, []string{"alice asks engineering"})
}

// checkOwnersAsked checks who a pull request asks, in GraphQL's order and with
// its asCodeOwner, against REST, and who its events, and its timeline, say asked
// them.
func checkOwnersAsked(t *testing.T, c lifecycleClient, repo string, number any, want, events []string) {
	t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct {
				ReviewRequests struct {
					Nodes []struct {
						AsCodeOwner       bool
						RequestedReviewer struct{ Login, Slug string }
					}
				}
				TimelineItems struct {
					Nodes []struct {
						Actor             struct{ Login string }
						RequestedReviewer struct{ Login, Slug string }
					}
				}
			}
		}
	}
	const reviewer = `requestedReviewer { ... on User { login } ... on Team { slug } }`
	org, name, _ := strings.Cut(repo, "/")
	c.graphql(fmt.Sprintf(`{ repository(owner: %q, name: %q) { pullRequest(number: %v) {
		reviewRequests(first: 10) { nodes { asCodeOwner %s } }
		timelineItems(first: 100, itemTypes: [REVIEW_REQUESTED_EVENT]) { nodes { ... on ReviewRequestedEvent { actor { login } %s } } } } } }`, org, name, number, reviewer, reviewer), &data)
	pr := data.Repository.PullRequest
	var users, teams []string
	asked, told := make([]string, 0, len(want)), make([]string, 0, len(events))
	for _, n := range pr.ReviewRequests.Nodes {
		who := n.RequestedReviewer.Login + n.RequestedReviewer.Slug
		if n.RequestedReviewer.Slug == "" {
			users = append(users, who)
		} else {
			teams = append(teams, who)
		}
		if n.AsCodeOwner {
			who += " as owner"
		}
		asked = append(asked, who)
	}
	if !slices.Equal(asked, want) {
		t.Errorf("#%v: GraphQL asks %v, want %v", number, asked, want)
	}
	if u, ts := c.requested(fmt.Sprintf("/repos/%s/pulls/%v", repo, number)); !slices.Equal(u, users) || !slices.Equal(ts, teams) {
		t.Errorf("#%v: REST asks %v and %v, and GraphQL %v and %v", number, u, ts, users, teams)
	}
	for _, n := range pr.TimelineItems.Nodes {
		told = append(told, n.Actor.Login+" asks "+n.RequestedReviewer.Login+n.RequestedReviewer.Slug)
	}
	if !slices.Equal(told, events) {
		t.Errorf("#%v: GraphQL's timeline has %v, want %v", number, told, events)
	}
	if rest := c.requestEvents(repo, number); !slices.Equal(rest, events) {
		t.Errorf("#%v: REST's events have %v, want %v", number, rest, events)
	}
}

// requestEvents are the pull request's review_requested events over REST.
func (c lifecycleClient) requestEvents(repo string, number any) []string {
	c.t.Helper()
	var rest []string
	for _, e := range c.list(c.do(http.MethodGet, fmt.Sprintf("/repos/%s/issues/%v/events", repo, number), "")) {
		if e["event"] == "review_requested" {
			who := asObject(e["requested_reviewer"])["login"]
			if who == nil {
				who = asObject(e["requested_team"])["slug"]
			}
			rest = append(rest, fmt.Sprintf("%v asks %v", asObject(e["review_requester"])["login"], who))
		}
	}
	return rest
}

// TestCodeOwnerWebhooks is what an App is told when a pull request's opening,
// or a draft made ready, asks the owners of its files: one review_requested for
// each, after the event that caused it, with the pull request as REST has it. A
// team the App can't see is withheld. Offline and believed (W70):
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
func TestCodeOwnerWebhooks(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	h.f.tell(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/ledger", Permission: orgdomain.Write}))
	h.rest(world.Alice, http.MethodPut, ledgerAPI+"/contents/CODEOWNERS", fmt.Sprintf(`{"message":"Owners","content":%q,"branch":"main"}`,
		base64.StdEncoding.EncodeToString([]byte("*.go @bob @acme/engineering\n"))))
	open := func(branch, more string) func() {
		return func() {
			h.branch(branch, "main")
			h.put(world.Alice, branch, branch+".go")
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", fmt.Sprintf(`{"title":"Owned","head":%q,"base":"main"%s}`, branch, more))
		}
	}
	for _, step := range []struct {
		name string
		do   func()
		want []string // each its action, and whom it asks or why it is withheld
	}{
		{"a team it can't see", open("one", ""), []string{"opened", "review_requested bob", "review_requested W27"}},
		{"a team it can", func() {
			covers(t, h.f, `"ledger"`, "members")
			open("two", "")()
		}, []string{"opened", "review_requested bob", "review_requested engineering"}},
		{"a draft", open("three", `,"draft":true`), []string{"opened"}},
		{"made ready", func() {
			h.mutate(fmt.Sprintf(`markPullRequestReadyForReview(input: {pullRequestId: %q})`, h.pull(world.RepoLedger, 4)["node_id"]))
		}, []string{"ready_for_review", "review_requested bob", "review_requested engineering"}},
	} {
		got := h.after(step.do)
		told := make([]string, 0, len(got))
		for _, d := range got {
			told = append(told, h.askedIn(d, world.Alice))
		}
		if !slices.Equal(told, step.want) {
			t.Errorf("%s: told %q, want %q", step.name, told, step.want)
		}
	}
}

// TestCodeOwnersAskedByAPush is a pull request whose files come to have owners
// after it opened: a git push by someone else, a new base and a reopening each
// ask the owners they bring in, once, by whoever did it, over both APIs, and the
// App hears of each. An owner who has reviewed isn't asked again. Offline and
// believed, from what GitHub shows of others' pull requests:
// https://github.com/python/cpython/pull/120971
// https://github.com/NixOS/nixpkgs/pull/340300
// https://github.com/NixOS/nixpkgs/pull/261801
func TestCodeOwnersAskedByAPush(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	gittest.Require(t)
	h := newPullHooks(t, world.ReviewerHookURL, WithGitDir(t.TempDir()))
	h.f.tell(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/ledger", Permission: orgdomain.Write}))
	covers(t, h.f, `"ledger"`, "members")
	h.branch("bare", "main") // without the file
	h.rest(world.Alice, http.MethodPut, ledgerAPI+"/contents/CODEOWNERS", fmt.Sprintf(`{"message":"Owners","content":%q,"branch":"main"}`,
		base64.StdEncoding.EncodeToString([]byte("*.go @"+world.Owner+"\n/docs/ @acme/engineering\n"))))
	reader := lifecycleClient{t: t, srv: h.f.srv, token: world.Token(world.Alice)}

	dir := t.TempDir()
	push := func(files ...string) {
		t.Helper()
		for _, f := range files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, f), []byte(f+" by bob\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		runGit(t, dir, "add", ".")
		runGit(t, dir, "-c", "user.name=Bob", "-c", "user.email=bob@acme.test", "commit", "--quiet", "-m", "More")
		runGit(t, dir, "push", "--quiet", "origin", "owned")
	}
	open := func(head, base string) {
		t.Helper()
		h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", fmt.Sprintf(`{"title":"Owned","head":%q,"base":%q}`, head, base))
	}
	ownerAsked, teamAsked := "review_requested "+world.Owner, "review_requested engineering"
	for _, step := range []struct {
		name          string
		do            func()
		sender        string
		told          []string // each its action, and whom it asks or why it is withheld
		number        int
		asked, events []string
	}{
		{"opened", func() {
			h.branch("owned", "main")
			h.put(world.Alice, "owned", "run.go")
			open("owned", "main")
		}, world.Alice, []string{"opened", ownerAsked}, 2, []string{world.Owner + " as owner"}, []string{"alice asks " + world.Owner}},
		{"bob pushes to a reviewed file and the team's", func() {
			h.rest(world.Owner, http.MethodPost, ledgerAPI+"/pulls/2/reviews", `{"event":"COMMENT","body":"And the docs?"}`)
			runGit(t, dir, "clone", "--quiet", "--branch", "owned", strings.Replace(h.f.srv.URL, "://", "://x-access-token:"+world.Token(world.Bob)+"@", 1)+"/"+world.RepoLedger+".git", ".")
			push("run.go", "docs/run.md")
		}, world.Bob, []string{"synchronize", teamAsked}, 2, []string{"engineering as owner"}, []string{"alice asks " + world.Owner, "bob asks engineering"}},
		{"and again", func() { push("docs/more.md") },
			world.Bob, []string{"synchronize"}, 2, []string{"engineering as owner"}, []string{"alice asks " + world.Owner, "bob asks engineering"}},
		{"into a branch without the file", func() {
			h.branch("moved", "bare")
			h.put(world.Alice, "moved", "moved.go")
			open("moved", "bare")
		}, world.Alice, []string{"opened"}, 3, nil, nil},
		{"and then into main", func() { h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/3", `{"base":"main"}`) },
			world.Alice, []string{"edited", ownerAsked}, 3, []string{world.Owner + " as owner"}, []string{"alice asks " + world.Owner}},
		{"with no owned file", func() {
			h.branch("shut", "main")
			h.put(world.Alice, "shut", "shut.txt")
			open("shut", "main")
		}, world.Alice, []string{"opened"}, 4, nil, nil},
		{"closed", func() { h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/4", `{"state":"closed"}`) },
			world.Alice, []string{"closed"}, 4, nil, nil},
		{"pushed to while closed", func() { h.put(world.Alice, "shut", "shut.go") }, world.Alice, nil, 4, nil, nil},
		{"and opened again", func() { h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/4", `{"state":"open"}`) },
			world.Alice, []string{"reopened", "synchronize W22", ownerAsked}, 4, []string{world.Owner + " as owner"}, []string{"alice asks " + world.Owner}},
	} {
		got := h.after(step.do)
		told := make([]string, 0, len(got))
		for _, d := range got {
			told = append(told, h.askedIn(d, step.sender))
		}
		if !slices.Equal(told, step.told) {
			t.Errorf("%s: told %q, want %q", step.name, told, step.told)
		}
		checkOwnersAsked(t, reader, world.RepoLedger, step.number, step.asked, step.events)
	}
}

// askedIn is a delivery's action and whom it asks, or its open question where
// it is withheld. It is the sender's, about the pull request as REST has it.
func (h *pullHooks) askedIn(d deliveryJSON, sender string) string {
	h.t.Helper()
	if d.State == "withheld" {
		_, question, _ := strings.Cut(d.Reason, "open question ")
		return d.Action + " " + strings.TrimSuffix(question, ")")
	}
	body := decodeBody(h.t, d)
	if asObject(body["sender"])["login"] != sender {
		h.t.Errorf("%s sent by %v", d.Action, body["sender"])
	}
	samePull(h.t, d, h.pull(world.RepoLedger, body["number"]))
	if who := asObject(body["requested_reviewer"]); who != nil {
		return fmt.Sprintf("%s %v", d.Action, who["login"])
	}
	if who := asObject(body["requested_team"]); who != nil {
		return fmt.Sprintf("%s %v", d.Action, who["slug"])
	}
	return d.Action
}

// TestCodeOwnersNotImplemented is what both APIs say of a case of CODEOWNERS the
// twin doesn't know GitHub's answer to: not implemented, by name, with nothing
// changed. Not a recording.
func TestCodeOwnersNotImplemented(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	write := func(branch, path, content string) {
		t.Helper()
		body := fmt.Sprintf(`{"message":"Write","content":%q,"branch":%q}`, base64.StdEncoding.EncodeToString([]byte(content)), branch)
		h.rest(world.Alice, http.MethodPut, ledgerAPI+"/contents/"+path, body)
	}
	const errors = ledgerAPI + "/codeowners/errors"
	h.f.tell(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/ledger", Permission: orgdomain.Write}))
	write("main", "docs/CODEOWNERS", "*.go @acme/engineering\n")
	for _, b := range []string{"plain", "stacked"} {
		h.branch(b, "main")
	}
	h.put(world.Alice, "plain", "plain.txt")
	h.put(world.Bob, "stacked", "stacked.go")
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Plain","head":"plain","base":"main"}`)    // 2
	h.rest(world.Bob, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Stacked","head":"stacked","base":"plain"}`) // 3
	// From now GitHub asks some of the team's members in its place.
	h.f.tell(eventlog.By("owen", orgdomain.TeamReviewAssignmentChanged{Org: "acme", Team: "engineering", Enabled: true}))

	token, tip, seq := world.Token(world.Alice), h.tip("plain"), h.f.twin.Status().Seq
	for name, c := range map[string]struct {
		got  reply
		want string
	}{
		"REST's merge into its head": {h.f.do(http.MethodPut, ledgerAPI+"/pulls/3/merge", token, ""), `CODEOWNERS: team \"engineering\" owns stacked.go and has review assignment on`},
		"GraphQL's commit": {h.f.query(token, fmt.Sprintf(`mutation { createCommitOnBranch(input: {branch: {repositoryNameWithOwner: "acme/ledger", branchName: "plain"}, expectedHeadOid: %q, message: {headline: "Go"}, fileChanges: {additions: [{path: "b.go", contents: "Yg=="}]}}) { clientMutationId } }`, tip)),
			`CODEOWNERS: team \"engineering\" owns b.go and has review assignment on`},
		"GraphQL's update of refs": {h.f.query(token, fmt.Sprintf(`mutation { updateRefs(input: {repositoryId: %q, refUpdates: [{name: "refs/heads/plain", afterOid: %q, force: true}]}) { clientMutationId } }`,
			h.rest(world.Alice, http.MethodGet, ledgerAPI, "")["node_id"], h.tip("stacked"))), `CODEOWNERS: team \"engineering\" owns stacked.go and has review assignment on`},
	} {
		if !strings.Contains(c.got.body, c.want) || c.got.status != http.StatusNotImplemented && !strings.Contains(c.got.body, "NOT_IMPLEMENTED") || h.f.twin.Status().Seq != seq {
			t.Errorf("%s: %d %s (seq %d, was %d)", name, c.got.status, c.got.body, h.f.twin.Status().Seq, seq)
		}
	}

	// On the Free plan a private repository's file asks nobody.
	h.f.tell(eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "free", Space: 976562499, PrivateRepos: 10000, Seats: 10}))
	if r := h.f.do(http.MethodGet, errors, token, ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "a file that has no effect") {
		t.Errorf("on Free: %d %s", r.status, r.body)
	}
	h.branch("free", "main")
	h.put(world.Alice, "free", "free.go")
	if p := h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Free","head":"free","base":"main"}`); len(logins(p["requested_reviewers"])) != 0 {
		t.Errorf("on Free: asks %v", p["requested_reviewers"])
	}
}

// TestOwnersOfAMovedFile is a CODEOWNERS file on a repository whose files move
// about: a renamed file asks the owner of its old name, a line with an App's bot
// on it is an error and counts for nothing, and someone who has reviewed isn't
// asked when a push touches a file of theirs, over both APIs. Offline and
// believed, from what GitHub shows of others' pull requests:
// https://github.com/apache/airflow/pull/60994
// https://github.com/orgs/community/discussions/23064
// https://github.com/apache/airflow/pull/75387
func TestOwnersOfAMovedFile(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	reader := lifecycleClient{t: t, srv: h.f.srv, token: world.Token(world.Alice)}
	write := func(branch, path, content string) {
		t.Helper()
		h.rest(world.Alice, http.MethodPut, ledgerAPI+"/contents/"+path, fmt.Sprintf(`{"message":"Write","content":%q,"branch":%q}`,
			base64.StdEncoding.EncodeToString([]byte(content)), branch))
	}
	open := func(head string) {
		t.Helper()
		h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", fmt.Sprintf(`{"title":"Owned","head":%q,"base":"main"}`, head))
	}
	const prose = "One.\nTwo.\nThree.\n"
	write("main", "CODEOWNERS", "/old/ @"+world.Owner+"\n*.go @bob\n*.go @"+world.Owner+" @reviewer[bot]\n")
	write("main", "old/notes.txt", prose)
	found := list(h.rest(world.Alice, http.MethodGet, ledgerAPI+"/codeowners/errors", "")["errors"])
	if len(found) != 1 || found[0]["line"] != 3.0 || found[0]["kind"] != "Invalid owner" {
		t.Errorf("errors %v", found)
	}

	h.branch("moved", "main")
	sha := h.rest(world.Alice, http.MethodGet, ledgerAPI+"/contents/old/notes.txt", "")["sha"]
	h.rest(world.Alice, http.MethodDelete, ledgerAPI+"/contents/old/notes.txt", fmt.Sprintf(`{"message":"Move","sha":%q,"branch":"moved"}`, sha))
	write("moved", "new/notes.txt", prose)
	open("moved")
	files := reader.list(reader.do(http.MethodGet, ledgerAPI+"/pulls/2/files", ""))
	if len(files) != 1 || files[0]["status"] != "renamed" || files[0]["previous_filename"] != "old/notes.txt" {
		t.Fatalf("files %v", files)
	}
	owner, event := world.Owner+" as owner", "alice asks "+world.Owner
	checkOwnersAsked(t, reader, world.RepoLedger, 2, []string{owner}, []string{event})

	h.branch("go", "main")
	h.put(world.Alice, "go", "run.go")
	open("go")
	checkOwnersAsked(t, reader, world.RepoLedger, 3, []string{"bob as owner"}, []string{"alice asks bob"})

	h.branch("early", "main")
	h.put(world.Alice, "early", "early.txt")
	open("early")
	h.rest(world.Bob, http.MethodPost, ledgerAPI+"/pulls/4/reviews", `{"event":"COMMENT","body":"Fine so far."}`)
	h.put(world.Alice, "early", "early.go")
	checkOwnersAsked(t, reader, world.RepoLedger, 4, nil, nil)
	h.put(world.Alice, "early", "old/early.txt")
	checkOwnersAsked(t, reader, world.RepoLedger, 4, []string{owner}, []string{event})
}

// TestAppWithoutMembersReadsATeamsRequest is an App that can't see teams on a
// pull request whose CODEOWNERS asks one: GraphQL lists the request, and its
// event, with a null reviewer and an error for each, and the rest of the answer;
// REST lists no team, and refuses the events by name (W27). With Members: read
// it sees the team everywhere. Offline and believed:
// https://github.com/pingdotgg/t3code/issues/19549
// https://github.com/lfreleng-actions/github-code-monkey-bot/issues/52
func TestAppWithoutMembersReadsATeamsRequest(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	h.f.tell(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/ledger", Permission: orgdomain.Write}))
	h.rest(world.Alice, http.MethodPut, ledgerAPI+"/contents/CODEOWNERS", fmt.Sprintf(`{"message":"Owners","content":%q,"branch":"main"}`,
		base64.StdEncoding.EncodeToString([]byte("*.go @bob @acme/engineering\n"))))
	h.branch("owned", "main")
	h.put(world.Alice, "owned", "owned.go")
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Owned","head":"owned","base":"main"}`)

	const (
		who   = `requestedReviewer { ... on User { login } ... on Team { slug } }`
		query = `{ repository(owner: "acme", name: "ledger") { pullRequest(number: 2) {
			reviewRequests(first: 5) { totalCount nodes { asCodeOwner ` + who + ` } }
			timelineItems(first: 5, itemTypes: [REVIEW_REQUESTED_EVENT]) { nodes { ... on ReviewRequestedEvent { ` + who + ` } } } } } }`
		events   = ledgerAPI + "/issues/2/events"
		bob      = `{"requestedReviewer":{"login":"bob"}}`
		asksBob  = `{"asCodeOwner":true,"requestedReviewer":{"login":"bob"}}`
		answered = `"reviewRequests":{"totalCount":2,"nodes":[` + asksBob + `,{"asCodeOwner":true,"requestedReviewer":%[1]s}]},"timelineItems":{"nodes":[` + bob + `,{"requestedReviewer":%[1]s}]}`
	)
	r := h.f.query(h.token, query)
	if !strings.Contains(r.body, fmt.Sprintf(answered, "null")) {
		t.Errorf("without Members: read: %s", r.body)
	}
	for _, field := range []string{"reviewRequests", "timelineItems"} {
		if want := fmt.Sprintf(`"type":"FORBIDDEN","path":["repository","pullRequest",%q,"nodes",1,"requestedReviewer"]`, field); !strings.Contains(r.body, want) {
			t.Errorf("no error with %s: %s", want, r.body)
		}
	}
	if n := strings.Count(r.body, `"message":"Resource not accessible by integration"`); n != 2 {
		t.Errorf("%d errors: %s", n, r.body)
	}
	app := lifecycleClient{t: t, srv: h.f.srv, token: h.token}
	if u, ts := app.requested(ledgerAPI + "/pulls/2"); !slices.Equal(u, []string{"bob"}) || len(ts) != 0 {
		t.Errorf("REST asks %v and %v", u, ts)
	}
	if r := app.do(http.MethodGet, events, ""); r.status != http.StatusNotImplemented {
		t.Errorf("REST's events: %d %s", r.status, r.body)
	}

	covers(t, h.f, `"ledger"`, "members")
	if r := h.f.query(h.token, query); strings.Contains(r.body, "errors") || !strings.Contains(r.body, fmt.Sprintf(answered, `{"slug":"engineering"}`)) {
		t.Errorf("with it: %s", r.body)
	}
	if got := app.requestEvents(world.RepoLedger, 2); !slices.Equal(got, []string{"alice asks bob", "alice asks engineering"}) {
		t.Errorf("with it, REST's events: %v", got)
	}
}
