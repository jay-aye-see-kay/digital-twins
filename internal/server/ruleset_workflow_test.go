package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestHarnessSeedsARuleset follows a harness that seeds rulesets through the
// control plane: one without rules is taken, saved with the log and holds
// nothing, and one that says something the twin hasn't built is refused whole, by
// name, rather than taken and not enforced.
//
// Source: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets.
// Believed: no recording has a ruleset.
func TestHarnessSeedsARuleset(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	seed := func(name, rules string) reply {
		return alice.do(http.MethodPost, "/_twin/events", fmt.Sprintf(
			`{"actor":%q,"type":"repository_ruleset_created","payload":{"repo":"acme/api","ruleset":{"name":%q,"enforcement":"active","include":["~DEFAULT_BRANCH"],"rules":%s,"bypass":[{"role":"admin","mode":"always"}]}}}`,
			world.Owner, name, rules))
	}
	alice.object(seed("trunk", `{}`), http.StatusOK)
	saved := alice.do(http.MethodGet, "/_twin/events", "").body
	if !strings.Contains(saved, `"name":"trunk"`) {
		t.Error("the saved log has no ruleset")
	}
	for rules, named := range map[string]string{
		`{"linear_history":true}`: "the rule required_linear_history",
		`{"merge_queue":{}}`:      "the rule merge_queue",
		`{"deletion":true}`:       "bypass actors on a ruleset with rules",
	} {
		if r := seed("strict", rules); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, "ruleset not modelled: "+named) {
			t.Errorf("a ruleset with %s: %d %s, want it refused naming %s", rules, r.status, r.body, named)
		}
	}
	if now := alice.do(http.MethodGet, "/_twin/events", "").body; now != saved {
		t.Error("a refused ruleset changed the log")
	}
}
