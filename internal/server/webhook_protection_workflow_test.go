package server

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const mainProtection = ledgerAPI + "/branches/main/protection"

// ruleHooks is acme/ledger, which is private, so acme is on Team.
type ruleHooks struct{ *pullHooks }

func newLedgerRules(t *testing.T, hookURL string) ruleHooks {
	t.Helper()
	h := ruleHooks{newPullHooks(t, hookURL)}
	h.f.tell(eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 976562499, PrivateRepos: 10000, Seats: 10}))
	return h
}

// newRuleHooks is acme/ledger with the reviewer App reading its administration
// too, and told of its branch protection rules.
func newRuleHooks(t *testing.T, hookURL string) ruleHooks {
	t.Helper()
	h := newLedgerRules(t, hookURL)
	covers(t, h.f, `"ledger"`, "administration")
	h.f.tell(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: []string{"branch_protection_rule"}}))
	return h
}

// told is what a step owes about rules.
func (h ruleHooks) told(step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return slices.DeleteFunc(owedAfter(h.t, h.f, seq), func(d deliveryJSON) bool { return d.Event != "branch_protection_rule" })
}

// owner sends the owner's request, and admin tells an event of theirs.
func (h ruleHooks) owner(method, path, body string) func() {
	return func() { h.t.Helper(); h.rest(world.Owner, method, path, body) }
}

func (h ruleHooks) admin(p eventlog.Payload) func() {
	return func() {
		h.t.Helper()
		h.f.tell(eventlog.By("owen", p))
	}
}

// ruleReadings is every rule of the repository as the installation reads it over
// GraphQL, by its pattern, in the webhook's words.
func (h ruleHooks) ruleReadings() map[string]map[string]any {
	h.t.Helper()
	repo := asObject(h.queryAs(h.token, `{ repository(owner: "acme", name: "ledger") { databaseId branchProtectionRules(first: 10) { nodes {
		databaseId pattern isAdminEnforced requiresApprovingReviews requiredApprovingReviewCount dismissesStaleReviews requiresCodeOwnerReviews
		restrictsReviewDismissals requireLastPushApproval requiresStatusChecks requiredStatusCheckContexts requiresStrictStatusChecks
		requiresCommitSignatures requiresLinearHistory lockBranch lockAllowsFetchAndMerge blocksCreations allowsForcePushes allowsDeletions
		requiresDeployments requiresConversationResolution restrictsPushes
		pushAllowances(first: 100) { nodes { actor { ... on User { login } } } } } } } }`)["repository"])
	out := map[string]map[string]any{}
	for _, r := range list(asObject(repo["branchProtectionRules"])["nodes"]) {
		level := levelUnder(r["isAdminEnforced"])
		count := r["requiredApprovingReviewCount"]
		if count == nil {
			count = 1.0 // W65
		}
		pushers := []any{}
		for _, a := range list(asObject(r["pushAllowances"])["nodes"]) {
			pushers = append(pushers, asObject(asObject(a)["actor"])["login"])
		}
		out[fmt.Sprint(r["pattern"])] = map[string]any{
			"id": r["databaseId"], "repository_id": repo["databaseId"], "name": r["pattern"], "admin_enforced": r["isAdminEnforced"],
			"pull_request_reviews_enforcement_level": level(r["requiresApprovingReviews"]), "required_approving_review_count": count,
			"dismiss_stale_reviews_on_push": r["dismissesStaleReviews"], "require_code_owner_review": r["requiresCodeOwnerReviews"],
			"authorized_dismissal_actors_only": r["restrictsReviewDismissals"], "require_last_push_approval": r["requireLastPushApproval"],
			"required_status_checks": r["requiredStatusCheckContexts"], "required_status_checks_enforcement_level": level(r["requiresStatusChecks"]),
			"strict_required_status_checks_policy":         r["requiresStrictStatusChecks"],
			"signature_requirement_enforcement_level":      level(r["requiresCommitSignatures"]),
			"linear_history_requirement_enforcement_level": level(r["requiresLinearHistory"]),
			"lock_branch_enforcement_level":                level(r["lockBranch"]), "lock_allows_fork_sync": r["lockAllowsFetchAndMerge"],
			"create_protected":                       r["blocksCreations"],
			"allow_force_pushes_enforcement_level":   levelUnder(true)(r["allowsForcePushes"]),
			"allow_deletions_enforcement_level":      levelUnder(true)(r["allowsDeletions"]),
			"required_deployments_enforcement_level": level(r["requiresDeployments"]),
			"required_conversation_resolution_level": level(r["requiresConversationResolution"]),
			"authorized_actors_only":                 r["restrictsPushes"], "authorized_actor_names": pushers,
			// What neither API has.
			"ignore_approvals_from_contributors": false, "merge_queue_enforcement_level": "off",
		}
	}
	return out
}

