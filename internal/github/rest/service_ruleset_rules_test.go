package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The rules, read from a body into an event and shown from one, beneath the
// domain's refusal of those no card has built yet (card 227).

// translator reads and shows a ruleset's rules on acme/api as owen, with no
// request and nothing written.
type translator struct {
	t    *testing.T
	f    *fixture
	s    *service
	x    *exchange
	repo orgproj.Repo
}

func newTranslator(t *testing.T) *translator {
	t.Helper()
	f := newBase(t)
	repo, err := f.tw.Reader().Repo(t.Context(), auth.Viewer(world.Owner), "acme/api")
	if err != nil {
		t.Fatal(err)
	}
	return &translator{t: t, f: f, s: &service{reader: f.tw.Reader(), pulls: f.tw.Pulls()}, x: &exchange{api: "http://twin.test"}, repo: repo}
}

// refused is why the last call was, or fails.
func (tr *translator) refused(err error) string {
	tr.t.Helper()
	if !errors.Is(err, ErrProblem) || tr.x.problem == nil {
		tr.t.Fatalf("not an answered refusal: %v", err)
	}
	return tr.x.problem.message
}

func (tr *translator) read(rules string) (prdomain.RulesetRules, error) {
	c, err := tr.s.rulesetChange(tr.t.Context(), tr.x, auth.Viewer(world.Owner), tr.repo, []byte(`{"rules":`+rules+`}`), prproj.Ruleset{})
	if err != nil {
		return prdomain.RulesetRules{}, err
	}
	return *c.Rules, nil
}

func (tr *translator) show(ctx context.Context, rules prdomain.RulesetRules) string {
	tr.t.Helper()
	objs, err := tr.s.ruleObjs(ctx, tr.x, auth.Viewer(world.Owner), tr.repo, rules)
	if err != nil {
		tr.t.Fatal(err)
	}
	raw, err := json.Marshal(objs)
	if err != nil {
		tr.t.Fatal(err)
	}
	return string(raw)
}

// The five parameters a pull_request rule must have, all off.
const plainPull = `"dismiss_stale_reviews_on_push":false,"require_code_owner_review":false,"require_last_push_approval":false,"required_approving_review_count":0,"required_review_thread_resolution":false`

func pullRule(more string) string {
	return `[{"type":"pull_request","parameters":{` + plainPull + more + `}}]`
}

// TestRulesetRulesBothWays: each rule from a body into an event and back into an
// answer, which fits the description of both versions.
func TestRulesetRulesBothWays(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	tr := newTranslator(t)
	bob, eng := tr.f.userID(world.Bob), tr.f.teamID("engineering")
	schemas := rulesetSchemas(t)
	yes, no, app := true, false, int64(7)
	for _, c := range []struct {
		sent string
		want prdomain.RulesetRules
		back string // sent when empty
	}{
		{sent: `[]`},
		{
			sent: `[{"type":"creation"},{"type":"update"},{"type":"required_signatures"},{"type":"required_linear_history"},{"type":"non_fast_forward"},{"type":"deletion"}]`,
			want: prdomain.RulesetRules{Creation: true, Update: &prdomain.UpdateRule{}, Signatures: true, LinearHistory: true, NonFastForward: true, Deletion: true},
			back: `[{"type":"deletion"},{"type":"non_fast_forward"},{"type":"required_linear_history"},{"type":"required_signatures"},{"type":"creation"},{"type":"update"}]`,
		},
		{
			sent: `[{"type":"update","parameters":{"update_allows_fetch_and_merge":false}}]`,
			want: prdomain.RulesetRules{Update: &prdomain.UpdateRule{FetchAndMerge: &no}},
		},
		{
			sent: `[{"type":"required_status_checks","parameters":{"do_not_enforce_on_create":true,"required_status_checks":[{"context":"ci","integration_id":7},{"context":"lint"}],"strict_required_status_checks_policy":true}}]`,
			want: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Strict: true, NotOnCreate: &yes, Required: []prdomain.RequiredCheck{{Context: "ci", AppID: &app}, {Context: "lint"}}}},
		},
		{
			sent: `[{"type":"required_status_checks","parameters":{"required_status_checks":[],"strict_required_status_checks_policy":false}}]`,
			want: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{}}},
		},
		{
			sent: `[{"type":"merge_queue","parameters":{"check_response_timeout_minutes":60,"grouping_strategy":"ALLGREEN","max_entries_to_build":5,"max_entries_to_merge":4,"merge_method":"SQUASH","min_entries_to_merge":1,"min_entries_to_merge_wait_minutes":3}}]`,
			want: prdomain.RulesetRules{MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 1, MinMergeWait: 3, MaxMerge: 4, CheckTimeout: 60}},
		},
		{sent: pullRule(""), want: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{}}},
		{
			sent: `[{"type":"pull_request","parameters":{"allowed_merge_methods":["squash","merge"],"dismiss_stale_reviews_on_push":true,` +
				fmt.Sprintf(`"dismissal_restriction":{"allowed_actors":[{"id":%d,"type":"User"},{"id":%d,"type":"Team"}],"enabled":true},`, bob, eng) +
				`"require_code_owner_review":true,"require_extra_approval_for_unattributed_changes":false,"require_last_push_approval":true,"required_approving_review_count":2,"required_review_thread_resolution":true}}]`,
			want: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{
				Reviews: prdomain.ReviewRule{Approvals: 2, DismissStale: true, CodeOwners: true, LastPush: true,
					Dismissers: &prdomain.ActorList{Users: []string{"bob"}, Teams: []string{"engineering"}}},
				Conversations: true, Methods: []gitmodel.MergeMethod{gitmodel.Squash, gitmodel.MergeCommit}, ExtraApproval: &no,
			}},
		},
		// An empty list asks for nobody (R44), and a restriction that is off restricts nobody.
		{
			sent: pullRule(`,"required_reviewers":[],"dismissal_restriction":{"enabled":false}`),
			want: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{}}, back: pullRule(""),
		},
	} {
		got, err := tr.read(c.sent)
		if err != nil {
			t.Errorf("%s: %s", c.sent, tr.refused(err))
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s\nread as %+v\nwant    %+v", c.sent, got, c.want)
		}
		back := tr.show(t.Context(), c.want)
		if want := c.back; back != want && (want != "" || back != c.sent) {
			t.Errorf("shown as %s, want %s", back, c.sent)
		}
		var rules []json.RawMessage
		if err := json.Unmarshal([]byte(back), &rules); err != nil {
			t.Fatal(err)
		}
		for version, v := range schemas {
			for _, r := range rules {
				for _, p := range v.Schema("repository-rule", r) {
					t.Errorf("%s, %s: %s", version, r, p)
				}
			}
		}
	}
}

