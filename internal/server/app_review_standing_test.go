package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// What an App's verdict counts for (card 156,
// docs/app-writers.md#who-a-verdict-counts-for), over the public server.
// Offline and inferred: no recording has a bot's verdict.

// verdictWorld is acme/shop#1 in one twin, written to through one API.
type verdictWorld struct {
	f    *fixture
	apps apptest.Issuer
	api  reviewAPI
	// people plays the Apps by people who stand as they do: bob has write, as
	// mender has contents:write, and dana reads, as gate does.
	people bool
	// revoked has the tokens revoked before the merge.
	revoked bool
	// tokens are the installation tokens that wrote.
	tokens []string
	// rule is main's, as the case has made it.
	rule prdomain.ProtectionRule
}

// step is something that happens to it.
type step func(t *testing.T, w *verdictWorld)

// by is a review with a new token of an App, or by a person.
func by(who, event string) step {
	return func(t *testing.T, w *verdictWorld) {
		t.Helper()
		token := world.Token(who)
		if slices.Contains([]string{world.Mender, world.Gate, world.Critic}, who) {
			if w.people {
				token = world.Token(map[string]string{world.Mender: world.Bob, world.Gate: world.Dana}[who])
			} else {
				token = w.apps.Token(who, world.Org, apptest.Ask{}).Token
				w.tokens = append(w.tokens, token)
			}
		}
		if _, a := w.api.review(t, w.f, token, world.RepoShop, 1, event, "x"); a.refused != "" {
			t.Fatalf("%s's %s: %+v", who, event, a)
		}
	}
}

// happens is events told to the twin.
func happens(jsonl string) step {
	return func(t *testing.T, w *verdictWorld) { t.Helper(); w.f.tell(jsonl) }
}

// ruled has main's rule require so many approvals, whatever else it asks.
func ruled(approvals int) step {
	return func(t *testing.T, w *verdictWorld) {
		t.Helper()
		w.protect(t, func(r *prdomain.ProtectionRule) { r.Reviews = &prdomain.ReviewRule{Approvals: approvals} })
	}
}

// protect changes main's rule, which the case's first change makes.
func (w *verdictWorld) protect(t *testing.T, change func(*prdomain.ProtectionRule)) {
	t.Helper()
	typ := prdomain.TypeBranchProtectionRuleEdited
	if w.rule == (prdomain.ProtectionRule{}) {
		typ = prdomain.TypeBranchProtectionRuleCreated
	}
	change(&w.rule)
	rule, err := json.Marshal(w.rule)
	if err != nil {
		t.Fatal(err)
	}
	w.f.tell(fmt.Sprintf(`{"actor":"owen","type":%q,"payload":{"repo":"acme/shop","pattern":"main","rule":%s}}`, typ, rule))
}

// onto moves the pull request to another base branch.
func onto(branch string) step {
	return func(t *testing.T, w *verdictWorld) {
		t.Helper()
		if r := w.f.do(http.MethodPatch, shopPull, world.Token(world.Alice), fmt.Sprintf(`{"base":%q}`, branch)); r.status != http.StatusOK {
			t.Fatalf("the base %s: %d %s", branch, r.status, r.body)
		}
	}
}

// granted changes what an App's installation holds: its contents, on the
// repository named.
func granted(app, org, contents, repo string) step {
	perms := fmt.Sprintf(`{"checks":"write","contents":%q,"metadata":"read","pull_requests":"write"}`, contents)
	owner := world.Owner
	if org == world.OtherOrg {
		owner = world.Frank
	}
	return happens(eventlog.By("owen", orgdomain.AppPermissionsChanged{App: app, Permissions: RAW(perms)}),
		eventlog.By(owner, orgdomain.AppInstallationChanged{App: app, Org: org, Selection: orgdomain.SelectionSelected, Repos: []string{repo}, Permissions: RAW(perms)}))
}

func uninstalled(app string) step {
	return happens(eventlog.By("owen", orgdomain.AppUninstalled{App: app, Org: "acme"}))
}

