package graphql

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/budget"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 176's reads: every setting of a rule, who its lists name, the rules it
// overlaps, and refUpdateRule. All believed.

const (
	ruleSwitches = `allowsDeletions allowsForcePushes blocksCreations isAdminEnforced lockAllowsFetchAndMerge lockBranch
		requireLastPushApproval requiresCodeOwnerReviews requiresCommitSignatures requiresConversationResolution requiresDeployments
		requiresLinearHistory restrictsPushes restrictsReviewDismissals`
	updateSwitches = `allowsDeletions allowsForcePushes blocksCreations requiresCodeOwnerReviews requiresConversationResolution
		requiresLinearHistory requiresSignatures`
	allowed  = `nodes { id actor { __typename ... on User { login } ... on Team { slug } ... on App { slug } } branchProtectionRule { pattern } }`
	mainRef  = `repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { `
	mainRule = mainRef + `branchProtectionRule { `
)

// protect gives acme/api's main a whole rule, given as an event has it, in
// place of the one it has.
func (f *fixture) protect(rule string) {
	f.t.Helper()
	f.append(`{"actor":"owen","type":"branch_protection_rule_edited","payload":{"repo":"acme/api","pattern":"main","rule":` + rule + `}}`)
}

// on are the switches of an object that are true, sorted.
func on(o map[string]any) string {
	var out []string
	for _, name := range sortedKeys(o) {
		if o[name] == true {
			out = append(out, name)
		}
	}
	return strings.Join(out, " ")
}

// whole is main's rule and refUpdateRule, by those of their fields that are
// switches.
func (f *fixture) whole(login string) (rule, update map[string]any) {
	f.t.Helper()
	r := f.ask(login, `{ `+mainRule+ruleSwitches+` } refUpdateRule { `+updateSwitches+` } } } }`)
	if len(r.Errors) != 0 {
		f.t.Fatalf("errors: %s", r.Raw)
	}
	ref := obj(obj(obj(r.Data)["repository"])["ref"])
	return obj(ref["branchProtectionRule"]), obj(ref["refUpdateRule"])
}

