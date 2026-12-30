package gitserve_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// contentsQuestion is something to read of a repository, over REST and GraphQL.
type contentsQuestion struct {
	name string
	// rest is a path under /repos/{owner}/{name}; empty where REST has nothing alike.
	rest string
	// graph is a selection on Repository, or with node, on the node with that ID; at
	// is where in the answer it is.
	node, graph string
	at          string
	// pulls says it takes pull_requests:read to get there.
	pulls bool
	// shown says no contents are asked for: REST shows it with what else it takes.
	shown bool
}

// mergedPull gives a repository a pull request that was merged, into a branch of its
// own, and an annotated tag. It answers their names in git.
func (g *gitTwin) mergedPull(repo string) (number int, merge, tag string) {
	t := g.t
	t.Helper()
	bob := world.Token(world.Bob)
	w := g.work(repo, bob)
	env := pushEnv(w)
	mustGitEnv(t, w, env, "checkout", "--quiet", "-b", "side")
	mustGitEnv(t, w, env, "tag", "-a", "v7", "-m", "Seven")
	mustGitEnv(t, w, env, "checkout", "--quiet", "-b", "feat")
	write(t, filepath.Join(w, "docs", "secret.txt"), "the text\n", 0o644)
	mustGitEnv(t, w, env, "add", "-A")
	mustGitEnv(t, w, env, "commit", "--quiet", "-m", "Tell a secret")
	mustGitEnv(t, w, env, "push", "--quiet", "origin", "side", "feat", "v7")
	send := func(method, path, body string, want int) any {
		t.Helper()
		status, v := g.do(method, "/repos/"+repo+path, bob, []byte(body))
		if status != want {
			t.Fatalf("%s %s: %d %v", method, path, status, v)
		}
		return v
	}
	n, _ := obj(send(http.MethodPost, "/pulls", `{"title":"Secret","head":"feat","base":"side"}`, http.StatusCreated), "number").(float64)
	merge = str(send(http.MethodPut, fmt.Sprintf("/pulls/%d/merge", int(n)), `{}`, http.StatusOK), "sha")
	return int(n), merge, strings.TrimSpace(mustGit(t, w, "rev-parse", "v7"))
}

// graph asks GraphQL, and answers the value at a dotted path and the errors.
func (g *gitTwin) graph(token, query, at string) (any, []any) {
	g.t.Helper()
	body, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		g.t.Fatal(err)
	}
	status, all := g.do(http.MethodPost, "/graphql", token, body)
	if status != http.StatusOK {
		g.t.Fatalf("graphql: %d %v", status, all)
	}
	v := obj(all, "data")
	for p := range strings.SplitSeq(at, ".") {
		if l, ok := v.([]any); ok { // the last of a list
			if len(l) == 0 {
				return nil, list(all, "errors")
			}
			v = l[len(l)-1]
		}
		v = obj(v, p)
	}
	return v, list(all, "errors")
}