// dismissed is bob dismissing the last review.
func dismissed(t *testing.T, w *verdictWorld) {
	t.Helper()
	var list []struct {
		ID     int64
		NodeID string `json:"node_id"`
	}
	bob := world.Token(world.Bob)
	readerDecode(t, w.f.do(http.MethodGet, shopPull+"/reviews", bob, ""), http.StatusOK, &list)
	last := list[len(list)-1]
	if _, a := w.api.dismiss(t, w.f, bob, commentID{last.NodeID, last.ID}, "Not this one"); a.refused != "" {
		t.Fatalf("bob dismisses %+v: %+v", last, a)
	}
}

// checked requires a status on main and reports it on the head.
func checked(state string) step {
	return func(t *testing.T, w *verdictWorld) {
		t.Helper()
		w.protect(t, func(r *prdomain.ProtectionRule) {
			r.Checks = &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "build"}}}
		})
		if r := w.f.do(http.MethodPost, "/repos/acme/shop/statuses/"+shopHead(t, w.f), world.Token(world.Alice), fmt.Sprintf(`{"context":"build","state":%q}`, state)); r.status != http.StatusCreated {
			t.Fatalf("the status: %d %s", r.status, r.body)
		}
	}
}

// unknownDecision is a decision refused by name.
const unknownDecision = "not implemented"

// verdictView is what acme/shop#1's reviews come to, for one viewer.
type verdictView struct {
	Decision, Merge           string
	Latest, Opinions, Writers []string
}

func viewVerdicts(t *testing.T, f *fixture, token string) verdictView {
	t.Helper()
	const list = `(first: 50) { nodes { state author { login } } }`
	r := f.query(token, `{ repository(owner: "acme", name: "shop") { pullRequest(number: 1) { title reviewDecision mergeStateStatus
		latestReviews`+list+` latestOpinionatedReviews`+list+` writers: latestOpinionatedReviews(first: 50, writersOnly: true) { nodes { state author { login } } } } } }`)
	type nodes struct{ Nodes []graphReviewNode }
	var out struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					Title                                            string
					ReviewDecision                                   *string
					MergeStateStatus                                 string
					LatestReviews, LatestOpinionatedReviews, Writers nodes
				}
			}
		}
		Errors []struct {
			Type, Message string
			Path          []any
		}
	}
	readerDecode(t, r, http.StatusOK, &out)
	pr := out.Data.Repository.PullRequest
	got := verdictView{"", pr.MergeStateStatus, briefly(pr.LatestReviews.Nodes), briefly(pr.LatestOpinionatedReviews.Nodes), briefly(pr.Writers.Nodes)}
	if pr.ReviewDecision != nil {
		got.Decision = *pr.ReviewDecision
	}
	if len(out.Errors) > 0 {
		// Only the one field is refused.
		e := out.Errors[0]
		if len(out.Errors) != 1 || e.Type != "NOT_IMPLEMENTED" || !strings.Contains(e.Message, "an App's review") ||
			!reflect.DeepEqual(e.Path, []any{"repository", "pullRequest", "reviewDecision"}) || pr.ReviewDecision != nil || pr.Title == "" {
			t.Errorf("the decision refused: %s", r.body)
		}
		got.Decision = unknownDecision
	}
	for _, version := range []string{restDefault, restNext} {
		var pull struct {
			State string `json:"mergeable_state"`
		}
		readerDecode(t, restComments(version).send(t, f, token, http.MethodGet, shopPull, ""), http.StatusOK, &pull)
		if strings.ToUpper(pull.State) != got.Merge {
			t.Errorf("REST %s's mergeable_state is %q, GraphQL's %q", version, pull.State, got.Merge)
		}
	}
	return got
}

// mergeAs merges acme/shop#1 as the token over REST or GraphQL.
func mergeAs(t *testing.T, f *fixture, token string, graph bool) answer {
	t.Helper()
	if !graph {
		return restAnswer(t, f.do(http.MethodPut, shopPull+"/merge", token, `{}`), http.StatusOK)
	}
	var out struct{ PullRequest struct{ State string } }
	return graphComments{}.send(t, f, token, "mergePullRequest", fmt.Sprintf(`pullRequestId: %q`, issueNode(t, f, world.RepoShop, 1)), `pullRequest { state }`, &out)
}

