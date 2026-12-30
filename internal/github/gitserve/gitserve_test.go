package gitserve_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/gitserve"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// These tests run the real git client against the twin over HTTP, as a
// consumer does, and use REST and GraphQL as the oracle for what the clone
// must hold. They skip when git isn't installed.

// afterBase is when the tests' clocks start: after the whole base world, so
// it is all visible and events a test schedules come later.
func afterBase() time.Time { return time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC) }

type gitTwin struct {
	t      *testing.T
	srv    *httptest.Server
	gitDir string
	twin   *twintest.Twin
}

// newGitTwin serves the base world, with git, on a manual clock.
func newGitTwin(t *testing.T) *gitTwin {
	t.Helper()
	gittest.Require(t)
	return serveSeed(t, world.BaseJSONL(), t.TempDir(), true)
}

func serveSeed(t *testing.T, seed []byte, gitDir string, withGit bool) *gitTwin {
	t.Helper()
	return serveConfig(t, twin.Config{Seed: bytes.NewReader(seed)}, gitDir, withGit)
}

func serveConfig(t *testing.T, cfg twin.Config, gitDir string, withGit bool) *gitTwin {
	t.Helper()
	clk, err := clock.NewManual(afterBase())
	if err != nil {
		t.Fatal(err)
	}
	cfg.Clock, cfg.Rand = clk, rng.New(1)
	seed, err := io.ReadAll(cfg.Seed)
	if err != nil {
		t.Fatal(err)
	}
	// Most of these begin with the base world, whose image the binary keeps
	// (twintest.SeededOn): the same twin, without the ticks of its events.
	tw, err := twintest.SeededOn(cfg, world.BaseJSONL(), seed)
	if err != nil {
		t.Fatal(err)
	}
	var opts []server.Option
	if withGit {
		opts = append(opts, server.WithGitDir(gitDir))
	}
	h, err := server.New(tw.Twin, opts...)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		srv.Close()
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	return &gitTwin{t: t, srv: srv, gitDir: gitDir}
}

// remote is a repository's clone URL with a token as git sends one (Basic,
// any user name), or none.
func (g *gitTwin) remote(repo, token string) string {
	u := strings.TrimPrefix(g.srv.URL, "http://")
	if token != "" {
		u = "x-access-token:" + token + "@" + u
	}
	return "http://" + u + "/" + repo + ".git"
}

// git runs the git client with no configuration of the machine's and no
// prompts, and returns its output and error.
func runGit(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	return runGitEnv(t, dir, gitEnv(dir), args...)
}

// runGitEnv is runGit in an environment of the caller's.
func runGitEnv(t *testing.T, dir string, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", args...) //nolint:gosec // G204: a test running git with arguments it chose
	cmd.Dir = dir
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		return out.String() + errb.String(), fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, errb.String())
	}
	return out.String(), nil
}

// gitEnv is the git client's environment: no configuration of the
// machine's and no prompts.
func gitEnv(dir string) []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
}

