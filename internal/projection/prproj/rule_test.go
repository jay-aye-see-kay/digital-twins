package prproj_test

import (
	"errors"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// checking requires contexts of a branch; reviewing requires approvals.
func checking(contexts ...string) prdomain.ProtectionRule {
	c := &prdomain.ChecksRule{}
	for _, name := range contexts {
		c.Required = append(c.Required, prdomain.RequiredCheck{Context: name})
	}
	return prdomain.ProtectionRule{Checks: c}
}

func reviewing(approvals int) prdomain.ProtectionRule {
	return prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: approvals}}
}

// A rule keeps its ID and creator however it is edited, its pattern too; one
// made again is another.
func TestBranchRuleIdentity(t *testing.T) {
	t.Parallel()
	const repo = "acme/api"
	w := acmeAPI()
	w.Do("alice", orgdomain.CollaboratorPermissionChanged{Repo: repo, User: "bob", Permission: orgdomain.Admin})
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	tw.replay(events, nil)
	tell := func(actor string, p eventlog.Payload) string {
		t.Helper()
		ev, err := tw.log.Append(eventlog.Draft{Actor: actor, At: w.Now(), Payload: p})
		if err != nil {
			t.Fatal(err)
		}
		return strconv.FormatInt(ev.Seq, 10)
	}
	want := func(want ...string) {
		t.Helper()
		if got := tw.strings(`SELECT r.id || ' ' || pattern || ' ' || login FROM branch_rules r JOIN actors a ON a.id = r.creator_id ORDER BY r.id`); !slices.Equal(got, want) {
			t.Fatalf("branch rules: got %v, want %v", got, want)
		}
	}
	first := tell("alice", prdomain.BranchProtectionRuleCreated{Repo: repo, Pattern: "main", Rule: checking("build")})
	want(first + " main alice")
	tell("bob", prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: "main", Rule: reviewing(1)})
	want(first + " main alice")
	tell("bob", prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: "main", NewPattern: "m*", Rule: reviewing(1)})
	want(first + " m* alice")
	tell("alice", prdomain.BranchProtectionRuleDeleted{Repo: repo, Pattern: "m*"})
	want()
	again := tell("bob", prdomain.BranchProtectionRuleCreated{Repo: repo, Pattern: "main", Rule: checking("build")})
	want(again + " main bob")
}

// A story's RequireReviews and RequireChecks each change half of a branch's
// rule: one event each, the last half's clearing a deletion.
func TestStoryRequiresHalves(t *testing.T) {
	t.Parallel()
	w := acmeAPI()
	before, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	build := prdomain.RequiredCheck{Context: "build"}
	w.Repo("acme/api").By("alice").
		RequireChecks("main", true, build).RequireReviews("main", 1, true).RequireChecks("main", false).
		RequireReviews("main", 0, true).RequireReviews("main", 0, false).RequireReviews("main", 2, false)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	reviews := func(n int, stale bool) *prdomain.ReviewRule {
		return &prdomain.ReviewRule{Approvals: n, DismissStale: stale}
	}
	checks := &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{build}}
	edited := func(r prdomain.ProtectionRule) eventlog.Payload {
		return prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: r}
	}
	want := []eventlog.Payload{
		prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Checks: checks}},
		edited(prdomain.ProtectionRule{Checks: checks, Reviews: reviews(1, true)}),
		edited(prdomain.ProtectionRule{Reviews: reviews(1, true)}),
		edited(prdomain.ProtectionRule{Reviews: reviews(0, true)}),
		prdomain.BranchProtectionRuleDeleted{Repo: "acme/api", Pattern: "main"},
		prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "main", Rule: reviewing(2)},
	}
	got := events[len(before):]
	if len(got) != len(want) {
		t.Fatalf("%d events, want %d", len(got), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i].Payload, want[i]) {
			t.Errorf("event %d: %+v, want %+v", i, got[i].Payload, want[i])
		}
	}
}

