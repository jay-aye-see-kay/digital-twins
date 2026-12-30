package hidden

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/server"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
)

const (
	owner = "owen-token"
	// front is public, vault and annex private, and attic a private fork of vault.
	front, vault, annex, attic = "acme/front", "acme/vault", "acme/annex", "globex/attic"
)

// A mark is a word of one kind of private thing, and the permissions that show one:
// any of them will do. What REST shows by a permission is the operations table's to say.
type mark struct {
	word string
	by   []string
}

const (
	nothing  = "nothing" // but metadata, which every App has
	issues   = "issues"
	pulls    = "pull_requests"
	contents = "contents"
	checks   = "checks"
	statuses = "statuses"
	actions  = "actions"
	// deployments is what reads a deployment and its statuses (card 370).
	deployments = "deployments"

	administration = "administration"
	members        = "members"
)

// marks are what the private repositories' things are called. A word has no other in it.
func marks() []mark {
	return []mark{
		{"zqissuetitle", []string{issues}},
		{"zqissuebody", []string{issues}},
		{"zqissuecomment", []string{issues}},
		// A label is shown by either, and so is a milestone (issues/get-label, issues/get-milestone).
		{"zqlabel", []string{issues, pulls}},
		{"zqmilestone", []string{issues, pulls}},
		// A pull request is an issue to issues/get, and contents show it too (pulls/get).
		// A run is called after its own (actions/get-workflow-run).
		{"zqpulltitle", []string{pulls, issues, contents, actions}},
		{"zqpullbody", []string{pulls, issues, contents}},
		{"zqpullcomment", []string{pulls, issues}},
		{"zqreview", []string{pulls}},
		{"zqline", []string{pulls}},
		// A pull request's commits and files, a suite's head commit, and the commit that a
		// status is delivered with.
		{"zqcommit", []string{contents, pulls, checks, actions, statuses}},
		{"zqfile", []string{contents, pulls}},
		{"zqtext", []string{contents, pulls}},
		{"zqstatus", []string{statuses}},
		{"zqdeploy", []string{deployments}},
		// An environment is named by its deployments, and is itself read with actions
		// (repos/get-environment), as are its name patterns.
		{"zqenvironment", []string{deployments, actions}},
		{"zqpolicy", []string{actions}},
		{"zqcheck", []string{checks}},
		{"zqoutput", []string{checks}},
		{"zqworkflow", []string{actions, checks, contents, pulls}},
		{"zqjob", []string{actions, checks, contents, pulls}},
		// A branch with a merge queue, which its pull request and checks name too.
		{"zqqueue", []string{contents, pulls, checks, actions, statuses, administration}},
		{"zqgroup", []string{actions, contents, pulls}},
		{"zqlog", []string{actions}},
		{"zqartifact", []string{actions}},
		{"zqrelease", []string{contents}},
		{"zqasset", []string{contents}},
		{"zqrule", []string{administration}},
		{"zqpattern", []string{administration}},
	}
}

// grants are the permissions that an App has, beside metadata: one each, and one with none.
func grants() []string {
	return []string{nothing, issues, pulls, contents, checks, statuses, deployments, actions, administration, members}
}

// lab is the twin with its world, and what a test may ask about.
type lab struct {
	t   *testing.T
	tw  *twintest.Twin
	api http.Handler
	// values are what a path's or a field's argument can be, by the parameter's name.
	values map[string][]string
}

type answer struct {
	status int
	header http.Header
	body   string
}