func mustGitEnv(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	out, err := runGitEnv(t, dir, env, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := runGit(t, dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// mirror clones every ref of a repository (refs/pull/* included) into a bare
// repository and returns its directory.
func (g *gitTwin) mirror(repo, token string) string {
	g.t.Helper()
	dir := g.t.TempDir()
	mustGit(g.t, dir, "clone", "--quiet", "--mirror", g.remote(repo, token), "m")
	return filepath.Join(dir, "m")
}

// refs reads a repository's refs: name to SHA.
func refs(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for line := range strings.Lines(mustGit(t, dir, "for-each-ref", "--format=%(refname) %(objectname)")) {
		name, sha, _ := strings.Cut(strings.TrimSpace(line), " ")
		out[name] = sha
	}
	return out
}

// do sends a request with a bearer token (or none) and decodes the JSON.
func (g *gitTwin) do(method, path, token string, body []byte) (int, any) {
	g.t.Helper()
	req, err := http.NewRequestWithContext(g.t.Context(), method, g.srv.URL+path, bytes.NewReader(body))
	if err != nil {
		g.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := g.srv.Client().Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer res.Body.Close() //nolint:errcheck // a test's response
	data, err := io.ReadAll(res.Body)
	if err != nil {
		g.t.Fatal(err)
	}
	var v any
	if len(data) > 0 && json.Unmarshal(data, &v) != nil {
		v = string(data)
	}
	return res.StatusCode, v
}

func (g *gitTwin) rest(path, token string) any {
	g.t.Helper()
	status, v := g.do(http.MethodGet, path, token, nil)
	if status != http.StatusOK {
		g.t.Fatalf("GET %s: %d %v", path, status, v)
	}
	return v
}

func (g *gitTwin) gql(query, token string) map[string]any {
	g.t.Helper()
	body, err := json.Marshal(map[string]any{"query": query})
	if err != nil {
		g.t.Fatal(err)
	}
	status, v := g.do(http.MethodPost, "/graphql", token, body)
	m, _ := v.(map[string]any)
	if status != http.StatusOK || m["errors"] != nil {
		g.t.Fatalf("graphql: %d %v", status, v)
	}
	data, _ := m["data"].(map[string]any)
	return data
}

func obj(v any, path ...string) any {
	for _, p := range path {
		m, _ := v.(map[string]any)
		v = m[p]
	}
	return v
}

func str(v any, path ...string) string { s, _ := obj(v, path...).(string); return s }

func list(v any, path ...string) []any { l, _ := obj(v, path...).([]any); return l }

// commitInGit is a commit as git reads it from a clone.
type commitInGit struct {
	parents             []string
	author, committer   string // "name <email>"
	authored, committed time.Time
	message             string
}

// commitFormat is how readCommit and readCommits have git print a commit.
const commitFormat = "%P%x00%an <%ae>%x00%cn <%ce>%x00%aI%x00%cI%x00%B"

func readCommit(t *testing.T, dir, sha string) commitInGit {
	t.Helper()
	return parseCommit(t, sha, mustGit(t, dir, "log", "-1", "--format="+commitFormat, sha))
}

// parseCommit reads a commit git printed with commitFormat.
func parseCommit(t *testing.T, sha, out string) commitInGit {
	t.Helper()
	parts := strings.SplitN(out, "\x00", 6)
	if len(parts) != 6 {
		t.Fatalf("commit %s: %q", sha, out)
	}
	parse := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	return commitInGit{
		parents: strings.Fields(parts[0]), author: parts[1], committer: parts[2],
		authored: parse(parts[3]), committed: parse(parts[4]), message: strings.TrimRight(parts[5], "\n"),
	}
}

func parseTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("time %q: %v", s, err)
	}
	return v
}

type cloneCase struct{ repo, viewer string }

// cloneable is every base world repository and a viewer who may read it.
func cloneable() []cloneCase {
	return []cloneCase{
		{"acme/api", world.Owner},
		{"acme/ops", world.Owner},
		{"acme/billing", world.Owner},
		{"frank/dotfiles", world.Frank},
		{"frank/notes", world.Frank},
	}
}

// TestCloneAgreesWithAPIs clones every base world repository, and the
// old-commit-dates story's (authors and committers years apart), and checks
// that the clone and both APIs agree: the default branch, every pull
// request's head (refs/pull/N/head, headRefOid), an open one's branches and
// test merge (refs/pull/N/merge, merge_commit_sha, potentialMergeCommit), a
// merged one's merge commit, and every commit of every pull request and every
// merge commit (SHA, parents, author and committer, their dates, the message).
// Each repository is cloned and checked in a parallel subtest of its own.
func TestCloneAgreesWithAPIs(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	story, err := world.StoryJSONL("old-commit-dates")
	if err != nil {
		t.Fatal(err)
	}
	h := serveSeed(t, story, t.TempDir(), true)
	var checked, history atomic.Int64
	// A test's cleanup runs once its parallel subtests have finished.
	t.Cleanup(func() {
		if n := checked.Load(); n < 30 {
			t.Errorf("only %d commits compared; the base world has more", n)
		}
		if n := history.Load(); n < 4 {
			t.Errorf("only %d commits compared in acme/history", n)
		}
	})
	for _, c := range cloneable() {
		t.Run(c.repo, func(t *testing.T) {
			t.Parallel()
			checked.Add(int64(g.with(t).agree(c)))
		})
	}
	t.Run("acme/history", func(t *testing.T) {
		t.Parallel()
		history.Add(int64(h.with(t).agree(cloneCase{"acme/history", world.Owner})))
	})
}

// with is the twin for a subtest: the same server, failing t.
func (g *gitTwin) with(t *testing.T) *gitTwin {
	t.Helper()
	c := *g
	c.t = t
	return &c
}

// clone is one repository cloned for the agreement checks. What the APIs say
// of its commits is collected as the checks run (want, need) and compared
// with the clone at the end (verify), with two runs of git, not two a commit.
type clone struct {
	repo, token, dir, head string
	refs                   map[string]string
	wants                  []commitWant
	needs                  []commitNeed
}

// commitWant is what an API says of a commit.
type commitWant struct {
	api, sha string
	want     apiCommit
}

// commitNeed is a commit an API names that must be in the clone, and the
// error if it isn't.
type commitNeed struct{ sha, missing string }

// agree clones a repository and compares it with the APIs, returning how
// many commits it compared.
func (g *gitTwin) agree(c cloneCase) int {
	token := world.Token(c.viewer)
	dir := g.mirror(c.repo, token)
	mustGit(g.t, dir, "fsck", "--strict")
	cl := &clone{repo: c.repo, token: token, dir: dir, refs: refs(g.t, dir),
		head: strings.TrimPrefix(strings.TrimSpace(mustGit(g.t, dir, "symbolic-ref", "HEAD")), "refs/heads/")}
	n, pulls := g.agreeREST(cl)
	n += g.agreeGraphQL(cl, pulls)
	g.verify(cl)
	return n
}

// agreeREST compares the clone with REST, returning how many commits it
// compared and how many pull requests REST lists.
func (g *gitTwin) agreeREST(cl *clone) (int, int) {
	t := g.t
	t.Helper()
	repo := g.rest("/repos/"+cl.repo, cl.token)
	if def := str(repo, "default_branch"); cl.head != def || cl.refs["refs/heads/"+def] == "" {
		t.Errorf("%s: HEAD names %s, default_branch %s (in the clone: %v)", cl.repo, cl.head, def, cl.refs["refs/heads/"+def] != "")
	}
	checked := 0
	pulls := list(map[string]any{"l": g.rest("/repos/"+cl.repo+"/pulls?state=all&per_page=100", cl.token)}, "l")
	for _, p := range pulls {
		n := fmt.Sprint(obj(p, "number"))
		if sha := str(p, "head", "sha"); cl.refs["refs/pull/"+n+"/head"] != sha {
			t.Errorf("%s#%s: refs/pull/%s/head = %s, REST head.sha %s", cl.repo, n, n, cl.refs["refs/pull/"+n+"/head"], sha)
		}
		if sha, ok := cl.refs["refs/heads/"+str(p, "head", "ref")]; ok && str(p, "state") == "open" && sha != str(p, "head", "sha") {
			t.Errorf("%s#%s: head branch %s at %s, REST head.sha %s", cl.repo, n, str(p, "head", "ref"), sha, str(p, "head", "sha"))
		}
		// base.sha is the base's tip when the pull request was opened
		// (captured, card 031), so it is in the clone, not always the tip.
		base := str(p, "base", "sha")
		cl.needs = append(cl.needs, commitNeed{base, fmt.Sprintf("%s#%s: base.sha %s isn't in the clone", cl.repo, n, base)})
		if mc := str(p, "merge_commit_sha"); str(p, "merged_at") != "" {
			cl.needs = append(cl.needs, commitNeed{mc, fmt.Sprintf("%s#%s: merge commit %s isn't in the clone", cl.repo, n, mc)})
		}
		// refs/pull/N/merge is an open pull request's test merge, REST's
		// merge_commit_sha, and is gone once closed or merged (card 137).
		want := ""
		if str(p, "state") == "open" {
			want = str(p, "merge_commit_sha")
		}
		if got := cl.refs["refs/pull/"+n+"/merge"]; got != want {
			t.Errorf("%s#%s (%s): refs/pull/%s/merge = %q, want %q", cl.repo, n, str(p, "state"), n, got, want)
		}
		for _, rc := range list(map[string]any{"l": g.rest("/repos/"+cl.repo+"/pulls/"+n+"/commits?per_page=100", cl.token)}, "l") {
			parents := make([]string, 0, len(list(rc, "parents")))
			for _, pp := range list(rc, "parents") {
				parents = append(parents, str(pp, "sha"))
			}
			cl.wants = append(cl.wants, commitWant{"REST", str(rc, "sha"), apiCommit{
				parents:   parents,
				author:    str(rc, "commit", "author", "name") + " <" + str(rc, "commit", "author", "email") + ">",
				committer: str(rc, "commit", "committer", "name") + " <" + str(rc, "commit", "committer", "email") + ">",
				authored:  str(rc, "commit", "author", "date"), committed: str(rc, "commit", "committer", "date"),
				message: str(rc, "commit", "message"),
			}})
			checked++
		}
	}
	return checked, len(pulls)
}

// agreeGraphQL compares the clone with GraphQL, returning how many merge
// commits it compared (the pull requests' own commits REST has counted).
func (g *gitTwin) agreeGraphQL(cl *clone, restPulls int) int {
	t := g.t
	t.Helper()
	owner, name, _ := strings.Cut(cl.repo, "/")
	data := g.gql(`{ repository(owner: "`+owner+`", name: "`+name+`") {
		defaultBranchRef { name }
		pullRequests(first: 100) { nodes { number state headRefOid mergeCommit { ...C } potentialMergeCommit { ...C }
			commits(first: 100) { nodes { commit { ...C } } } } } } }
		fragment C on Commit { oid authoredDate committedDate message
			author { name email } committer { name email } parents(first: 10) { nodes { oid } } }`, cl.token)
	if def := str(data, "repository", "defaultBranchRef", "name"); cl.head != def {
		t.Errorf("%s: HEAD names %s, defaultBranchRef %s", cl.repo, cl.head, def)
	}
	pulls := list(data, "repository", "pullRequests", "nodes")
	if len(pulls) != restPulls {
		t.Errorf("%s: %d pull requests in GraphQL, %d in REST", cl.repo, len(pulls), restPulls)
	}
	checked := 0
	for _, p := range pulls {
		n := fmt.Sprint(obj(p, "number"))
		if cl.refs["refs/pull/"+n+"/head"] != str(p, "headRefOid") {
			t.Errorf("%s#%s: refs/pull/%s/head = %s, headRefOid %s", cl.repo, n, n, cl.refs["refs/pull/"+n+"/head"], str(p, "headRefOid"))
		}
		if mc := obj(p, "mergeCommit"); mc != nil {
			cl.wantGraphQL(mc)
			checked++
		}
		// The test merge's bytes, as potentialMergeCommit describes it, are
		// refs/pull/N/merge's while the pull request is open (card 137).
		if tm := obj(p, "potentialMergeCommit"); tm != nil && str(p, "state") == "OPEN" {
			if cl.refs["refs/pull/"+n+"/merge"] != str(tm, "oid") {
				t.Errorf("%s#%s: refs/pull/%s/merge = %s, potentialMergeCommit %s", cl.repo, n, n, cl.refs["refs/pull/"+n+"/merge"], str(tm, "oid"))
			}
			cl.wantGraphQL(tm)
			checked++
		}
		for _, node := range list(p, "commits", "nodes") {
			cl.wantGraphQL(obj(node, "commit"))
		}
	}
	return checked
}

// apiCommit is a commit as an API describes it.
type apiCommit struct {
	parents                                         []string
	author, committer, authored, committed, message string
}

// wantGraphQL notes what a GraphQL Commit says.
func (cl *clone) wantGraphQL(cm any) {
	parents := make([]string, 0, len(list(cm, "parents", "nodes")))
	for _, pp := range list(cm, "parents", "nodes") {
		parents = append(parents, str(pp, "oid"))
	}
	cl.wants = append(cl.wants, commitWant{"GraphQL", str(cm, "oid"), apiCommit{
		parents:   parents,
		author:    str(cm, "author", "name") + " <" + str(cm, "author", "email") + ">",
		committer: str(cm, "committer", "name") + " <" + str(cm, "committer", "email") + ">",
		authored:  str(cm, "authoredDate"), committed: str(cm, "committedDate"),
		message: str(cm, "message"),
	}})
}

// verify compares what the APIs said of the clone's commits with the clone:
// every commit named is in it, and each one's parents, author, committer,
// message and dates are the API's.
func (g *gitTwin) verify(cl *clone) {
	t := g.t
	t.Helper()
	shas := make([]string, 0, len(cl.wants)+len(cl.needs))
	for _, w := range cl.wants {
		shas = append(shas, w.sha)
	}
	for _, n := range cl.needs {
		shas = append(shas, n.sha)
	}
	oids := commitOIDs(t, cl.dir, shas)
	for _, n := range cl.needs {
		if oids[n.sha] == "" {
			t.Error(n.missing)
		}
	}
	commits := readCommits(t, cl.dir, slices.Collect(maps.Values(oids)))
	for _, w := range cl.wants {
		oid := oids[w.sha]
		if oid == "" {
			t.Errorf("%s: commit %s isn't in the clone", cl.repo, w.sha)
			continue
		}
		gc := commits[oid]
		for _, x := range []struct{ what, git, api string }{
			{"parents", strings.Join(gc.parents, " "), strings.Join(w.want.parents, " ")},
			{"author", gc.author, w.want.author},
			{"committer", gc.committer, w.want.committer},
			{"message", gc.message, w.want.message},
		} {
			if x.git != x.api {
				t.Errorf("%s %s: %s %q in git, %q in %s", cl.repo, w.sha, x.what, x.git, x.api, w.api)
			}
		}
		if !parseTime(t, w.want.authored).Equal(gc.authored) || !parseTime(t, w.want.committed).Equal(gc.committed) {
			t.Errorf("%s %s: dates %s %s in git, %s %s in %s", cl.repo, w.sha, gc.authored, gc.committed, w.want.authored, w.want.committed, w.api)
		}
	}
}

// commitOIDs asks the clone, in one run of git, which of shas name a commit
// (as `git cat-file -e <sha>^{commit}` would), and returns each one's object
// ID; a sha that names none is absent.
func commitOIDs(t *testing.T, dir string, shas []string) map[string]string {
	t.Helper()
	var asked []string
	var in strings.Builder
	for _, s := range shas {
		if s == "" || strings.ContainsAny(s, " \t\r\n") || slices.Contains(asked, s) {
			continue // "" and whitespace name nothing; each once
		}
		asked = append(asked, s)
		in.WriteString(s + "^{commit}\n")
	}
	out := map[string]string{}
	if len(asked) == 0 {
		return out
	}
	lines := strings.Split(strings.TrimSuffix(gitIn(t, dir, in.String(), "cat-file", "--batch-check"), "\n"), "\n")
	if len(lines) != len(asked) {
		t.Fatalf("cat-file --batch-check answered %d lines for %d commits", len(lines), len(asked))
	}
	for i, line := range lines {
		if f := strings.Fields(line); len(f) == 3 && f[1] == "commit" {
			out[asked[i]] = f[0]
		}
	}
	return out
}

// readCommits reads commits from a clone, by object ID, in one run of git.
func readCommits(t *testing.T, dir string, oids []string) map[string]commitInGit {
	t.Helper()
	out := map[string]commitInGit{}
	if len(oids) == 0 {
		return out
	}
	slices.Sort(oids)
	oids = slices.Compact(oids)
	args := append([]string{"log", "--no-walk=unsorted", "--format=%H%x00" + commitFormat + "%x1e"}, oids...)
	for rec := range strings.SplitSeq(mustGit(t, dir, args...), "\x1e") {
		rec = strings.TrimLeft(rec, "\n")
		if rec == "" {
			continue
		}
		oid, rest, _ := strings.Cut(rec, "\x00")
		out[oid] = parseCommit(t, oid, rest)
	}
	if len(out) != len(oids) {
		t.Fatalf("git log read %d of %d commits", len(out), len(oids))
	}
	return out
}

// gitIn is mustGit with stdin.
func gitIn(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", args...) //nolint:gosec // G204: a test running git with arguments it chose
	cmd.Dir = dir
	cmd.Env = gitEnv(dir)
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, errb.String())
	}
	return out.String()
}

