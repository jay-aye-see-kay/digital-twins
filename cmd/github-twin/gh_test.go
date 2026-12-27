package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The gh CLI as a consumer (card 041; docs/server.md "Pointing gh at the
// twin"): the flake's gh runs its everyday read commands against this binary,
// serving the base world, as each viewer, and each command either works, and
// agrees with the twin's REST API, or fails with a named "not implemented"
// field or an expected refusal. Any other failure fails the test.
//
// gh comes from the Nix flake's dev shell (flake.nix, docs/tools-and-shipping.md) and the
// test checks its version against ghPin, because another gh sends other
// queries. It runs TWIN_GH if set, else the first gh on PATH. A missing gh or
// another version skips the test; `mise run check` and `verify` set
// TWIN_GH_REQUIRED, so there it fails instead.
//
// It never reaches GitHub: every gh and git runs with an environment built
// from scratch (no GITHUB_TOKEN, GH_ENTERPRISE_TOKEN or the user's config,
// credential helpers and keyring), a fresh GH_CONFIG_DIR, HOME and git
// config, GH_HOST=github.localhost and a twin token, plain HTTP through
// HTTP_PROXY to the twin, and HTTPS through a proxy on a closed port, so a
// stray https request fails at once.

// ghHost is gh's development host: plain HTTP to api.github.localhost.
const ghHost = "github.localhost"

// closedProxy is where HTTPS goes: nothing listens on the discard port.
const closedProxy = "http://127.0.0.1:9"

// ghPin is the gh version the flake gives (nixpkgs' gh, locked in flake.lock).
// After `nix flake update`, if the tests say it differs: run
// `gh --version` in `nix develop`, set ghPin to it, run
// scripts/gh-queries.sh (offline; its header says how) to regenerate
// internal/github/graphql/testdata/gh-queries.json, and fix what the new gh
// changed (docs/tools-and-shipping.md).
const ghPin = "2.106.1"

// ghTools finds the flake's gh (at ghPin) and git, or skips (fails under TWIN_GH_REQUIRED).
func ghTools(t *testing.T) (gh, git string) {
	t.Helper()
	unavailable := func(format string, args ...any) {
		t.Helper()
		if os.Getenv("TWIN_GH_REQUIRED") != "" {
			t.Fatalf(format, args...)
		}
		t.Skipf(format+" (set TWIN_GH_REQUIRED to fail instead)", args...)
	}
	gh, from := ghPath()
	if gh == "" {
		unavailable("gh %s is not on PATH: run inside `nix develop` (docs/tools-and-shipping.md), or set TWIN_GH to its path", ghPin)
	}
	out, err := exec.CommandContext(t.Context(), gh, "--version").Output()
	if err != nil {
		t.Fatalf("%s --version (%s): %v", gh, from, err)
	}
	if !strings.HasPrefix(string(out), "gh version "+ghPin+" ") {
		unavailable("gh from %s (%s) is %q, but ghPin is %s: after `nix flake update`, re-pin ghPin in cmd/github-twin/gh_test.go to `gh --version`, regenerate gh-queries.json with scripts/gh-queries.sh and fix what changed (docs/tools-and-shipping.md)",
			from, gh, strings.SplitN(string(out), "\n", 2)[0], ghPin)
	}
	if git, err = exec.LookPath("git"); err != nil {
		unavailable("git is not on PATH")
	}
	return gh, git
}

// ghPath is the gh to run and where it came from: TWIN_GH if set, else the
// first gh on PATH; "" if there is none.
func ghPath() (path, from string) {
	if p := os.Getenv("TWIN_GH"); p != "" {
		return p, "TWIN_GH"
	}
	if p, err := exec.LookPath("gh"); err == nil {
		return p, "PATH"
	}
	return "", ""
}

// ghToken is the gho_-style token the test issues each user, with the base
// world's scopes: gh shows "Token scopes" only for a token that starts gho_
// or ghp_ (card 040).
func ghToken(login string) string { return "gho_twin_" + login }

// issueGhTokens issues each user's gho_ token through the control plane.
func issueGhTokens(t *testing.T, addr string) {
	t.Helper()
	var lines bytes.Buffer
	for _, v := range world.Viewers() {
		if v.Login == "" || v.Login == world.AppBot {
			continue
		}
		line, err := json.Marshal(map[string]any{"actor": "twin", "type": "token_issued", "payload": map[string]any{
			"token": ghToken(v.Login), "login": v.Login, "scopes": world.Scopes(v.Login), "oauth_client_id": "178c6fc778ccc68e1d6a",
		}})
		if err != nil {
			t.Fatal(err)
		}
		lines.Write(append(line, '\n'))
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+"/_twin/events", &lines)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("issue tokens: %d %s", res.StatusCode, b)
	}
}