// restReading is main's rule as the installation reads it over REST, in the
// webhook's words, nil without one.
func (h ruleHooks) restReading() map[string]any {
	h.t.Helper()
	r := h.f.do(http.MethodGet, mainProtection, h.token, "")
	if r.status == http.StatusNotFound {
		return nil
	}
	var p map[string]any
	readerDecode(h.t, r, http.StatusOK, &p)
	on := func(key string) any { return asObject(p[key])["enabled"] }
	reviews, checks := asObject(p["required_pull_request_reviews"]), asObject(p["required_status_checks"])
	level := levelUnder(on("enforce_admins"))
	out := map[string]any{
		"admin_enforced":                         on("enforce_admins"),
		"pull_request_reviews_enforcement_level": level(reviews != nil), "required_status_checks_enforcement_level": level(checks != nil),
		"signature_requirement_enforcement_level":      level(on("required_signatures")),
		"linear_history_requirement_enforcement_level": level(on("required_linear_history")),
		"lock_branch_enforcement_level":                level(on("lock_branch")), "lock_allows_fork_sync": on("allow_fork_syncing"),
		"create_protected": on("block_creations"), "required_conversation_resolution_level": level(on("required_conversation_resolution")),
		"allow_force_pushes_enforcement_level": levelUnder(true)(on("allow_force_pushes")),
		"allow_deletions_enforcement_level":    levelUnder(true)(on("allow_deletions")),
		"authorized_actors_only":               p["restrictions"] != nil,
	}
	if reviews != nil {
		out["required_approving_review_count"] = reviews["required_approving_review_count"]
		out["dismiss_stale_reviews_on_push"] = reviews["dismiss_stale_reviews"]
		out["require_code_owner_review"] = reviews["require_code_owner_reviews"]
		out["require_last_push_approval"] = reviews["require_last_push_approval"]
	}
	if who := asObject(p["restrictions"]); who != nil {
		pushers := []any{}
		for _, u := range list(who["users"]) {
			pushers = append(pushers, asObject(u)["login"])
		}
		out["authorized_actor_names"] = pushers
	}
	if checks != nil {
		out["required_status_checks"], out["strict_required_status_checks_policy"] = checks["contexts"], checks["strict"]
	}
	return out
}

// levelUnder is a switch as an enforcement level, under a rule that does or
// doesn't hold admins.
func levelUnder(admins any) func(on any) any {
	return func(on any) any {
		switch {
		case on != true:
			return "off"
		case admins == true:
			return "everyone"
		}
		return "non_admins"
	}
}

// checkRule checks a payload's rule and changes, and its times against when its
// event was. was is the same rule's payload before, nil for a new one.
func checkRule(t *testing.T, step string, d deliveryJSON, readings []map[string]any, changes, was map[string]any) map[string]any {
	t.Helper()
	body := decodeBody(t, d)
	rule := asObject(body["rule"])
	for i, reading := range readings {
		for k, want := range reading {
			if !reflect.DeepEqual(rule[k], want) {
				t.Errorf("%s: rule.%s is %v, and reading %d has %v", step, k, rule[k], i, want)
			}
		}
	}
	got := map[string]any{}
	for k, v := range asObject(body["changes"]) {
		if len(asObject(v)) != 1 {
			t.Errorf("%s: changes.%s is %v", step, k, v)
		}
		got[k] = asObject(v)["from"]
	}
	if _, there := body["changes"]; there != (changes != nil) || changes != nil && !reflect.DeepEqual(got, changes) {
		t.Errorf("%s: changes %v, want the old values %v", step, body["changes"], changes)
	}
	if was == nil {
		was = map[string]any{"created_at": rule["created_at"]}
	}
	updated := rule["updated_at"]
	if d.Action == "deleted" {
		updated = was["updated_at"]
	} else if at, err := time.Parse("2006-01-02T15:04:05.000Z07:00", fmt.Sprint(updated)); err != nil || at.UTC().Format(time.RFC3339) != d.Due {
		t.Errorf("%s: updated_at %v, and the event was at %s (%v)", step, updated, d.Due, err)
	}
	if d.Action == "created" && rule["created_at"] != updated || rule["created_at"] != was["created_at"] || rule["updated_at"] != updated {
		t.Errorf("%s: created %v and updated %v, before it %v and %v", step, rule["created_at"], rule["updated_at"], was["created_at"], was["updated_at"])
	}
	return rule
}

