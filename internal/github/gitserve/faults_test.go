package gitserve_test

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// script posts a fault rule and returns the answer's status and body.
func (g *gitTwin) script(rule string) (int, any) {
	g.t.Helper()
	return g.do(http.MethodPost, "/__control/faults", "", []byte(rule))
}

func (g *gitTwin) mustScript(rule string) {
	g.t.Helper()
	if status, v := g.script(rule); status != http.StatusOK {
		g.t.Fatalf("script %s: %d %v", rule, status, v)
	}
}

// hits is how many calls each rule in force has matched and faulted.
func (g *gitTwin) hits() [][2]int {
	g.t.Helper()
	status, v := g.do(http.MethodGet, "/__control/faults", "", nil)
	if status != http.StatusOK {
		g.t.Fatalf("faults: %d %v", status, v)
	}
	rules := list(v, "rules")
	out := make([][2]int, 0, len(rules))
	for _, r := range rules {
		matched, _ := obj(r, "matched").(float64)
		fired, _ := obj(r, "fired").(float64)
		out = append(out, [2]int{int(matched), int(fired)})
	}
	return out
}

// closedEnv is gitEnv with no way out but to this machine: anything else goes to
// a proxy that isn't there.
func closedEnv(dir string) []string {
	return append(gitEnv(dir), "http_proxy=http://127.0.0.1:1", "https_proxy=http://127.0.0.1:1", "no_proxy=127.0.0.1", "LC_ALL=C")
}

// fails runs git, which must fail having printed each of want, in order.
func fails(t *testing.T, dir string, env, want []string, args ...string) {
	t.Helper()
	out, err := runGitEnv(t, dir, env, args...)
	if err == nil {
		t.Fatalf("git %v got through a fault: %s", args, out)
	}
	rest := out
	for _, w := range want {
		_, after, ok := strings.Cut(rest, w)
		if !ok {
			t.Fatalf("git %v printed no %q, or not in order:\n%s", args, w, out)
		}
		rest = after
	}
}

// cutPack is what git prints when a pack stops short.
func cutPack() []string {
	return []string{"error: RPC failed; curl 18 ", "fetch-pack: unexpected disconnect while reading sideband packet", "fatal: early EOF", "fatal: fetch-pack: invalid index-pack output"}
}

// TestCloneFaults scripts each effect on one request of a clone. Real git fails
// with the error a user would see and leaves no clone behind. The rule is then
// spent, and the same command gets the whole repository.
func TestCloneFaults(t *testing.T) {
	t.Parallel()
	refused := func(status string) []string {
		return []string{"fatal: unable to access 'http://", "/acme/api.git/': The requested URL returned error: " + status}
	}
	for _, tc := range []struct {
		name, rule string
		want       []string
		matched    int // of the faulted clone's requests and the whole one's
	}{
		{"502", `{"git":{"repo":"acme/api","request":"info/refs"},"times":1,"effect":"bad_gateway"}`, refused("502"), 2},
		{"503 on any request", `{"git":{"repo":"acme/api"},"times":1,"effect":"service_unavailable"}`, refused("503"), 4},
		{"timeout", `{"git":{"repo":"ACME/{repo}","request":"info/refs"},"times":1,"effect":"timeout","status":504}`, refused("504"), 2},
		{"timeout of the pack", `{"git":{"request":"git-upload-pack"},"after":1,"times":1,"effect":"timeout"}`,
			[]string{"error: RPC failed; HTTP 502 ", "fatal: expected 'packfile'"}, 4},
		{"refs cut off", `{"git":{"repo":"acme/api","request":"info/refs"},"times":1,"effect":"cut_off","bytes":20}`,
			[]string{"fatal: unable to access 'http://", "/acme/api.git/': transfer closed with outstanding read data remaining"}, 2},
		{"pack cut off", `{"git":{"repo":"acme/api","request":"git-upload-pack"},"after":1,"times":1,"effect":"cut_off","bytes":2000}`, cutPack(), 4},
		{"pack cut off at its start", `{"git":{"repo":"acme/api","request":"git-upload-pack"},"after":1,"times":1,"effect":"cut_off","bytes":0}`,
			[]string{"error: RPC failed; curl 18 ", "fatal: expected 'packfile'"}, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newGitTwin(t)
			g.mustScript(tc.rule)
			dir := t.TempDir()
			env := closedEnv(dir)
			clone := []string{"-c", "protocol.version=2", "clone", g.remote("acme/api", ""), "c"}
			fails(t, dir, env, tc.want, clone...)
			if _, err := os.Stat(filepath.Join(dir, "c")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the failed clone left its directory: %v", err)
			}

			mustGitEnv(t, dir, env, clone...)
			c := filepath.Join(dir, "c")
			mustGitEnv(t, c, env, "fsck", "--strict")
			head := strings.TrimSpace(mustGitEnv(t, c, env, "rev-parse", "origin/main"))
			if want := str(g.rest("/repos/acme/api/branches/main", ""), "commit", "sha"); head != want {
				t.Errorf("the next clone has main at %s, REST says %s", head, want)
			}
			if got, want := g.hits(), [][2]int{{tc.matched, 1}}; !slices.Equal(got, want) {
				t.Errorf("matched and fired %v, want %v", got, want)
			}
		})
	}
}