// TestRulesetRulesPassedOn: what the twin has no model of reaches the domain,
// which refuses it by name.
func TestRulesetRulesPassedOn(t *testing.T) {
	t.Parallel()
	tr := newTranslator(t)
	got, err := tr.read(`[{"type":"lock_branch","parameters":{"max_entries_to_build":5}},{"type":"workflows"}]`)
	if err != nil || !reflect.DeepEqual(got, prdomain.RulesetRules{Unmodelled: []string{"lock_branch", "workflows"}}) {
		t.Errorf("%+v, %v", got, err)
	}
	const reviewer = `{"file_patterns":["*"],"minimum_approvals":1,"reviewer":{"id":1,"type":"Team"}}`
	got, err = tr.read(pullRule(`,"required_reviewers":[` + reviewer + `]`))
	if err != nil || got.PullRequest == nil || len(got.PullRequest.RequiredReviewers) != 1 || string(got.PullRequest.RequiredReviewers[0]) != reviewer {
		t.Errorf("%+v, %v", got, err)
	}
}

// TestRulesetRulesRefused: a rule whose answer isn't known names what isn't.
func TestRulesetRulesRefused(t *testing.T) {
	t.Parallel()
	tr := newTranslator(t)
	restricted := func(who string) string {
		return pullRule(`,"dismissal_restriction":{"enabled":true,"allowed_actors":[` + who + `]}`)
	}
	for sent, named := range map[string]string{
		`[{"type":"pull_request"}]`: "pull_request without parameters (R43)",
		`[{"type":"pull_request","parameters":{"required_approving_review_count":1}}]`: "without dismiss_stale_reviews_on_push",
		pullRule(`,"teams":[]`):                 "teams",
		pullRule(`,"dismissal_restriction":{}`): "dismissal_restriction.enabled",
		pullRule(`,"dismissal_restriction":{"enabled":false,"allowed_actors":[{"id":1,"type":"User"}]}`): "R45",
		restricted(`{"id":1,"type":"IntegrationInstallation"}`):                                          "R42",
		restricted(`{"id":5,"type":"RepositoryRole"}`):                                                   "R42",
		restricted(`{"type":"User"}`):                                                                    "an id",
		restricted(`{"id":999999,"type":"User"}`):                                                        "R5",
		`[{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":true}}]`: "without required_status_checks",
		`[{"type":"required_status_checks","parameters":{"required_status_checks":[]}}]`:                 "strict_required_status_checks_policy",
		`[{"type":"required_status_checks","parameters":{"required_status_checks":[{"integration_id":1}],"strict_required_status_checks_policy":true}}]`: "a context",
		`[{"type":"update","parameters":{}}]`:                "update_allows_fetch_and_merge",
		`[{"type":"deletion","parameters":{"except":"me"}}]`: "except",
		`[{"type":"creation","when":"now"}]`:                 "when",
		`[{"type":"creation"},{"type":"creation"}]`:          "R12",
	} {
		_, err := tr.read(sent)
		if err == nil {
			t.Errorf("%s was read", sent)
		} else if got := tr.refused(err); !strings.Contains(got, named) {
			t.Errorf("%s: %s, want it to name %s", sent, got, named)
		}
	}
	_, err := tr.s.ruleObjs(t.Context(), tr.x, auth.Viewer(world.Owner), tr.repo, prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{
		Reviews: prdomain.ReviewRule{Dismissers: &prdomain.ActorList{Apps: []string{"acme-reader"}}}}})
	if got := tr.refused(err); !strings.Contains(got, "R42") {
		t.Errorf("an App shown among who may dismiss: %s", got)
	}
}