// TestProtocolsAndPartialClones checks what real git asks of GitHub: both
// protocol versions, a shallow clone, a blobless partial clone, and fetching
// a pull request's head by its ref.
func TestProtocolsAndPartialClones(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	remote := g.remote("acme/api", "")
	dir := t.TempDir()
	for _, v := range []string{"0", "2"} {
		mustGit(t, dir, "-c", "protocol.version="+v, "clone", "--quiet", remote, "v"+v)
	}
	if a, b := mustGit(t, filepath.Join(dir, "v0"), "rev-parse", "HEAD"), mustGit(t, filepath.Join(dir, "v2"), "rev-parse", "HEAD"); a != b {
		t.Errorf("v0 and v2 clones disagree: %s %s", a, b)
	}
	mustGit(t, dir, "clone", "--quiet", "--depth", "1", remote, "shallow")
	if n := strings.TrimSpace(mustGit(t, filepath.Join(dir, "shallow"), "rev-list", "--count", "HEAD")); n != "1" {
		t.Errorf("a depth 1 clone has %s commits", n)
	}
	mustGit(t, dir, "clone", "--quiet", "--filter=blob:none", remote, "partial")
	if out := mustGit(t, filepath.Join(dir, "partial"), "config", "remote.origin.promisor"); strings.TrimSpace(out) != "true" {
		t.Errorf("the partial clone isn't one: promisor %q", out)
	}
	pull := g.rest("/repos/acme/api/pulls/1", "")
	mustGit(t, filepath.Join(dir, "v2"), "fetch", "--quiet", "origin", "refs/pull/1/head:pr1")
	if sha := strings.TrimSpace(mustGit(t, filepath.Join(dir, "v2"), "rev-parse", "pr1")); sha != str(pull, "head", "sha") {
		t.Errorf("fetched refs/pull/1/head is %s, REST head.sha %s", sha, str(pull, "head", "sha"))
	}
}