// TestFetchAndPushFaults: from a point onward every fetch is cut off, and moves
// no ref, until the rules are cleared. A push whose answer is cut off was taken,
// though git says that it failed.
func TestFetchAndPushFaults(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice := world.Token(world.Alice)
	reader, w := g.mirror("acme/api", alice), filepath.Join(t.TempDir(), "w")
	mustGit(t, filepath.Dir(w), "clone", "--quiet", g.remote("acme/api", alice), w)
	env := append(pushEnv(w), closedEnv(w)...)
	writeFile(t, filepath.Join(w, "x.txt"), strings.Repeat("a line\n", 10), 0o644)
	mustGitEnv(t, w, env, "checkout", "--quiet", "-b", "cut")
	mustGitEnv(t, w, env, "add", "-A")
	mustGitEnv(t, w, env, "commit", "--quiet", "-m", "x")
	head := strings.TrimSpace(mustGitEnv(t, w, env, "rev-parse", "HEAD"))

	g.mustScript(`{"git":{"repo":"acme/api","request":"git-receive-pack"},"times":1,"effect":"cut_off","bytes":0}`)
	fails(t, w, env, []string{"error: RPC failed; curl 18 ", "the remote end hung up unexpectedly"}, "push", "origin", "cut")
	if got := str(g.rest("/repos/acme/api/branches/cut", alice), "commit", "sha"); got != head {
		t.Errorf("after the cut off push REST has the branch at %q, want %s", got, head)
	}
	mustGitEnv(t, w, env, "push", "--quiet", "origin", "cut") // up to date

	g.mustScript(`{"git":{"repo":"acme/api","request":"git-upload-pack"},"after":1,"effect":"cut_off","bytes":60}`)
	renv := closedEnv(reader)
	for range 2 {
		fails(t, reader, renv, []string{"error: RPC failed; curl 18 "}, "-c", "protocol.version=2", "fetch", "origin")
		if got := refs(t, reader)["refs/heads/cut"]; got != "" {
			t.Errorf("a fetch cut off moved the branch to %s", got)
		}
	}
	if status, v := g.do(http.MethodDelete, "/__control/faults", "", nil); status != http.StatusOK {
		t.Fatalf("clear: %d %v", status, v)
	}
	mustGitEnv(t, reader, renv, "fetch", "--quiet", "origin")
	if got := refs(t, reader)["refs/heads/cut"]; got != head {
		t.Errorf("after the clear the fetch has the branch at %q, want %s", got, head)
	}
}

// TestGitAndAPIRulesApart: an API rule never counts git's requests, whatever its
// path, nor a git rule the API's, and an API rule on one of git's paths is
// refused by name.
func TestGitAndAPIRulesApart(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	g.mustScript(`{"path":"/**","after":100,"effect":"bad_gateway"}`)
	g.mustScript(`{"git":{},"after":100,"effect":"bad_gateway"}`)
	dir := t.TempDir()
	mustGitEnv(t, dir, closedEnv(dir), "-c", "protocol.version=2", "clone", "--quiet", g.remote("acme/api", ""), "c")
	g.rest("/repos/acme/api", "")
	if got, want := g.hits(), [][2]int{{1, 0}, {3, 0}}; !slices.Equal(got, want) {
		t.Errorf("the API's and git's rules matched %v, want %v", got, want)
	}
	status, v := g.script(`{"path":"/acme/api.git/info/refs","effect":"bad_gateway"}`)
	if status != http.StatusUnprocessableEntity || !strings.Contains(str(v, "message"), "is git's, not the API's") {
		t.Errorf("an API rule on git's path: %d %v", status, v)
	}
}
