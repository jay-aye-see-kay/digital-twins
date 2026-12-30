package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const noCommit = "0000000000000000000000000000000000000000"

// pushHooks is acme/ledger with the reviewer App on every repository of acme and
// told of pushes and statuses too, and alice's clone of it.
type pushHooks struct {
	*pullHooks
	dir string
}

func newPushHooks(t *testing.T, hookURL string) *pushHooks {
	t.Helper()
	gittest.Require(t)
	h := &pushHooks{pullHooks: newPullHooks(t, hookURL, WithGitDir(t.TempDir())), dir: t.TempDir()}
	permissions := world.ReviewerPermissions()
	permissions["statuses"] = "write"
	h.f.tell(eventlog.By("owen", orgdomain.AppPermissionsChanged{App: "reviewer", Permissions: permissions}))
	h.f.tell(eventlog.By("owen", orgdomain.AppInstallationChanged{App: "reviewer", Org: "acme", Selection: "all", Permissions: permissions}))
	h.f.tell(eventlog.By("owen", orgdomain.AppWebhookChanged{App: "reviewer", Events: orgdomain.SubscribableEvents(permissions)}))
	h.token = issuerOn(t, h.f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token
	h.git("clone", "--quiet", h.remote(world.Token(world.Alice)), ".")
	return h
}

func (h *pushHooks) remote(token string) string {
	return strings.Replace(h.f.srv.URL, "://", "://x-access-token:"+token+"@", 1) + "/" + world.RepoLedger + ".git"
}

func (h *pushHooks) git(args ...string) string { h.t.Helper(); return runGit(h.t, h.dir, args...) }

// commit makes a commit of files, "-name" for one that goes, by an account's
// email or by one that is nobody's.
func (h *pushHooks) commit(email string, files ...string) {
	h.t.Helper()
	for _, file := range files {
		if gone, ok := strings.CutPrefix(file, "-"); ok {
			h.git("rm", "--quiet", gone)
			continue
		}
		path := filepath.Join(h.dir, file)
		was, err := os.ReadFile(path) //nolint:gosec // the test's own file
		if err != nil && !os.IsNotExist(err) {
			h.t.Fatal(err)
		}
		if err := os.WriteFile(path, append(was, file+"\n"...), 0o600); err != nil { //nolint:gosec // the test's own file
			h.t.Fatal(err)
		}
		h.git("add", file)
	}
	h.git("-c", "user.name=Alice", "-c", "user.email="+email, "commit", "--quiet", "-m", "Change "+strings.Join(files, ", "))
}

// owed runs a step and is every delivery it owes, whatever the event.
func (h *pushHooks) owed(step func()) []deliveryJSON {
	h.t.Helper()
	seq := h.f.twin.Status().Seq
	step()
	return owedAfter(h.t, h.f, seq)
}

// watch adds the events a step's names are of to the set: a name starts with
// its event.
func watch(set map[string]bool, names []string) {
	for _, name := range names {
		event, _, _ := strings.Cut(strings.ReplaceAll(name, ":", " "), " ")
		set[event] = true
	}
}

// ofEvents are the deliveries of the events in the set, in order. A table of
// steps checks every delivery of the events it names, and leaves another
// family's, which the same causes may come to make, to that family's tests.
func ofEvents(ds []deliveryJSON, set map[string]bool) []deliveryJSON {
	out := make([]deliveryJSON, 0, len(ds))
	for _, d := range ds {
		if set[d.Event] {
			out = append(out, d)
		}
	}
	return out
}

// eventSet is the set of the events named, for ofEvents.
func eventSet(events ...string) map[string]bool {
	set := make(map[string]bool, len(events))
	for _, event := range events {
		set[event] = true
	}
	return set
}

// listedEvents is the set of the events in a JSON list, as a subscription
// writes them.
func listedEvents(t *testing.T, list string) map[string]bool {
	t.Helper()
	var events []string
	if err := json.Unmarshal([]byte(list), &events); err != nil {
		t.Fatalf("%s: %v", list, err)
	}
	return eventSet(events...)
}

// pushNames are deliveries as "event action", a push as "push ref" with what
// it says it did, and a withheld one with the open question it names.
func pushNames(t *testing.T, ds []deliveryJSON) []string {
	t.Helper()
	out := make([]string, 0, len(ds))
	for _, d := range ds {
		name := strings.TrimSpace(d.Event + " " + d.Action)
		if d.State == "withheld" {
			_, question, _ := strings.Cut(d.Reason, "(open question ")
			out = append(out, name+" "+strings.TrimSuffix(question, ")"))
			continue
		}
		body := decodeBody(t, d)
		switch d.Event {
		case "push":
			name += " " + fmt.Sprint(body["ref"])
			parts := []string{name}
			for _, did := range []string{"created", "deleted", "forced"} {
				if body[did] == true {
					parts = append(parts, did)
				}
			}
			name = strings.Join(parts, " ")
		case "create", "delete":
			name += fmt.Sprintf(" %v %v", body["ref_type"], body["ref"])
		case "status":
			name += fmt.Sprintf(" %v by %v", body["state"], asObject(body["sender"])["login"])
		}
		out = append(out, name)
	}
	return out
}

func list(v any) []map[string]any {
	items, _ := v.([]any)
	out := make([]map[string]any, len(items))
	for i, item := range items {
		out[i] = asObject(item)
	}
	return out
}

// distincts is the distinct of each commit of a push, in order: + for true, -
// for false and ? for none.
func distincts(body map[string]any) string {
	marks := map[any]string{true: "+", false: "-", nil: "?"}
	commits := list(body["commits"])
	out := make([]string, len(commits))
	for i, c := range commits {
		out[i] = marks[c["distinct"]]
	}
	return strings.Join(out, "")
}

func column(items []map[string]any, key string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, fmt.Sprint(item[key]))
	}
	return out
}

