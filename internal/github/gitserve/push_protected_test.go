package gitserve_test

import (
	"fmt"
	"maps"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A push a branch's protection rule refuses (card 174,
// docs/domain-branch-protection.md#what-a-rule-does-to-a-branch). GitHub's
// GH006 line and a required check's are documented; that there is one line per
// violation, and the reason beside the ref, are believed.

const (
	gh006     = "remote: error: GH006: Protected branch update failed for refs/heads/"
	mustPull  = "remote: error: Changes must be made through a pull request."
	noForce   = "remote: error: Cannot force-push to this branch"
	noDelete  = "remote: error: Cannot delete this branch"
	declined  = "(protected branch hook declined)"
	otherwise = "(pre-receive hook declined)"
)

// events is the twin's whole log.
func (g *gitTwin) events() string {
	g.t.Helper()
	status, v := g.do(http.MethodGet, "/_twin/events", "", nil)
	if status != http.StatusOK {
		g.t.Fatalf("the log: %d", status)
	}
	return fmt.Sprint(v)
}

// protect puts a rule on a branch of acme/api as its owner.
func (g *gitTwin) protect(branch, body string) {
	g.t.Helper()
	status, v := g.do(http.MethodPut, "/repos/acme/api/branches/"+branch+"/protection", world.Token(world.Owner), []byte(body))
	if status != http.StatusOK {
		g.t.Fatalf("protecting %s: %d %v", branch, status, v)
	}
}

// aRule is a rule that asks for a pull request, with more keys.
func aRule(admins bool, more string) string {
	return fmt.Sprintf(`{"required_status_checks":null,"enforce_admins":%t,"required_pull_request_reviews":{"required_approving_review_count":1},"restrictions":null%s}`, admins, more)
}

// pusher is a clone of acme/api that pushes as anyone.
type pusher struct {
	*gitTwin
	dir string
	env []string
}

func (g *gitTwin) pusher() pusher {
	g.t.Helper()
	dir := g.work("acme/api", world.Token(world.Alice))
	return pusher{g, dir, pushEnv(dir)}
}

func (p pusher) git(args ...string) string {
	p.t.Helper()
	return strings.TrimSpace(mustGitEnv(p.t, p.dir, p.env, args...))
}

// commit makes a commit with a file of the name.
func (p pusher) commit(name string) string {
	p.t.Helper()
	write(p.t, filepath.Join(p.dir, name), name+"\n", 0o644)
	p.git("add", "-A")
	p.git("commit", "--quiet", "-m", "Add "+name)
	return p.git("rev-parse", "HEAD")
}

// refused pushes, and wants these lines and only these from the twin, with
// nothing appended and no ref moved.
func (p pusher) refused(token string, want []string, args ...string) {
	p.t.Helper()
	before, log := refs(p.t, p.mirror("acme/api", token)), p.events()
	out, err := gitWith(p.t, p.dir, p.env, append([]string{"push", p.remote("acme/api", token)}, args...)...)
	if err == nil {
		p.t.Fatalf("push %v was taken: %s", args, out)
	}
	var got []string
	for line := range strings.Lines(out) {
		line = strings.Join(strings.Fields(line), " ") // git pads a remote's line
		if strings.HasPrefix(line, "remote: ") || strings.HasPrefix(line, "! ") {
			got = append(got, line)
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		p.t.Errorf("push %v says\n%s\nwant\n%s", args, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if after := refs(p.t, p.mirror("acme/api", token)); !maps.Equal(after, before) {
		p.t.Errorf("push %v moved refs: %v, were %v", args, after, before)
	}
	if p.events() != log {
		p.t.Errorf("push %v appended", args)
	}
}

// taken pushes and wants the branch at the commit.
func (p pusher) taken(token, branch, sha string, args ...string) {
	p.t.Helper()
	p.git(append([]string{"push", "--quiet", p.remote("acme/api", token)}, args...)...)
	if got := refs(p.t, p.mirror("acme/api", token))["refs/heads/"+branch]; got != sha {
		p.t.Errorf("push %v left %s at %q, want %q", args, branch, got, sha)
	}
}

func rejected(what, reason string) string { return "! [remote rejected] " + what + " " + reason }

// TestPushProtected: a real push to a protected branch, forward, forced and as
// a deletion, by a writer, an App and an admin the rule includes, and one it
// doesn't.
func TestPushProtected(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice, owen := world.Token(world.Alice), world.Token(world.Owner)
	p := g.pusher()
	old := p.git("rev-parse", "HEAD")
	p.git("push", "--quiet", p.remote("acme/api", alice), "HEAD:refs/heads/stable")
	g.protect("main", aRule(false, ""))
	g.protect("stable", aRule(true, ""))

	first := p.commit("one.txt")
	held := []string{gh006 + "main.", mustPull, rejected("main -> main", declined)}
	p.refused(alice, held, "main")
	// The same objects again: nothing of the first try was kept.
	p.refused(alice, held, "main")
	tellPusher(g)
	p.refused("pusher-token", held, "main")

	// An admin the rule doesn't include pushes, but doesn't force.
	p.taken(owen, "main", first, "main")
	p.git("reset", "--quiet", "--hard", old)
	p.commit("two.txt")
	p.refused(alice, []string{gh006 + "main.", mustPull, noForce, rejected("main -> main", declined)}, "--force", "main")
	p.refused(owen, []string{gh006 + "main.", noForce, rejected("main -> main", declined)}, "--force", "main")

	// The stable branch includes admins, and nobody deletes it.
	for _, token := range []string{alice, owen} {
		p.refused(token, []string{gh006 + "stable.", mustPull, rejected("main -> stable", declined)}, "main:stable")
		p.refused(token, []string{gh006 + "stable.", noDelete, rejected("stable", declined)}, ":stable")
	}
}

// tellPusher installs an App that may write acme's contents, with a token.
func tellPusher(g *gitTwin) {
	g.t.Helper()
	const grants = `"permissions":{"contents":"write","metadata":"read"}`
	body := `{"actor":"owen","type":"app_registered","payload":{"slug":"pusher","name":"Pusher","owner":"acme","url":"https://acme.test/pusher",` + grants + `}}
{"actor":"owen","type":"app_installed","payload":{"app":"pusher","org":"acme","repository_selection":"all",` + grants + `}}
{"actor":"twin","type":"token_issued","payload":{"token":"pusher-token","login":"pusher[bot]"}}`
	if status, v := g.do(http.MethodPost, "/_twin/events", "", []byte(body)); status != http.StatusOK {
		g.t.Fatalf("the App: %d %v", status, v)
	}
}

// TestPushProtectedAmongOthers: a push of several refs is all or nothing
// (B16), and each ref that is refused says why: a protected one in GitHub's
// words, another in the twin's, and the rest that the push was declined. Then
// the same commits push on their own.
func TestPushProtectedAmongOthers(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice := world.Token(world.Alice)
	p := g.pusher()
	p.git("push", "--quiet", p.remote("acme/api", alice), "HEAD:refs/heads/stable")
	g.protect("main", aRule(false, ""))
	g.protect("stable", aRule(false, `,"allow_deletions":false`))
	sha := p.commit("one.txt")
	said := []string{
		gh006 + "main.", mustPull, gh006 + "stable.", noDelete,
		rejected("main -> main", declined), rejected("stable", declined), rejected("main -> free", otherwise),
	}
	p.refused(alice, said, "main", "main:free", ":stable")
	p.refused(alice, said, "--atomic", "main", "main:free", ":stable")
	p.taken(alice, "free", sha, "main:free")

	// More refs than a pipe holds the names of.
	const refs = 900
	long := strings.Repeat("long", 20)
	many := append(make([]string, 0, 1+refs), "main")
	want := append(make([]string, 0, 3+refs), gh006+"main.", mustPull, rejected("main -> main", declined))
	for i := range refs {
		name := fmt.Sprintf("%s-%03d", long, i)
		many = append(many, "main:refs/heads/"+name)
		want = append(want, rejected("main -> "+name, otherwise))
	}
	p.refused(alice, want, many...)
}

// TestPushUnderLockSignaturesLinear: the other rules a push meets, each with
// its line, and a signed commit refused in the twin's own words.
func TestPushUnderLockSignaturesLinear(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice, owen := world.Token(world.Alice), world.Token(world.Owner)
	p := g.pusher()
	const none = `{"required_status_checks":null,"enforce_admins":false,"required_pull_request_reviews":null,"restrictions":null%s}`
	const failed = `{"required_status_checks":{"strict":false,"contexts":["ci/build"]},"enforce_admins":false,"required_pull_request_reviews":null,"restrictions":null}`
	line := func(words string) []string {
		return []string{gh006 + "main.", "remote: error: " + words, rejected("main -> main", declined)}
	}
	start := p.git("rev-parse", "HEAD")
	p.commit("one.txt")
	g.protect("main", fmt.Sprintf(none, `,"lock_branch":true`))
	p.refused(alice, line("Cannot change this locked branch"), "main")
	g.protect("main", failed)
	p.refused(alice, line(`Required status check "ci/build" is expected.`), "main")

	g.protect("main", fmt.Sprintf(none, ""))
	if status, v := g.do(http.MethodPost, "/repos/acme/api/branches/main/protection/required_signatures", owen, nil); status != http.StatusOK {
		t.Fatalf("signatures: %d %v", status, v)
	}
	p.refused(alice, line("Commits must have verified signatures."), "main")
	// The same commit, signed: the twin can't tell whose the signature is.
	head, message, _ := strings.Cut(mustGit(t, p.dir, "cat-file", "commit", "HEAD"), "\n\n")
	signed := strings.TrimSpace(gitIn(t, p.dir, head+"\ngpgsig -----BEGIN PGP SIGNATURE-----\n \n abc\n -----END PGP SIGNATURE-----\n\n"+message, "hash-object", "-t", "commit", "-w", "--stdin"))
	out, err := gitWith(t, p.dir, p.env, "push", p.remote("acme/api", alice), signed+":refs/heads/main")
	if err == nil || strings.Contains(out, "GH006") || !strings.Contains(out, "a signed commit where signatures are required") || !strings.Contains(out, otherwise) {
		t.Errorf("a signed commit: %v\n%s", err, out)
	}
	if status, v := g.do(http.MethodDelete, "/repos/acme/api/branches/main/protection/required_signatures", owen, nil); status != http.StatusNoContent {
		t.Fatalf("signatures off: %d %v", status, v)
	}

	g.protect("main", fmt.Sprintf(none, `,"required_linear_history":true`))
	p.git("checkout", "--quiet", "-b", "side", start)
	p.commit("side.txt")
	p.git("checkout", "--quiet", "main")
	p.git("merge", "--quiet", "--no-ff", "-m", "Merge side", "side")
	p.refused(alice, line("This branch must not contain merge commits."), "main")
	p.git("reset", "--quiet", "--hard", "HEAD^1")
	p.taken(alice, "main", p.git("rev-parse", "HEAD"), "main")
}

// TestPushRestricted: a push to a branch whose rule says who may push, and one
// that makes a branch such a rule won't let everyone make, is refused in the
// same form (believed: GitHub's line for a creation isn't documented).
func TestPushRestricted(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice, bob, owen := world.Token(world.Alice), world.Token(world.Bob), world.Token(world.Owner)
	p := g.pusher()
	const mayNot = "remote: error: You're not authorized to push to this branch."
	const rule = `"rule":{"pushers":{"users":["bob"]},"block_creations":true,"enforce_admins":true}}`
	if status, v := g.do(http.MethodPost, "/_twin/events", "", []byte(`{"actor":"owen","type":"branch_protection_rule_edited","payload":{"repo":"acme/api","pattern":"main",`+rule+`}
{"actor":"owen","type":"branch_protection_rule_created","payload":{"repo":"acme/api","pattern":"cut/*",`+rule+`}`)); status != http.StatusOK {
		t.Fatalf("the rules: %d %v", status, v)
	}
	first := p.commit("one.txt")
	p.refused(alice, []string{gh006 + "main.", mayNot, rejected("main -> main", declined)}, "main")
	tellPusher(g)
	p.refused("pusher-token", []string{gh006 + "cut/1.", mayNot, rejected("main -> cut/1", declined)}, "main:refs/heads/cut/1")
	// With another ref beside it, neither is made.
	p.refused(alice, []string{gh006 + "cut/1.", mayNot, rejected("main -> cut/1", declined), rejected("main -> free", otherwise)}, "main:refs/heads/cut/1", "main:refs/heads/free")
	p.taken(bob, "main", first, "main")
	p.taken(bob, "cut/1", first, "main:refs/heads/cut/1")
	second := p.commit("two.txt")
	p.refused(alice, []string{gh006 + "cut/1.", mayNot, rejected("main -> cut/1", declined)}, "main:refs/heads/cut/1")
	p.taken(owen, "cut/1", second, "main:refs/heads/cut/1")
	p.taken(owen, "cut/2", second, "main:refs/heads/cut/2")
}
