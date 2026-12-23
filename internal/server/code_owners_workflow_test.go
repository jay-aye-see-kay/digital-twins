package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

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
	checkOwnersAsked(t, alice, opened["number"], []string{"mia as owner", "engineering as owner"}, []string{"alice asks mia", "alice asks engineering"})
	// Someone asked by hand is no owner, and comes after them.
	alice.object(alice.do(http.MethodPost, fmt.Sprintf("%s/pulls/%v/requested_reviewers", api, opened["number"]), `{"reviewers":["bob"]}`), http.StatusCreated)
	checkOwnersAsked(t, alice, opened["number"], []string{"mia as owner", "engineering as owner", "bob"}, []string{"alice asks mia", "alice asks engineering", "alice asks bob"})

	// A push that brings in nobody new, and one that isn't modelled.
	put(alice, "routed", "cmd/stop.go", "stop\n")
	branch("plain", "LICENCE")
	plain := alice.object(alice.do(http.MethodPost, api+"/pulls", `{"title":"Licence","head":"plain","base":"main"}`), http.StatusCreated)
	checkOwnersAsked(t, alice, plain["number"], nil, nil)
	refused := alice.do(http.MethodPut, api+"/contents/late.go", `{"message":"Late","content":"bGF0ZQo=","branch":"plain"}`)
	if refused.status != http.StatusNotImplemented || !strings.Contains(refused.body, `CODEOWNERS: a change that brings in \"mia\"`) {
		t.Errorf("a push with a new owner: %d %s", refused.status, refused.body)
	}

	// A draft asks nobody until it is ready.
	branch("sketch", "docs/sketch.md")
	draft := alice.object(alice.do(http.MethodPost, api+"/pulls", `{"title":"Sketch","head":"sketch","base":"main","draft":true}`), http.StatusCreated)
	checkOwnersAsked(t, alice, draft["number"], nil, nil)
	alice.graphql(fmt.Sprintf(`mutation { markPullRequestReadyForReview(input: {pullRequestId: %q}) { clientMutationId } }`, draft["node_id"]), &struct{}{})
	checkOwnersAsked(t, alice, draft["number"], []string{"engineering as owner"}, []string{"alice asks engineering"})
}

// checkOwnersAsked checks who a pull request asks, in GraphQL's order and with
// its asCodeOwner, against REST, and who its events, and its timeline, say asked
// them.
func checkOwnersAsked(t *testing.T, c lifecycleClient, number any, want, events []string) {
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
	c.graphql(fmt.Sprintf(`{ repository(owner: "acme", name: "api") { pullRequest(number: %v) {
		reviewRequests(first: 10) { nodes { asCodeOwner %s } }
		timelineItems(first: 100, itemTypes: [REVIEW_REQUESTED_EVENT]) { nodes { ... on ReviewRequestedEvent { actor { login } %s } } } } } }`, number, reviewer, reviewer), &data)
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
	if u, ts := c.requested(fmt.Sprintf("/repos/acme/api/pulls/%v", number)); !slices.Equal(u, users) || !slices.Equal(ts, teams) {
		t.Errorf("#%v: REST asks %v and %v, and GraphQL %v and %v", number, u, ts, users, teams)
	}
	for _, n := range pr.TimelineItems.Nodes {
		told = append(told, n.Actor.Login+" asks "+n.RequestedReviewer.Login+n.RequestedReviewer.Slug)
	}
	if !slices.Equal(told, events) {
		t.Errorf("#%v: GraphQL's timeline has %v, want %v", number, told, events)
	}
	if rest := c.requestEvents(number); !slices.Equal(rest, events) {
		t.Errorf("#%v: REST's events have %v, want %v", number, rest, events)
	}
}

// requestEvents are the pull request's review_requested events over REST.
func (c lifecycleClient) requestEvents(number any) []string {
	c.t.Helper()
	var rest []string
	for _, e := range c.list(c.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/issues/%v/events", number), "")) {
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
	tell(t, h.f, ownerEvent("team_repo_added", `{"org":"acme","team":"engineering","repo":"acme/ledger","permission":"write"}`))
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
			told = append(told, h.askedIn(d))
		}
		if !slices.Equal(told, step.want) {
			t.Errorf("%s: told %q, want %q", step.name, told, step.want)
		}
	}
	checkWebhookReplay(t, h.f)
}