func stringsOf(v any) []string {
	items, _ := v.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, fmt.Sprint(item))
	}
	return out
}

// as reads as the installation.
func (h *pushHooks) as(path string) map[string]any {
	h.t.Helper()
	var out map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, path, h.token, ""), http.StatusOK, &out)
	return out
}

// samePush checks a push's commits and their files against REST's compare and
// against the clone, which fetches.
func (h *pushHooks) samePush(d deliveryJSON) {
	h.t.Helper()
	body := decodeBody(h.t, d)
	name := pushNames(h.t, []deliveryJSON{d})[0]
	commits, before, after := list(body["commits"]), fmt.Sprint(body["before"]), fmt.Sprint(body["after"])
	page := "https://github.com/" + world.RepoLedger
	switch {
	case after == noCommit:
		if len(commits) != 0 || body["head_commit"] != nil || body["compare"] != page+"/compare/"+before[:12]+"...000000000000" {
			h.t.Errorf("%s: %v %v %v", name, commits, body["head_commit"], body["compare"])
		}
		return
	case before == noCommit: // from the default branch
		if ref := strings.SplitN(fmt.Sprint(body["ref"]), "/", 3)[2]; body["compare"] != page+"/compare/"+ref {
			h.t.Errorf("%s: compare %v", name, body["compare"])
		}
		before = h.tip("main")
	case body["compare"] != page+"/compare/"+before[:12]+"..."+after[:12]:
		h.t.Errorf("%s: compare %v", name, body["compare"])
	}
	h.git("fetch", "--quiet", "--force", "--tags", "origin", "+refs/heads/*:refs/remotes/origin/*")
	compared := list(h.as(ledgerAPI + "/compare/" + before + "..." + after)["commits"])
	cloned := strings.Fields(h.git("rev-list", "--reverse", "--topo-order", before+".."+after))
	if got := column(commits, "id"); !slices.Equal(got, column(compared, "sha")) || !slices.Equal(got, cloned) {
		h.t.Errorf("%s: commits %q, REST's %q, the clone's %q", name, got, column(compared, "sha"), cloned)
	}
	head := asObject(body["head_commit"])
	if head["id"] != after || len(commits) > 0 && !reflect.DeepEqual(head, commits[len(commits)-1]) {
		h.t.Errorf("%s: head_commit %v", name, head)
	}
	for _, c := range append(commits, head) {
		h.sameCommit(name, c)
	}
}