func contentsQuestions(g *gitTwin, repo string, number int, merge, tag string) []contentsQuestion {
	owner, name, _ := strings.Cut(repo, "/")
	alice := world.Token(world.Alice)
	ids := g.gql(fmt.Sprintf(`{ repository(owner: %q, name: %q) { ref(qualifiedName: "side") { id }
		commit: object(oid: %q) { ... on Commit { id } } } }`, owner, name, merge), alice)
	id := func(path ...string) string { return str(ids, append([]string{"repository"}, path...)...) }
	pull := func(what string) string { return fmt.Sprintf(`pullRequest(number: %d) { %s }`, number, what) }
	return []contentsQuestion{
		{name: "a file's text", rest: "/contents/docs/secret.txt?ref=side", graph: `object(expression: "side:docs/secret.txt") { ... on Blob { text } }`, at: "object.text"},
		{name: "a file that isn't there", rest: "/contents/nope?ref=side", graph: `object(expression: "side:nope") { oid }`, at: "object"},
		{name: "a directory", rest: "/contents/docs?ref=side", graph: `object(expression: "side:docs") { ... on Tree { entries { name object { ... on Blob { text } } } } }`, at: "object.entries"},
		{name: "a tree", rest: "/git/trees/side", graph: `object(expression: "side") { ... on Commit { tree { oid } } }`, at: "object.tree.oid"},
		{name: "a commit", rest: "/commits/" + merge, graph: `object(oid: "` + merge + `") { ... on Commit { message additions } }`, at: "object.message"},
		{name: "a tag object", rest: "/git/tags/" + tag, graph: `object(oid: "` + tag + `") { ... on Tag { message } }`, at: "object.message"},
		{name: "a branch", rest: "/branches/side", graph: `ref(qualifiedName: "refs/heads/side") { target { oid } }`, at: "ref.target.oid"},
		{name: "a branch that isn't there", rest: "/git/ref/heads/nope", graph: `ref(qualifiedName: "refs/heads/nope") { name }`, at: "ref"},
		{name: "the branches", rest: "/branches", graph: `refs(refPrefix: "refs/heads/", first: 5) { totalCount }`, at: "refs.totalCount"},
		{name: "the history", rest: "/commits?sha=side", graph: `object(expression: "side") { ... on Commit { history(first: 5) { nodes { message } } } }`, at: "object.history.nodes.message"},
		{name: "the default branch's history", rest: "/commits", graph: `defaultBranchRef { target { ... on Commit { history(first: 1) { totalCount } } } }`, at: "defaultBranchRef.target.history.totalCount"},
		{name: "a comparison", rest: "/compare/feat...side", graph: `defaultBranchRef { compare(headRef: "side") { aheadBy } }`, at: "defaultBranchRef.compare.aheadBy"},
		{name: "who wrote a line", graph: `object(expression: "side") { ... on Commit { blame(path: "docs/secret.txt") { ranges { commit { message } } } } }`, at: "object.blame.ranges.commit.message"},
		{name: "the submodules", graph: `submodules(first: 5) { totalCount }`, at: "submodules.totalCount"},
		{name: "a commit by its ID", rest: "/git/commits/" + merge, node: id("commit", "id"), graph: `... on Commit { message }`, at: "message"},
		{name: "a branch by its ID", rest: "/git/ref/heads/side", node: id("ref", "id"), graph: `... on Ref { name }`, at: "name"},
		{name: "a merge commit", rest: "/git/commits/" + merge, graph: pull(`mergeCommit { oid message }`), at: "pullRequest.mergeCommit.message", pulls: true},
		{name: "the event's", rest: "/commits/" + merge, graph: pull(`timelineItems(last: 1, itemTypes: [MERGED_EVENT]) { nodes { ... on MergedEvent { commit { message } } } }`), at: "pullRequest.timelineItems.nodes.commit.message", pulls: true},
		{name: "a file at a pull request's commit", rest: "/readme", graph: pull(`commits(last: 1) { nodes { commit { file(path: "docs/secret.txt") { object { ... on Blob { text } } } } } }`), at: "pullRequest.commits.nodes.commit.file.object.text", pulls: true},
		{name: "what is before a pull request's commit", graph: pull(`commits(last: 1) { nodes { commit { parents(first: 1) { nodes { message } } } } }`), at: "pullRequest.commits.nodes.commit.parents.nodes.message", pulls: true},
		{name: "how much a pull request's commit changes", graph: pull(`commits(last: 1) { nodes { commit { changedFilesIfAvailable } } }`), at: "pullRequest.commits.nodes.commit.changedFilesIfAvailable", pulls: true},
		{name: "where a pull request's branch is", graph: pull(`baseRef { target { oid } }`), at: "pullRequest.baseRef.target.oid", pulls: true},

		{name: "the default branch's name", graph: `defaultBranchRef { name }`, at: "defaultBranchRef.name", shown: true},
		{name: "a pull request's commits", rest: fmt.Sprintf("/pulls/%d/commits", number), graph: pull(`commits(last: 1) { nodes { commit { oid message author { name } } } }`), at: "pullRequest.commits.nodes.commit.message", pulls: true, shown: true},
		{name: "a pull request's files", rest: fmt.Sprintf("/pulls/%d/files", number), graph: pull(`files(first: 1) { nodes { path } }`), at: "pullRequest.files.nodes.path", pulls: true, shown: true},
		{name: "a pull request's branches", rest: fmt.Sprintf("/pulls/%d", number), graph: pull(`baseRef { name } headRefOid`), at: "pullRequest.baseRef.name", pulls: true, shown: true},
	}
}

