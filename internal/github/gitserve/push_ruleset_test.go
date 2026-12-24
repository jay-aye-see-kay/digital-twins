package gitserve_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const byRuleset = "(push declined due to repository rule violations)"

// ruled is what a push refused by a ruleset says of a branch, without its empty
// lines (internal/server's TestConsumerRefsUnderARuleset has those).
func ruled(branch, escaped string, words ...string) []string {
	out := append(make([]string, 0, 2+len(words)),
		"remote: error: GH013: Repository rule violations found for refs/heads/"+branch+".",
		"remote: Review all repository rules at https://github.com/acme/api/rules?ref=refs%2Fheads%2F"+escaped)
	for _, w := range words {
		out = append(out, "remote: - "+w)
	}
	return out
}

func (g *gitTwin) ruleset(name, include, rules string) {
	g.t.Helper()
	body := fmt.Sprintf(`{"actor":"owen","type":"repository_ruleset_created","payload":{"repo":"acme/api","ruleset":{"name":%q,"enforcement":"active","include":[%q],"rules":%s}}}`, name, include, rules)
	if status, v := g.do(http.MethodPost, "/_twin/events", "", []byte(body)); status != http.StatusOK {
		g.t.Fatalf("the ruleset %s: %d %v", name, status, v)
	}
}

// TestPushUnderRulesets: a real push that a ruleset refuses, alone, beside a
// protection rule (R10), and among refs that a rule or nothing refuses. What
// protection alone refuses still reads GH006.
func TestPushUnderRulesets(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice, owen := world.Token(world.Alice), world.Token(world.Owner)
	p := g.pusher()
	old := p.git("rev-parse", "HEAD")
	next := p.commit("one.txt")
	p.git("push", "--quiet", p.remote("acme/api", alice), "main:refs/heads/kept", "main:refs/heads/stable")
	g.protect("stable", aRule(true, ""))
	g.ruleset("still", "~ALL", `{"non_fast_forward":true}`)
	g.ruleset("cut/*", "refs/heads/cut/*", `{"creation":true}`)
	g.ruleset("kept", "refs/heads/kept", `{"deletion":true}`)
	g.ruleset("checked", "refs/heads/checked/*", `{"checks":{"required":[{"context":"ci"},{"context":"lint"}]}}`)
	const cannotForce, cannotCreate, cannotDelete = "Cannot force-push to this branch", "Cannot create ref due to creations being restricted.", "Cannot delete this branch"

	back := old + ":refs/heads/"
	for _, token := range []string{alice, owen} { // an admin too
		p.refused(token, append(ruled("kept", "kept", cannotForce), rejected(old+" -> kept", byRuleset)), "--force", back+"kept")
	}
	p.refused(alice, append(ruled("stable", "stable", "Changes must be made through a pull request.", cannotForce), rejected(old+" -> stable", byRuleset)), "--force", back+"stable")
	p.refused(alice, []string{gh006 + "stable.", noDelete, rejected("stable", declined)}, ":stable")

	// All or nothing, each ref with its own answer; git puts deletions first.
	want := append(ruled("kept", "kept", cannotDelete), gh006+"stable.", noDelete)
	want = append(append(want, ruled("cut/a", "cut%2Fa", cannotCreate)...),
		rejected("kept", byRuleset), rejected("stable", declined), rejected("main -> cut/a", byRuleset), rejected("main -> free", "(pre-receive hook declined)"))
	p.refused(alice, want, ":kept", ":stable", "main:cut/a", "main:free")
	p.refused(owen, append(ruled("checked/a", "checked%2Fa", "2 of 2 required status checks are expected."), rejected("main -> checked/a", byRuleset)), "main:checked/a")
	p.taken(alice, "free", next, "main:free")
}