// sameCommit checks one commit of a push against REST's and the clone's.
func (h *pushHooks) sameCommit(name string, c map[string]any) {
	h.t.Helper()
	sha := fmt.Sprint(c["id"])
	r := h.as(ledgerAPI + "/commits/" + sha)
	inner := asObject(r["commit"])
	for _, who := range []string{"author", "committer"} {
		want := map[string]any{"name": asObject(inner[who])["name"], "email": asObject(inner[who])["email"]}
		if account := asObject(r[who]); account != nil {
			want["username"] = account["login"]
		}
		if !reflect.DeepEqual(asObject(c[who]), want) {
			h.t.Errorf("%s: %s of %s is %v, and REST's %v", name, who, sha, c[who], want)
		}
	}
	if c["tree_id"] != asObject(inner["tree"])["sha"] || c["message"] != inner["message"] || c["timestamp"] != asObject(inner["committer"])["date"] || c["url"] != r["html_url"] {
		h.t.Errorf("%s: %v, and REST's %v", name, c, r)
	}
	rest, clone := map[string][]string{"added": {}, "removed": {}, "modified": {}}, map[string][]string{"added": {}, "removed": {}, "modified": {}}
	for _, f := range list(r["files"]) {
		file, status := fmt.Sprint(f["filename"]), fmt.Sprint(f["status"])
		if status == "renamed" {
			rest["removed"] = append(rest["removed"], fmt.Sprint(f["previous_filename"]))
			status = "added"
		}
		rest[status] = append(rest[status], file)
	}
	for line := range strings.Lines(h.git("diff", "--name-status", "--no-renames", sha+"^", sha)) {
		status, file, _ := strings.Cut(strings.TrimSpace(line), "\t")
		key := map[string]string{"A": "added", "D": "removed", "M": "modified"}[status]
		clone[key] = append(clone[key], file)
	}
	for key := range rest {
		if got := stringsOf(c[key]); !slices.Equal(got, slices.Sorted(slices.Values(rest[key]))) || !slices.Equal(got, clone[key]) {
			h.t.Errorf("%s: %s %s %q, REST's %q, the clone's %q", name, sha, key, got, rest[key], clone[key])
		}
	}
}