// TestWhoMayClone checks who may clone what, with the client.
func TestWhoMayClone(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	for _, c := range []struct {
		name, repo, token string
		ok                bool
		says              string // in git's error output
	}{
		{"anonymous, public", "acme/api", "", true, ""},
		{"non-member, public", "acme/api", world.Token(world.Erin), true, ""},
		{"member, private", "acme/ops", world.Token(world.Dana), true, ""},
		{"collaborator, private", "acme/billing", world.Token(world.Dave), true, ""},
		{"the App's bot", "acme/ops", world.AppToken, true, ""},
		{"anonymous, private: git asks for credentials", "acme/ops", "", false, "could not read Username"},
		{"non-member, private: not found", "acme/ops", world.Token(world.Erin), false, "not found"},
		{"outside collaborator elsewhere: not found", "acme/ops", world.Token(world.Dave), false, "not found"},
		{"no such repository: not found", "acme/nope", world.Token(world.Alice), false, "not found"},
		{"a token nobody issued, private", "acme/ops", "fake-token-nobody", false, "Authentication failed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out, err := runGit(t, t.TempDir(), "ls-remote", g.remote(c.repo, c.token))
			if (err == nil) != c.ok || !strings.Contains(out, c.says) {
				t.Errorf("ok %v, output:\n%s", err == nil, out)
			}
		})
	}
}