// The refusals of a merge.
const (
	needsApproval  = "At least "
	needsCheck     = "Required status check"
	mergeUnclear   = "an App's review without contents:write"
	mergesNoReason = ""
)

// verdictCase is what happens to acme/shop#1, and what it comes to: the last
// verdicts, those of reviewers with write, and how bob's merge is refused.
type verdictCase struct {
	name              string
	steps             []step
	decision, merge   string
	opinions, writers []string
	refused           string
}

// run plays the case, reads it as several people, and has bob merge.
func (c verdictCase) run(t *testing.T, w *verdictWorld) {
	t.Helper()
	for _, s := range c.steps {
		s(t, w)
	}
	want := verdictView{Decision: c.decision, Merge: c.merge, Opinions: c.opinions, Writers: c.writers}
	if w.people {
		want.Opinions, want.Writers = asPeople(c.opinions), asPeople(c.writers)
	}
	check := func(f *fixture, when string) verdictView {
		t.Helper()
		got := viewVerdicts(t, f, world.Token(world.Owner))
		if got.Decision != want.Decision || got.Merge != want.Merge || !slices.Equal(got.Opinions, want.Opinions) || !slices.Equal(got.Writers, want.Writers) {
			t.Errorf("%s: %+v\nwant %+v", when, got, want)
		}
		for _, o := range want.Opinions { // submitted is visible, counted or not
			if !slices.Contains(got.Latest, o) {
				t.Errorf("%s: latestReviews %q lacks %q", when, got.Latest, o)
			}
		}
		return got
	}
	was := check(w.f, "now")
	if other := viewVerdicts(t, w.f, world.Token(world.Dana)); !reflect.DeepEqual(other, was) {
		t.Errorf("dana reads %+v, the owner %+v", other, was)
	}
	worlds := []*fixture{w.f}
	if w.revoked {
		for _, tok := range w.tokens { // 401 for one whose App is uninstalled
			if r := w.f.do(http.MethodDelete, "/installation/token", tok, ""); r.status != http.StatusNoContent && r.status != http.StatusUnauthorized {
				t.Fatalf("revoke: %d %s", r.status, r.body)
			}
		}
		check(w.f, "its tokens revoked")
	}
	c.merges(t, w, worlds)
}

// merges has bob merge: in each of the worlds through the case's API, or
// refused over both.
func (c verdictCase) merges(t *testing.T, w *verdictWorld, worlds []*fixture) {
	t.Helper()
	bob := world.Token(world.Bob)
	_, graph := w.api.(graphReviews)
	if c.refused == mergesNoReason {
		for _, f := range worlds {
			if a := mergeAs(t, f, bob, graph); a.refused != "" {
				t.Errorf("bob merges: %+v", a)
			}
		}
		return
	}
	twintest.WantNothingAppended(t, w.f.twin, func() {
		for _, graph := range []bool{true, false} {
			a := mergeAs(t, w.f, bob, graph)
			code := map[bool]string{true: "UNPROCESSABLE", false: "405"}[graph]
			if c.refused == mergeUnclear {
				code = map[bool]string{true: "NOT_IMPLEMENTED", false: "501"}[graph]
			}
			if a.refused != code || !strings.Contains(a.message, c.refused) {
				t.Errorf("bob merges: %+v, want %s %q", a, code, c.refused)
			}
		}
	})
}

// asPeople is verdicts by the people who play the Apps.
func asPeople(verdicts []string) []string {
	out := make([]string, len(verdicts))
	for i, v := range verdicts {
		out[i] = strings.NewReplacer("mender ", "bob ", "gate ", "dana ").Replace(v)
	}
	slices.Sort(out)
	return out
}

// How runVerdicts plays its cases: by Apps, by Apps whose tokens are then revoked, or by the people
// who stand as they do.
const (
	once     = "once"
	revoked  = "revoked"
	byPeople = "by people"
)