// askedIn is a delivery's action and whom it asks, or its open question where
// it is withheld. It is alice's, about the pull request as REST has it.
func (h *pullHooks) askedIn(d deliveryJSON) string {
	h.t.Helper()
	if d.State == "withheld" {
		_, question, _ := strings.Cut(d.Reason, "open question ")
		return d.Action + " " + strings.TrimSuffix(question, ")")
	}
	body := decodeBody(h.t, d)
	if asObject(body["sender"])["login"] != world.Alice {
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
	write("main", "docs/CODEOWNERS", "*.go @bob\n")
	for _, b := range []string{"plain", "stacked"} {
		h.branch(b, "main")
	}
	h.put(world.Alice, "plain", "plain.txt")
	h.put(world.Bob, "stacked", "stacked.go")
	h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Plain","head":"plain","base":"main"}`)    // 2
	h.rest(world.Bob, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Stacked","head":"stacked","base":"plain"}`) // 3

	token, tip, seq := world.Token(world.Alice), h.tip("plain"), h.f.twin.Status().Seq
	for name, c := range map[string]struct {
		got  reply
		want string
	}{
		"REST's merge into its head": {h.f.do(http.MethodPut, ledgerAPI+"/pulls/3/merge", token, ""), `CODEOWNERS: a change that brings in \"bob\", a code owner #2 of acme/ledger didn't ask`},
		"GraphQL's commit": {h.f.query(token, fmt.Sprintf(`mutation { createCommitOnBranch(input: {branch: {repositoryNameWithOwner: "acme/ledger", branchName: "plain"}, expectedHeadOid: %q, message: {headline: "Go"}, fileChanges: {additions: [{path: "b.go", contents: "Yg=="}]}}) { clientMutationId } }`, tip)),
			`CODEOWNERS: a change that brings in \"bob\"`},
		"GraphQL's update of refs": {h.f.query(token, fmt.Sprintf(`mutation { updateRefs(input: {repositoryId: %q, refUpdates: [{name: "refs/heads/plain", afterOid: %q, force: true}]}) { clientMutationId } }`,
			h.rest(world.Alice, http.MethodGet, ledgerAPI, "")["node_id"], h.tip("stacked"))), `CODEOWNERS: a change that brings in \"bob\"`},
	} {
		if !strings.Contains(c.got.body, c.want) || c.got.status != http.StatusNotImplemented && !strings.Contains(c.got.body, "NOT_IMPLEMENTED") || h.f.twin.Status().Seq != seq {
			t.Errorf("%s: %d %s (seq %d, was %d)", name, c.got.status, c.got.body, h.f.twin.Status().Seq, seq)
		}
	}

	h.branch("bots", "main")
	h.rest(world.Alice, http.MethodPut, ledgerAPI+"/contents/.github/CODEOWNERS", fmt.Sprintf(`{"message":"Bot","content":%q,"branch":"bots"}`, base64.StdEncoding.EncodeToString([]byte("* @reviewer[bot]\n"))))
	if r := h.f.do(http.MethodGet, errors+"?ref=bots", token, ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "@reviewer[bot], an App's bot, as an owner") {
		t.Errorf("a bot: %d %s", r.status, r.body)
	}
	// On the Free plan a private repository's file asks nobody.
	tell(t, h.f, `{"actor":"twin","type":"org_plan_set","payload":{"org":"acme","name":"free","space":976562499,"private_repos":10000,"seats":10}}`)
	if r := h.f.do(http.MethodGet, errors, token, ""); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "a file that has no effect") {
		t.Errorf("on Free: %d %s", r.status, r.body)
	}
	h.branch("free", "main")
	h.put(world.Alice, "free", "free.go")
	if p := h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Free","head":"free","base":"main"}`); len(logins(p["requested_reviewers"])) != 0 {
		t.Errorf("on Free: asks %v", p["requested_reviewers"])
	}
}