// TestGitHubsAnswers checks the twin's answers byte for byte where GitHub's
// were observed (package comment), and the believed ones.
// answer is one request to the twin's git endpoints and GitHub's answer.
type answer struct {
	name, method, path, auth string
	status                   int
	header                   map[string]string
	body                     string // exact, or a prefix if it ends in "..."
}

// answers are the observed and believed answers TestGitHubsAnswers checks.
func answers() []answer {
	basic := func(token string) string {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
	}
	const notFound = "Repository not found."
	return []answer{
		{"public advertisement", "GET", "/acme/api.git/info/refs?service=git-upload-pack", "", 200,
			map[string]string{"Content-Type": "application/x-git-upload-pack-advertisement", "Cache-Control": "no-store", "Pragma": "no-cache", "X-Content-Type-Options": "nosniff", "Expires": ""},
			"001e# service=git-upload-pack\n0000..."},
		{"no .git, other case", "GET", "/ACME/Api/info/refs?service=git-upload-pack", "", 200,
			map[string]string{"Content-Type": "application/x-git-upload-pack-advertisement"}, "001e# service=git-upload-pack\n0000..."},
		{"anonymous, private", "GET", "/acme/ops.git/info/refs?service=git-upload-pack", "", 401,
			map[string]string{"WWW-Authenticate": `Basic realm="git", charset="UTF-8"`, "Content-Type": "application/x-git-upload-pack-advertisement", "Cache-Control": "no-store"}, notFound},
		{"anonymous, missing", "GET", "/acme/nope.git/info/refs?service=git-upload-pack", "", 401,
			map[string]string{"WWW-Authenticate": `Basic realm="git", charset="UTF-8"`}, notFound},
		{"anonymous upload-pack, private", "POST", "/acme/ops.git/git-upload-pack", "", 401,
			map[string]string{"Content-Type": "application/x-git-upload-pack-result"}, notFound},
		{"token that can't see it", "GET", "/acme/ops.git/info/refs?service=git-upload-pack", basic(world.Token(world.Erin)), 404,
			map[string]string{"WWW-Authenticate": "", "Content-Type": "application/x-git-upload-pack-advertisement"}, notFound},
		{"token that can", "GET", "/acme/ops.git/info/refs?service=git-upload-pack", basic(world.Token(world.Alice)), 200, nil, "001e# service=git-upload-pack\n0000..."},
		{"bad token", "GET", "/acme/api.git/info/refs?service=git-upload-pack", basic("fake-token-nobody"), 401,
			map[string]string{"WWW-Authenticate": `Basic realm="GitHub"`, "Content-Type": "text/plain; charset=UTF-8"},
			"Invalid username or token. Password authentication is not supported for Git operations."},
		{"bearer scheme", "GET", "/acme/api.git/info/refs?service=git-upload-pack", "Bearer " + world.Token(world.Alice), 401,
			map[string]string{"WWW-Authenticate": `Basic realm="GitHub"`}, "Invalid username or token..."},
		{"dumb HTTP", "GET", "/acme/api.git/info/refs", "", 403, map[string]string{"Content-Type": "text/plain"},
			"Please upgrade your git client.\r\nGitHub.com no longer supports git over dumb-http: https://github.com/blog/809-git-dumb-http-transport-to-be-turned-off-in-90-days\r\n"},
		{"push advertisement", "GET", "/acme/api.git/info/refs?service=git-receive-pack", basic(world.Token(world.Alice)), 200,
			map[string]string{"Content-Type": "application/x-git-receive-pack-advertisement"}, "001f# service=git-receive-pack\n0000..."},
		{"anonymous push", "GET", "/acme/api.git/info/refs?service=git-receive-pack", "", 401,
			map[string]string{"WWW-Authenticate": `Basic realm="GitHub"`}, ""},
		{"push without write", "GET", "/acme/api.git/info/refs?service=git-receive-pack", basic(world.Token(world.Erin)), 403,
			map[string]string{"Content-Type": "text/plain; charset=UTF-8"}, "Permission to acme/api.git denied to erin.\n"},
		{"push to a repository it can't see", "POST", "/acme/ops.git/git-receive-pack", basic(world.Token(world.Erin)), 404, nil, notFound},
		{"not a git path", "GET", "/acme/api.git/HEAD", "", 404, map[string]string{"Content-Type": "application/json; charset=utf-8"}, "..."},
	}
}