func runVerdicts(t *testing.T, cases []verdictCase, how string) {
	t.Helper()
	// The cases take the APIs in turn to write, which TestAppReviewSubmission
	// compares; each is read, and its merge refused, over both.
	apis := []reviewAPI{restReviews{restDefault}, graphReviews{}, restReviews{restNext}}
	for i, c := range cases {
		api := apis[i%len(apis)]
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, apps := newMarkerWriters(t)
			c.run(t, &verdictWorld{f: f, apps: apps, api: api, people: how == byPeople, revoked: how == revoked})
		})
	}
}

// TestAppVerdictCounts: an App with contents:write counts as a person with
// write does, and one without is seen approving a pull request that needs
// approvals and not counted, as a person who only reads is. Each case is
// played by Apps, and the first six by those people too, with the same
// outcome. The rest needn't be: Decide adds up voters, not Apps or people
// (TestVoterCounts says who is which), and people's own decisions are
// TestReviewDecisionUnderARule's and its neighbours'.
func TestAppVerdictCounts(t *testing.T) {
	t.Parallel()
	stale := happens(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/shop", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}}})...)
	push := happens(pushShop()...)
	menders, gates := []string{"mender APPROVED"}, []string{"gate APPROVED"}
	objects := []string{"mender CHANGES_REQUESTED"}
	shared := []verdictCase{
		{"one required, approved", []step{ruled(1), by(world.Mender, approve)}, stateApproved, "CLEAN", menders, menders, ""},
		{"one required, changes requested", []step{ruled(1), by(world.Mender, requestChanges)}, stateChanges, "BLOCKED", objects, objects, needsApproval + "1"},
		{"one required, approved without contents:write", []step{ruled(1), by(world.Gate, approve)}, "REVIEW_REQUIRED", "BLOCKED", gates, nil, needsApproval + "1"},
		{"two required, the other without contents:write", []step{ruled(2), by(world.Mender, approve), by(world.Gate, approve)}, "REVIEW_REQUIRED", "BLOCKED", []string{"gate APPROVED", "mender APPROVED"}, menders, needsApproval + "2"},
		{"pushed, stale approvals dismissed", []step{stale, by(world.Mender, approve), push}, "REVIEW_REQUIRED", "BLOCKED", nil, nil, needsApproval},
		{"its approval dismissed by a person", []step{ruled(1), by(world.Mender, approve), dismissed}, "REVIEW_REQUIRED", "BLOCKED", nil, nil, needsApproval},
	}
	t.Run("Apps", func(t *testing.T) { t.Parallel(); runVerdicts(t, shared, revoked) })
	t.Run("people", func(t *testing.T) { t.Parallel(); runVerdicts(t, shared, byPeople) })
	runVerdicts(t, []verdictCase{
		{"no rule, approved", []step{by(world.Mender, approve)}, stateApproved, "CLEAN", menders, menders, ""},
		{"no rule, changes requested", []step{by(world.Mender, requestChanges)}, stateChanges, "CLEAN", objects, objects, ""},
		{"none required, approved", []step{ruled(0), by(world.Mender, approve)}, stateApproved, "CLEAN", menders, menders, ""},
		{"none required, changes requested", []step{ruled(0), by(world.Mender, requestChanges)}, stateChanges, "CLEAN", objects, objects, ""},
		{"one required, approved by both", []step{ruled(1), by(world.Gate, approve), by(world.Mender, approve)}, stateApproved, "CLEAN", []string{"gate APPROVED", "mender APPROVED"}, menders, ""},
		{"two required, one approval", []step{ruled(2), by(world.Mender, approve)}, "REVIEW_REQUIRED", "BLOCKED", menders, menders, needsApproval + "2"},
		{"two required, the other a person's", []step{ruled(2), by(world.Mender, approve), by(world.Owner, approve)}, stateApproved, "CLEAN", []string{"mender APPROVED", "owen APPROVED"}, []string{"mender APPROVED", "owen APPROVED"}, ""},
		{"two required, approved twice by one", []step{ruled(2), by(world.Mender, approve), by(world.Mender, approve)}, "REVIEW_REQUIRED", "BLOCKED", menders, menders, needsApproval + "2"},
		{"approved beside a person's change request", []step{ruled(1), by(world.Mender, approve), by(world.Owner, requestChanges)}, stateChanges, "BLOCKED", []string{"mender APPROVED", "owen CHANGES_REQUESTED"}, []string{"mender APPROVED", "owen CHANGES_REQUESTED"}, needsApproval},
		{"changes requested beside a person's approval", []step{ruled(1), by(world.Mender, requestChanges), by(world.Owner, approve)}, stateChanges, "BLOCKED", []string{"mender CHANGES_REQUESTED", "owen APPROVED"}, []string{"mender CHANGES_REQUESTED", "owen APPROVED"}, needsApproval},
		{"changes requested, then approved", []step{ruled(1), by(world.Mender, requestChanges), by(world.Mender, justComment), by(world.Mender, approve)}, stateApproved, "CLEAN", menders, menders, ""},
		{"approved, then changes requested", []step{ruled(1), by(world.Mender, approve), by(world.Mender, requestChanges)}, stateChanges, "BLOCKED", objects, objects, needsApproval},
		{"pushed, stale approvals kept", []step{ruled(1), by(world.Mender, approve), push}, stateApproved, "CLEAN", menders, menders, ""},
		{"pushed, stale ones dismissed, approved again", []step{stale, by(world.Mender, approve), push, by(world.Mender, approve)}, stateApproved, "CLEAN", menders, menders, ""},
		{"pushed, a change request is never stale", []step{stale, by(world.Mender, requestChanges), push}, stateChanges, "BLOCKED", objects, objects, needsApproval},
		{"pushed, an uncounted approval is stale too", []step{stale, by(world.Gate, approve), push}, "REVIEW_REQUIRED", "BLOCKED", nil, nil, needsApproval},
		{"its change request dismissed by a person", []step{ruled(1), by(world.Owner, approve), by(world.Mender, requestChanges), dismissed}, stateApproved, "CLEAN", []string{"owen APPROVED"}, []string{"owen APPROVED"}, ""},
		{"approved, a required check failing", []step{ruled(1), by(world.Mender, approve), checked("failure")}, stateApproved, "BLOCKED", menders, menders, needsCheck},
		{"approved, a required check passing", []step{ruled(1), by(world.Mender, approve), checked("success")}, stateApproved, "CLEAN", menders, menders, ""},
		{"not counted, a required check passing", []step{ruled(1), by(world.Gate, approve), checked("success")}, "REVIEW_REQUIRED", "BLOCKED", gates, nil, needsApproval},
		{"changes requested, a required check passing", []step{ruled(1), by(world.Mender, requestChanges), checked("success")}, stateChanges, "BLOCKED", objects, objects, needsApproval},
	}, once)
}

// TestTwoAppVerdicts: two Apps with contents:write are two reviewers.
func TestTwoAppVerdicts(t *testing.T) {
	t.Parallel()
	pushes := granted(world.Critic, world.Org, "write", "shop")
	both := []string{"critic APPROVED", "mender APPROVED"}
	split := []string{"critic CHANGES_REQUESTED", "mender APPROVED"}
	runVerdicts(t, []verdictCase{
		{"both approve", []step{pushes, ruled(2), by(world.Mender, approve), by(world.Critic, approve)}, stateApproved, "CLEAN", both, both, ""},
		{"one objects", []step{pushes, ruled(1), by(world.Mender, approve), by(world.Critic, requestChanges)}, stateChanges, "BLOCKED", split, split, needsApproval},
	}, once)
}

// TestAppVerdictLaterChanges: what an accepted verdict counts for once its
// base branch's rule, or its App's installation, changes. It is judged as
// things are now, as a person's is. Where that comes to a case the contract
// calls unknown (a verdict without contents:write, but an approval where
// approvals are required) and the answer turns on it, reviewDecision is
// refused by name, and so is a merge if the rule's answer does too.
func TestAppVerdictLaterChanges(t *testing.T) {
	t.Parallel()
	menders, gates := []string{"mender APPROVED"}, []string{"gate APPROVED"}
	objects := []string{"mender CHANGES_REQUESTED"}
	split := []string{"mender CHANGES_REQUESTED", "owen APPROVED"}
	owens := []string{"owen APPROVED"}
	reduced, raised := granted(world.Mender, world.Org, "read", "shop"), granted(world.Mender, world.Org, "write", "shop")
	releaseRule := happens(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/shop", Pattern: "release", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: false}}})...)
	reinstalled := happens(eventlog.By("owen", orgdomain.AppInstalled{App: "mender", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "write", "metadata": "read", "pull_requests": "write"}}))
	mixed := func(then ...step) []step {
		return append([]step{ruled(1), by(world.Mender, requestChanges), by(world.Owner, approve)}, then...)
	}
	runVerdicts(t, []verdictCase{
		// A rule after the verdict: as if it had been there.
		{"approved, then a rule", []step{by(world.Mender, approve), ruled(1)}, stateApproved, "CLEAN", menders, menders, ""},
		{"changes requested, then a rule", []step{by(world.Mender, requestChanges), ruled(1)}, stateChanges, "BLOCKED", objects, objects, needsApproval},
		{"approved, then onto a rule", []step{releaseRule, by(world.Mender, approve), onto("release")}, stateApproved, "CLEAN", menders, menders, ""},
		{"changes requested, then onto a rule", []step{releaseRule, by(world.Mender, requestChanges), onto("release")}, stateChanges, "BLOCKED", objects, objects, needsApproval},
		{"approved, then two required", []step{ruled(1), by(world.Mender, approve), ruled(2)}, "REVIEW_REQUIRED", "BLOCKED", menders, menders, needsApproval + "2"},

		// The rule gone after an approval that didn't count.
		{"not counted, then no approval required", []step{ruled(1), by(world.Gate, approve), ruled(0)}, unknownDecision, "CLEAN", gates, nil, ""},
		{"not counted, no rule, but a person decides", []step{ruled(1), by(world.Gate, approve), ruled(0), by(world.Owner, approve)}, stateApproved, "CLEAN", []string{"gate APPROVED", "owen APPROVED"}, owens, ""},
		{"counted, then no approval required", []step{ruled(1), by(world.Mender, approve), ruled(0)}, stateApproved, "CLEAN", menders, menders, ""},

		// The installation's grant.
		{"approved, then reduced", []step{ruled(1), by(world.Mender, approve), reduced}, "REVIEW_REQUIRED", "BLOCKED", menders, nil, needsApproval},
		{"approved without a rule, then reduced", []step{by(world.Mender, approve), reduced}, unknownDecision, "CLEAN", menders, nil, ""},
		{"changes requested without a rule, then reduced", []step{by(world.Mender, requestChanges), reduced}, unknownDecision, "CLEAN", objects, nil, ""},
		{"changes requested, then reduced, unmet either way", []step{ruled(1), by(world.Mender, requestChanges), reduced}, unknownDecision, "BLOCKED", objects, nil, needsApproval},
		{"… a required check failing", mixed(reduced, checked("failure")), unknownDecision, "BLOCKED", split, owens, mergeUnclear},
		{"… then dismissed by a person", []step{ruled(1), by(world.Owner, approve), by(world.Mender, requestChanges), reduced, dismissed}, stateApproved, "CLEAN", owens, owens, ""},
		{"… then approved again", mixed(reduced, by(world.Mender, approve)), stateApproved, "CLEAN", []string{"mender APPROVED", "owen APPROVED"}, owens, ""},
		{"… then raised again", mixed(reduced, raised), stateChanges, "BLOCKED", split, split, needsApproval},
		{"not counted, then raised", []step{ruled(1), by(world.Gate, approve), granted(world.Gate, world.Org, "write", "shop")}, stateApproved, "CLEAN", gates, gates, ""},

		// The installation gone, or no longer on the repository.
		{"approved, then uninstalled", []step{ruled(1), by(world.Mender, approve), uninstalled(world.Mender)}, "REVIEW_REQUIRED", "BLOCKED", menders, nil, needsApproval},
		{"approved, uninstalled and installed again", []step{ruled(1), by(world.Mender, approve), uninstalled(world.Mender), reinstalled}, stateApproved, "CLEAN", menders, menders, ""},
		{"changes requested, then not selected", mixed(granted(world.Mender, world.Org, "write", "api")), unknownDecision, "UNKNOWN", split, owens, mergeUnclear},

		// Another organisation's installation of the App says nothing here.
		{"not counted, its other installation raised", []step{ruled(1), by(world.Gate, approve), granted(world.Gate, world.OtherOrg, "write", "portal")}, "REVIEW_REQUIRED", "BLOCKED", gates, nil, needsApproval},
	}, once)
	// One of each kind of change: no verdict goes with the token that wrote it.
	runVerdicts(t, []verdictCase{
		{"not counted, then onto no rule", []step{ruled(1), by(world.Gate, approve), onto("release")}, unknownDecision, "CLEAN", gates, nil, ""},
		{"changes requested beside an approval, then reduced", mixed(reduced), unknownDecision, "UNKNOWN", split, owens, mergeUnclear},
		{"changes requested, then uninstalled", mixed(uninstalled(world.Mender)), unknownDecision, "UNKNOWN", split, owens, mergeUnclear},
		{"approved, then not selected", []step{ruled(1), by(world.Mender, approve), granted(world.Mender, world.Org, "write", "api")}, "REVIEW_REQUIRED", "BLOCKED", menders, nil, needsApproval},
	}, revoked)
}

// TestAppVerdictUnclearMerge: while a merge turns on an unknown verdict, each
// way to ask for one as a writer, and an admin's asynchronous one, is refused
// by name and appends nothing. An admin still merges past the rule.
func TestAppVerdictUnclearMerge(t *testing.T) {
	t.Parallel()
	f, apps := newMarkerWriters(t)
	w := &verdictWorld{f: f, apps: apps, api: restReviews{restDefault}}
	for _, s := range []step{ruled(1), by(world.Mender, requestChanges), by(world.Owner, approve), granted(world.Mender, world.Org, "read", "shop")} {
		s(t, w)
	}
	bob, owner := world.Token(world.Bob), world.Token(world.Owner)
	twintest.WantNothingAppended(t, f.twin, func() {
		for name, token := range map[string]string{"bob": bob, "the owner": owner} {
			if r := f.do(http.MethodPut, shopPull+"/merge-async", token, `{}`); r.status != http.StatusNotImplemented || !strings.Contains(r.body, mergeUnclear) {
				t.Errorf("%s merges asynchronously: %d %s", name, r.status, r.body)
			}
		}
	})
	if a := mergeAs(t, f, owner, false); a.refused != "" {
		t.Errorf("an admin merges: %+v", a)
	}
}

// TestAppVerdictOneBot: a verdict is the bot's, whichever token gave it: a
// later one, by another token, replaces it.
func TestAppVerdictOneBot(t *testing.T) {
	t.Parallel()
	eachReviewAPI(t, func(t *testing.T, f *fixture, apps apptest.Issuer, api reviewAPI) { //nolint:thelper // the test itself, run per API
		f.tell(eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/shop", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: false}}})...)
		first := apps.Token(world.Mender, world.Org, apptest.Ask{}).Token
		narrow := apps.Token(world.Mender, world.Org, apptest.Ask{Repositories: []string{"shop"}}).Token
		nodes := make([]string, 0, 2)
		for i, token := range []string{first, narrow} {
			event := []string{requestChanges, approve}[i]
			got, _ := accepted(t, f, world.Mender, token, func(token string) (reviewed, answer) {
				return api.review(t, f, token, world.RepoShop, 1, event, "x")
			})
			nodes = append(nodes, got.NodeID)
		}
		got := viewVerdicts(t, f, world.Token(world.Bob))
		if got.Decision != stateApproved || !slices.Equal(got.Opinions, []string{"mender APPROVED"}) || nodes[0] == nodes[1] {
			t.Errorf("%+v after %v", got, nodes)
		}
		var events []json.RawMessage
		for line := range strings.Lines(f.written()) {
			if strings.Contains(line, `"type":"review_submitted"`) && strings.Contains(line, `"mender[bot]"`) {
				events = append(events, json.RawMessage(line))
			}
		}
		if len(events) != 2 {
			t.Errorf("mender's events: %s", events)
		}
	})
}
