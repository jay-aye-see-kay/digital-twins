package rest

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// editPayload is the edited payload of a ruleset that was one thing and is
// another, checked against GitHub's schema, and its changes. It is beneath the
// domain's refusal of the rules no card has built yet.
func (tr *translator) editPayload(v *webhooktest.Validator, was, is prdomain.Ruleset) string {
	tr.t.Helper()
	x := &exchange{version: Version20221128, api: "http://twin.test", viewer: auth.Viewer(world.Owner)}
	p := webhook.Payload{Event: "repository_ruleset", Action: "edited", Sender: world.Owner, Installation: &orgproj.Installation{ID: 1}, Repo: tr.repo.ID}
	var changes *obj
	o, err := tr.s.payload(tr.t.Context(), x, p, func(ctx context.Context, s *service, x *exchange, _ webhook.Payload) (*obj, error) {
		shown, err := s.rulesetObj(ctx, x, x.viewer, tr.repo, prproj.Ruleset{ID: 9, RepoID: tr.repo.ID, Says: is}, rulesetShown{bypassActors: true})
		if err != nil {
			return nil, err
		}
		changes, err = s.rulesetChanges(ctx, x, tr.repo, was, is, shown.vals[keyConditions])
		return newObj().set("repository_ruleset", shown).set("changes", changes), err
	})
	if err != nil {
		tr.t.Fatal(err)
	}
	body, err := json.Marshal(o)
	if err != nil {
		tr.t.Fatal(err)
	}
	for _, problem := range v.Payload("repository_ruleset edited", body) {
		tr.t.Errorf("%s", problem)
	}
	out, err := json.Marshal(changes)
	if err != nil {
		tr.t.Fatal(err)
	}
	return string(out)
}

// TestRulesetWebhookRuleChanges: each type of rule the twin has a model of put
// in a ruleset, taken out of it, changed if it has parameters, and left alone.
func TestRulesetWebhookRuleChanges(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	tr, v := newTranslator(t), webhooktest.Load(t)
	ruled := func(rules string) prdomain.Ruleset {
		t.Helper()
		out, err := tr.read(rules)
		if err != nil {
			t.Fatal(tr.refused(err))
		}
		return prdomain.Ruleset{Name: "trunk", Target: prdomain.TargetBranch, Enforcement: prdomain.EnforcementActive, Include: []string{"~ALL"}, Rules: out}
	}
	// Beside it, a rule that stays: what isn't changed isn't named.
	const signed, forced = `{"type":"required_signatures"}`, `{"type":"non_fast_forward"}`
	pull := strings.Trim(pullRule(""), "[]")
	checks := func(more string) string {
		return `{"type":"required_status_checks","parameters":{` + more + `"strict_required_status_checks_policy":false}}`
	}
	for _, c := range []struct {
		rule    string
		changed []string // the same type, with other parameters
	}{
		{rule: `{"type":"deletion"}`},
		{rule: signed},
		{rule: forced},
		{rule: `{"type":"required_linear_history"}`},
		{rule: `{"type":"creation"}`},
		{rule: `{"type":"update"}`, changed: []string{
			`{"type":"update","parameters":{"update_allows_fetch_and_merge":false}}`,
			`{"type":"update","parameters":{"update_allows_fetch_and_merge":true}}`,
		}},
		{rule: checks(`"required_status_checks":[{"context":"ci"}],`), changed: []string{
			checks(`"required_status_checks":[{"context":"ci","integration_id":7}],`),
			checks(`"required_status_checks":[{"context":"ci"},{"context":"lint"}],`),
			checks(`"do_not_enforce_on_create":false,"required_status_checks":[{"context":"ci"}],`),
		}},
		{rule: pull, changed: []string{
			strings.Replace(pull, `"required_approving_review_count":0`, `"required_approving_review_count":2`, 1),
			strings.Replace(pull, `"required_review_thread_resolution":false`, `"required_review_thread_resolution":true`, 1),
			strings.Replace(pull, `"dismiss_stale_reviews_on_push"`, `"allowed_merge_methods":["squash"],"dismiss_stale_reviews_on_push"`, 1),
			strings.Replace(pull, `"require_code_owner_review"`, fmt.Sprintf(`"dismissal_restriction":{"allowed_actors":[{"id":%d,"type":"User"}],"enabled":true},"require_code_owner_review"`, tr.f.userID(world.Bob)), 1),
		}},
	} {
		stays := signed
		if c.rule == signed {
			stays = forced
		}
		without, with := ruled("["+stays+"]"), ruled("["+c.rule+","+stays+"]")
		check := func(what, want string, was, is prdomain.Ruleset) {
			t.Helper()
			if got := tr.editPayload(v, was, is); got != want {
				t.Errorf("%s %s: changes %s\nwant %s", c.rule, what, got, want)
			}
		}
		check("added", `{"rules":{"added":[`+c.rule+`]}}`, without, with)
		check("deleted", `{"rules":{"deleted":[`+c.rule+`]}}`, with, without)
		check("left alone", `{}`, with, ruled("["+stays+","+c.rule+"]"))
		for _, now := range c.changed {
			check("updated", `{"rules":{"updated":[{"rule":`+now+`}]}}`, with, ruled("["+now+","+stays+"]"))
			check("updated back", `{"rules":{"updated":[{"rule":`+c.rule+`}]}}`, ruled("["+now+"]"), ruled("["+c.rule+"]"))
		}
	}

	// All at once, the rest of the ruleset too.
	was, is := ruled(`[{"type":"deletion"},{"type":"creation"},{"type":"update"}]`), ruled(`[`+forced+`,`+signed+`,{"type":"update","parameters":{"update_allows_fetch_and_merge":true}}]`)
	is.Name, is.Enforcement, is.Exclude = "main line", prdomain.EnforcementDisabled, []string{"refs/heads/wip/**"}
	want := `{"name":{"from":"trunk"},"enforcement":{"from":"active"},` +
		`"conditions":{"updated":[{"condition":{"ref_name":{"include":["~ALL"],"exclude":["refs/heads/wip/**"]}},"changes":{"exclude":{"from":[]}}}]},` +
		`"rules":{"added":[{"type":"non_fast_forward"},{"type":"required_signatures"}],"deleted":[{"type":"deletion"},{"type":"creation"}],` +
		`"updated":[{"rule":{"type":"update","parameters":{"update_allows_fetch_and_merge":true}}}]}}`
	if got := tr.editPayload(v, was, is); got != want {
		t.Errorf("all at once: %s\nwant %s", got, want)
	}
}