// The rule each branch gets as rules, branches and bases come and go, and
// what an open pull request's base asks of it. The oracle compares it with the
// domain's after every event.
func TestEffectiveRules(t *testing.T) {
	t.Parallel()
	const repo = "acme/api"
	w := acmeAPI()
	api := w.Repo(repo).By("alice")
	step := func(name string, pull string, effective ...string) {
		t.Helper()
		events, err := w.Events()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		checkDomainAgreement(t, events, []string{repo})
		tw := newTwin(t)
		tw.replay(events, nil)
		if got := tw.strings(`SELECT branch || '=' || pattern FROM branch_protection ORDER BY branch`); !slices.Equal(got, effective) {
			t.Errorf("%s: got %q, want %q", name, got, effective)
		}
		if got := tw.strings(`SELECT base_branch || ', ' || COALESCE(review_decision, 'undecided') || ', ' || COALESCE(checks_gate, 'ungated') FROM pulls`); len(got) > 0 && got[0] != pull {
			t.Errorf("%s: the pull request is %q, want %q", name, got[0], pull)
		}
	}
	const required = prproj.DecisionReviewRequired
	api.Protect("release/*", reviewing(1)).Protect("*/1.0", checking("build"))
	step("before the branch", "")
	api.CreateRef(gitmodel.HeadsPrefix+"release/1.0", "main")
	step("a branch made later", "", "release/1.0=release/*")
	api.Branch("fix").From("main").By("bob").Push(story.Commit("Fix").File("fix.txt", "f\n"))
	api.OpenPR("bob", "Fix").Head("fix").Base("release/1.0").Number()
	step("a pull request", "release/1.0, "+required+", ungated", "release/1.0=release/*")
	api.Protect("release/1.0", checking("test"))
	step("exact over wildcard", "release/1.0, undecided, blocked", "release/1.0=release/1.0")
	api.Unprotect("release/1.0")
	step("the exact one deleted", "release/1.0, "+required+", ungated", "release/1.0=release/*")
	api.Unprotect("release/*")
	step("the older wildcard deleted", "release/1.0, undecided, blocked", "release/1.0=*/1.0")
	api.RenameBranch("release/1.0", "release/1.1")
	step("renamed off a wildcard", "release/1.1, undecided, ungated")
	api.RenameBranch("release/1.1", "beta/1.0")
	step("renamed onto a wildcard", "beta/1.0, undecided, blocked", "beta/1.0=*/1.0")
	w.Do("alice", prdomain.BranchProtectionRuleEdited{Repo: repo, Pattern: "*/1.0", NewPattern: "main", Rule: reviewing(1)})
	step("the pattern changed", "beta/1.0, undecided, ungated", "main=main")
	main := "main"
	w.Do("bob", prdomain.PREdited{Repo: repo, Number: 1, Base: &main})
	step("retargeted", "main, "+required+", ungated", "main=main")
}