// TestPushWebhooks is a repository's branches and tags as an App is told of
// them moving: by git push, over REST and GraphQL, and as a pull request is
// merged, with the other events of the same causes, in order; then a status by
// the App and one by a person. The commits and files of each push are what
// REST's compare and a clone have. Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#push
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#status
func TestPushWebhooks(t *testing.T) { //nolint:funlen // one life, step by step
	t.Parallel()
	app := newHookApp(t)
	h := newPushHooks(t, app.srv.URL)
	const alice, nobody = "4+alice@users.noreply.github.com", "someone@example.com"
	const suite = "check_suite requested"
	var all []deliveryJSON
	steps := []struct {
		name     string
		do       func()
		want     []string
		distinct string // as distincts has them
	}{
		{"a branch of two commits", func() {
			h.git("checkout", "--quiet", "-b", "fees/flat")
			h.commit(alice, "fees.go", "rates.go")
			h.commit(nobody, "-rates.go", "fees.go", "table.go")
			h.git("push", "--quiet", "origin", "fees/flat")
		}, []string{"push refs/heads/fees/flat created", suite, "create branch fees/flat"}, "++"},
		{"its pull request", func() {
			h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Fees","head":"fees/flat","base":"main"}`)
		}, []string{"pull_request opened"}, ""},
		{"a push to it", func() { h.commit(alice, "min.go"); h.git("push", "--quiet", "origin", "fees/flat") },
			[]string{"push refs/heads/fees/flat", "pull_request synchronize", suite}, "+"},
		{"a file renamed, forced", func() {
			h.git("reset", "--quiet", "--hard", "HEAD~1")
			h.git("mv", "fees.go", "charges.go")
			h.commit(alice, "max.go")
			h.git("push", "--quiet", "--force", "origin", "fees/flat")
		}, []string{"push refs/heads/fees/flat forced", "pull_request synchronize", suite}, "+"},
		{"back one commit", func() {
			h.git("push", "--quiet", "--force", "origin", "HEAD~1:fees/flat")
		}, []string{"push refs/heads/fees/flat forced", "pull_request synchronize"}, ""},
		{"and on again", func() { h.git("push", "--quiet", "origin", "fees/flat") },
			[]string{"push refs/heads/fees/flat", "pull_request synchronize"}, "?"}, // W56
		{"a file written to the base", func() { h.put(world.Bob, "main", "c.go") }, []string{"push refs/heads/main", suite}, "+"},
		{"a commit by GraphQL", func() {
			h.mutate(fmt.Sprintf(`createCommitOnBranch(input: {branch: {repositoryNameWithOwner: "acme/ledger", branchName: "fees/flat"}, expectedHeadOid: %q, message: {headline: "Add b"}, fileChanges: {additions: [{path: "b.go", contents: "Yg=="}]}})`, h.tip("fees/flat")))
		}, []string{"push refs/heads/fees/flat", "pull_request synchronize", suite}, "+"},
		{"the merge", func() { h.rest(world.Bob, http.MethodPut, ledgerAPI+"/pulls/2/merge", "") },
			[]string{"push refs/heads/main", "pull_request closed", suite}, "----+"},
		{"a tag", func() {
			h.git("fetch", "--quiet", "origin")
			h.git("tag", "v1", "origin/main")
			h.git("push", "--quiet", "origin", "v1")
		}, []string{"push refs/tags/v1 created", "create tag v1"}, ""},
		{"the tag moved", func() {
			h.git("tag", "--force", "v1", "origin/main~1")
			h.git("push", "--quiet", "--force", "origin", "v1")
		}, []string{"push refs/tags/v1 forced"}, ""},
		{"the tag deleted", func() { h.git("push", "--quiet", "origin", "--delete", "v1") }, []string{"push refs/tags/v1 deleted", "delete tag v1"}, ""},
		{"a branch over the refs API", func() { h.branch("spare", "main") }, []string{"push refs/heads/spare created", "create branch spare"}, ""},
		{"a commit made object by object", func() {
			main := h.tip("main")
			tree := h.rest(world.Alice, http.MethodPost, ledgerAPI+"/git/trees", fmt.Sprintf(`{"base_tree":%q,"tree":[{"path":"api.go","mode":"100644","type":"blob","content":"api\n"}]}`, main))["sha"]
			commit := h.rest(world.Alice, http.MethodPost, ledgerAPI+"/git/commits", fmt.Sprintf(`{"message":"Over the API","tree":%q,"parents":[%q]}`, tree, main))["sha"]
			h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/git/refs/heads/spare", fmt.Sprintf(`{"sha":%q}`, commit))
		}, []string{"push refs/heads/spare", "check_suite requested W36"}, "+"},
		{"a branch deleted by git", func() { h.git("push", "--quiet", "origin", "--delete", "spare") }, []string{"push refs/heads/spare deleted", "delete branch spare"}, ""},
		{"a merged one, over REST", func() { h.rest(world.Alice, http.MethodDelete, ledgerAPI+"/git/refs/heads/fees/flat", "") },
			[]string{"push refs/heads/fees/flat deleted", "delete branch fees/flat"}, ""},
		{"the App's own push", func() {
			h.git("checkout", "--quiet", "-B", "fix", "origin/main")
			h.commit(nobody, "fix.go")
			h.git("push", "--quiet", h.remote(h.token), "fix")
		}, []string{"push refs/heads/fix created", suite, "create branch fix"}, "+"},
		{"a refused one", func() {
			refusedPush(t, h.dir, nil, "origin", "origin/main~2:main") // not a fast-forward
		}, nil, ""},
		{"statuses", func() {
			post := func(token, body string) {
				t.Helper()
				if r := h.f.do(http.MethodPost, ledgerAPI+"/statuses/"+h.tip("main"), token, body); r.status != http.StatusCreated {
					t.Fatalf("status: %d %s", r.status, r.body)
				}
			}
			post(h.token, `{"state":"pending"}`)
			post(world.Token(world.Bob), `{"state":"failure","context":"ci/build","description":"2 of 9 failed","target_url":"https://ci.acme.test/7"}`)
		}, []string{"status pending by reviewer[bot]", "status failure by bob"}, ""},
	}
	watched := map[string]bool{}
	for _, step := range steps {
		watch(watched, step.want)
	}
	for _, step := range steps {
		got := ofEvents(h.owed(step.do), watched)
		if !slices.Equal(pushNames(t, got), step.want) {
			t.Fatalf("%s: owed %q\nwant %q", step.name, pushNames(t, got), step.want)
		}
		for _, d := range got {
			switch {
			case d.State == "withheld":
				continue
			case d.Event == "push":
				h.samePush(d)
				if distinct := distincts(decodeBody(t, d)); distinct != step.distinct {
					t.Errorf("%s: distinct %q, want %q", step.name, distinct, step.distinct)
				}
			case d.Event == "status":
				h.sameStatus(d)
			}
			all = append(all, d)
		}
	}
	h.checkPushMembers(all)

	app.received()
	out := deliver(t, h.f, "")
	want := make([]string, 0, len(all))
	for _, d := range all {
		want = append(want, strings.TrimSpace(d.Event+" "+d.Action))
	}
	sent := slices.DeleteFunc(app.received(), func(name string) bool {
		event, _, _ := strings.Cut(name, " ")
		return !watched[event]
	})
	if !out.Settled || len(sent) < len(want) || !slices.Equal(sent[len(sent)-len(want):], want) {
		t.Errorf("the App got %q, want at the end %q (settled %v)", sent, want, out.Settled)
	}
}

