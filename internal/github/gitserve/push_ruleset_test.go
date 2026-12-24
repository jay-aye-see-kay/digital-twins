package gitserve_test

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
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

// TestPushPastRulesets: a real push that rulesets' bypass actors make is taken and
// told what it got past, a line for each, for every branch it moved, made or
// deleted; and told nothing where no rule is broken, where only protection let them
// past (R11) or where the bypass is for merges alone, which refuses it.
func TestPushPastRulesets(t *testing.T) { //nolint:funlen // one world, push by push
	t.Parallel()
	g := newGitTwin(t)
	alice, owen := world.Token(world.Alice), world.Token(world.Owner)
	p := g.pusher()
	old := p.git("rev-parse", "HEAD")
	p.git("push", "--quiet", p.remote("acme/api", alice), "main:refs/heads/kept", "main:refs/heads/stable", "main:refs/heads/old")
	g.protect("stable", aRule(false, ""))
	next := p.commit("one.txt")
	past := func(name, include, rules, mode string) {
		t.Helper()
		g.ruleset(name, include, rules+`,"bypass":[{"user":"alice","mode":"`+mode+`"},{"org_admins":true,"mode":"always"}]`)
	}
	past("kept", "refs/heads/kept", `{"non_fast_forward":true,"checks":{"required":[{"context":"ci"},{"context":"lint"}]}}`, "always")
	past("more", "refs/heads/kept", `{"checks":{"required":[{"context":"ci"},{"context":"docs"}]}}`, "always")
	past("cut", "refs/heads/cut/*", `{"creation":true}`, "always")
	past("old", "refs/heads/old", `{"deletion":true}`, "always")
	past("merges", "refs/heads/merged", `{"creation":true}`, "pull_request")

	says := func(token string, want []string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"push", p.remote("acme/api", token)}, args...)...) //nolint:gosec // the test's own arguments
		cmd.Dir, cmd.Env = p.dir, append(os.Environ(), p.env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("push %v: %v: %s", args, err, out)
		}
		var got []string
		for line := range strings.Lines(string(out)) {
			if line = strings.Join(strings.Fields(line), " "); strings.HasPrefix(line, "remote: ") {
				got = append(got, line)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("push %v says\n%s\nwant\n%s", args, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
	bypassed := func(branch string, words ...string) []string {
		out := append(make([]string, 0, 1+len(words)), "remote: Bypassed rule violations for refs/heads/"+branch+":")
		for _, w := range words {
			out = append(out, "remote: - "+w)
		}
		return out
	}
	const checks = "3 of 3 required status checks are expected."
	says(alice, bypassed("kept", checks), "main:kept")
	says(alice, bypassed("kept", "Cannot force-push to this branch", checks), "--force", old+":refs/heads/kept")
	// Git puts deletions first.
	says(alice, append(bypassed("old", "Cannot delete this branch"), bypassed("cut/a", "Cannot create ref due to creations being restricted.")...), ":old", "main:cut/a", "main:free")
	says(owen, nil, "main:stable")
	p.refused(alice, append(ruled("merged", "merged", "Cannot create ref due to creations being restricted."), rejected("main -> merged", byRuleset)), "main:merged")
	if got := refs(t, p.mirror("acme/api", alice)); got["refs/heads/kept"] != old || got["refs/heads/cut/a"] != next || got["refs/heads/old"] != "" {
		t.Errorf("the refs after the pushes: %v", got)
	}
}