// contentsToken is an installation token and what it was narrowed to, or a job's.
type contentsToken struct {
	name, token, narrowed string
	pulls, contents       bool
}

// jobToken is the GITHUB_TOKEN of a job of a run on a repository's side branch.
func (g *gitTwin) jobToken(repo, name, permissions string) string {
	t := g.t
	t.Helper()
	bob := world.Token(world.Bob)
	tell := func(actor, kind, payload string) {
		t.Helper()
		ev := fmt.Sprintf(`{"actor":%q,"type":%q,"payload":{"repo":%q,%s}}`, actor, kind, repo, payload)
		if status, body := g.do(http.MethodPost, "/__control/events", "", []byte(ev)); status != http.StatusOK {
			t.Fatalf("append: %d %v", status, body)
		}
	}
	tell(world.Bob, prdomain.WorkflowRunRequested{Path: ".github/workflows/" + name + ".yml", Name: name, Event: "push", SHA: str(g.rest("/repos/"+repo+"/branches/side", bob), "commit", "sha"), Branch: "side", Title: name, Jobs: prdomain.Plan{{Key: name, Name: name, Labels: []string{"self-hosted"}, Permissions: RAW(permissions)}}})
	runs := list(g.rest("/repos/"+repo+"/actions/runs", bob), "workflow_runs")
	run, _ := obj(runs[0], "id").(float64)
	jobs := list(g.rest(fmt.Sprintf("/repos/%s/actions/runs/%.0f/jobs", repo, run), bob), "jobs")
	if len(jobs) == 0 {
		t.Fatal("the run has no jobs")
	}
	job, _ := obj(jobs[0], "id").(float64)
	tell("github-actions[bot]", prdomain.CheckRunUpdated{Run: int64(job), Status: prdomain.CheckInProgress, Runner: &prdomain.JobRunner{ID: 4, Name: "arm-4", GroupID: 1, GroupName: "Default"}})
	status, v := g.do(http.MethodPost, "/__control/actions/token", "", fmt.Appendf(nil, `{"job":%.0f}`, job))
	if status != http.StatusCreated {
		t.Fatalf("the job's token: %d %v", status, v)
	}
	return str(v, "token")
}