func (l *lab) send(method, path, token, body string) answer {
	l.t.Helper()
	req := httptest.NewRequestWithContext(l.t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	l.api.ServeHTTP(rec, req)
	return answer{rec.Code, rec.Header(), rec.Body.String()}
}

// tell appends events.
func (l *lab) kind.tell(payload string) {
	l.t.Helper()
	line := fmt.Sprintf(`{"actor":%q,"type":%q,"payload":%s}`, actor, kind, payload)
	if r := l.send(http.MethodPost, "/__control/events", "", line); r.status != http.StatusOK {
		l.t.Fatalf("%s: %d %s", line, r.status, r.body)
	}
}

// act is one of owen's writes, or reads, over REST.
func (l *lab) act(method, path, body string) any {
	l.t.Helper()
	r := l.send(method, path, owner, body)
	if r.status >= http.StatusBadRequest {
		l.t.Fatalf("%s %s %s: %d %s", method, path, body, r.status, r.body)
	}
	if r.body == "" {
		return nil
	}
	var v any
	dec := json.NewDecoder(strings.NewReader(r.body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		l.t.Fatalf("%s %s: %v: %s", method, path, err, r.body)
	}
	return v
}

// at is the value at a path of an answer, as text.
func at(v any, path ...string) string {
	for _, p := range path {
		switch x := v.(type) {
		case map[string]any:
			v = x[p]
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i >= len(x) {
				return ""
			}
			v = x[i]
		}
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// items is the list at a path of an answer, or none.
func items(v any, path ...string) []any {
	for _, p := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[p]
	}
	list, _ := v.([]any)
	return list
}

// value notes values of a parameter.
func (l *lab) value(name string, of ...string) {
	for _, v := range of {
		if v != "" && !slices.Contains(l.values[name], v) {
			l.values[name] = append(l.values[name], v)
		}
	}
}

func newLab(t *testing.T) *lab {
	t.Helper()
	clk, err := clock.NewStep(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	tw, err := twintest.Seeded(twin.Config{
		Clock: clk, Rand: rng.New(1), RateLimits: ratelimit.Raised(100_000_000),
		Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test"), webhooktest.At("http://twin.test")), Feed: rest.NewFeedItems(),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, err := server.New(tw.Twin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tw.Close(); err != nil {
			t.Error(err)
		}
	})
	l := &lab{t: t, tw: tw, api: h, values: map[string][]string{}}
	l.people()
	l.repositories()
	l.issues()
	l.pulls()
	l.runs()
	l.releases()
	l.links()
	l.notStarted()
	l.numbers()
	return l
}

func (l *lab) people() {
	for _, login := range []string{"owen", "bob"} {
		l.tell(login, orgdomain.UserCreated{Login: login})
		l.tell(login, orgdomain.TokenIssued{Token: login + "-token", Login: login, Scopes: []string{"repo", "read:org", "admin:org", "read:packages", "read:user"}})
	}
	for _, org := range []string{"acme", "globex"} {
		l.tell("owen", orgdomain.OrgCreated{Login: org})
		l.tell("twin", orgdomain.OrgPlanSet{Org: org, Name: "enterprise", Space: 976562499, PrivateRepos: 999999, Seats: 10})
		l.tell("owen", orgdomain.OrgSettingChanged{Org: org, MembersCanForkPrivateRepos: new(true)})
	}
	l.tell("owen", orgdomain.MemberInvited{Org: "acme", Invitee: "bob", Role: orgdomain.RoleMember})
	l.tell("bob", orgdomain.InvitationAccepted{Org: "acme", Invitee: "bob"})
	for _, g := range grants() {
		l.app(g)
	}
	l.tell("owen", orgdomain.TeamCreated{Org: "acme", Name: "crew", Privacy: orgdomain.TeamClosed})
	l.tell("owen", orgdomain.TeamMemberAdded{Org: "acme", Team: "crew", Member: "bob", Role: orgdomain.TeamMember})
	l.value("team_slug", "crew")
	// Of what no App here may read, one is enough.
	for _, name := range []string{"role_id", "hook_id", "delivery_id", "invitation_id", "uuid", "version_id", "key_id", "ssh_signing_key_id", "secret_name"} {
		l.value(name, "1")
	}
	// The one that tells of checks.
	const writes = `"permissions":{"checks":"write","metadata":"read"}`
	l.tell("owen", orgdomain.AppRegistered{Slug: "ci", Name: "ci", Owner: "acme", URL: "https://acme.test", Permissions: map[string]string{"checks": "write", "metadata": "read"}})
	l.tell("owen", orgdomain.AppInstalled{App: "ci", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"checks": "write", "metadata": "read"}})
	l.value("org", "acme", "globex")
	l.value("username", "owen", "bob", "acme")
	l.value("assignee", "owen")
	l.value("target_user", "bob")
	l.value("app_slug", "issues-app")
	l.value("context", "openstatus", "zqstatus")
}

// app is an App with one permission, installed on all of acme, that hears of all it may.
func (l *lab) app(grant string) {
	permissions := map[string]string{"metadata": "read"}
	if grant != nothing {
		permissions[grant] = "read"
	}
	events := slices.Concat([]string{"label", "public", "repository", "star", "watch"}, map[string][]string{
		issues:      {"issue_comment", "issue_dependencies", "issues", "sub_issues", "milestone"},
		pulls:       {"pull_request", "pull_request_review", "pull_request_review_comment", "pull_request_review_thread", "milestone"},
		contents:    {"push", "create", "delete", "fork"},
		checks:      {"check_run", "check_suite"},
		statuses:    {"status"},
		deployments: {"deployment", "deployment_status"},
		actions:     {"workflow_run", "workflow_job"},

		administration: {"branch_protection_rule", "repository_ruleset"},
		members:        {"member", "organization", "team", "team_add", "membership"},
	}[grant])
	l.install(appOf(grant), `"repository_selection":"all"`, permissions, events)
}

func (l *lab) install(slug, selection string, permissions map[string]string, events []string) {
	l.t.Helper()
	p, err := json.Marshal(permissions)
	if err != nil {
		l.t.Fatal(err)
	}
	e, err := json.Marshal(events)
	if err != nil {
		l.t.Fatal(err)
	}
	l.tell("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", ClientID: "client-" + slug, URL: "https://acme.test", Permissions: RAW(p), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:1/", ContentType: orgdomain.HookJSON}, Events: RAW(e)})
	l.tell("owen", "app_installed", fmt.Sprintf(`{"app":%q,"org":"acme",%s,"permissions":%s}`, slug, selection, p))
}

// appOf is the App with a permission. Its slug has no word of its own in it.
func appOf(grant string) string { return strings.ReplaceAll(grant, "_", "-") + "-app" }

// tokens gives each App a token that reaches everything, and one that reaches only what
// is public.
func (l *lab) tokens() {
	all := items(l.act(http.MethodGet, "/orgs/acme/repos?type=public", ""))
	public := make([]string, len(all))
	for i, r := range all {
		public[i] = at(r, "name")
	}
	only, err := json.Marshal(public)
	if err != nil {
		l.t.Fatal(err)
	}
	for _, g := range grants() {
		installation := l.installation(appOf(g))
		for token, narrowed := range map[string]string{reaching(g): "", blind(g): `,"repositories":` + string(only)} {
			l.tell("twin", "token_issued", fmt.Sprintf(`{"token":%q,"login":"%s[bot]","installation":%s%s}`, token, appOf(g), installation, narrowed))
		}
	}
}

func reaching(grant string) string { return "reaching-" + grant }
func blind(grant string) string    { return "blind-" + grant }

func (l *lab) installation(slug string) string {
	l.t.Helper()
	for _, in := range items(l.act(http.MethodGet, "/orgs/acme/installations", ""), "installations") {
		if at(in, "app_slug") == slug {
			return at(in, "id")
		}
	}
	l.t.Fatalf("no installation of %s", slug)
	return ""
}

func (l *lab) repositories() {
	repo := func(name, visibility string) {
		l.act(http.MethodPost, "/orgs/acme/repos", fmt.Sprintf(`{"name":%q,"visibility":%q,"auto_init":true,"allow_forking":true}`, name, visibility))
	}
	repo("front", "public")
	// One that is on the public repositories alone, and may read all there.
	l.install("front-only", `"repository_selection":"selected","repositories":["front"]`,
		map[string]string{"metadata": "read", issues: "read", pulls: "read", contents: "read", checks: "read", statuses: "read"},
		[]string{"issues", "sub_issues", "issue_dependencies", "issue_comment", "pull_request", "push", "check_run", "status", "label", "milestone"})
	repo("vault", "private")
	repo("annex", "private")
	l.tell("owen", orgdomain.RepoSettingsChanged{Repo: "acme/vault", IsTemplate: new(true), RepoSettingsChange: orgdomain.RepoSettingsChange{AllowForking: new(true)}})
	l.tell("owen", orgdomain.RepoGenerated{Template: "acme/vault", Owner: "acme", Name: "made", Visibility: orgdomain.Public})
	for _, r := range []string{front, vault, annex} {
		w := word(r)
		l.act(http.MethodPost, "/repos/"+r+"/labels", fmt.Sprintf(`{"name":%q,"description":%[1]q,"color":"ff0000"}`, w("label")))
		l.act(http.MethodPost, "/repos/"+r+"/milestones", fmt.Sprintf(`{"title":%q,"description":%[1]q}`, w("milestone")))
		l.value("name", w("label"))
	}
	l.value("owner/repo", front, vault, annex, attic, "acme/made")
	l.value("package_type", "npm", "container")
	l.value("package_name", "none")
	l.value("package_version_id", "1")
	l.value("milestone_number", "1")
}

// word marks a private repository's things, and names a public one's.
func word(repo string) func(string) string {
	if repo == front {
		return func(kind string) string { return "open" + kind }
	}
	return func(kind string) string { return "zq" + kind }
}

func (l *lab) issue(repo, more string) string {
	l.t.Helper()
	w := word(repo)
	is := l.act(http.MethodPost, "/repos/"+repo+"/issues", fmt.Sprintf(`{"title":%q,"body":%q%s}`, w("issuetitle"), w("issuebody"), more))
	l.value("issue_id", at(is, "id"))
	return at(is, "number")
}

// idOf is an issue's database ID.
func (l *lab) idOf(repo, number string) string {
	return at(l.act(http.MethodGet, "/repos/"+repo+"/issues/"+number, ""), "id")
}

func (l *lab) comment(repo, number, text string) {
	c := l.act(http.MethodPost, "/repos/"+repo+"/issues/"+number+"/comments", fmt.Sprintf(`{"body":%q}`, text))
	l.value("comment_id", at(c, "id"))
	l.act(http.MethodPost, "/repos/"+repo+"/issues/comments/"+at(c, "id")+"/reactions", `{"content":"heart"}`)
}

// issues are ten in each repository, by number, with all that one can have.
func (l *lab) issues() {
	for _, r := range []string{front, vault, annex} {
		w := word(r)
		for range 10 {
			l.issue(r, fmt.Sprintf(`,"labels":[%q],"milestone":1,"assignees":["owen"]`, w("label")))
		}
		l.comment(r, "1", w("issuecomment"))
		l.comment(r, "2", w("issuecomment"))
		l.act(http.MethodPost, "/repos/"+r+"/issues/1/reactions", `{"content":"heart"}`)
		l.act(http.MethodPatch, "/repos/"+r+"/issues/2", fmt.Sprintf(`{"title":"%s again"}`, w("issuetitle")))
		l.act(http.MethodPatch, "/repos/"+r+"/issues/3", `{"state":"closed"}`)
		l.act(http.MethodPut, "/repos/"+r+"/issues/4/lock", `{}`)
		l.tell("owen", prdomain.IssuePinned{Repo: r, Number: 1})
	}
	l.tell("owen", prdomain.IssueTypeChanged{Repo: "acme/vault", Number: 8, Type: "Bug"})
}

func (l *lab) commit(repo, branch, path, text, message string) {
	l.t.Helper()
	l.tell("owen", prdomain.CommitsPushed{Repo: repo, Branch: branch, From: "main", Commits: []prdomain.PushedCommit{{Message: message, Files: []prdomain.File{{Path: path, Content: text}}}}})
	l.value("sha", at(l.act(http.MethodGet, "/repos/"+repo+"/branches/"+branch, ""), "commit", "sha"))
}

// pull is a pull request with a review, a comment on a line, and a status and a check on
// its head.
func (l *lab) pull(repo, base, branch, more string) string {
	l.t.Helper()
	w := word(repo)
	if more == "" {
		l.commit(repo, branch, w("file")+"-"+branch+".txt", w("text")+"\n", w("commit"))
	}
	p := l.act(http.MethodPost, "/repos/"+repo+"/pulls", fmt.Sprintf(`{"title":%q,"body":%q,"head":%q,"base":%q%s}`, w("pulltitle"), w("pullbody"), branch, base, more))
	return at(p, "number")
}

func (l *lab) pulls() {
	for _, r := range []string{front, vault} {
		w := word(r)
		n := l.pull(r, "main", "topic", "")
		path := "/repos/" + r + "/pulls/" + n
		sha := at(l.act(http.MethodGet, path, ""), "head", "sha")
		l.act(http.MethodPost, path+"/requested_reviewers", `{"reviewers":["bob"]}`)
		rv := l.send(http.MethodPost, path+"/reviews", "bob-token", fmt.Sprintf(`{"event":"COMMENT","body":%q,"comments":[{"path":"%s-topic.txt","line":1,"side":"RIGHT","body":%q}]}`, w("review"), w("file"), w("line")))
		if rv.status != http.StatusOK && r != front {
			l.t.Fatalf("a review: %d %s", rv.status, rv.body)
		}
		l.act(http.MethodPost, path+"/reviews", fmt.Sprintf(`{"event":"COMMENT","body":%q,"comments":[{"path":"%s-topic.txt","line":1,"side":"RIGHT","body":%q}]}`, w("review"), w("file"), w("line")))
		l.comment(r, n, w("pullcomment"))
		l.act(http.MethodPost, "/repos/"+r+"/statuses/"+sha, fmt.Sprintf(`{"state":"success","context":%q,"description":%[1]q}`, w("status")))
		made := l.act(http.MethodPost, "/repos/"+r+"/deployments", fmt.Sprintf(`{"ref":"topic","environment":%q,"description":%q,"payload":{"note":%[2]q},"auto_merge":false,"required_contexts":[]}`, w("environment"), w("deploy")))
		l.act(http.MethodPut, "/repos/"+r+"/environments/"+w("environment"), `{"wait_timer":5,"reviewers":[{"type":"User","id":`+at(l.act(http.MethodGet, "/users/bob", ""), "id")+`}],"deployment_branch_policy":{"protected_branches":false,"custom_branch_policies":true}}`)
		l.act(http.MethodPost, "/repos/"+r+"/environments/"+w("environment")+"/deployment-branch-policies", fmt.Sprintf(`{"name":%q}`, w("policy")+"/*"))
		l.act(http.MethodPost, "/repos/"+r+"/deployments/"+at(made, "id")+"/statuses", fmt.Sprintf(`{"state":"success","description":%q,"log_url":"https://deploy.test/%[1]s"}`, w("deploy")))
		l.act(http.MethodPost, "/repos/"+r+"/labels", `{"name":"plain","color":"00ff00"}`)
		// First, as the payload of a labelled pull request's milestone breaks GitHub's schema
		// (tasks/backlog/milestoned-label-schema.md).
		l.act(http.MethodPatch, "/repos/"+r+"/issues/"+n, `{"milestone":1}`)
		l.act(http.MethodPost, "/repos/"+r+"/issues/"+n+"/labels", fmt.Sprintf(`{"labels":[%q]}`, w("label")))
		l.tell("ci[bot]", prdomain.CheckRunCreated{Repo: r, HeadSHA: sha, Name: w("check"), Conclusion: prdomain.ConclusionFailure, Output: &prdomain.CheckOutput{Title: new(w("output")), Summary: new(w("output")), Text: new(w("output")), Annotations: []prdomain.CheckAnnotation{{Path: "a.txt", StartLine: 1, EndLine: 1, Level: prdomain.AnnotationNotice, Message: w("output")}}}})
		// One that is merged.
		m := l.pull(r, "main", "merged", "")
		l.act(http.MethodPut, "/repos/"+r+"/pulls/"+m+"/merge", fmt.Sprintf(`{"commit_title":%q,"commit_message":""}`, w("commit")))
		l.tell("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "crew", Repo: r, Permission: orgdomain.Write})
		tag := l.act(http.MethodPost, "/repos/"+r+"/git/tags", fmt.Sprintf(`{"tag":"v1","message":%q,"object":%q,"type":"commit"}`, w("commit"), sha))
		l.act(http.MethodPost, "/repos/"+r+"/git/refs", fmt.Sprintf(`{"ref":"refs/tags/v1","sha":%q}`, at(tag, "sha")))
		l.value("sha", at(tag, "sha"))
		l.act(http.MethodPost, "/repos/"+r+"/rulesets", fmt.Sprintf(`{"name":%q,"enforcement":"active","conditions":{"ref_name":{"include":["refs/heads/kept"],"exclude":[]}},"rules":[{"type":"deletion"}]}`, w("rule")))
		l.tell("owen", prdomain.BranchProtectionRuleCreated{Repo: r, Pattern: w("pattern") + "*", Rule: prdomain.ProtectionRule{LinearHistory: true}})
	}
	for _, r := range []string{front, vault} {
		l.queue(r)
	}
	l.tell("owen", orgdomain.RepoForked{Source: "acme/vault", Owner: "globex", Name: "attic"})
	l.commit(attic, "from-fork", "zqfile-fork.txt", "zqtext\n", "zqcommit")
	l.pull(vault, "main", "globex:from-fork", `,"maintainer_can_modify":false`)
	l.same()
}

// queue is a branch with a merge queue, and a pull request in it.
func (l *lab) queue(repo string) {
	branch := word(repo)("queue")
	l.commit(repo, branch, "queue.txt", "q\n", "Start a queue")
	l.tell("owen", prdomain.BranchProtectionRuleCreated{Repo: repo, Pattern: branch, Rule: prdomain.ProtectionRule{MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 5, MinMergeWait: 300, MaxMerge: 5, CheckTimeout: 60}}})
	l.tell("owen", prdomain.PREnqueued{Repo: repo, Number: RAW(l.pull(repo, branch, "waits", ""))})
}

// same is one commit in a public and in a private repository, where a pull request, a
// status and a check are about it.
func (l *lab) same() {
	const by = `{"name":"o","email":"o@acme.test","date":"2026-01-01T00:00:00Z"}`
	var sha string
	for _, r := range []string{front, vault} {
		blob := at(l.act(http.MethodPost, "/repos/"+r+"/git/blobs", `{"content":"the same"}`), "sha")
		tree := at(l.act(http.MethodPost, "/repos/"+r+"/git/trees", fmt.Sprintf(`{"tree":[{"path":"same.txt","mode":"100644","type":"blob","sha":%q}]}`, blob)), "sha")
		c := at(l.act(http.MethodPost, "/repos/"+r+"/git/commits", fmt.Sprintf(`{"message":"The same","tree":%q,"parents":[],"author":%s,"committer":%s}`, tree, by, by)), "sha")
		if sha != "" && sha != c {
			l.t.Fatalf("%s isn't %s", c, sha)
		}
		sha = c
		l.act(http.MethodPost, "/repos/"+r+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/same","sha":%q}`, c))
		l.value("sha", sha, tree, blob)
	}
	l.act(http.MethodPost, "/repos/"+vault+"/statuses/"+sha, `{"state":"success","context":"zqstatus"}`)
	l.tell("ci[bot]", prdomain.CheckRunCreated{Repo: vault, HeadSHA: sha, Name: "zqcheck"})
	l.act(http.MethodPost, "/repos/"+vault+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/base-same","sha":%q}`, sha))
	l.commit(vault, "on-same", "zqfile-x.txt", "zqtext", "zqcommit")
}

// runs are GitHub Actions' in both.
func (l *lab) runs() {
	for _, r := range []string{front, vault} {
		w := word(r)
		if got := l.send(http.MethodPost, "/__control/runners", "", fmt.Sprintf(`{"labels":["repo=%s"],"run_for":1,"outcome":{"conclusion":"success","log":"%s\n","artifacts":[{"name":%q,"files":{"a":%[3]q}}]}}`, r, w("log"), w("artifact"))); got.status >= http.StatusBadRequest {
			l.t.Fatalf("a runner: %d %s", got.status, got.body)
		}
		l.commit(r, "ci", ".github/workflows/"+w("workflow")+".yml",
			fmt.Sprintf("name: %s\non: push\nconcurrency: %s\njobs:\n  %s:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo\n", w("workflow"), w("group"), w("job")), w("commit"))
	}
}

// releases are one published in each, of the annotated tag that is there, and a draft.
func (l *lab) releases() {
	for _, r := range []string{front, vault} {
		w := word(r)
		made := l.act(http.MethodPost, "/repos/"+r+"/releases", fmt.Sprintf(`{"tag_name":"v1","name":%q,"body":%q}`, w("release"), w("release")))
		draft := l.act(http.MethodPost, "/repos/"+r+"/releases", fmt.Sprintf(`{"tag_name":"v2","name":%q,"draft":true}`, "zqrelease"))
		// Each has an asset: "a", by a name that says whose it is.
		for _, a := range [][2]string{{at(made, "id"), w("asset")}, {at(draft, "id"), "zqasset-draft"}} {
			l.tell("owen", prdomain.ReleaseAssetUploaded{Repo: r, Release: RAW(a[0]), Name: a[1], Label: new(a[1]), ContentType: "text/plain", File: blob.NewRef([]byte("a"))})
		}
	}
	l.value("tag", "v1", "v2")
}

// notStarted is a pull request in annex whose workflow the twin can't start, which it says
// beside GitHub's answers (docs/checks.md#a-check-that-is-missing).
func (l *lab) notStarted() {
	l.commit(annex, "deploy", ".github/workflows/zqworkflow.yml",
		"name: zqworkflow\non: pull_request\njobs:\n  zqjob:\n    runs-on: {group: g}\n    steps:\n      - run: echo\n", "zqcommit")
	l.act(http.MethodPost, "/repos/"+annex+"/pulls", `{"title":"zqpulltitle","body":"zqpullbody Closes acme/front#1","head":"deploy","base":"main"}`)
	if r := l.send(http.MethodGet, "/__control/actions", "", ""); !strings.Contains(r.body, "zqworkflow") {
		l.t.Fatalf("it is started: %s", r.body)
	}
}

// links join the two: what is in front to what is in vault, each way, and by every means.
func (l *lab) links() {
	sub := func(parent, n, child, m string) {
		l.act(http.MethodPost, "/repos/"+parent+"/issues/"+n+"/sub_issues", fmt.Sprintf(`{"sub_issue_id":%s}`, l.idOf(child, m)))
	}
	blocks := func(blocked, n, blocker, m string) {
		l.act(http.MethodPost, "/repos/"+blocked+"/issues/"+n+"/dependencies/blocked_by", fmt.Sprintf(`{"issue_id":%s}`, l.idOf(blocker, m)))
	}
	sub(front, "1", front, "2")
	sub(front, "1", vault, "1")
	sub(front, "1", vault, "3")
	sub(vault, "2", front, "3")
	sub(front, "4", vault, "4")
	l.act(http.MethodDelete, "/repos/"+front+"/issues/4/sub_issue", fmt.Sprintf(`{"sub_issue_id":%s}`, l.idOf(vault, "4")))
	sub(vault, "5", front, "5")
	l.act(http.MethodDelete, "/repos/"+vault+"/issues/5/sub_issue", fmt.Sprintf(`{"sub_issue_id":%s}`, l.idOf(front, "5")))
	blocks(front, "1", vault, "5")
	blocks(vault, "6", front, "1")
	blocks(front, "1", front, "6")
	blocks(front, "7", vault, "7")
	l.act(http.MethodDelete, "/repos/"+front+"/issues/7/dependencies/blocked_by/"+l.idOf(vault, "7"), "")
	blocks(vault, "7", front, "7")
	l.act(http.MethodDelete, "/repos/"+vault+"/issues/7/dependencies/blocked_by/"+l.idOf(front, "7"), "")

	// A pull request in each that closes an issue of the other, and speaks of it.
	closes := func(repo, branch, other string) {
		n := l.pull(repo, "main", branch, "")
		l.act(http.MethodPatch, "/repos/"+repo+"/pulls/"+n, fmt.Sprintf(`{"body":"%s Closes %s#1. Closes #8"}`, word(repo)("pullbody"), other))
	}
	closes(front, "closes", vault)
	closes(vault, "closes", front)
	l.comment(front, "1", "See acme/vault#1, https://github.com/acme/vault/pull/11")
	l.comment(vault, "1", "zqissuecomment: see acme/front#1")

	// The original of a duplicate, and an issue of its own, move into the private one; and
	// a private one that was linked to another comes out.
	l.tell("owen", prdomain.IssueClosed{Repo: "acme/front", Number: 9, Reason: prdomain.Duplicate, DuplicateOf: 10})
	l.tell("owen", prdomain.IssueTransferred{Repo: "acme/front", Number: 10, To: "acme/annex"})
	l.act(http.MethodPatch, "/repos/"+annex+"/issues/11", `{"title":"zqissuetitle moved","body":"zqissuebody"}`)
}

// numbers reads, as their owner, the IDs of what there is, private or not.
func (l *lab) numbers() {
	l.tokens()
	for _, r := range []string{front, vault} {
		repo := "/repos/" + r
		l.note(repo+"/issues/comments", "", "comment_id", "id")
		l.note(repo+"/pulls/comments", "", "comment_id", "id")
		l.note(repo+"/issues/events?per_page=100", "", "event_id", "id")
		l.note(repo+"/commits", "", "sha", "sha")
		l.note(repo+"/branches", "", "branch", "name")
		l.note(repo+"/actions/artifacts", "artifacts", "artifact_id", "id")
		for _, rel := range l.note(repo+"/releases", "", "release_id", "id") {
			l.note(repo+"/releases/"+at(rel, "id")+"/assets", "", "asset_id", "id")
		}
		l.note(repo+"/actions/workflows", "workflows", "workflow_id", "id")
		l.note(repo+"/rulesets", "", "ruleset_id", "id")
		for _, e := range l.note(repo+"/environments", "environments", "environment_name", "name") {
			l.note(repo+"/environments/"+at(e, "name")+"/deployment-branch-policies", "branch_policies", "branch_policy_id", "id")
		}
		for _, d := range l.note(repo+"/deployments", "", "deployment_id", "id") {
			l.note(repo+"/deployments/"+at(d, "id")+"/statuses", "", "status_id", "id")
		}
		l.note(repo+"/issues?state=all", "", "issue_number", "number")
		for _, run := range l.note(repo+"/actions/runs", "workflow_runs", "run_id", "id") {
			for _, job := range l.note(repo+"/actions/runs/"+at(run, "id")+"/jobs", "jobs", "job_id", "id") {
				l.value("check_run_id", at(job, "id"))
			}
		}
		for _, p := range l.note(repo+"/pulls?state=all", "", "pull_number", "number") {
			l.pullNumbers(repo, p)
		}
	}
	l.value("commitish", append([]string{"main", "topic", "v1"}, l.values["sha"]...)...)
	l.value("git-ref", "heads/main", "heads/topic", "heads/ci", "tags/v1", "heads/closes")
	l.value("basehead", "main...topic", "main...closes", "topic...ci")
	l.value("concurrency_group_name", "opengroup", "zqgroup")
	l.value("archive_format", "zip")
	l.value("dir", ".")
	l.value("attempt_number", "1")
	l.value("step_number", "1")
	for _, r := range l.values["owner/repo"] {
		l.value("repository_id", at(l.act(http.MethodGet, "/repos/"+r, ""), "id"))
	}
	for _, u := range []string{"owen", "bob"} {
		l.value("account_id", at(l.act(http.MethodGet, "/users/"+u, ""), "id"))
	}
}

// note notes a member of each item of a list, which can't be empty, as a parameter's.
func (l *lab) note(path, list, name, member string) []any {
	l.t.Helper()
	var in []string
	if list != "" {
		in = []string{list}
	}
	found := items(l.act(http.MethodGet, path, ""), in...)
	if len(found) == 0 {
		l.t.Errorf("the world has nothing at %s", path)
	}
	for _, i := range found {
		l.value(name, at(i, member))
	}
	return found
}

// pullNumbers are the IDs of what a pull request has.
func (l *lab) pullNumbers(repo string, p any) {
	head := at(p, "head", "sha")
	l.value("sha", head)
	path := repo + "/pulls/" + at(p, "number")
	for _, rv := range items(l.act(http.MethodGet, path+"/reviews", "")) {
		l.value("review_id", at(rv, "id"))
	}
	for _, f := range l.note(path+"/files", "", "sha", "sha") {
		l.value("path", at(f, "filename"))
	}
	for _, s := range items(l.act(http.MethodGet, repo+"/commits/"+head+"/check-suites", ""), "check_suites") {
		l.value("check_suite_id", at(s, "id"))
		for _, c := range items(l.act(http.MethodGet, repo+"/check-suites/"+at(s, "id")+"/check-runs", ""), "check_runs") {
			l.value("check_run_id", at(c, "id"))
		}
	}
}