// TestBranchProtectionRuleSettings turns each setting on alone, and reads it in
// the rule and, where it is there, in refUpdateRule.
func TestBranchProtectionRuleSettings(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, tc := range []struct{ rule, on, update string }{
		{`{}`, "", ""},
		{`{"deletions":true}`, "allowsDeletions", "allowsDeletions"},
		{`{"force_pushes":true}`, "allowsForcePushes", "allowsForcePushes"},
		{`{"enforce_admins":true}`, "isAdminEnforced", ""},
		{`{"fork_syncing":true}`, "lockAllowsFetchAndMerge", ""},
		{`{"lock":true}`, "lockBranch", ""},
		{`{"signatures":true}`, "requiresCommitSignatures", "requiresSignatures"},
		{`{"conversations":true}`, "requiresConversationResolution", "requiresConversationResolution"},
		{`{"linear_history":true}`, "requiresLinearHistory", "requiresLinearHistory"},
	} {
		f.protect(tc.rule)
		rule, update := f.whole("owen")
		if on(rule) != tc.on || on(update) != tc.update || len(rule) != 14 || len(update) != 7 {
			t.Errorf("%s: %v and %v, want %q and %q on", tc.rule, rule, update, tc.on, tc.update)
		}
	}
	// The rest of refUpdateRule, and who made the rule, whoever edits it.
	f.append(`{"actor":"owen","type":"collaborator_permission_changed","payload":{"repo":"acme/api","user":"alice","permission":"admin"}}
{"actor":"alice","type":"branch_protection_rule_edited","payload":{"repo":"acme/api","pattern":"main","rule":{"reviews":{"approvals":0},"checks":{"required":[{"context":"b"},{"context":"a"}]}}}}`)
	const rest = `refUpdateRule { pattern requiredApprovingReviewCount requiredStatusCheckContexts } `
	f.ask("dana", `{ `+mainRef+rest+`branchProtectionRule { creator { __typename login } } } } }`).want(t, `{"repository":{"ref":{
		"refUpdateRule":{"pattern":"main","requiredApprovingReviewCount":0,"requiredStatusCheckContexts":["b","a"]},
		"branchProtectionRule":{"creator":{"__typename":"User","login":"owen"}}}}}`)
	f.protect(`{}`)
	f.ask("dana", `{ `+mainRef+rest+`} } }`).want(t, `{"repository":{"ref":{
		"refUpdateRule":{"pattern":"main","requiredApprovingReviewCount":null,"requiredStatusCheckContexts":[]}}}}`)
	f.ask("dana", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "rework-config") { refUpdateRule { pattern } } } }`).
		want(t, `{"repository":{"ref":{"refUpdateRule":null}}}`)
}

// names are who an allowance connection names, in order.
func names(conn any) string {
	nodes := arr(obj(conn)["nodes"])
	out := make([]string, len(nodes))
	for i, n := range nodes {
		who := obj(obj(n)["actor"])
		out[i] = str(who["__typename"]) + " " + str(who["login"]) + str(who["slug"])
	}
	return strings.Join(out, ", ")
}

// TestRuleAllowances: the two lists a rule can have today, as connections and
// as nodes that keep their IDs while the rule keeps the actor.
func TestRuleAllowances(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	read := func() map[string]any {
		t.Helper()
		r := f.ask("owen", `{ `+mainRule+`bypassPullRequestAllowances(first: 10) { totalCount `+allowed+` } bypassForcePushAllowances(first: 10) { totalCount `+allowed+` }
			pushAllowances(first: 10) { totalCount `+allowed+` } reviewDismissalAllowances(first: 10) { totalCount `+allowed+` } } } } }`)
		if len(r.Errors) != 0 {
			t.Fatalf("errors: %s", r.Raw)
		}
		return obj(lookup(r.Data, "repository", "ref", "branchProtectionRule"))
	}
	for name, conn := range read() {
		if obj(conn)["totalCount"] != float64(0) || jsonString(t, obj(conn)["nodes"]) != "[]" {
			t.Errorf("%s of a rule without lists: %v", name, conn)
		}
	}
	f.protect(`{"reviews":{"approvals":1,"bypassers":{"users":["bob","alice"],"teams":["platform"],"apps":["acme-ci"]}},"force_pushers":{"users":["bob"]}}`)
	rule := read()
	if got := names(rule["bypassPullRequestAllowances"]); got != "User bob, User alice, App acme-ci, Team platform" {
		t.Errorf("bypassPullRequestAllowances: %s", got)
	}
	if got := names(rule["bypassForcePushAllowances"]); got != "User bob" {
		t.Errorf("bypassForcePushAllowances: %s", got)
	}
	pulls, pushes := arr(obj(rule["bypassPullRequestAllowances"])["nodes"]), arr(obj(rule["bypassForcePushAllowances"])["nodes"])
	alice, team, force := str(obj(pulls[1])["id"]), str(obj(pulls[3])["id"]), str(obj(pushes[0])["id"])
	for id, want := range map[string]string{
		alice: `{"__typename":"BypassPullRequestAllowance","id":"` + alice + `","actor":{"login":"alice"},"branchProtectionRule":{"pattern":"main"}}`,
		force: `{"__typename":"BypassForcePushAllowance","id":"` + force + `"}`,
	} {
		f.ask("owen", fmt.Sprintf(`{ node(id: %q) { __typename id ... on BypassPullRequestAllowance { actor { ... on User { login } } branchProtectionRule { pattern } } } }`, id)).
			want(t, `{"node":`+want+`}`)
	}

	// An edit that keeps alice keeps her ID, and one that drops her ends it.
	gone := func(id string) {
		t.Helper()
		f.ask("owen", fmt.Sprintf(`{ node(id: %q) { id } }`, id)).
			wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	f.protect(`{"reviews":{"approvals":2,"bypassers":{"users":["alice"]}}}`)
	if kept := arr(obj(read()["bypassPullRequestAllowances"])["nodes"]); len(kept) != 1 || str(obj(kept[0])["id"]) != alice {
		t.Errorf("after an edit that keeps alice: %v, want %s", kept, alice)
	}
	gone(team)
	gone(force)
	f.append(`{"actor":"owen","type":"branch_protection_rule_deleted","payload":{"repo":"acme/api","pattern":"main"}}`)
	gone(alice)
	// The right IDs under another list's prefix name nobody.
	gone("PA" + strings.TrimPrefix(alice, "BPRA"))
	f.ask("owen", `{ node(id: "BPRA_kgDOFZhgGw") { id } }`).wantError(t, "NOT_FOUND", `["node"]`, "Invalid global ID template")
}

// TestRuleAllowanceOfAHiddenTeam: a secret team is refused by name to someone
// who can't see it, and the rest of the list is served.
func TestRuleAllowanceOfAHiddenTeam(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.protect(`{"reviews":{"approvals":1,"bypassers":{"users":["bob"],"teams":["security"]}}}`)
	query := `{ ` + mainRule + `bypassPullRequestAllowances(first: 10) { totalCount nodes { actor { ... on User { login } ... on Team { slug } } } } } } } }`
	f.ask("owen", query).want(t, `{"repository":{"ref":{"branchProtectionRule":{"bypassPullRequestAllowances":{"totalCount":2,"nodes":[{"actor":{"login":"bob"}},{"actor":{"slug":"security"}}]}}}}}`)
	r := f.ask("alice", query)
	r.wantError(t, "NOT_IMPLEMENTED", `["repository","ref","branchProtectionRule","bypassPullRequestAllowances","nodes",1,"actor"]`,
		"not implemented: BypassPullRequestAllowance.actor for a team the viewer can't see")
	r.wantData(t, `{"repository":{"ref":{"branchProtectionRule":{"bypassPullRequestAllowances":{"totalCount":2,"nodes":[{"actor":{"login":"bob"}},{"actor":null}]}}}}}`)
}

// TestRuleSettingsNoRuleHasYet reads a rule with everything the domain still
// refuses (cards 175 and 179), told to a projection alone: its settings and
// lists are shown the day the domain takes them.
func TestRuleSettingsNoRuleHasYet(t *testing.T) {
	t.Parallel()
	base := newBase(t)
	log, err := eventlog.Load(bytes.NewReader(world.BaseJSONL()), nil, domains.All)
	if err != nil {
		t.Fatal(err)
	}
	events := log.Events()
	at := events[len(events)-1].At.Add(time.Hour)
	who := prdomain.ActorList{Users: []string{"bob"}, Teams: []string{"platform"}, Apps: []string{"acme-ci"}}
	events = append(events, eventlog.Event{Seq: int64(len(events) + 1), At: at, Actor: "owen", Payload: prdomain.BranchProtectionRuleEdited{
		Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{
			Reviews: &prdomain.ReviewRule{Approvals: 1, CodeOwners: true, LastPush: true, Dismissers: &who},
			Pushers: &who, BlockCreations: true,
		},
	}})
	p, err := projection.New(orgproj.New(), consistproj.New(), prproj.New(), faultproj.New())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	p.Bind(func() (time.Time, error) { return at, nil })
	if err := p.Rebuild(events); err != nil {
		t.Fatal(err)
	}
	reader := orgproj.NewReader(p)
	clk := base.tw.Clock()
	h, err := New(auth.New(reader, clk), budget.New(reader, ratelimit.New(ratelimit.Raised(1<<30)...).On(clk), clk), reader, prproj.NewReader(p, reader), base.tw.Writer())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, tw: base.tw, h: h}
	rule, update := f.whole("owen")
	if got, want := on(rule), "blocksCreations requireLastPushApproval requiresCodeOwnerReviews restrictsPushes restrictsReviewDismissals"; got != want {
		t.Errorf("the rule has %s on, want %s", got, want)
	}
	if got, want := on(update), "blocksCreations requiresCodeOwnerReviews"; got != want {
		t.Errorf("refUpdateRule has %s on, want %s", got, want)
	}
	r := f.ask("owen", `{ `+mainRule+`pushAllowances(first: 10) { `+allowed+` } reviewDismissalAllowances(first: 10) { `+allowed+` } } } } }`)
	const listed = "User bob, App acme-ci, Team platform"
	lists := obj(lookup(r.Data, "repository", "ref", "branchProtectionRule"))
	for field, typ := range map[string]string{"pushAllowances": "PushAllowance", "reviewDismissalAllowances": "ReviewDismissalAllowance"} {
		if names(lists[field]) != listed {
			t.Errorf("%s: %s", field, r.Raw)
			continue
		}
		id := str(obj(arr(obj(lists[field])["nodes"])[0])["id"])
		f.ask("owen", fmt.Sprintf(`{ node(id: %q) { __typename id } }`, id)).want(t, fmt.Sprintf(`{"node":{"__typename":%q,"id":%q}}`, typ, id))
	}
	// Whether the viewer may dismiss is card 179's to answer.
	f.ask("alice", `{ `+mainRef+`refUpdateRule { viewerAllowedToDismissReviews } } } }`).wantError(t, "NOT_IMPLEMENTED",
		`["repository","ref","refUpdateRule","viewerAllowedToDismissReviews"]`,
		"not implemented: RefUpdateRule.viewerAllowedToDismissReviews under a rule that restricts who may dismiss reviews")
}

// TestBranchProtectionRuleConflicts: a rule for a name and three wildcards that
// match some of the same branches each list the branches they share, by name and
// then by the other rule's age, whichever wins; one that shares none lists none.
func TestBranchProtectionRuleConflicts(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, pattern := range []string{"*n", "re*", "*-*", "nowhere/*"} {
		f.append(`{"actor":"owen","type":"branch_protection_rule_created","payload":{"repo":"acme/api","pattern":"` + pattern + `","rule":{}}}`)
	}
	want := map[string]string{
		"main":      "main with *n",
		"*n":        "main with main",
		"re*":       "readme-badges with *-*, request-logging with *-*, rework-config with *-*, rework-routes with *-*",
		"*-*":       "readme-badges with re*, request-logging with re*, rework-config with re*, rework-routes with re*",
		"nowhere/*": "",
	}
	r := f.ask("owen", `{ repository(owner: "acme", name: "api") { branchProtectionRules(first: 10) { nodes { pattern
		branchProtectionRuleConflicts(first: 100) { totalCount nodes { ref { name } branchProtectionRule { pattern } conflictingBranchProtectionRule { pattern } } } } } } }`)
	rules := arr(lookup(r.Data, "repository", "branchProtectionRules", "nodes"))
	if len(r.Errors) != 0 || len(rules) != len(want) {
		t.Fatalf("the rules: %s", r.Raw)
	}
	for _, n := range rules {
		pattern, conflicts := str(obj(n)["pattern"]), obj(obj(n)["branchProtectionRuleConflicts"])
		var got []string
		for _, n := range arr(conflicts["nodes"]) {
			c := obj(n)
			got = append(got, str(obj(c["ref"])["name"])+" with "+str(obj(c["conflictingBranchProtectionRule"])["pattern"]))
			if obj(c["branchProtectionRule"])["pattern"] != pattern {
				t.Errorf("%s: a conflict of another rule, %v", pattern, c)
			}
		}
		if strings.Join(got, ", ") != want[pattern] || conflicts["totalCount"] != float64(len(got)) {
			t.Errorf("%s: %q, %v in all, want %q", pattern, got, conflicts["totalCount"], want[pattern])
		}
	}
}

// ruleReader registers an App with the grants given, installs it on acme, and
// issues it a token, which it returns as ask's viewer.
func (f *fixture) ruleReader(slug, grants string) string {
	f.t.Helper()
	f.append(fmt.Sprintf(`{"actor":"owen","type":"app_registered","payload":{"slug":%[1]q,"name":%[1]q,"owner":"acme"}}
{"actor":"owen","type":"app_installed","payload":{"app":%[1]q,"org":"acme","repository_selection":"all","permissions":{"metadata":"read"%[2]s}}}`, slug, grants))
	f.append(fmt.Sprintf(`{"actor":"twin","type":"token_issued","payload":{"token":%[1]q,"login":"%[1]s[bot]","installation":%[2]d}}`, slug, f.installationOn(slug)))
	return "token:" + slug
}

// TestWhoReadsARule: anyone who sees the branch reads refUpdateRule. The rule
// itself is read by an admin, a writer and a reader alike, as the twin has had
// it since card 144, and by an App with administration:read alone.
func TestWhoReadsARule(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.protect(`{"conversations":true,"reviews":{"approvals":1,"bypassers":{"users":["bob"]}}}`)
	reads, writes := f.ruleReader("rule-reader", `,"administration":"read"`), f.ruleReader("writer", `,"contents":"write","pull_requests":"write"`)
	listed := f.ask("owen", `{ `+mainRule+`id bypassPullRequestAllowances(first: 1) { nodes { id } } } } } }`)
	rule := obj(lookup(listed.Data, "repository", "ref", "branchProtectionRule"))
	allowance := str(obj(arr(obj(rule["bypassPullRequestAllowances"])["nodes"])[0])["id"])
	type read struct{ query, path, want string }
	own := []read{
		{`{ ` + mainRule + `requiresConversationResolution } } } }`, `["repository","ref","branchProtectionRule"]`,
			`{"repository":{"ref":{"branchProtectionRule":{"requiresConversationResolution":true}}}}`},
		{`{ repository(owner: "acme", name: "api") { branchProtectionRules(first: 1) { nodes { bypassPullRequestAllowances(first: 1) { totalCount } } } } }`,
			`["repository","branchProtectionRules"]`, `{"repository":{"branchProtectionRules":{"nodes":[{"bypassPullRequestAllowances":{"totalCount":1}}]}}}`},
		{fmt.Sprintf(`{ node(id: %q) { ... on BranchProtectionRule { pattern } } }`, str(rule["id"])), `["node"]`, `{"node":{"pattern":"main"}}`},
		{fmt.Sprintf(`{ node(id: %q) { ... on BypassPullRequestAllowance { actor { ... on User { login } } } } }`, allowance), `["node"]`, `{"node":{"actor":{"login":"bob"}}}`},
	}
	anyone := read{query: `{ ` + mainRef + `refUpdateRule { requiresConversationResolution } } } }`, want: `{"repository":{"ref":{"refUpdateRule":{"requiresConversationResolution":true}}}}`}
	for _, viewer := range []string{"owen", "alice", "erin", reads} {
		for _, q := range append(own, anyone) {
			f.ask(viewer, q.query).want(t, q.want)
		}
	}
	for _, viewer := range []string{ciTok, writes} {
		for _, q := range own {
			f.ask(viewer, q.query).wantError(t, "FORBIDDEN", q.path, integrationError)
		}
		f.ask(viewer, anyone.query).want(t, anyone.want)
	}
	// An allowance that isn't there is refused the same, so it can't be told
	// from one that is.
	f.ask(ciTok, `{ node(id: "`+allowance[:len(allowance)-1]+`A") { id } }`).wantError(t, "FORBIDDEN", `["node"]`, integrationError)
}

// TestRefUpdateRuleViewer: what the rule lets each viewer do.
func TestRefUpdateRuleViewer(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	writer := f.ruleReader("writer", `,"contents":"write","pull_requests":"write"`)
	admin := f.ruleReader("app-admin", `,"contents":"write","administration":"write"`)
	const (
		reviews = `"reviews":{"approvals":1,"bypassers":{"users":["bob"]}}`
		checks  = `"checks":{"required":[{"context":"build"}]}`
		admins  = `"enforce_admins":true`
	)
	const unknownAdmin, unknownBypass = "an App with administration:write", "its bypass list with admins included"
	for _, tc := range []struct {
		name, rule string
		push       map[string]any // true, false, or what the refusal names
	}{
		{"a pull request", `{` + reviews + `}`, map[string]any{"owen": true, "alice": false, "bob": true, "mia": false, "dana": false, "erin": false, writer: false, admin: unknownAdmin, ciTok: false}},
		{"a pull request, of admins too", `{` + reviews + `,` + admins + `}`, map[string]any{"owen": false, "alice": false, "bob": unknownBypass, writer: false, admin: false}},
		{"a pull request with no approvals", `{"reviews":{"approvals":0}}`, map[string]any{"owen": true, "alice": false}},
		{"checks alone", `{` + checks + `}`, map[string]any{"owen": true, "alice": true, "dana": false, writer: true, admin: true, ciTok: false}},
		{"what commits must be", `{"signatures":true,"linear_history":true}`, map[string]any{"alice": true, writer: true}},
		{"a lock", `{"lock":true}`, map[string]any{"owen": true, "alice": false, "bob": false, writer: false, admin: unknownAdmin}},
		{"a lock, of admins too", `{"lock":true,` + admins + `}`, map[string]any{"owen": false}},
	} {
		f.protect(tc.rule)
		for viewer, want := range tc.push {
			r := f.ask(viewer, `{ `+mainRef+`refUpdateRule { viewerCanPush } } } }`)
			if why, unknown := want.(string); unknown {
				if len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" || !strings.Contains(str(r.Errors[0]["message"]), "RefUpdateRule.viewerCanPush for branch protection: ") ||
					!strings.Contains(str(r.Errors[0]["message"]), why) {
					t.Errorf("%s, %s: %s, want a refusal that names %q", tc.name, viewer, r.Raw, why)
				}
				continue
			}
			if got := lookup(r.Data, "repository", "ref", "refUpdateRule", "viewerCanPush"); got != want || len(r.Errors) != 0 {
				t.Errorf("%s: %s can push is %v, want %v: %s", tc.name, viewer, got, want, r.Raw)
			}
		}
	}

	dismiss := func(viewer string) reply {
		return f.ask(viewer, `{ `+mainRef+`refUpdateRule { viewerAllowedToDismissReviews } } } }`)
	}
	const may = `{"repository":{"ref":{"refUpdateRule":{"viewerAllowedToDismissReviews":%v}}}}`
	for viewer, want := range map[string]bool{"owen": true, "alice": true, "dana": false, "erin": false, writer: true, admin: false, ciTok: false} {
		dismiss(viewer).want(t, fmt.Sprintf(may, want)) // no pull request required
	}
	f.protect(`{` + reviews + `}`)
	dismiss("alice").want(t, fmt.Sprintf(may, true))
	// Its dismissal isn't known here either (docs/app-writers.md).
	dismiss(writer).wantError(t, "NOT_IMPLEMENTED", `["repository","ref","refUpdateRule","viewerAllowedToDismissReviews"]`,
		"not implemented: RefUpdateRule.viewerAllowedToDismissReviews for a dismissal by an App's installation token on a base branch with a review rule")

	// Nobody writes an archived repository.
	f.append(`{"actor":"owen","type":"repo_archived","payload":{"repo":"acme/api"}}`)
	for _, viewer := range []string{"owen", writer} {
		f.ask(viewer, `{ `+mainRef+`refUpdateRule { viewerCanPush viewerAllowedToDismissReviews } } } }`).
			want(t, `{"repository":{"ref":{"refUpdateRule":{"viewerCanPush":false,"viewerAllowedToDismissReviews":false}}}}`)
	}
}

// TestAllowanceNodeIDs: the four kinds round trip, and a rule's ID is not one.
func TestAllowanceNodeIDs(t *testing.T) {
	t.Parallel()
	for kind := range allowanceLists {
		id := ids.NodeAllowance(kind, 29, 58, 1<<40)
		if got, err := ids.ParseAllowanceNode(id); err != nil || got != (ids.Allowance{Kind: kind, RepoID: 29, RuleID: 58, ActorID: 1 << 40}) {
			t.Errorf("%s: %+v %v", id, got, err)
		}
	}
	for _, id := range []string{"", "PA", "PA_!", ids.NodeInRepo(ids.BranchProtectionRule, 29, 58), ids.NodePullRequestCommit(29, 58, "x"), ids.NodeAllowance(ids.PushAllowance, 1, 2, 3) + "AA"} {
		if _, err := ids.ParseAllowanceNode(id); err == nil {
			t.Errorf("%q parsed", id)
		}
	}
}