// sameStatus checks a status against REST's, and its commit and branches.
func (h *pushHooks) sameStatus(d deliveryJSON) {
	h.t.Helper()
	body := decodeBody(h.t, d)
	sha := fmt.Sprint(body["sha"])
	var statuses []map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, ledgerAPI+"/commits/"+sha+"/statuses", h.token, ""), http.StatusOK, &statuses)
	i := slices.IndexFunc(statuses, func(s map[string]any) bool { return s["id"] == body["id"] })
	if i < 0 {
		h.t.Fatalf("no status %v", body["id"])
	}
	for _, k := range []string{"state", "context", "description", "target_url", "avatar_url"} {
		if body[k] != statuses[i][k] {
			h.t.Errorf("status %s is %v, and REST's %v", k, body[k], statuses[i][k])
		}
	}
	at, err := time.Parse("2006-01-02T15:04:05+00:00", fmt.Sprint(body["created_at"]))
	if err != nil || at.Format(time.RFC3339) != statuses[i]["created_at"] || body["updated_at"] != body["created_at"] {
		h.t.Errorf("status created_at %v, and REST's %v (%v)", body["created_at"], statuses[i]["created_at"], err)
	}
	commit := h.as(ledgerAPI + "/commits/" + sha)
	delete(commit, "stats")
	delete(commit, "files")
	if !reflect.DeepEqual(body["commit"], any(commit)) || body["name"] != world.RepoLedger {
		h.t.Errorf("status of %v on commit %v, and REST's %v", body["name"], body["commit"], commit)
	}
	var branches []map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, ledgerAPI+"/branches", h.token, ""), http.StatusOK, &branches)
	for _, b := range list(body["branches"]) {
		if !slices.ContainsFunc(branches, func(r map[string]any) bool { return reflect.DeepEqual(r, b) }) {
			h.t.Errorf("status branch %v isn't among REST's %v", b, branches)
		}
	}
	if got := column(list(body["branches"]), "name"); !slices.Equal(got, []string{"main", "fix"}) {
		h.t.Errorf("status branches %q", got)
	}
}

// checkPushMembers checks who pushed, and the repository in the shape a push has.
func (h *pushHooks) checkPushMembers(all []deliveryJSON) {
	h.t.Helper()
	pushers := map[string]int{}
	for _, d := range all {
		if d.Event != "push" {
			continue
		}
		body := decodeBody(h.t, d)
		login := fmt.Sprint(asObject(body["sender"])["login"])
		pushers[login]++
		if !reflect.DeepEqual(asObject(body["pusher"]), map[string]any{"name": login}) {
			h.t.Errorf("pusher %v, sender %s", body["pusher"], login)
		}
		if _, ok := body["base_ref"]; ok {
			h.t.Error("a push has a base_ref") // W50
		}
	}
	if want := map[string]int{"alice": 13, "bob": 2, "reviewer[bot]": 1}; !reflect.DeepEqual(pushers, want) {
		h.t.Errorf("pushers %v, want %v", pushers, want)
	}
	last := all[slices.IndexFunc(all, func(d deliveryJSON) bool {
		return d.Event == "push" && asObject(decodeBody(h.t, d)["sender"])["login"] == "reviewer[bot]"
	})]
	got, rest := asObject(decodeBody(h.t, last)["repository"]), h.as(ledgerAPI)
	unix := func(v any) any {
		at, err := time.Parse(time.RFC3339, fmt.Sprint(v))
		if err != nil {
			h.t.Fatal(err)
		}
		return float64(at.Unix())
	}
	owner := asObject(rest["owner"])
	owner["name"] = world.Org
	want := map[string]any{
		"url": rest["html_url"], "created_at": unix(rest["created_at"]), "pushed_at": unix(rest["pushed_at"]), "owner": owner,
		"stargazers": rest["stargazers_count"], "master_branch": "main", "organization": world.Org,
	}
	for k, v := range got {
		w, special := want[k]
		if !special {
			w = rest[k]
		}
		if !reflect.DeepEqual(v, w) {
			h.t.Errorf("a push's repository.%s is %v, want %v", k, v, w)
		}
		delete(want, k)
	}
	if len(want) > 0 {
		h.t.Errorf("a push's repository lacks %v", want)
	}
}