func TestGitHubsAnswers(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	for _, c := range answers() {
		req, err := http.NewRequestWithContext(t.Context(), c.method, g.srv.URL+c.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if c.auth != "" {
			req.Header.Set("Authorization", c.auth)
		}
		res, err := g.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != c.status {
			t.Errorf("%s: status %d, want %d (%s)", c.name, res.StatusCode, c.status, data)
		}
		if got, want := res.Header.Get("Date"), afterBase().Format(http.TimeFormat); got != want {
			t.Errorf("%s: Date = %q, want the clock's %q", c.name, got, want)
		}
		for k, v := range c.header {
			if got := res.Header.Get(k); got != v {
				t.Errorf("%s: %s = %q, want %q", c.name, k, got, v)
			}
		}
		if prefix, ok := strings.CutSuffix(c.body, "..."); ok {
			if !strings.HasPrefix(string(data), prefix) {
				t.Errorf("%s: body %q, want it to start %q", c.name, data, prefix)
			}
		} else if string(data) != c.body {
			t.Errorf("%s: body %q, want %q", c.name, data, c.body)
		}
	}
}

// TestCloneFollowsTheClock checks that a clone shows what is visible at the
// clock's now: a push scheduled for later appears when the clock reaches it,
// and a force push and a deleted head branch move and remove refs.
func TestCloneFollowsTheClock(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	alice := world.Token(world.Alice)
	var open map[string]any
	for _, p := range list(map[string]any{"l": g.rest("/repos/acme/api/pulls?state=open", alice)}, "l") {
		open, _ = p.(map[string]any)
		break
	}
	if open == nil {
		t.Fatal("the base world has no open pull request in acme/api")
	}
	n, headRef := fmt.Sprint(open["number"]), str(open, "head", "ref")
	at := func(h int) string { return afterBase().Add(time.Duration(h) * time.Hour).Format(time.RFC3339) }
	events := strings.Join([]string{
		`{"at":"` + at(1) + `","actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"later","from":"main","commits":[{"message":"Later","files":[{"path":"later.txt","content":"later\n"}]}]}}`,
		`{"at":"` + at(2) + `","actor":"alice","type":"commits_pushed","payload":{"repo":"acme/api","branch":"later","from":"main","force":true,"commits":[{"message":"Rewritten","files":[{"path":"later.txt","content":"rewritten\n"}]}]}}`,
		`{"at":"` + at(3) + `","actor":"alice","type":"head_ref_deleted","payload":{"repo":"acme/api","number":` + n + `}}`,
	}, "\n")
	if status, v := g.do(http.MethodPost, "/_twin/events", "", []byte(events)); status != http.StatusOK {
		t.Fatalf("schedule events: %d %v", status, v)
	}
	dir := g.mirror("acme/api", alice)
	before := refs(t, dir)
	if _, ok := before["refs/heads/later"]; ok {
		t.Fatal("a push scheduled for later is already in the clone")
	}
	setClock := func(h int) map[string]string {
		t.Helper()
		if status, v := g.do(http.MethodPost, "/_twin/clock", "", []byte(`{"set":"`+at(h)+`"}`)); status != http.StatusOK {
			t.Fatalf("set the clock: %d %v", status, v)
		}
		mustGit(t, dir, "fetch", "--quiet", "--prune", "origin")
		return refs(t, dir)
	}

	first := setClock(1)["refs/heads/later"]
	if first == "" || readCommit(t, dir, first).message != "Later" {
		t.Fatalf("after the push, refs/heads/later = %q", first)
	}
	second := setClock(2)["refs/heads/later"]
	if second == first || readCommit(t, dir, second).message != "Rewritten" {
		t.Errorf("after the force push, refs/heads/later = %s (was %s)", second, first)
	}
	if mb := strings.TrimSpace(mustGit(t, dir, "merge-base", second, "refs/heads/main")); mb != before["refs/heads/main"] {
		t.Errorf("the force push isn't on main: merge base %s", mb)
	}
	after := setClock(3)
	if _, ok := after["refs/heads/"+headRef]; ok {
		t.Errorf("#%s's head branch %s is still in the clone after it was deleted", n, headRef)
	}
	if after["refs/pull/"+n+"/head"] != before["refs/pull/"+n+"/head"] {
		t.Errorf("refs/pull/%s/head moved when its branch was deleted: %s, was %s", n, after["refs/pull/"+n+"/head"], before["refs/pull/"+n+"/head"])
	}
}

// TestMergeDeletesHeadBranchInClone (card 133b): a merge in a repository
// that deletes head branches on merge takes the head branch out of a clone,
// and moves main to the merge commit; refs/pull/7/head stays.
func TestMergeDeletesHeadBranchInClone(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	owner := world.Token(world.Owner)
	if status, v := g.do(http.MethodPatch, "/repos/acme/api", owner, []byte(`{"delete_branch_on_merge":true}`)); status != http.StatusOK {
		t.Fatalf("the setting: %d %v", status, v)
	}
	headRef := str(g.rest("/repos/acme/api/pulls/7", owner), "head", "ref")
	before := refs(t, g.mirror("acme/api", owner))
	status, v := g.do(http.MethodPut, "/repos/acme/api/pulls/7/merge", owner, []byte(`{}`))
	if status != http.StatusOK {
		t.Fatalf("the merge: %d %v", status, v)
	}
	sha, _ := v.(map[string]any)["sha"].(string)
	after := refs(t, g.mirror("acme/api", owner))
	if _, ok := before["refs/heads/"+headRef]; !ok {
		t.Fatalf("%s isn't in the clone before the merge", headRef)
	}
	if _, ok := after["refs/heads/"+headRef]; ok {
		t.Errorf("%s is still in the clone after the merge", headRef)
	}
	if after["refs/heads/main"] != sha || after["refs/pull/7/head"] != before["refs/pull/7/head"] {
		t.Errorf("main %s (want %s), refs/pull/7/head %s (was %s)", after["refs/heads/main"], sha, after["refs/pull/7/head"], before["refs/pull/7/head"])
	}
}

// TestCloneAdvertisesEveryRef (card 107): a tag, a custom ref and a branch
// made with the refs API are in a clone, at the commit they name, and gone
// from it once deleted.
func TestCloneAdvertisesEveryRef(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	owner := world.Token(world.Owner)
	before := refs(t, g.mirror("acme/api", owner))
	main := before["refs/heads/main"]
	made := []string{"refs/tags/v9", "refs/custom/thing", "refs/heads/made"}
	for _, ref := range made {
		body := []byte(`{"ref":"` + ref + `","sha":"` + main + `"}`)
		if status, v := g.do(http.MethodPost, "/repos/acme/api/git/refs", owner, body); status != http.StatusCreated {
			t.Fatalf("create %s: %d %v", ref, status, v)
		}
	}
	after := refs(t, g.mirror("acme/api", owner))
	for _, ref := range made {
		if after[ref] != main {
			t.Errorf("the clone's %s is %q, want main's %s", ref, after[ref], main)
		}
	}
	for _, ref := range made {
		if status, v := g.do(http.MethodDelete, "/repos/acme/api/git/"+ref, owner, nil); status != http.StatusNoContent {
			t.Fatalf("delete %s: %d %v", ref, status, v)
		}
	}
	if gone := refs(t, g.mirror("acme/api", owner)); !maps.Equal(gone, before) {
		t.Errorf("after the deletes the clone's refs are %v, want %v", gone, before)
	}
}

// TestSameSeedSameRepositories checks that two twins from one seed write the
// same bytes: the repositories depend on nothing but the log.
func TestSameSeedSameRepositories(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	trees := make([]map[string][]byte, 0, 2)
	for range 2 {
		g := serveSeed(t, world.BaseJSONL(), t.TempDir(), true)
		for _, c := range cloneable() {
			mustGit(t, t.TempDir(), "ls-remote", g.remote(c.repo, world.Token(c.viewer)))
		}
		trees = append(trees, files(t, g.gitDir))
	}
	if len(trees[0]) == 0 || len(trees[0]) != len(trees[1]) {
		t.Fatalf("%d files and %d", len(trees[0]), len(trees[1]))
	}
	for name, data := range trees[0] {
		if !bytes.Equal(trees[1][name], data) {
			t.Errorf("%s differs", name)
		}
	}
}

// TestGitOff checks that a twin built without a git directory says so.
func TestGitOff(t *testing.T) {
	t.Parallel()
	g := serveSeed(t, world.BaseJSONL(), "", false)
	status, v := g.do(http.MethodGet, "/acme/api.git/info/refs?service=git-upload-pack", "", nil)
	if status != http.StatusNotImplemented || !strings.HasPrefix(fmt.Sprint(v), "not implemented: git serving is off") {
		t.Errorf("got %d %v", status, v)
	}
}

func TestMatch(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]*gitserve.Request{
		"/acme/api.git/info/refs":        {Repo: "acme/api", Rest: "info/refs"},
		"/acme/api/info/refs":            {Repo: "acme/api", Rest: "info/refs"},
		"/acme/api.git/git-upload-pack":  {Repo: "acme/api", Rest: "git-upload-pack"},
		"/acme/api.git/git-receive-pack": {Repo: "acme/api", Rest: "git-receive-pack"},
		"/acme/api.git/HEAD":             nil,
		"/repos/acme/api":                nil,
		"/acme/info/refs":                nil,
		"//api.git/info/refs":            nil,
		"/acme/.git/info/refs":           nil,
	} {
		got, ok := gitserve.Match(path)
		if (want == nil) == ok || (want != nil && got != *want) {
			t.Errorf("Match(%q) = %+v, %v; want %+v", path, got, ok, want)
		}
	}
}

