package prdomain_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Who gets past which block (docs/domain-branch-protection.md#who-gets-past):
// a row per actor and setting, a letter per block in the order of blocks.
// "." is held, "s" skipped, "A" an App that administers (B13), "E" a bypasser
// under a rule that includes admins (B12).
func TestWhoPasses(t *testing.T) {
	t.Parallel()
	blocks := []prdomain.Block{
		prdomain.BlockLock, prdomain.BlockRestricted, prdomain.BlockReviews, prdomain.BlockCodeOwners, prdomain.BlockLastPush, prdomain.BlockConversations,
		prdomain.BlockChecks, prdomain.BlockSignatures, prdomain.BlockBehind, prdomain.BlockLinearHistory, prdomain.BlockForcePush, prdomain.BlockDeletion,
	}
	letters := map[prdomain.Passage]string{prdomain.Applies: ".", prdomain.Skipped: "s", prdomain.AdminApp: "A", prdomain.EnforcedBypasser: "E"}
	rule := func(enforced bool) prdomain.ProtectionRule {
		return prdomain.ProtectionRule{
			EnforceAdmins: enforced,
			Reviews:       &prdomain.ReviewRule{Bypassers: &prdomain.ActorList{Users: []string{"Skipper"}, Teams: []string{"crew"}, Apps: []string{"helper"}}},
			Pushers:       &prdomain.ActorList{Users: []string{"pusher"}},
			ForcePushers:  &prdomain.ActorList{Users: []string{"forcer"}},
		}
	}
	person := func(login string, role orgdomain.Permission, teams ...string) prdomain.RuleActor {
		return prdomain.RuleActor{Login: login, Role: role, Teams: teams}
	}
	app := func(slug string, role orgdomain.Permission) prdomain.RuleActor {
		return prdomain.RuleActor{Login: slug, Bot: true, Role: role}
	}
	for _, c := range []struct {
		name          string
		actor         prdomain.RuleActor
		off, enforced string // enforce_admins
	}{
		{"a writer", person("bob", orgdomain.Write), "............", "............"},
		{"a maintainer", person("mia", orgdomain.Maintain), "............", "............"},
		{"an admin", person("alice", orgdomain.Admin), "ssssssssss..", ".s.........."},
		{"a listed user, in another case", person("skipper", orgdomain.Write), "..sss.......", "..EEE......."},
		{"a listed team's member", person("bob", orgdomain.Write, "others", "Crew"), "..sss.......", "..EEE......."},
		{"another team's member", person("bob", orgdomain.Write, "others"), "............", "............"},
		{"a listed admin", person("skipper", orgdomain.Admin), "ssssssssss..", ".sEEE......."},
		{"a listed App", app("helper", orgdomain.Write), "..sss.......", "..EEE......."},
		{"an App with a listed user's name", app("skipper", orgdomain.Write), "............", "............"},
		{"a user with a listed App's name", person("helper", orgdomain.Write), "............", "............"},
		{"an App", app("other", orgdomain.Write), "............", "............"},
		{"an App that administers", app("other", orgdomain.Admin), "AsAAAAAAAA..", ".s.........."},
		{"a listed App that administers", app("helper", orgdomain.Admin), "AssssAAAAA..", ".sEEE......."},
		{"who may push", person("pusher", orgdomain.Write), ".s..........", ".s.........."},
		{"who may force push", person("forcer", orgdomain.Write), "..........s.", "..........s."},
	} {
		for enforced, want := range map[bool]string{false: c.off, true: c.enforced} {
			var said strings.Builder
			for _, b := range blocks {
				said.WriteString(letters[prdomain.WhoPasses(c.actor, alone(rule(enforced))[0], b, true)])
			}
			if got := said.String(); got != want {
				t.Errorf("%s, enforce_admins %t: %s, want %s", c.name, enforced, got, want)
			}
		}
	}
	// Without lists, or without a review part, nobody is on one.
	for _, r := range []prdomain.ProtectionRule{{}, reviewing(1)} {
		if got := prdomain.WhoPasses(person("skipper", orgdomain.Write), alone(r)[0], prdomain.BlockReviews, true); got != prdomain.Applies {
			t.Errorf("no list in %+v: %v", r, got)
		}
	}
}

// passing is base with someone of every kind who may merge #1: alice an
// admin, bob a writer, carol to be listed herself, dave by a team (he is in
// deckhands, crew's child), and three Apps, of which ruler administers.
func passing(t *testing.T) *story.World {
	t.Helper()
	w := shipping()
	w.Check(t)
	return w
}

var shipping = begun(func() *story.World { //nolint:gochecknoglobals // told once, and copied
	w := base()
	fleet := w.Org("fleet", "alice")
	for _, u := range []string{"bob", "carol", "dave"} {
		fleet.Member(u)
	}
	// alice makes the teams, which puts her in them.
	crew := fleet.Team("Crew").Closed().Remove("alice")
	fleet.Team("Deckhands").Parent(crew).Member("dave").Remove("alice")
	writes := map[string]string{"contents": "write", "pull_requests": "write", "metadata": "read"}
	fleet.App("helper", "Helper").Install(writes)
	fleet.App("other", "Other").Install(writes)
	fleet.App("ruler", "Ruler").Install(map[string]string{"administration": "write", "contents": "write", "pull_requests": "write", "metadata": "read"})
	ship := fleet.Repo("ship").AutoInit()
	for _, u := range []string{"bob", "carol", "dave"} {
		ship.Collaborator(u, orgdomain.Write)
	}
	w.Wait(orgdomain.SetupTime)
	r := w.Repo("fleet/ship")
	r.Branch("feature").From("main").By("bob").Push(story.Commit("Add a").File("a.txt", "a\n"))
	r.OpenPR("bob", "Add a").Head("feature").Number()
	return w
})

// Each kind of actor merging past each block the twin builds
// (TestWhoMergesPastARule has the APIs').
func TestMergePastProtection(t *testing.T) {
	t.Parallel()
	const ship = "fleet/ship"
	listed := &prdomain.ActorList{Users: []string{"carol"}, Teams: []string{"crew"}, Apps: []string{"helper"}}
	reviews := prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, Bypassers: listed}}
	checks := prdomain.ProtectionRule{Checks: checking("build").Checks, Reviews: &prdomain.ReviewRule{Bypassers: listed}}
	strict := prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Strict: true}, Reviews: &prdomain.ReviewRule{Bypassers: listed}}
	threads := prdomain.ProtectionRule{Conversations: true, Reviews: &prdomain.ReviewRule{Bypassers: listed}}
	unknown := prdomain.ErrProtectionUnmodelled
	for _, c := range []struct {
		actor                                           string
		reviews, threads, checks, behind                error
		enforcedReviews, enforcedT, enforced, enforcedB error
	}{
		{"bob", prdomain.ErrReviewRequired, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind, prdomain.ErrReviewRequired, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind},
		{"alice", nil, nil, nil, nil, prdomain.ErrReviewRequired, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind},
		{"carol", nil, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind, unknown, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind},
		{"dave", nil, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind, unknown, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind},
		{"helper[bot]", nil, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind, unknown, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind},
		{"other[bot]", prdomain.ErrReviewRequired, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind, prdomain.ErrReviewRequired, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind},
		{"ruler[bot]", unknown, unknown, unknown, unknown, prdomain.ErrReviewRequired, prdomain.ErrConversationsOpen, prdomain.ErrChecksRequired, prdomain.ErrBehind},
	} {
		for _, k := range []struct {
			name           string
			rule           prdomain.ProtectionRule
			want, enforced error
		}{
			{"reviews", reviews, c.reviews, c.enforcedReviews},
			{"an open thread", threads, c.threads, c.enforcedT},
			{"checks", checks, c.checks, c.enforced},
			{"behind", strict, c.behind, c.enforcedB},
		} {
			for enforce, want := range map[bool]error{false: k.want, true: k.enforced} {
				w := passing(t)
				w.Repo(ship).By("alice").Branch("main").Push(story.Commit("Elsewhere").File("b.txt", "b\n"))
				w.Repo(ship).PR(1).By("other[bot]").ReviewComment("", story.Inline("a.txt", 1, "Why?")) // an App's thread
				rule := k.rule
				rule.EnforceAdmins = enforce
				w.Do("alice", protect(ship, "main", rule))
				if err := w.Err(); err != nil {
					t.Fatal(err)
				}
				w.Do(c.actor, prdomain.PRMerged{Repo: ship, Number: 1, Method: gitmodel.MergeCommit})
				if err := w.Err(); !errors.Is(err, want) || want == nil && err != nil {
					t.Errorf("%s past %s, enforce_admins %t: %v, want %v", c.actor, k.name, enforce, err, want)
				}
			}
		}
	}
}