// Everything a rule can say is stored, those settings the domain refuses
// until their effect is built included: whoever builds one finds it here.
func TestWholeRuleIsStored(t *testing.T) {
	t.Parallel()
	w := story.New(start(), story.WithStep(time.Second))
	w.User("alice")
	w.User("bob")
	acme := w.Org("acme", "alice")
	acme.App("mender", "Mender")
	acme.Repo("api").AutoInit()
	w.Do("alice", orgdomain.TeamCreated{Org: "acme", Name: "Crew"})
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	rule := prdomain.ProtectionRule{
		Reviews: &prdomain.ReviewRule{
			Approvals: 2, DismissStale: true, CodeOwners: true, LastPush: true,
			Dismissers: &prdomain.ActorList{Users: []string{"bob"}, Teams: []string{"crew"}, Apps: []string{"mender"}},
			Bypassers:  &prdomain.ActorList{Users: []string{"alice"}},
		},
		Checks:        &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: "b"}, {Context: "a"}}},
		Conversations: true, Signatures: true, LinearHistory: true, EnforceAdmins: true, Lock: true, ForkSyncing: true,
		Pushers: &prdomain.ActorList{}, BlockCreations: true, ForcePushes: true, Deletions: true,
		MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Rebase, Grouping: prdomain.HeadGreen, MaxBuild: 1, MinMerge: 2, MinMergeWait: 3, MaxMerge: 4, CheckTimeout: 5},
	}
	events = append(events, eventlog.Event{
		Seq: int64(len(events) + 1), At: w.Now(), Actor: "alice",
		Payload: prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "main", Rule: rule},
	})
	tw := newTwin(t)
	if err := tw.proj.Rebuild(events); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string][]string{
		`SELECT approvals || ':' || (reviews + dismiss_stale + code_owners + last_push + restrict_dismissals + checks + strict + conversations + signatures +
			linear_history + enforce_admins + lock + fork_syncing + restrict_pushes + block_creations + force_pushes + deletions) FROM branch_rules`: {"2:17"},
		`SELECT context FROM required_checks ORDER BY position`: {"b", "a"},
		`SELECT list || ' ' || COALESCE(a.login, t.slug) FROM branch_rule_actors x LEFT JOIN actors a ON a.id = x.actor_id
			LEFT JOIN teams t ON t.id = x.team_id ORDER BY list, position`: {
			"reviews.bypassers alice", "reviews.dismissers bob", "reviews.dismissers mender[bot]", "reviews.dismissers crew",
		},
		`SELECT branch FROM branch_protection`: {"main"},
	} {
		if got := tw.strings(query); !slices.Equal(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", query, got, want)
		}
	}
	// And read back whole, as a write that changes part of it starts from.
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	got, ok, err := r.Protection(t.Context(), "alice", repoID(t, tw, "acme/api"), "main")
	if err != nil || !ok || got.Pattern != "main" || !reflect.DeepEqual(got.Rule, rule) {
		t.Errorf("read back: %v %v\n got %+v\nwant %+v", ok, err, got, rule)
	}
	if got, ok, err := r.Protection(t.Context(), "alice", repoID(t, tw, "acme/api"), "other"); ok || err != nil {
		t.Errorf("another branch's rule: %+v %v", got, err)
	}
}

func TestBranchRenameOntoDeletedNameWithRule(t *testing.T) {
	t.Parallel()
	const repo, from, to = "acme/api", "source", "target"
	for _, tc := range []struct {
		name       string
		targetRule prdomain.ProtectionRule
		sourceRule bool
		clear      bool
	}{
		{"would combine checks and reviews", reviewing(1), true, false},
		{"would collide with another checks rule", checking("build"), true, false},
		{"would inherit a rule", checking("build"), false, false},
		{"can move a rule onto a cleared name", checking("build"), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := acmeAPI()
			api := w.Repo(repo).By("alice")
			api.CreateRef(gitmodel.HeadsPrefix+from, "main").CreateRef(gitmodel.HeadsPrefix+to, "main")
			if tc.sourceRule {
				api.RequireChecks(from, false, prdomain.RequiredCheck{Context: "test"})
			}
			tc.targetRule.Deletions = !tc.clear // so the name can go
			api.Protect(to, tc.targetRule)
			if tc.clear {
				api.RequireChecks(to, false)
			}
			api.DeleteRef(gitmodel.HeadsPrefix + to)
			events, err := w.Events()
			if err != nil {
				t.Fatal(err)
			}
			tw := newTwin(t)
			tw.replay(events, nil)
			before := tw.dump()
			_, err = tw.log.Append(eventlog.Draft{Actor: "alice", At: w.Now(), Payload: prdomain.BranchRenamed{Repo: repo, Branch: from, NewName: to}})
			if tc.clear {
				if err != nil {
					t.Fatalf("rename onto cleared name: %v", err)
				}
				if got := tw.strings(`SELECT pattern || ':' || context FROM required_checks c JOIN branch_rules r ON r.id = c.rule_id`); !slices.Equal(got, []string{to + ":test"}) {
					t.Fatalf("renamed checks: %v", got)
				}
				return
			}
			assertBranchRenameRefused(t, tw, err, len(events), before)
		})
	}
}

func assertBranchRenameRefused(t *testing.T, tw *twin, err error, eventCount int, before string) {
	t.Helper()
	if !errors.Is(err, prdomain.ErrRefUnmodelled) || !errors.Is(err, eventlog.ErrInvalid) {
		t.Fatalf("rename onto a name with a surviving rule: got %v, want an unmodelled ref operation", err)
	}
	if got := len(tw.log.Events()); got != eventCount {
		t.Fatalf("refused rename appended an event: got %d events, want %d", got, eventCount)
	}
	if tw.dump() != before {
		t.Fatal("refused rename changed the projection")
	}
}