// ghViewer runs gh and git as one viewer, in a directory of its own.
type ghViewer struct {
	t           *testing.T
	gh, git     string
	addr, login string
	token       string
	dir         string
	env         []string
	stdin       string // of the commands to come
}

func newGhViewer(t *testing.T, gh, git, addr string, v world.Viewer) *ghViewer {
	t.Helper()
	g := &ghViewer{t: t, gh: gh, git: git, addr: addr, login: v.Login, token: v.Token, dir: t.TempDir()}
	if v.Login != world.AppBot {
		g.token = ghToken(v.Login)
	}
	home := filepath.Join(g.dir, "home")
	work := filepath.Join(g.dir, "work")
	for _, d := range []string{home, work} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// gh's credential helper answers only for https, and gh clones
	// github.localhost over http, so git gets the token as the URL's
	// password (Basic, as the twin takes it: docs/git.md).
	gitconfig := filepath.Join(home, "gitconfig")
	cfg := fmt.Sprintf("[url \"http://x-access-token:%s@%s/\"]\n\tinsteadOf = http://%s/\n", g.token, ghHost, ghHost)
	if err := os.WriteFile(gitconfig, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	proxy := "http://" + addr
	g.env = []string{
		"PATH=" + filepath.Dir(gh) + string(os.PathListSeparator) + filepath.Dir(git) + string(os.PathListSeparator) + "/usr/bin:/bin",
		"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_STATE_HOME=" + filepath.Join(home, "state"),
		"XDG_DATA_HOME=" + filepath.Join(home, "data"), "XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"GH_CONFIG_DIR=" + filepath.Join(home, "gh"), "GH_HOST=" + ghHost, "GH_TOKEN=" + g.token,
		"GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1", "GH_PROMPT_DISABLED=1", "GH_SPINNER_DISABLED=1",
		"GH_PAGER=cat", "PAGER=cat", "NO_COLOR=1", "TZ=UTC",
		"GIT_CONFIG_GLOBAL=" + gitconfig, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"HTTP_PROXY=" + proxy, "http_proxy=" + proxy,
		"HTTPS_PROXY=" + closedProxy, "https_proxy=" + closedProxy, "ALL_PROXY=" + closedProxy, "all_proxy=" + closedProxy,
		"NO_PROXY=", "no_proxy=",
	}
	return g
}

// run runs a command with the viewer's environment, in its work directory.
func (g *ghViewer) run(name string, args ...string) (stdout, stderr string, err error) {
	g.t.Helper()
	for _, kv := range g.env { // the safety belt, checked on every run
		k, _, _ := strings.Cut(kv, "=")
		if k == "GITHUB_TOKEN" || k == "GH_ENTERPRISE_TOKEN" || k == "GITHUB_ENTERPRISE_TOKEN" || (k == "GH_HOST" && kv != "GH_HOST="+ghHost) {
			g.t.Fatalf("unsafe environment for gh: %s", k)
		}
	}
	if name == g.gh && len(args) >= 2 && args[0] == "auth" && args[1] == "status" && !slices.Contains(args, "--hostname") {
		g.t.Fatal("gh auth status without --hostname sends the token to api.github.com too")
	}
	cmd := exec.CommandContext(g.t.Context(), name, args...) //nolint:gosec // G204: the test's own gh and git, against its own twin
	cmd.Env, cmd.Dir = g.env, filepath.Join(g.dir, "work")
	cmd.Stdin = strings.NewReader(g.stdin)
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	err = cmd.Run()
	return o.String(), e.String(), err
}

// rest reads the twin's REST API as the viewer, for what gh must agree with.
func (g *ghViewer) rest(path, accept string) (int, []byte) {
	g.t.Helper()
	req, err := http.NewRequestWithContext(g.t.Context(), http.MethodGet, "http://"+g.addr+path, nil)
	if err != nil {
		g.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response body
	b, err := io.ReadAll(res.Body)
	if err != nil {
		g.t.Fatal(err)
	}
	return res.StatusCode, b
}

func (g *ghViewer) restJSON(path string, v any) {
	g.t.Helper()
	status, b := g.rest(path, "")
	if status != http.StatusOK {
		g.t.Fatalf("GET %s: %d %s", path, status, b)
	}
	if err := json.Unmarshal(b, v); err != nil {
		g.t.Fatalf("GET %s: %v", path, err)
	}
}

// sees is whether the viewer can read a repository, by the twin's REST.
func (g *ghViewer) sees(repo string) bool {
	g.t.Helper()
	status, _ := g.rest("/repos/"+repo, "")
	return status == http.StatusOK
}

// A ghCase is a command and what it must do for a viewer: succeed (and pass
// check), fail with "not implemented" naming only fields in notImplemented,
// or fail with an expected error (substring in fails, exact in failsStderr).
// A nonzero exitCode can instead be expected with clean stderr and checked stdout.
type ghCase struct {
	args           []string
	check          func(g *ghViewer, stdout string)
	notImplemented []string
	fails          string
	failsStderr    string
	exitCode       int
}

var (
	gqlNotImplemented  = regexp.MustCompile(`not implemented: ([A-Za-z]+\.[A-Za-z]+|search\(type: ISSUE_ADVANCED\))`)
	restNotImplemented = regexp.MustCompile(`HTTP 501: not implemented(?:: advanced_search)? \(http://api\.github\.localhost(/[^?)\s]*)`)
)

// namedNotImplemented are the fields (GraphQL coordinates) and REST paths a
// failure names as not implemented.
func namedNotImplemented(stderr string) []string {
	var out []string
	for _, re := range []*regexp.Regexp{gqlNotImplemented, restNotImplemented} {
		for _, m := range re.FindAllStringSubmatch(stderr, -1) {
			if !slices.Contains(out, m[1]) {
				out = append(out, m[1])
			}
		}
	}
	return out
}

func (c ghCase) verify(g *ghViewer) {
	g.t.Helper()
	stdout, stderr, err := g.run(g.gh, c.args...)
	name := "gh " + strings.Join(c.args, " ")
	switch {
	case c.notImplemented != nil:
		named := namedNotImplemented(stderr)
		if err == nil || len(named) == 0 {
			g.t.Errorf("%s: want not implemented (%v), got %v\n%s", name, c.notImplemented, err, stderr)
		}
		for _, f := range named {
			if !slices.Contains(c.notImplemented, f) {
				g.t.Errorf("%s: names %s as not implemented, want only %v", name, f, c.notImplemented)
			}
		}
	case c.failsStderr != "":
		if err == nil || stdout != "" || strings.TrimSpace(stderr) != c.failsStderr {
			g.t.Errorf("%s: want only the error %q, got %v\nstdout: %s\nstderr: %s", name, c.failsStderr, err, stdout, stderr)
		}
	case c.fails != "":
		if err == nil || !strings.Contains(stderr+stdout, c.fails) {
			g.t.Errorf("%s: want it to fail with %q, got %v\n%s%s", name, c.fails, err, stdout, stderr)
		}
	default:
		code := 0
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				g.t.Fatalf("%s: %v", name, err)
			}
			code = exit.ExitCode()
		}
		if code != c.exitCode || (c.exitCode != 0 && stderr != "") {
			g.t.Errorf("%s: exit %d (want %d)\nstdout: %s\nstderr: %s", name, code, c.exitCode, stdout, stderr)
			return
		}
		if c.check != nil {
			c.check(g, stdout)
		}
	}
}

