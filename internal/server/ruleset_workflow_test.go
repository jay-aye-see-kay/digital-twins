package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestHarnessSeedsARuleset follows a harness that seeds rulesets through the
// control plane: one without rules is taken and holds nothing, and one that says something the twin
// hasn't built is refused whole, by name, rather than taken and not enforced.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets.
// Believed: no recording has a ruleset.
func TestHarnessSeedsARuleset(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	seed := func(name, rules string) reply {
		return alice.tell(eventlog.By(world.Owner, prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: prdomain.Ruleset{Name: name, Enforcement: prdomain.EnforcementActive, Include: []string{"~DEFAULT_BRANCH"}, Rules: RAW(rules), Bypass: []prdomain.BypassActor{{Role: orgdomain.CreatorGrant, Mode: prdomain.BypassAlways}}}}))
	}
	alice.object(seed("trunk", `{}`), http.StatusOK)
	saved := alice.written()
	if !strings.Contains(saved, `"name":"trunk"`) {
		t.Error("no ruleset is written")
	}
	for rules, named := range map[string]string{
		`{"pull_request":{"reviews":{},"required_reviewers":[{}]}}`: "required_reviewers",
	} {
		if r := seed("strict", rules); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, "ruleset not modelled: "+named) {
			t.Errorf("a ruleset with %s: %d %s, want it refused naming %s", rules, r.status, r.body, named)
		}
	}
	if now := alice.written(); now != saved {
		t.Error("a refused ruleset is written")
	}
}
