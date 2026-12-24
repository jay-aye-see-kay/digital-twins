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
func TestPushPastRulesets(t *testing.T) {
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

	const checks = "3 of 3 required status checks are expected."
	p.says(alice, bypassed("kept", checks), "main:kept")
	p.says(alice, bypassed("kept", "Cannot force-push to this branch", checks), "--force", old+":refs/heads/kept")
	// Git puts deletions first.
	p.says(alice, append(bypassed("old", "Cannot delete this branch"), bypassed("cut/a", "Cannot create ref due to creations being restricted.")...), ":old", "main:cut/a", "main:free")
	p.says(owen, nil, "main:stable")
	// Someone exempt is told nothing of that ruleset, and where whether they are isn't
	// known, that.
	g.ruleset("quiet", "refs/heads/quiet/*", `{"creation":true},"bypass":[{"user":"alice","mode":"exempt"}]`)
	g.ruleset("maybe", "refs/heads/maybe", `{"creation":true},"bypass":[{"user":"alice","mode":"always"},{"user":"owen","mode":"always"},{"role":"write","mode":"exempt"}]`)
	p.says(alice, nil, "main:quiet/a")
	p.says(owen, []string{`remote: not implemented: whether the push of refs/heads/maybe bypassed a rule: branch protection: whether they are exempt isn't known: the ruleset "maybe" exempts the role write, and theirs is higher (R4)`}, "main:maybe")
	p.refused(alice, append(ruled("merged", "merged", "Cannot create ref due to creations being restricted."), rejected("main -> merged", byRuleset)), "main:merged")
	if got := refs(t, p.mirror("acme/api", alice)); got["refs/heads/kept"] != old || got["refs/heads/cut/a"] != next || got["refs/heads/old"] != "" {
		t.Errorf("the refs after the pushes: %v", got)
	}
}

// says makes a push that is taken, and wants these lines of the remote.
func (p pusher) says(token string, want []string, args ...string) {
	t := p.t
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

// bypassed is what a push that got past a branch's rulesets is told, without its
// empty lines.
func bypassed(branch string, words ...string) []string {
	out := append(make([]string, 0, 1+len(words)), "remote: Bypassed rule violations for refs/heads/"+branch+":")
	for _, w := range words {
		out = append(out, "remote: - "+w)
	}
	return out
}

// signedCopy is the checked out commit with a signature, which the twin can't
// verify.
func (p pusher) signedCopy() string {
	t := p.t
	t.Helper()
	head, message, _ := strings.Cut(mustGit(t, p.dir, "cat-file", "commit", "HEAD"), "\n\n")
	return strings.TrimSpace(gitIn(t, p.dir, head+"\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n abc\n -----END PGP SIGNATURE-----\n\n"+message, "hash-object", "-t", "commit", "-w", "--stdin"))
}

// TestPushUnderSignedRulesets: a real push of unsigned commits where rulesets ask
// for signed ones, to a branch and to a new one, which is asked about the commits
// that no other branch had before the push; and of one the twin can't verify,
// refused by name, or taken from a bypass actor and named in the notice.
func TestPushUnderSignedRulesets(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice, bob, owen := world.Token(world.Alice), world.Token(world.Bob), world.Token(world.Owner)
	p := g.pusher()
	old := p.git("rev-parse", "HEAD")
	if status, v := g.do(http.MethodDelete, "/repos/acme/api/branches/main/protection", owen, nil); status != http.StatusNoContent {
		t.Fatalf("main's rule: %d %v", status, v)
	}
	g.ruleset("main", "refs/heads/main", `{"signatures":true},"bypass":[{"user":"alice","mode":"always"}]`)
	g.ruleset("cut", "refs/heads/cut/*", `{"signatures":true},"bypass":[{"user":"alice","mode":"always"}]`)
	g.ruleset("signed", "refs/heads/signed/*", `{"signatures":true}`)
	const unsigned = "Commits must have verified signatures."
	next := p.commit("one.txt")
	held := func(branch, escaped string) []string {
		return append(ruled(branch, escaped, unsigned), rejected("main -> "+branch, byRuleset))
	}
	for _, token := range []string{bob, owen} { // an admin too
		p.refused(token, held("main", "main"), "main")
		p.refused(token, held("cut/a", "cut%2Fa"), "main:cut/a")
	}
	p.refused(bob, append(ruled("cut/a", "cut%2Fa", unsigned), rejected("main -> free", "(pre-receive hook declined)"), rejected("main -> cut/a", byRuleset)), "main:free", "main:cut/a")
	p.taken(bob, "cut/old", old, old+":refs/heads/cut/old")

	copied := p.signedCopy()
	out, err := gitWith(t, p.dir, p.env, "push", p.remote("acme/api", bob), copied+":refs/heads/cut/s")
	if err == nil || strings.Contains(out, "GH013") || !strings.Contains(out, "a signed commit where signatures are required") {
		t.Errorf("a new branch with a signed commit: %v\n%s", err, out)
	}

	// Two at once: neither is why the other's commit isn't new.
	p.says(alice, append(bypassed("cut/a", unsigned), bypassed("cut/b", unsigned)...), "main:cut/a", "main:cut/b")
	p.says(alice, nil, "main:cut/c") // which others have now
	p.taken(bob, "signed/a", next, "main:signed/a")
	p.says(alice, bypassed("main", unsigned), "main")
	unknown := func(branch string) string {
		return "remote: not implemented: whether the push of refs/heads/" + branch + " bypassed a rule about signatures: branch protection: a signed commit where signatures are required, as the twin can't verify it (R131)"
	}
	p.says(alice, []string{unknown("cut/s")}, copied+":refs/heads/cut/s")
	g.ruleset("forced", "refs/heads/main", `{"non_fast_forward":true},"bypass":[{"user":"alice","mode":"always"}]`)
	p.says(alice, append(bypassed("main", "Cannot force-push to this branch"), unknown("main")), "--force", copied+":refs/heads/main")
}