// decode reads gh's --json output.
func decode[T any](g *ghViewer, stdout string) T {
	g.t.Helper()
	var v T
	if err := json.Unmarshal([]byte(stdout), &v); err != nil {
		g.t.Fatalf("gh's output is not the JSON wanted: %v\n%s", err, stdout)
	}
	return v
}

func equal[T comparable](g *ghViewer, what string, got, want T) {
	g.t.Helper()
	if got != want {
		g.t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// ghCases are card 041's table: the everyday read commands, and what each
// must do for viewer g.
func ghCases(g *ghViewer) []ghCase {
	return slices.Concat(authAndRepoCases(g), cloneCases(g), pullCases(g), checkCases(g), runCases(g), notImplementedCases())
}

const (
	byIntegration = "Resource not accessible by integration"
	hiddenOps     = "Could not resolve to a Repository with the name 'acme/ops'."
)

// advancedSearch is what the twin names for gh 2.106's ISSUE_ADVANCED search.
const advancedSearch = "search(type: ISSUE_ADVANCED)"

// nameList is gh's --json nameWithOwner list, sorted.
func nameList(g *ghViewer, out string) string {
	repos := decode[[]struct{ NameWithOwner string }](g, out)
	names := make([]string, 0, len(repos))
	for _, r := range repos {
		names = append(names, r.NameWithOwner)
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

// authAndRepoCases: auth status, the repository lists and repo view.
func authAndRepoCases(g *ghViewer) []ghCase {
	isBot := g.login == world.AppBot
	// auth status: logged in, with the token's scopes. An installation
	// token can't read `viewer`, so gh reports it invalid.
	auth := ghCase{args: []string{"auth", "status", "--hostname", ghHost}, fails: byIntegration}
	// The viewer's own repositories (frank's two), which a bot has no viewer
	// for.
	own := ghCase{args: []string{"repo", "list", "--json", "nameWithOwner"}, fails: byIntegration}
	if !isBot {
		auth = ghCase{args: auth.args, check: func(g *ghViewer, out string) {
			scopes := "'" + strings.Join(world.Scopes(g.login), "', '") + "'"
			for _, want := range []string{"Logged in to " + ghHost + " account " + g.login + " (GH_TOKEN)", "Token scopes: " + scopes} {
				if !strings.Contains(out, want) {
					g.t.Errorf("gh auth status: no %q in\n%s", want, out)
				}
			}
		}}
		own = ghCase{args: own.args, check: func(g *ghViewer, out string) {
			want := ""
			if g.login == world.Frank {
				want = "frank/dotfiles frank/notes"
			}
			equal(g, "gh repo list", nameList(g, out), want)
		}}
	}
	return []ghCase{
		auth, own,
		// An organisation's repositories, as REST lists them for the viewer.
		{args: []string{"repo", "list", "acme", "--limit", "100", "--json", "nameWithOwner"}, check: func(g *ghViewer, out string) {
			var rest []struct {
				FullName string `json:"full_name"`
			}
			g.restJSON("/orgs/acme/repos?per_page=100", &rest)
			want := make([]string, 0, len(rest))
			for _, r := range rest {
				want = append(want, r.FullName)
			}
			slices.Sort(want)
			equal(g, "gh repo list acme", nameList(g, out), strings.Join(want, " "))
		}},
		// repo view: the fields, against REST; the default view renders the
		// README (card 111).
		{args: []string{"repo", "view", "acme/api", "--json", "nameWithOwner,isPrivate,stargazerCount,forkCount,defaultBranchRef,viewerPermission"}, check: checkRepoView},
		{args: []string{"repo", "view", "acme/api"}, check: func(g *ghViewer, out string) {
			g.t.Helper()
			if !strings.Contains(out, "The public API") {
				g.t.Errorf("gh repo view acme/api: no README in %q", out)
			}
		}},
	}
}

func checkRepoView(g *ghViewer, out string) {
	g.t.Helper()
	var rest struct {
		FullName        string `json:"full_name"`
		Private         bool   `json:"private"`
		StargazersCount int    `json:"stargazers_count"`
		ForksCount      int    `json:"forks_count"`
		DefaultBranch   string `json:"default_branch"`
	}
	g.restJSON("/repos/acme/api", &rest)
	got := decode[struct {
		NameWithOwner    string
		IsPrivate        bool
		StargazerCount   int
		ForkCount        int
		DefaultBranchRef struct{ Name string }
	}](g, out)
	equal(g, "nameWithOwner", got.NameWithOwner, rest.FullName)
	equal(g, "isPrivate", got.IsPrivate, rest.Private)
	equal(g, "stargazerCount", got.StargazerCount, rest.StargazersCount)
	equal(g, "forkCount", got.ForkCount, rest.ForksCount)
	equal(g, "defaultBranchRef", got.DefaultBranchRef.Name, rest.DefaultBranch)
}

// cloneCases: the public repository, with the pull request refs the API
// names, and the private one, only for a viewer who can read it.
func cloneCases(g *ghViewer) []ghCase {
	private := ghCase{args: []string{"repo", "clone", "acme/ops", "ops"}, fails: hiddenOps}
	if g.sees("acme/ops") {
		private = ghCase{args: private.args}
	}
	return []ghCase{{args: []string{"repo", "clone", "acme/api", "api"}, check: func(g *ghViewer, _ string) {
		var pull struct {
			Head struct{ SHA string } `json:"head"`
		}
		g.restJSON("/repos/acme/api/pulls/1", &pull)
		out, stderr, err := g.run(g.git, "-C", "api", "ls-remote", "origin", "refs/pull/1/head")
		if err != nil || !strings.HasPrefix(out, pull.Head.SHA+"\t") {
			g.t.Errorf("refs/pull/1/head of the clone = %q (%v %s), want the API's head.sha %s", out, err, stderr, pull.Head.SHA)
		}
		if _, err := os.Stat(filepath.Join(g.dir, "work", "api", "README.md")); err != nil {
			g.t.Errorf("the clone has no README: %v", err)
		}
	}}, private}
}

// withRollupRead keeps the normal command expectation except for Acme Reader:
// that installation has neither checks:read nor statuses:read. Assert the
// refusal at the rollup itself, without accepting errors from other fields.
func withRollupRead(g *ghViewer, c ghCase, path string) ghCase {
	if g.login == world.AppBot {
		return ghCase{args: c.args, failsStderr: "GraphQL: " + byIntegration + " (" + path + ".statusCheckRollup.nodes.0.commit.statusCheckRollup)"}
	}
	return c
}

// pullCases: pr list, pr view and pr diff.
func pullCases(g *ghViewer) []ghCase {
	const pullPath = "repository.pullRequest"
	opsList := ghCase{args: []string{"pr", "list", "-R", "acme/ops", "--json", "number"}, fails: hiddenOps}
	if g.sees("acme/ops") {
		opsList = ghCase{args: opsList.args}
	}
	return append([]ghCase{
		// Every pull request, as REST lists them; the default list.
		{args: []string{"pr", "list", "-R", "acme/api", "--state", "all", "--limit", "100", "--json", "number,state,headRefOid,headRepositoryOwner,isCrossRepository,maintainerCanModify,reviewDecision,mergeable"}, check: checkPullList},
		{args: []string{"pr", "list", "-R", "acme/api"}},
		opsList,
		// pr view: metadata, the default view and --comments, and the check
		// summary of #3, which has statuses on its head.
		{args: []string{"pr", "view", "9", "-R", "acme/api", "--json", "number,commits,comments,autoMergeRequest,maintainerCanModify,headRepositoryOwner,reviewRequests,latestReviews,files,assignees,labels,milestone,reactionGroups"}, check: checkPull9},
		withRollupRead(g, ghCase{args: []string{"pr", "view", "1", "-R", "acme/api"}, check: checkPullDefault}, pullPath),
		withRollupRead(g, ghCase{args: []string{"pr", "view", "1", "-R", "acme/api", "--comments"}, check: checkPullComments}, pullPath),
		withRollupRead(g, ghCase{args: []string{"pr", "view", "3", "-R", "acme/api", "--json", "statusCheckRollup"}, check: checkPullRollup}, pullPath),
		// Card 146: GitHub Actions' jobs on acme/api#11's head, each with its
		// workflow's name.
		withRollupRead(g, ghCase{args: []string{"pr", "view", "11", "-R", "acme/api", "--json", "statusCheckRollup"}, check: checkPullActions}, pullPath),
		// Card 130b: the closing references gh's query reads.
		{args: []string{"pr", "view", "1", "-R", "acme/api", "--json", "closingIssuesReferences"}},
	}, diffCases()...)
}

// diffCases: pr diff, git's diff and format-patch, as REST serves them.
func diffCases() []ghCase {
	cases := make([]ghCase, 0, 2)
	for _, d := range []struct{ flag, accept, prefix string }{
		{"", "application/vnd.github.diff", "diff --git "},
		{"--patch", "application/vnd.github.patch", "From "},
	} {
		args := []string{"pr", "diff", "1", "-R", "acme/api"}
		if d.flag != "" {
			args = append(args, d.flag)
		}
		cases = append(cases, ghCase{args: args, check: func(g *ghViewer, out string) {
			status, want := g.rest("/repos/acme/api/pulls/1", d.accept)
			if status != http.StatusOK || out != string(want) || !strings.HasPrefix(out, d.prefix) {
				g.t.Errorf("gh %s printed\n%s\nREST (%d) has\n%s", strings.Join(args, " "), out, status, want)
			}
		}})
	}
	return cases
}

func checkPullList(g *ghViewer, out string) {
	g.t.Helper()
	var rest []struct {
		Number int
		Head   struct {
			SHA  string
			User struct{ Login string }
		}
	}
	g.restJSON("/repos/acme/api/pulls?state=all&per_page=100", &rest)
	got := decode[[]struct {
		Number              int
		HeadRefOid          string
		HeadRepositoryOwner struct{ Login string }
	}](g, out)
	if len(got) != len(rest) || len(got) == 0 {
		g.t.Fatalf("gh pr list: %d pull requests, REST %d", len(got), len(rest))
	}
	for i := range got {
		equal(g, fmt.Sprintf("pull request %d", i), got[i].Number, rest[i].Number)
		equal(g, fmt.Sprintf("#%d headRefOid", got[i].Number), got[i].HeadRefOid, rest[i].Head.SHA)
		equal(g, fmt.Sprintf("#%d headRepositoryOwner", got[i].Number), got[i].HeadRepositoryOwner.Login, rest[i].Head.User.Login)
	}
}

// notImplementedCases covers gh 2.106's advanced issue search
// (search(type: ISSUE_ADVANCED), advanced_search=true); issue list itself
// instead reads Repository.issues, which is implemented.
func notImplementedCases() []ghCase {
	return []ghCase{
		{args: []string{"pr", "list", "-R", "acme/api", "--author", "alice"}, notImplemented: []string{advancedSearch}},
		{args: []string{"issue", "list", "-R", "acme/api"}},
		{args: []string{"search", "prs", "health"}, notImplemented: []string{"/search/issues"}},
	}
}

func checkPullDefault(g *ghViewer, out string) {
	g.t.Helper()
	var pr struct{ Title string }
	g.restJSON("/repos/acme/api/pulls/1", &pr)
	if pr.Title == "" || !strings.Contains(out, pr.Title) {
		g.t.Errorf("gh pr view: missing title %q in\n%s", pr.Title, out)
	}
}

func checkPullComments(g *ghViewer, out string) {
	g.t.Helper()
	var comments []struct{ Body string }
	g.restJSON("/repos/acme/api/issues/1/comments", &comments)
	if len(comments) == 0 {
		g.t.Fatal("acme/api#1 must have a comment for gh to render")
	}
	for _, c := range comments {
		if c.Body == "" || !strings.Contains(out, c.Body) {
			g.t.Errorf("gh pr view --comments: missing comment %q in\n%s", c.Body, out)
		}
	}
}

// checkPullActions: gh's checks of acme/api#11 are GitHub Actions' jobs,
// as REST lists them, each named with its workflow (card 146).
func checkPullActions(g *ghViewer, out string) {
	g.t.Helper()
	var pr struct{ Head struct{ SHA string } }
	g.restJSON("/repos/acme/api/pulls/11", &pr)
	var rest struct {
		CheckRuns []struct {
			Name       string
			DetailsURL string `json:"details_url"`
			App        struct{ Slug string }
		} `json:"check_runs"`
	}
	g.restJSON("/repos/acme/api/commits/"+pr.Head.SHA+"/check-runs", &rest)
	got := decode[struct {
		StatusCheckRollup []struct {
			Type                                               string `json:"__typename"`
			Name, WorkflowName, Status, Conclusion, DetailsURL string
		}
	}](g, out).StatusCheckRollup
	if len(got) != len(rest.CheckRuns) || len(got) != 4 {
		g.t.Fatalf("gh pr view 11 statusCheckRollup: %d checks, REST %d, want 4:\n%s", len(got), len(rest.CheckRuns), out)
	}
	urls := map[string]bool{}
	for _, r := range rest.CheckRuns {
		equal(g, r.Name+"'s App", r.App.Slug, "github-actions")
		urls[r.DetailsURL] = true
	}
	for _, c := range got {
		equal(g, c.Name+" type", c.Type, "CheckRun")
		equal(g, c.Name+" workflow", c.WorkflowName, "CI")
		equal(g, c.Name+" conclusion", c.Conclusion, "SUCCESS")
		if !urls[c.DetailsURL] || !strings.Contains(c.DetailsURL, "/actions/runs/") {
			g.t.Errorf("gh pr view 11: %s's details URL %q is not a job's page REST lists", c.Name, c.DetailsURL)
		}
	}
}

func checkPullRollup(g *ghViewer, out string) {
	g.t.Helper()
	var pr struct{ Head struct{ SHA string } }
	g.restJSON("/repos/acme/api/pulls/3", &pr)
	var rest struct {
		Statuses []struct {
			Context, State string
			TargetURL      string `json:"target_url"`
			CreatedAt      string `json:"created_at"`
		}
	}
	g.restJSON("/repos/acme/api/commits/"+pr.Head.SHA+"/status", &rest)
	// gh 2.106.1 selects createdAt and description for a StatusContext.
	// Its --json exporter omits description and emits createdAt as startedAt.
	got := decode[struct {
		StatusCheckRollup []struct {
			Type                                 string `json:"__typename"`
			Context, State, TargetURL, StartedAt string
		}
	}](g, out).StatusCheckRollup
	if len(got) != len(rest.Statuses) || len(got) == 0 {
		g.t.Fatalf("gh pr view statusCheckRollup: %d contexts, REST %d", len(got), len(rest.Statuses))
	}
	// Compare by context, not by order (C10). Remove each match so that a
	// duplicate entry cannot pass while another context is missing.
	byContext := make(map[string]int, len(rest.Statuses))
	for i, s := range rest.Statuses {
		byContext[s.Context] = i
	}
	for _, s := range got {
		i, ok := byContext[s.Context]
		if !ok {
			g.t.Errorf("gh pr view statusCheckRollup: unexpected context %q", s.Context)
			continue
		}
		want := rest.Statuses[i]
		equal(g, s.Context+" type", s.Type, "StatusContext")
		equal(g, s.Context+" state", s.State, strings.ToUpper(want.State))
		equal(g, s.Context+" target URL", s.TargetURL, want.TargetURL)
		equal(g, s.Context+" startedAt", s.StartedAt, want.CreatedAt)
		delete(byContext, s.Context)
	}
}

// checkPull9 checks gh's view of acme/api#9 (five commits, one of them by an
// address that is no account, and an edited comment) against REST.
func checkPull9(g *ghViewer, out string) {
	g.t.Helper()
	got := decode[struct {
		Commits []struct {
			Oid, MessageHeadline, MessageBody string
			Authors                           []struct{ Email, Login string }
		}
		Comments []struct {
			Author                                            struct{ Login string }
			Body                                              string
			IncludesCreatedEdit, IsMinimized, ViewerDidAuthor bool
		}
		AutoMergeRequest    *struct{}
		MaintainerCanModify bool
	}](g, out)
	var commits []struct {
		SHA    string `json:"sha"`
		Commit struct {
			Message string
			Author  struct{ Email string }
		}
		Author *struct{ Login string }
	}
	g.restJSON("/repos/acme/api/pulls/9/commits", &commits)
	if len(got.Commits) != len(commits) || len(commits) == 0 {
		g.t.Fatalf("gh pr view 9: %d commits, REST %d", len(got.Commits), len(commits))
	}
	for i, c := range commits {
		gc := got.Commits[i]
		first, _, _ := strings.Cut(c.Commit.Message, "\n")
		equal(g, "commit oid", gc.Oid, c.SHA)
		equal(g, "messageHeadline", gc.MessageHeadline, first)
		equal(g, "messageBody", gc.MessageBody, "")
		login := ""
		if c.Author != nil {
			login = c.Author.Login
		}
		if len(gc.Authors) != 1 {
			g.t.Fatalf("commit %s: authors %v, want its author alone", c.SHA, gc.Authors)
		}
		equal(g, "author email", gc.Authors[0].Email, c.Commit.Author.Email)
		equal(g, "author login", gc.Authors[0].Login, login)
	}
	var comments []struct {
		User struct{ Login string }
		Body string
	}
	g.restJSON("/repos/acme/api/issues/9/comments", &comments)
	if len(got.Comments) != len(comments) || len(comments) == 0 {
		g.t.Fatalf("gh pr view 9: %d comments, REST %d", len(got.Comments), len(comments))
	}
	for i, c := range comments {
		gc := got.Comments[i]
		equal(g, "comment author", gc.Author.Login, c.User.Login)
		equal(g, "comment body", gc.Body, c.Body)
		equal(g, "viewerDidAuthor", gc.ViewerDidAuthor, c.User.Login == g.login)
		equal(g, "isMinimized", gc.IsMinimized, false)
		equal(g, "includesCreatedEdit", gc.IncludesCreatedEdit, true) // erin edited it
	}
	if got.AutoMergeRequest != nil {
		g.t.Errorf("autoMergeRequest = %v, want null", got.AutoMergeRequest)
	}
}

func TestGhCLI(t *testing.T) {
	t.Parallel()
	gh, git := ghTools(t)
	addr, stderr, stop := runInBackground(t, "-seed-file", "../../internal/world/base.jsonl", "-clock", "manual")
	t.Cleanup(func() {
		if err := stop(); err != nil {
			t.Errorf("the twin: %v\n%s", err, stderr)
		}
	})
	issueGhTokens(t, addr)
	for _, v := range world.Viewers() {
		if v.Login == "" {
			// gh has no anonymous mode: with no token it sends an empty
			// Authorization header to github.localhost, which no real
			// consumer does.
			continue
		}
		t.Run(v.Kind, func(t *testing.T) {
			t.Parallel()
			g := newGhViewer(t, gh, git, addr, v)
			for _, c := range ghCases(g) {
				c.verify(g)
			}
		})
	}
}