// A refusal of a case GitHub's answer to isn't known names it.
func TestProtectionCase(t *testing.T) {
	t.Parallel()
	for actor, c := range map[string]struct {
		enforce bool
		want    string
	}{
		"carol":      {true, "branch protection: getting past a rule by its bypass list with admins included (enforce_admins) (reviews)"},
		"ruler[bot]": {false, "branch protection: getting past a rule as an App with administration:write (reviews)"},
	} {
		w := passing(t)
		rule := reviewing(1)
		rule.EnforceAdmins, rule.Reviews.Bypassers = c.enforce, &prdomain.ActorList{Users: []string{"carol"}}
		w.Do("alice", protect("fleet/ship", "main", rule))
		w.Do(actor, prdomain.PRMerged{Repo: "fleet/ship", Number: 1, Method: gitmodel.MergeCommit})
		// The world wraps it, so its end is what is compared.
		if err := w.Err(); err == nil || prdomain.ProtectionCase(err) != c.want {
			t.Errorf("%s: %v, want %q", actor, err, c.want)
		}
	}
}

// A commit made over the contents APIs: whoever the rule holds is refused,
// admins included when the rule includes them, and a bypasser commits under a
// rule that only asks for a pull request.
func TestContentsWritesPastProtection(t *testing.T) {
	t.Parallel()
	const ship = "fleet/ship"
	listed := &prdomain.ActorList{Users: []string{"carol"}, Teams: []string{"crew"}, Apps: []string{"helper"}}
	reviews := prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, Bypassers: listed}}
	both := prdomain.ProtectionRule{Reviews: reviews.Reviews, Checks: checking("build").Checks}
	enforced := reviews
	enforced.EnforceAdmins = true
	for _, c := range []struct {
		name string
		rule prdomain.ProtectionRule
		past []string
		// unknown are those who may or may not get past (B12, B13).
		unknown []string
	}{
		{"nothing on", prdomain.ProtectionRule{}, []string{"alice", "bob", "carol", "dave", "helper[bot]", "other[bot]", "ruler[bot]"}, nil},
		{"reviews", reviews, []string{"alice", "carol", "dave", "helper[bot]"}, []string{"ruler[bot]"}},
		{"reviews and checks", both, []string{"alice"}, []string{"ruler[bot]"}},
		{"admins included", enforced, nil, []string{"carol", "dave", "helper[bot]"}},
	} {
		for _, actor := range []string{"alice", "bob", "carol", "dave", "helper[bot]", "other[bot]", "ruler[bot]"} {
			w := passing(t)
			w.Do("alice", protect(ship, "main", c.rule))
			tip := w.Repo(ship).RefSHA("main")
			l := copied(t, w)
			for _, p := range []write.Payload{
				prdomain.BranchCommitted{Repo: ship, Branch: "main", ExpectedHeadID: tip, Headline: "Add c", Additions: []prdomain.File{{Path: "c.txt", ContentBase64: "aGkK"}}},
				prdomain.FileCommitted{Repo: ship, Branch: "main", Path: "d.txt", ContentBase64: "aGkK", Message: "Add d"},
			} {
				_, err := l.Tell(write.Draft{Actor: actor, At: w.Now(), Payload: p})
				want := prdomain.ErrBranchProtected
				switch {
				case slices.Contains(c.past, actor):
					want = nil
				case slices.Contains(c.unknown, actor):
					want = prdomain.ErrProtectionUnmodelled
				}
				if !errors.Is(err, want) || want == nil && err != nil {
					t.Errorf("%s: %s by %s: %v, want %v", c.name, p.WriteType(), actor, err, want)
				}
			}
		}
	}
}

// A list that lets its actors through and names nobody is no list.
func TestEmptyBypassList(t *testing.T) {
	t.Parallel()
	w := base()
	rule := reviewing(1)
	rule.Reviews.Bypassers = &prdomain.ActorList{}
	w.Do("alice", protect("acme/api", "main", rule))
	info := readsOf(t, copied(t, w)).layers("main")[0]
	if info.Rule.Reviews.Bypassers != nil {
		t.Errorf("%+v", info.Rule)
	}
}