// TestProtectionRuleWebhooks is an owner protecting a branch over REST, changing
// one setting at a time and then many, and removing it; then a wildcard rule,
// told as events (TestConsumerProtectsReleases writes one). An App that reads the repository's
// administration is told of each: the rule is what its token reads then over
// REST and GraphQL, a deleted one what it read just before. Offline and
// believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#branch_protection_rule
func TestProtectionRuleWebhooks(t *testing.T) { //nolint:funlen // one life, step by step
	t.Parallel()
	app := newHookApp(t)
	h := newRuleHooks(t, app.srv.URL)
	var all []deliveryJSON
	rules := map[any]map[string]any{} // each rule as it was last told, by ID
	for _, step := range []struct {
		name          string
		do            func()
		action, about string
		changes       map[string]any // the old values; nil for no changes in the payload
	}{
		{"protected", h.owner(http.MethodPut, mainProtection, `{"required_status_checks":{"strict":true,"checks":[{"context":"ci/build","app_id":-1}]},"enforce_admins":false,"required_pull_request_reviews":{"required_approving_review_count":1,"dismiss_stale_reviews":true},"restrictions":null,"required_conversation_resolution":true}`), "created", "main", nil},
		{"admins included", h.owner(http.MethodPost, mainProtection+"/enforce_admins", ""), "edited", "main", map[string]any{
			"admin_enforced": false, "pull_request_reviews_enforcement_level": "non_admins", "required_status_checks_enforcement_level": "non_admins",
		}},
		{"another approval", h.owner(http.MethodPatch, mainProtection+"/required_pull_request_reviews", `{"required_approving_review_count":2}`), "edited", "main", nil},
		{"another check", h.owner(http.MethodPost, mainProtection+"/required_status_checks/contexts", `["ci/lint"]`), "edited", "main", map[string]any{
			"required_status_checks": []any{"ci/build"},
		}},
		{"replaced", h.owner(http.MethodPut, mainProtection, `{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":null,"restrictions":null,"required_linear_history":true,"lock_branch":true,"allow_fork_syncing":true,"allow_force_pushes":true,"allow_deletions":true}`), "edited", "main", map[string]any{
			"admin_enforced": true, "pull_request_reviews_enforcement_level": "everyone", "required_status_checks_enforcement_level": "everyone",
			"required_status_checks": []any{"ci/build", "ci/lint"}, "linear_history_requirement_enforcement_level": "off",
			"lock_branch_enforcement_level": "off", "lock_allows_fork_sync": false,
		}},
		{"only two may push", h.owner(http.MethodPut, mainProtection, `{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":null,"restrictions":{"users":["bob","alice"],"teams":[]},"block_creations":true}`), "edited", "main", map[string]any{
			"authorized_actors_only": false, "authorized_actor_names": []any{}, "linear_history_requirement_enforcement_level": "non_admins",
			"lock_branch_enforcement_level": "non_admins", "lock_allows_fork_sync": true,
		}},
		{"one may push", h.owner(http.MethodDelete, mainProtection+"/restrictions/users", `["bob"]`), "edited", "main", map[string]any{
			"authorized_actor_names": []any{"bob", "alice"},
		}},
		{"nobody may push", h.owner(http.MethodPut, mainProtection+"/restrictions/users", `[]`), "edited", "main", map[string]any{
			"authorized_actor_names": []any{"alice"},
		}},
		{"removed", h.owner(http.MethodDelete, mainProtection, ""), "deleted", "main", nil},
		{"a wildcard", h.admin(prdomain.BranchProtectionRuleCreated{Repo: "acme/ledger", Pattern: "release/*", Rule: prdomain.ProtectionRule{Signatures: true, EnforceAdmins: true}}), "created", "release/*", nil},
		{"another pattern", h.admin(prdomain.BranchProtectionRuleEdited{Repo: "acme/ledger", Pattern: "release/*", NewPattern: "rel/*", Rule: prdomain.ProtectionRule{Signatures: true, EnforceAdmins: true}}), "edited", "rel/*", nil},
		{"the wildcard removed", h.admin(prdomain.BranchProtectionRuleDeleted{Repo: "acme/ledger", Pattern: "rel/*"}), "deleted", "rel/*", nil},
	} {
		graph, rest := h.ruleReadings(), h.restReading()
		got := h.told(step.do)
		if len(got) != 1 || got[0].Action != step.action || got[0].State != "owed" {
			t.Fatalf("%s: owed %+v, want one %s", step.name, got, step.action)
		}
		if step.action != "deleted" {
			graph, rest = h.ruleReadings(), h.restReading()
		}
		readings := []map[string]any{graph[step.about]}
		if step.about == "main" {
			readings = append(readings, rest)
		}
		if slices.ContainsFunc(readings, func(r map[string]any) bool { return r == nil }) {
			t.Fatalf("%s: no reading of the rule: %v", step.name, readings)
		}
		id := readings[0]["id"]
		rules[id] = checkRule(t, step.name, got[0], readings, step.changes, rules[id])
		all = append(all, got...)
	}
	if len(rules) != 2 || len(h.ruleReadings()) != 0 {
		t.Errorf("told of %d rules, and %d are left", len(rules), len(h.ruleReadings()))
	}
	for _, d := range all {
		if body := decodeBody(t, d); asObject(body["sender"])["login"] != world.Owner || asObject(body["repository"])["full_name"] != world.RepoLedger {
			t.Errorf("%s of %v by %v", d.Action, body["repository"], body["sender"])
		}
	}

	app.received()
	out := deliver(t, h.f, "")
	sent := slices.DeleteFunc(app.received(), func(name string) bool { return !strings.HasPrefix(name, "branch_protection_rule ") })
	if !out.Settled || len(sent) != len(all) {
		t.Fatalf("the App got %q (settled %v), want %d", sent, out.Settled, len(all))
	}
	for i, d := range all {
		if sent[i] != d.Event+" "+d.Action {
			t.Errorf("sent %q, want %s %s", sent[i], d.Event, d.Action)
		}
	}
}