// TestContentsAccess (card 328): whether an App's token, or a job's, may read a repository's git
// data is one answer, from REST, GraphQL and git: with contents:read, or if the
// repository is public. A refusal is REST's 403, GraphQL's FORBIDDEN beside a null
// (found or not), and git's not found. A repository that the token doesn't reach is
// not found by any.
func TestContentsAccess(t *testing.T) {
	t.Parallel()
	gittest.Require(t)
	g := newGitTwin(t)
	inst := g.installation(world.App)
	const rest = `"metadata":"read","pull_requests":"read","checks":"read","issues":"read"`
	tokens := []contentsToken{
		{"nothing", "nothing", `"permissions":{}`, false, false},
		{"all but contents", "all-but", `"permissions":{` + strings.Replace(rest, `"checks":"read",`, "", 1) + `}`, true, false},
		{"contents", "contents", `"permissions":{"contents":"read","pull_requests":"read"}`, true, true},
		{"contents, narrowed to acme/api", "narrow", `"repositories":["api"]`, true, true},
		{"the CI App", world.CIAppToken, "", false, false},
	}
	for _, tok := range tokens {
		if tok.narrowed == "" {
			continue
		}
		ev := fmt.Sprintf(`{"actor":"twin","type":"token_issued","payload":{"token":%q,"login":%q,"installation":%d,%s}}`, tok.token, world.AppBot, inst, tok.narrowed)
		if status, body := g.do(http.MethodPost, "/__control/events", "", []byte(ev)); status != http.StatusOK {
			t.Fatalf("append: %d %v", status, body)
		}
	}
	for _, repo := range []string{"acme/api", "acme/ops"} {
		number, merge, tag := g.mergedPull(repo)
		tokens := append(slices.Clone(tokens),
			contentsToken{"a job with nothing", g.jobToken(repo, "none", `{}`), "", false, false},
			contentsToken{"a job without contents", g.jobToken(repo, "some", `{"pull_requests":"read"}`), "", true, false},
			contentsToken{"a job with contents", g.jobToken(repo, "all", `{"contents":"read","pull_requests":"read"}`), "", true, true})
		questions := contentsQuestions(g, repo, number, merge, tag)
		for _, tok := range tokens {
			t.Run(repo+", "+tok.name, func(t *testing.T) {
				t.Parallel()
				g := g.with(t)
				public := repo == "acme/api"
				reaches := public || tok.token != "narrow"
				for _, q := range questions {
					if q.pulls && !tok.pulls {
						continue
					}
					g.askContents(repo, tok.token, q, reaches, tok.contents || public || q.shown)
				}
				_, err := runGit(t, t.TempDir(), "ls-remote", g.remote(repo, tok.token))
				if want := reaches && (tok.contents || public); (err == nil) != want {
					t.Errorf("git may read it: %t, want %t (%v)", err == nil, want, err)
				}
			})
		}
	}
}

// askContents asks one question of both APIs.
func (g *gitTwin) askContents(repo, token string, q contentsQuestion, reaches, may bool) {
	t := g.t
	t.Helper()
	missing := strings.Contains(q.name, "isn't there")
	if q.rest != "" {
		status, v := g.do(http.MethodGet, "/repos/"+repo+q.rest, token, nil)
		want, words := http.StatusOK, ""
		switch {
		case !reaches:
			want = http.StatusNotFound
		case !may:
			want, words = http.StatusForbidden, "Resource not accessible by integration"
		case missing:
			want = http.StatusNotFound
		}
		if status != want || words != "" && str(v, "message") != words {
			t.Errorf("%s over REST: %d %.200v, want %d", q.name, status, v, want)
		}
	}
	owner, name, _ := strings.Cut(repo, "/")
	query, root := fmt.Sprintf(`{ repository(owner: %q, name: %q) { %s } }`, owner, name, q.graph), "repository."
	if q.node != "" {
		query, root = fmt.Sprintf(`{ node(id: %q) { %s } }`, q.node, q.graph), "node."
	}
	got, errs := g.graph(token, query, root+q.at)
	kind := ""
	if len(errs) > 0 {
		kind = str(errs[0], "type")
	}
	switch {
	case !reaches:
		if kind != "NOT_FOUND" || got != nil {
			t.Errorf("%s over GraphQL: %v, %v; want NOT_FOUND", q.name, got, errs)
		}
	case !may:
		if len(errs) != 1 || kind != "FORBIDDEN" || str(errs[0], "message") != "Resource not accessible by integration" || got != nil {
			t.Errorf("%s over GraphQL: %v, %v; want FORBIDDEN", q.name, got, errs)
		}
	case len(errs) != 0 || (got == nil) != missing:
		t.Errorf("%s over GraphQL: %v, %v", q.name, got, errs)
	}
}