// TestPushWebhooksAtTheEdges: a push of every shape the documents settle in part,
// or not at all, told the twin, and over GraphQL and git. What isn't settled is owed
// by name; a push over GitHub's caps owes nothing. Offline and believed, not a
// recording: https://docs.github.com/en/webhooks/webhook-events-and-payloads#push
func TestPushWebhooksAtTheEdges(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	h := newPushHooks(t, world.ReviewerHookURL)
	event := func(p eventlog.Payload) func() {
		return func() {
			h.f.do(http.MethodPost, "/__control/clock", "", `{"advance":"5s"}`) // a new repository is set up by then
			h.f.tell(eventlog.By("owen", p))
		}
	}
	const files = `"commits":[{"message":"One","files":[{"path":"a.txt","content":"a"}]},{"message":"Two","files":[{"path":"b.txt","content":"b"}]}]`
	orphan := func(branch string, commits int) func() {
		return func() {
			h.git("checkout", "--quiet", "--orphan", branch)
			for i := range commits {
				h.commit("alice@acme.test", fmt.Sprintf("%s-%d.txt", branch, i))
			}
			h.git("push", "--quiet", "origin", branch)
			h.git("checkout", "--quiet", "--force", "main")
		}
	}
	tag := func(name, target string) string {
		return fmt.Sprintf(`{name: "refs/tags/%s", afterOid: %q}`, name, target)
	}
	const suite, newRepo, labels, moved = "check_suite requested", "installation_repositories W19", "label created W86", "moved" // from one commit to another
	const repo, firsts, four = "repository created", "create W111", "create W112"
	steps := []struct {
		name string
		do   func()
		want []string
		// compare is the last push's, after the repository's URL, and distinct
		// its commits', as distincts has them.
		compare, distinct string
	}{
		{"a repository without a commit", event(orgdomain.RepoCreated{Owner: "acme", Name: "bare", Visibility: orgdomain.Private}), []string{newRepo, labels, repo}, "", ""},
		{"its first push", event(prdomain.CommitsPushed{Repo: "acme/bare", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "One", Files: []prdomain.File{{Path: "a.txt", Content: "a"}}}, {Message: "Two", Files: []prdomain.File{{Path: "b.txt", Content: "b"}}}}}), []string{"push refs/heads/main created", suite, "create branch main"}, "<nil>", "++"},
		{"a repository with one", event(orgdomain.RepoCreated{Owner: "acme", Name: "ready", Visibility: orgdomain.Private, AutoInit: true}), []string{newRepo, "push W55", labels, repo, firsts}, "", ""},
		{"a template", func() {
			event(orgdomain.RepoSettingsChanged{Repo: "acme/bare", IsTemplate: new(true)})()
		}, nil, "", ""},
		{"a repository made from it", event(orgdomain.RepoGenerated{Template: "acme/bare", Owner: "acme", Name: "made", Visibility: orgdomain.Private}),
			[]string{newRepo, "push refs/heads/main created", labels, repo, firsts}, "/commit/", "+"},
		{"another branch in it", event(prdomain.CommitsPushed{Repo: "acme/bare", Branch: "next", From: "main", Commits: []prdomain.PushedCommit{{Message: "Next", Files: []prdomain.File{{Path: "n.txt", Content: "n"}}}}}),
			[]string{"push refs/heads/next created", suite, "create branch next"}, "/compare/next", "+"},
		{"every branch from it", event(orgdomain.RepoGenerated{Template: "acme/bare", Owner: "acme", Name: "whole", Visibility: orgdomain.Private, IncludeAllBranches: true}),
			[]string{newRepo, "push refs/heads/main created", "push W55", labels, repo, firsts}, "/commit/", "+"},
		{"a branch renamed", event(prdomain.BranchRenamed{Repo: "acme/bare", Branch: "next", NewName: "later"}), []string{"push W54", "create W110", "delete W110"}, "", ""},
		{"a branch from another branch", func() {
			h.branch("stacked", "skip-voided")
		}, []string{"push W51", "create branch stacked"}, "", ""},
		{"a branch of its own", orphan("pages", 1), []string{"push refs/heads/pages created", suite, "create branch pages"}, "/commit/", "+"},
		{"one of two commits", orphan("site", 2), []string{"push refs/heads/site created", suite, "create branch site"}, "<nil>", "++"},
		{"no history in common", func() { h.git("push", "--quiet", "--force", "origin", "site:pages") }, []string{"push W60"}, "", ""},
		{"an annotated tag", func() {
			h.git("-c", "user.name=Alice", "-c", "user.email=alice@acme.test", "tag", "-a", "-m", "One", "v1")
			h.git("push", "--quiet", "origin", "v1")
		}, []string{"push W52", "create tag v1"}, "", ""},
		{"and deleted", func() { h.git("push", "--quiet", "origin", "--delete", "v1") }, []string{"push W52", "delete tag v1"}, "", ""},
		{"a note", func() { h.git("push", "--quiet", "origin", "HEAD:refs/notes/n") }, []string{"push W53"}, "", ""},
		{"a branch and three tags", func() {
			h.git("checkout", "--quiet", "-b", "together")
			h.commit("alice@acme.test", "together.txt")
			for _, name := range []string{"a", "b", "c"} {
				h.git("tag", name, "main")
			}
			h.git("push", "--quiet", "origin", "together", "a", "b", "c")
		}, []string{
			"push refs/heads/together created", suite, "create branch together",
			"push refs/tags/a created", "create tag a", "push refs/tags/b created", "create tag b", "push refs/tags/c created", "create tag c",
		}, "/compare/c", ""},
		{"and four", func() {
			h.git("branch", "alone", "main")
			h.git("push", "--quiet", "origin", "alone", "a:refs/tags/d", "a:refs/tags/e", "a:refs/tags/f", "a:refs/tags/g")
		}, []string{"push refs/heads/alone created", suite, "create branch alone"}, "/compare/alone", ""},
		{"two branches with one commit", func() {
			h.commit("alice@acme.test", "twice.txt")
			h.git("push", "--quiet", "origin", "together", "together:alone")
		}, []string{"push refs/heads/alone", suite, "push refs/heads/together"}, moved, "?"},
		{"deleted, four at once", func() {
			h.git("push", "--quiet", "origin", "--delete", "d", "e", "f", "g")
		}, nil, "", ""},
		{"four by GraphQL", func() {
			main := h.tip("main")
			h.mutate(fmt.Sprintf(`updateRefs(input: {repositoryId: %q, refUpdates: [%s, %s, %s, %s]})`, h.as(ledgerAPI)["node_id"], tag("h", main), tag("i", main), tag("j", main), tag("k", main)))
		}, []string{"push W58", four, "push W58", four, "push W58", four, "push W58", four}, "", ""},
		{"among 5000 branches", event(prdomain.RefCreated{Repo: "acme/ledger", Ref: "refs/heads/most", SHA: h.tip("main"), Together: &prdomain.RefsTogether{Branches: 5000}}),
			[]string{"push refs/heads/most created", "create branch most"}, "/compare/most", ""},
		{"among 5001", event(prdomain.RefCreated{Repo: "acme/ledger", Ref: "refs/heads/more", SHA: h.tip("main"), Together: &prdomain.RefsTogether{Branches: 5001}}), []string{four}, "", ""},
	}
	watched := map[string]bool{}
	for _, step := range steps {
		watch(watched, step.want)
	}
	for _, step := range steps {
		got := ofEvents(h.owed(step.do), watched)
		if !slices.Equal(pushNames(t, got), step.want) {
			t.Fatalf("%s: owed %q\nwant %q", step.name, pushNames(t, got), step.want)
		}
		if step.compare == "" {
			continue
		}
		var body map[string]any
		for _, d := range got {
			if d.Event == "push" && d.State != "withheld" {
				body = decodeBody(t, d)
			}
		}
		compare := strings.TrimPrefix(fmt.Sprint(body["compare"]), fmt.Sprint(asObject(body["repository"])["html_url"]))
		switch before, after := fmt.Sprint(body["before"]), fmt.Sprint(body["after"]); step.compare {
		case "/commit/":
			step.compare += after
		case moved:
			step.compare = "/compare/" + before[:12] + "..." + after[:12]
		}
		if distinct := distincts(body); compare != step.compare || distinct != step.distinct {
			t.Errorf("%s: compare %q, distinct %q, want %q, %q", step.name, compare, distinct, step.compare, step.distinct)
		}
	}
	h.f.refuses(eventlog.By("owen", prdomain.RefCreated{Repo: "acme/ledger", Ref: "refs/tags/z", SHA: h.tip("main"), Together: &prdomain.RefsTogether{Branches: 2}}), "isn't among")
}