// TestProtectionRuleWebhookAudience: an App needs Administration: read on the
// repository, and to ask. One that writes a rule hears of its own.
func TestProtectionRuleWebhookAudience(t *testing.T) {
	t.Parallel()
	h := newLedgerRules(t, world.ReviewerHookURL)
	const none, read, write = `{"metadata":"read"}`, `{"metadata":"read","administration":"read"}`, `{"metadata":"read","administration":"write"}`
	for _, app := range []struct{ slug, events, repo, may, granted string }{
		{"guard", `["branch_protection_rule"]`, "ledger", read, read},
		{"elsewhere", `["branch_protection_rule"]`, "api", read, read},
		{"not-asking", `[]`, "ledger", read, read},
		{"unable", `["branch_protection_rule"]`, "ledger", read, none},
		{"keeper", `["branch_protection_rule"]`, "ledger", write, write},
	} {
		h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: app.slug, Name: app.slug, Owner: "acme", URL: "https://acme.test/" + app.slug, Permissions: twintest.JSON[map[string]string](t, app.may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + app.slug, ContentType: orgdomain.HookJSON}, Events: twintest.JSON[[]string](t, app.events)}))
		h.f.tell(eventlog.By("owen", orgdomain.AppInstalled{App: app.slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{app.repo}, Permissions: twintest.JSON[map[string]string](t, app.granted)}))
	}
	h.f.tell(eventlog.By("twin", orgdomain.TokenIssued{Token: "keeper-token", Login: "keeper[bot]"}))
	got := h.told(func() {
		const rule = `{"required_status_checks":null,"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null}`
		if r := h.f.do(http.MethodPut, mainProtection, "keeper-token", rule); r.status != http.StatusOK {
			t.Fatalf("an App protects main: %d %s", r.status, r.body)
		}
	})
	if want := []string{"guard branch_protection_rule created owed", "keeper branch_protection_rule created owed"}; !slices.Equal(names(got), want) {
		t.Fatalf("a rule made: %q, want %q", names(got), want)
	}
	if by := asObject(decodeBody(t, got[0])["sender"])["login"]; by != "keeper[bot]" {
		t.Errorf("sent by %v", by)
	}

	seq := h.f.twin.Status().Seq
	for name, d := range map[string]eventlog.Draft{
		"a new App":     eventlog.By("owen", orgdomain.AppRegistered{Slug: "hopeful", Name: "hopeful", Owner: "acme", URL: "https://acme.test/hopeful", Permissions: map[string]string{"metadata": "read"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/hopeful", ContentType: orgdomain.HookJSON}, Events: []string{"branch_protection_rule"}}),
		"the reviewer":  eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: []string{"branch_protection_rule"}}),
		"write to code": eventlog.By("owen", orgdomain.AppRegistered{Slug: "coder", Name: "coder", Owner: "acme", URL: "https://acme.test/coder", Permissions: map[string]string{"contents": "write", "metadata": "read"}, Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/coder", ContentType: orgdomain.HookJSON}, Events: []string{"branch_protection_rule"}}),
	} {
		if said := h.f.refusal(d); !strings.Contains(said, "branch_protection_rule") {
			t.Errorf("%s subscribes without Administration: %s", name, said)
		}
	}
	if now := h.f.twin.Status().Seq; now != seq {
		t.Errorf("a refused subscription recorded something: %d, was %d", now, seq)
	}
}

// TestProtectionRuleWebhooksWithheld: what no document settles about a rule is
// listed by name, and what is known beside it is still told.
func TestProtectionRuleWebhooksWithheld(t *testing.T) {
	t.Parallel()
	h := newRuleHooks(t, world.ReviewerHookURL)
	h.branch("side", "main")
	h.branch("plain", "main")
	h.f.tell(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "engineering", Repo: "acme/ledger", Permission: orgdomain.Write}))
	rename := func(from, to string) func() {
		return h.owner(http.MethodPost, ledgerAPI+"/branches/"+from+"/rename", fmt.Sprintf(`{"new_name":%q}`, to))
	}
	var edited map[string]any // the rule as an edit last told it
	for _, step := range []struct {
		name string
		do   func()
		want string // the action, and the open question of a withheld one
	}{
		{"only bob force pushes", h.admin(prdomain.BranchProtectionRuleCreated{Repo: "acme/ledger", Pattern: "side", Rule: prdomain.ProtectionRule{ForcePushers: &prdomain.ActorList{Users: []string{"bob"}}}}), "created W64"},
		{"bob no more", h.admin(prdomain.BranchProtectionRuleEdited{Repo: "acme/ledger", Pattern: "side", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}}}), "edited"},
		{"the same again", h.admin(prdomain.BranchProtectionRuleEdited{Repo: "acme/ledger", Pattern: "side", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}}}), "edited W62"},
		{"bob skips the review", h.admin(prdomain.BranchProtectionRuleEdited{Repo: "acme/ledger", Pattern: "side", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, Bypassers: &prdomain.ActorList{Users: []string{"bob"}}}}}), "edited W62"},
		{"a team may push", h.admin(prdomain.BranchProtectionRuleEdited{Repo: "acme/ledger", Pattern: "side", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}, Pushers: &prdomain.ActorList{Teams: []string{"engineering"}}}}), "edited W65"},
		{"bob alone may push", h.admin(prdomain.BranchProtectionRuleEdited{Repo: "acme/ledger", Pattern: "side", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}, Pushers: &prdomain.ActorList{Users: []string{"bob"}}}}), "edited W65"}, // the old names
		{"anyone may push", h.admin(prdomain.BranchProtectionRuleEdited{Repo: "acme/ledger", Pattern: "side", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}}}), "edited"},
		{"its branch renamed", rename("side", "aside"), "edited W63"},
		{"a branch without a rule renamed", rename("plain", "plainer"), ""},
		{"removed under its new name", h.admin(prdomain.BranchProtectionRuleDeleted{Repo: "acme/ledger", Pattern: "aside"}), "deleted"},
	} {
		var got []string
		owed := h.told(step.do)
		for _, d := range owed {
			name := d.Action
			if d.State == "withheld" {
				_, question, _ := strings.Cut(d.Reason, "(open question ")
				name += " " + strings.TrimSuffix(question, ")")
			}
			got = append(got, name)
		}
		if strings.Join(got, ", ") != step.want {
			t.Errorf("%s: %q, want %q", step.name, got, step.want)
		}
		if step.want == "edited" && len(owed) == 1 {
			edited = asObject(decodeBody(t, owed[0])["rule"])
		}
		if step.want != "deleted" || len(owed) != 1 {
			continue
		}
		// The rename took the rule along, and changed it.
		rule := asObject(decodeBody(t, owed[0])["rule"])
		if rule["name"] != "aside" || rule["updated_at"] == edited["updated_at"] || rule["created_at"] != edited["created_at"] {
			t.Errorf("%s: %v, and as last edited %v", step.name, rule, edited)
		}
	}
}