// files reads every file under dir, by path relative to it.
func files(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: a test reading the repositories the twin wrote
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		rel, _ := filepath.Rel(dir, path)
		out[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// installation is the ID of an App's installation in the base world.
func (g *gitTwin) installation(app string) int64 {
	g.t.Helper()
	for line := range strings.Lines(string(world.BaseJSONL())) {
		var ev struct {
			Seq     int64  `json:"seq"`
			Type    string `json:"type"`
			Payload struct {
				App string `json:"app"`
			} `json:"payload"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			g.t.Fatal(err)
		}
		if ev.Type == "app_installed" && ev.Payload.App == app {
			return ev.Seq
		}
	}
	g.t.Fatalf("no installation of %s", app)
	return 0
}

// TestInstallationTokensClone: an installation token clones a private
// repository with contents=read, and one narrowed to other repositories, or
// without contents, can't; a public repository is anyone's (card 081,
// believed).
func TestInstallationTokensClone(t *testing.T) {
	t.Parallel()
	g := newGitTwin(t)
	inst := g.installation(world.App)
	events := fmt.Sprintf(`{"actor":"twin","type":"token_issued","payload":{"token":"narrow","login":%q,"installation":%d,"repositories":["api"]}}
{"actor":"twin","type":"token_issued","payload":{"token":"no-contents","login":%q,"installation":%d,"permissions":{"metadata":"read"}}}`,
		world.AppBot, inst, world.AppBot, inst)
	if status, body := g.do(http.MethodPost, "/_twin/events", "", []byte(events)); status != http.StatusOK {
		t.Fatalf("append: %d %v", status, body)
	}
	for _, c := range []struct {
		name, repo, token string
		ok                bool
	}{
		{"the whole installation, private", "acme/ops", world.AppToken, true},
		{"narrowed elsewhere, private", "acme/ops", "narrow", false},
		{"narrowed to it", "acme/api", "narrow", true},
		{"without contents, private", "acme/ops", "no-contents", false},
		{"without contents, public", "acme/api", "no-contents", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out, err := runGit(t, t.TempDir(), "ls-remote", g.remote(c.repo, c.token))
			if (err == nil) != c.ok || (!c.ok && !strings.Contains(out, "not found")) {
				t.Errorf("ok %v, output:\n%s", err == nil, out)
			}
		})
	}
}