// TestStatusWebhookBranches: a status names ten of the branches that have its
// commit at most, the default one first, and none for a commit no branch has.
// Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#status
func TestStatusWebhookBranches(t *testing.T) {
	t.Parallel()
	h := newPushHooks(t, world.ReviewerHookURL)
	main := h.tip("main")
	want := append(make([]string, 0, 12), "main")
	for i := range 11 {
		h.branch(fmt.Sprintf("b%02d", i), "main")
		want = append(want, fmt.Sprintf("b%02d", i))
	}
	lone := h.rest(world.Alice, http.MethodPost, ledgerAPI+"/git/commits", fmt.Sprintf(`{"message":"Lone","tree":%q,"parents":[%q]}`, h.git("rev-parse", "HEAD^{tree}"), main))["sha"]
	for sha, branches := range map[any][]string{main: want[:10], lone: {}} {
		got := h.owed(func() {
			h.rest(world.Bob, http.MethodPost, fmt.Sprintf("%s/statuses/%v", ledgerAPI, sha), `{"state":"success"}`)
		})
		if len(got) != 1 || got[0].Event != "status" {
			t.Fatalf("owed %q", pushNames(t, got))
		}
		if names := column(list(decodeBody(t, got[0])["branches"]), "name"); !slices.Equal(names, branches) {
			t.Errorf("a status on %v names branches %q, want %q", sha, names, branches)
		}
	}
}

// TestPushWebhookAudience: an App is told of pushes only if it subscribed and may
// read contents, and of statuses only if it may read those. Offline and believed,
// not a recording: https://docs.github.com/en/webhooks/webhook-events-and-payloads#push
func TestPushWebhookAudience(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	app := func(slug, events, repo, may, granted string) {
		t.Helper()
		h.f.tell(eventlog.By("owen", orgdomain.AppRegistered{Slug: slug, Name: slug, Owner: "acme", URL: "https://acme.test/" + slug, Permissions: twintest.JSON[map[string]string](t, may), Webhook: &orgdomain.Webhook{URL: "http://127.0.0.1:9/" + slug, ContentType: orgdomain.HookJSON}, Events: twintest.JSON[[]string](t, events)}))
		h.f.tell(eventlog.By("owen", orgdomain.AppInstalled{App: slug, Org: "acme", Selection: orgdomain.SelectionSelected, Repos: []string{repo}, Permissions: twintest.JSON[map[string]string](t, granted)}))
	}
	const contents, statuses, both = `{"metadata":"read","contents":"read"}`, `{"metadata":"read","statuses":"read"}`, `{"metadata":"read","contents":"read","statuses":"read"}`
	app("pushes", `["push"]`, "ledger", contents, contents)
	app("statuses", `["status"]`, "ledger", statuses, statuses)
	app("elsewhere", `["push","status"]`, "api", both, both)
	app("pushes-only", `["push"]`, "ledger", both, both)
	app("unable", `["push","status"]`, "ledger", both, `{"metadata":"read"}`)
	told := func(step func()) []string {
		t.Helper()
		seq := h.f.twin.Status().Seq
		step()
		out := []string{}
		for _, d := range owedAfter(t, h.f, seq) {
			if d.Event == "push" || d.Event == "status" {
				out = append(out, d.App+" "+d.Event)
			}
		}
		return out
	}
	if got, want := told(func() { h.put(world.Alice, "main", "heard.go") }), []string{"reviewer push", "pushes push", "pushes-only push"}; !slices.Equal(got, want) {
		t.Errorf("a push: %q, want %q", got, want)
	}
	got := told(func() {
		h.rest(world.Bob, http.MethodPost, ledgerAPI+"/statuses/"+h.tip("main"), `{"state":"success"}`)
	})
	if want := []string{"statuses status"}; !slices.Equal(got, want) {
		t.Errorf("a status: %q, want %q", got, want)
	}
}
