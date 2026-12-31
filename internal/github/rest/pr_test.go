package rest

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// The pull request domain over REST, against the base world
// (docs/base-world.md "Pull requests"); docs/rest-pull-requests.md says what
// each assertion's rule is and whether it was observed. That GraphQL and REST
// agree on the same data is the agreement tests' (internal/github/agreement).

// num is a whole number field of a JSON object.
func num(t *testing.T, m map[string]any, key string) int {
	t.Helper()
	f, ok := m[key].(float64)
	if !ok {
		t.Fatalf("%s is not a number: %v", key, m[key])
	}
	return int(f)
}

// first is the first element of a JSON list, as an object.
func first(t *testing.T, xs []any) map[string]any {
	t.Helper()
	if len(xs) == 0 {
		t.Fatal("empty list")
	}
	m, ok := xs[0].(map[string]any)
	if !ok {
		t.Fatalf("not an object: %v", xs[0])
	}
	return m
}

// numbers is the number of each pull request of a list.
func numbers(t *testing.T, r reply) []int {
	t.Helper()
	if r.Status != http.StatusOK {
		t.Fatalf("%d: %s", r.Status, r.Raw)
	}
	items := r.list(t)
	out := make([]int, 0, len(items))
	for _, p := range items {
		out = append(out, num(t, p, "number"))
	}
	return out
}

// idsOf is the id of each element of a list.
func idsOf(t *testing.T, r reply) []int {
	t.Helper()
	if r.Status != http.StatusOK {
		t.Fatalf("%d: %s", r.Status, r.Raw)
	}
	items := r.list(t)
	out := make([]int, 0, len(items))
	for _, p := range items {
		out = append(out, num(t, p, "id"))
	}
	return out
}

func TestPullRequestShape(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.get(alice, "/repos/acme/api/pulls/3")
	if r.Status != http.StatusOK {
		t.Fatalf("%d: %s", r.Status, r.Raw)
	}
	p := r.object(t)
	for k, want := range map[string]any{
		"state": "open", "merged": false, "draft": false, "mergeable": true, "locked": false,
		"html_url": "https://github.com/acme/api/pull/3", "url": "http://twin.test/repos/acme/api/pulls/3",
		"issue_url": "http://twin.test/repos/acme/api/issues/3", "auto_merge": nil, "maintainer_can_modify": false,
		"author_association": "MEMBER",
	} {
		if p[k] != want {
			t.Errorf("%s = %v, want %v", k, p[k], want)
		}
	}
	// An open pull request's merge_commit_sha is its test merge (card 031).
	if sha, _ := p["merge_commit_sha"].(string); len(sha) != 40 {
		t.Errorf("merge_commit_sha = %v, want the test merge's SHA", p["merge_commit_sha"])
	}
	if s := p["mergeable_state"]; s != "clean" && s != "blocked" {
		t.Errorf("mergeable_state = %v, want clean or blocked", s)
	}
	head, base := sub(t, p, "head"), sub(t, p, "base")
	if str(t, head, "label") != "acme:rework-config" || str(t, head, "ref") != "rework-config" || str(t, base, "label") != "acme:main" {
		t.Errorf("head %v, base %v", head["label"], base["label"])
	}
	for _, b := range []map[string]any{head, base} {
		repo := sub(t, b, "repo")
		if _, ok := repo["permissions"]; ok || repo["full_name"] != "acme/api" {
			t.Errorf("a branch's repository is acme/api without permissions (observed): %v", repo["full_name"])
		}
		if sub(t, b, "user")["login"] != "acme" {
			t.Errorf("a branch's user is the repository's owner: %v", b["user"])
		}
	}
	if !strings.HasSuffix(str(t, p, "statuses_url"), "/statuses/"+str(t, head, "sha")) {
		t.Errorf("statuses_url names the head: %v", p["statuses_url"])
	}
	if ms := sub(t, p, "milestone"); ms["title"] != "v1.1" || ms["state"] != "open" || ms["html_url"] != "https://github.com/acme/api/milestone/2" {
		t.Errorf("milestone %v", ms)
	}
	if links := sub(t, p, "_links"); sub(t, links, "self")["href"] != p["url"] || sub(t, links, "html")["href"] != p["html_url"] {
		t.Errorf("_links %v", links)
	}
	if got := r.Header.Get("X-Twin-Omitted-Fields"); !strings.Contains(got, "stack") || strings.Contains(got, "rebaseable") {
		t.Errorf("stack is not served and says so, rebaseable is served: %q", got)
	}

	merged := f.get(alice, "/repos/acme/api/pulls/1").object(t)
	if merged["state"] != "closed" || merged["merged"] != true || merged["mergeable"] != nil || merged["merge_commit_sha"] == nil || merged["mergeable_state"] != "unknown" {
		t.Errorf("a merged pull request is closed, merged, mergeable null (observed) with its merge commit: %v %v %v %v",
			merged["state"], merged["merged"], merged["mergeable"], merged["merge_commit_sha"])
	}
	if sub(t, merged, "merged_by")["login"] == nil {
		t.Errorf("merged_by: %v", merged["merged_by"])
	}

}

// 2026-03-10 removes merge_commit_sha and assignee (docs/domain.md).
// GET /pulls/{n}/merge is 204 with no body once merged, else 404 (captured
// 2026-12-02 in merge-gate and merge-ok).
func TestCheckIfMerged(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for path, want := range map[string]int{
		"/repos/acme/api/pulls/1/merge":  http.StatusNoContent, // merged
		"/repos/acme/api/pulls/3/merge":  http.StatusNotFound,  // open
		"/repos/acme/api/pulls/5/merge":  http.StatusNotFound,  // closed unmerged
		"/repos/acme/api/pulls/99/merge": http.StatusNotFound,
	} {
		r := f.get(alice, path)
		if r.Status != want {
			t.Errorf("%s: %d %s, want %d", path, r.Status, r.Raw, want)
		}
		if want == http.StatusNoContent && len(r.Raw) != 0 {
			t.Errorf("%s: a body %q", path, r.Raw)
		}
		if want == http.StatusNotFound && !strings.Contains(r.Raw, "check-if-a-pull-request-has-been-merged") {
			t.Errorf("%s: %s, want the operation's documentation_url", path, r.Raw)
		}
	}
}

func TestPullRequestVersions(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	merged := f.get(alice, "/repos/acme/api/pulls/1").object(t)
	v2026 := f.get(alice, "/repos/acme/api/pulls/1", "X-GitHub-Api-Version", "2026-03-10").object(t)
	for _, k := range []string{"merge_commit_sha", "assignee"} {
		if _, ok := v2026[k]; ok {
			t.Errorf("2026-03-10 has %s", k)
		}
		if _, ok := merged[k]; !ok {
			t.Errorf("2022-11-28 lacks %s", k)
		}
	}
}

func TestPullListItemIsSimple(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	items := f.get(alice, "/repos/acme/api/pulls").list(t)
	if len(items) == 0 {
		t.Fatal("no open pull requests")
	}
	for _, k := range []string{"merged", "mergeable", "comments", "commits", "additions", "deletions", "changed_files", "merged_by", "maintainer_can_modify"} {
		if _, ok := items[0][k]; ok {
			t.Errorf("a list item has %s (observed: only the single GET)", k)
		}
	}
}

// TestBranchRepoMadeOnce: an answer makes a repository that branches of its pull requests are in
// once, however many they are, and again after a write.
func TestBranchRepoMadeOnce(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	s := &service{reader: f.tw.Reader(), pulls: f.tw.Pulls(), writer: f.tw.Writer()}
	x := &exchange{version: Version20221128}
	stars := func() int { // of the base's repository, as the last of the pull requests has it
		counted := map[any]int{}
		watch := func(told func(string, []any)) error {
			return f.tw.Ask(t.Context(), func(db statedb.DB) error { statedb.Watch(db, told); return nil })
		}
		pulls, err := s.pulls.Pulls(t.Context(), world.Owner, world.RepoAPI, prdb.PullQuery{Page: childPage()})
		err = errors.Join(err, watch(func(query string, args []any) {
			if strings.Contains(query, "FROM stars") {
				counted[args[0]]++
			}
		}))
		var last *oas.PullRequestSimple
		for _, p := range pulls.Items {
			one, failed := represented[oas.PullRequestSimple](s.pullObj(t.Context(), x, world.Owner, p, false))
			last, err = one, errors.Join(err, failed)
		}
		if err = errors.Join(err, watch(nil)); err != nil {
			t.Fatal(err)
		}
		if n := counted[pulls.Items[0].RepoID]; n != 1 || len(pulls.Items) <= len(counted) {
			t.Errorf("stars counted for %d pull requests, by repository: %v", len(pulls.Items), counted)
		}
		return last.Base.Repo.StargazersCount
	}
	if err := f.tw.Exclusive(func() error {
		was := stars()
		if err := s.command(x, world.Owner, orgdomain.RepoStarred{Repo: world.RepoAPI}, refusals{}); err != nil {
			return err
		}
		if now := stars(); now != was+1 {
			t.Errorf("%d stars after one more than %d", now, was)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPullsListParameters(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"", []int{11, 7, 4, 3}},                // open, newest first
		{"state=bogus", []int{11, 7, 4, 3}},     // observed: open
		{"direction=asc", []int{3, 4, 7, 11}},   //
		{"direction=bogus", []int{11, 7, 4, 3}}, // observed: anything but asc is desc
		{"sort=bogus", []int{3, 4, 7, 11}},      // observed: created, oldest first
		{"sort=updated&direction=desc", nil},    // checked below
		{"state=closed&direction=asc", []int{1, 2, 5, 6, 8, 9, 10, 12}},
		{"state=all&base=release", []int{12}},           //
		{"head=acme:rework-config", []int{3}},           // owner:branch
		{"head=ACME:rework-config", []int{3}},           // the owner ignoring case
		{"head=bob:rework-config", []int{}},             // another owner: nothing
		{"head=rework-config", []int{11, 7, 4, 3}},      // observed: no colon, ignored
		{"state=all&head=acme:no-such-branch", []int{}}, //
	} {
		got := numbers(t, f.get(alice, "/repos/acme/api/pulls?"+tc.query))
		if tc.want != nil && !slices.Equal(got, tc.want) {
			t.Errorf("?%s: %v, want %v", tc.query, got, tc.want)
		}
	}
	asc := numbers(t, f.get(alice, "/repos/acme/api/pulls?state=all&sort=updated"))
	desc := numbers(t, f.get(alice, "/repos/acme/api/pulls?state=all&sort=updated&direction=desc"))
	slices.Reverse(desc)
	if len(asc) != 12 || !slices.Equal(asc, desc) {
		t.Errorf("updated: ascending by default (%v), and desc its reverse (%v)", asc, desc)
	}
}

func TestPullsLinkFollowsTheRepositoryID(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.get(alice, "/repos/acme/api/pulls?state=all&head=acme%3Arework-config&per_page=1")
	if r.Header.Get("Link") != "" {
		t.Errorf("one row, no Link: %q", r.Header.Get("Link"))
	}
	r = f.get(alice, "/repos/acme/api/pulls/3/comments?per_page=2")
	link := r.Header.Get("Link")
	want := "<http://twin.test/repositories/29/pulls/3/comments?per_page=2&page=2>; rel=\"next\""
	if !strings.HasPrefix(link, want) {
		t.Fatalf("Link %q, want it to start %q (observed: the /repositories/{id} form)", link, want)
	}
	next := f.get(alice, "/repositories/29/pulls/3/comments?per_page=2&page=2")
	if next.Status != http.StatusOK || len(next.list(t)) == 0 {
		t.Errorf("the next page answers: %d %s", next.Status, next.Raw)
	}
}

func TestPullVisibility(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	paths := []string{
		"/repos/acme/ops/pulls", "/repos/acme/ops/pulls/2", "/repos/acme/ops/pulls/2/files", "/repos/acme/ops/pulls/2/commits",
		"/repos/acme/ops/pulls/2/reviews", "/repos/acme/ops/pulls/2/comments", "/repos/acme/ops/pulls/2/requested_reviewers",
		"/repos/acme/ops/issues/2/comments", "/repos/acme/ops/issues/2/reactions", "/repos/acme/ops/pulls/comments",
		"/repos/acme/ops/issues/comments",
	}
	for _, p := range paths {
		if r := f.get(alice, p); r.Status != http.StatusOK {
			t.Errorf("%s as a member: %d %s", p, r.Status, r.Raw)
		}
		for _, who := range []string{erin, ""} {
			r := f.get(who, p)
			if r.Status != http.StatusNotFound || str(t, r.object(t), "message") != "Not Found" {
				t.Errorf("%s as %q: %d %s; want the 404 of a missing repository (observed)", p, who, r.Status, r.Raw)
			}
		}
	}
	// A pull request that doesn't exist is a 404 with the operation's
	// documentation (observed).
	for p, docs := range map[string]string{
		"/repos/acme/api/pulls/999":           "https://docs.github.com/rest/pulls/pulls#get-a-pull-request",
		"/repos/acme/api/pulls/999/files":     "https://docs.github.com/rest/pulls/pulls#list-pull-requests-files",
		"/repos/acme/api/issues/999/comments": "https://docs.github.com/rest/issues/comments#list-issue-comments",
	} {
		r := f.get(alice, p)
		if r.Status != http.StatusNotFound || r.object(t)["documentation_url"] != docs {
			t.Errorf("%s: %d %s", p, r.Status, r.Raw)
		}
	}
}

func TestPullFiles(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	pr := f.get(alice, "/repos/acme/ops/pulls/2").object(t)
	headSHA := str(t, sub(t, pr, "head"), "sha")
	files := f.get(alice, "/repos/acme/ops/pulls/2/files").list(t)
	if len(files) != 1 {
		t.Fatalf("files: %v", files)
	}
	fl := files[0]
	for k, want := range map[string]any{
		"filename": "docs/oncall.md", "status": "added",
		"blob_url":     "https://github.com/acme/ops/blob/" + headSHA + "/docs%2Foncall.md",
		"raw_url":      localDownloadURL("http://twin.test", mediaRaw, "acme/ops", headSHA, "docs/oncall.md"),
		"contents_url": "http://twin.test/repos/acme/ops/contents/docs%2Foncall.md?ref=" + headSHA,
	} {
		if fl[k] != want {
			t.Errorf("%s = %v, want %v (observed: the path is one escaped segment)", k, fl[k], want)
		}
	}
	raw := f.get(alice, str(t, fl, "raw_url"))
	if raw.Status != http.StatusOK || !strings.HasPrefix(raw.Raw, "# On-call rota") {
		t.Fatalf("raw file: %d %q", raw.Status, raw.Raw)
	}
	if num(t, fl, "changes") != num(t, fl, "additions")+num(t, fl, "deletions") || len(str(t, fl, "sha")) != 40 || str(t, fl, "patch") == "" {
		t.Errorf("changes, sha, patch: %v", fl)
	}

	// A removed file names the base commit, and its sha is the old blob
	// (observed).
	f.tell(write.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "drop-scaffold", From: "main", Commits: []prdomain.PushedCommit{{Message: "Drop the README", Files: []prdomain.File{{Path: "README.md", Delete: true}}}}}),
		write.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Drop the README", Base: "main", Head: "drop-scaffold"}))
	pr15 := f.get(alice, "/repos/acme/api/pulls/15").object(t)
	files = f.get(alice, "/repos/acme/api/pulls/15/files").list(t)
	if len(files) != 1 || files[0]["status"] != "removed" {
		t.Fatalf("files: %v", files)
	}
	baseSHA := str(t, sub(t, pr15, "base"), "sha")
	wantStatus(t, f.get(alice, str(t, files[0], "raw_url")), http.StatusOK, "")
	if files[0]["blob_url"] != "https://github.com/acme/api/blob/"+baseSHA+"/README.md" || len(str(t, files[0], "sha")) != 40 {
		t.Errorf("removed: %v %v", files[0]["blob_url"], files[0]["sha"])
	}
}

// A moved file is renamed, with previous_filename last and no patch when its
// content is unchanged; a binary file counts no lines and has no patch
// (observed on github/docs, 2026-12-01).
func TestPullFilesRenamedAndBinary(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.tell(write.By("owen", prdomain.CommitsPushed{Repo: "acme/api", Branch: "main", Commits: []prdomain.PushedCommit{{Message: "Add notes", Files: []prdomain.File{{Path: "notes.txt", Content: "one\ntwo\nthree\n"}}}}}),
		write.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: "move-notes", From: "main", Commits: []prdomain.PushedCommit{{Message: "Move the notes", Files: []prdomain.File{{Path: "notes.txt", Delete: true}, {Path: "docs/notes.txt", Content: "one\ntwo\nthree\n"}, {Path: "logo.png", ContentBase64: "iVBORw0KGgoAAAAA"}}}}}),
		write.By("alice", prdomain.PROpened{Repo: "acme/api", Title: "Move the notes", Base: "main", Head: "move-notes"}))
	files := f.get(alice, "/repos/acme/api/pulls/15/files").list(t)
	if len(files) != 2 {
		t.Fatalf("files: %v", files)
	}
	moved, logo := files[0], files[1]
	if moved["filename"] != "docs/notes.txt" || moved["status"] != "renamed" || moved["previous_filename"] != "notes.txt" || num(t, moved, "changes") != 0 {
		t.Errorf("renamed: %v", moved)
	}
	if _, ok := moved["patch"]; ok {
		t.Errorf("an unchanged rename has no patch: %v", moved)
	}
	if raw := f.get(alice, "/repos/acme/api/pulls/15/files").Raw; !strings.Contains(raw, `"previous_filename":"notes.txt"}`) {
		t.Errorf("previous_filename is last: %s", raw)
	}
	if logo["filename"] != "logo.png" || logo["status"] != "added" || num(t, logo, "additions") != 0 || num(t, logo, "changes") != 0 {
		t.Errorf("binary: %v", logo)
	}
	if _, ok := logo["patch"]; ok {
		t.Errorf("a binary file has no patch: %v", logo)
	}
}

func TestPullCommits(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	commits := f.get(alice, "/repos/acme/api/pulls/9/commits").list(t)
	if len(commits) != 5 {
		t.Fatalf("acme/api#9 has five commits: %d", len(commits))
	}
	unmapped := 0
	for _, c := range commits {
		cc := sub(t, c, "commit")
		sha := str(t, c, "sha")
		if cc["url"] != "http://twin.test/repos/acme/api/git/commits/"+sha || c["html_url"] != "https://github.com/acme/api/commit/"+sha {
			t.Errorf("urls: %v %v", cc["url"], c["html_url"])
		}
		tree := sub(t, cc, "tree")
		if len(str(t, tree, "sha")) != 40 || tree["url"] != "http://twin.test/repos/acme/api/git/trees/"+str(t, tree, "sha") {
			t.Errorf("tree %v", tree)
		}
		if v := sub(t, cc, "verification"); v["verified"] != false || v["reason"] != "unsigned" {
			t.Errorf("verification %v", v)
		}
		parents := subs(t, c, "parents")
		if len(parents) != 1 || len(str(t, first(t, parents), "sha")) != 40 {
			t.Errorf("parents %v", parents)
		}
		if c["author"] == nil {
			unmapped++
		}
	}
	if unmapped != 1 {
		t.Errorf("one commit's author maps to no account (base world), so author is null: %d", unmapped)
	}
	// Each commit's first parent is the one before it.
	for i := 1; i < len(commits); i++ {
		if first(t, subs(t, commits[i], "parents"))["sha"] != commits[i-1]["sha"] {
			t.Errorf("commit %d's parent is not commit %d", i, i-1)
		}
	}
}

func TestCommentListOrders(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	reversed := func(xs []int) []int { ys := slices.Clone(xs); slices.Reverse(ys); return ys }

	// issues/comments: by ID; a direction alone reverses (observed).
	base := idsOf(t, f.get(alice, "/repos/acme/api/issues/comments"))
	if len(base) < 3 || !slices.IsSorted(base) {
		t.Fatalf("by ID: %v", base)
	}
	for _, q := range []string{"direction=desc", "direction=bogus", "sort=created&direction=desc", "sort=bogus&direction=desc"} {
		if got := idsOf(t, f.get(alice, "/repos/acme/api/issues/comments?"+q)); !slices.Equal(got, reversed(base)) {
			t.Errorf("issues ?%s: %v", q, got)
		}
	}

	// pulls/comments: by ID; a direction needs a sort (observed).
	for _, path := range []string{"/repos/acme/api/pulls/comments", "/repos/acme/api/pulls/3/comments"} {
		all := idsOf(t, f.get(alice, path))
		if len(all) < 3 || !slices.IsSorted(all) {
			t.Fatalf("%s by ID: %v", path, all)
		}
		if got := idsOf(t, f.get(alice, path+"?direction=desc")); !slices.Equal(got, all) {
			t.Errorf("%s?direction=desc without a sort: %v", path, got)
		}
		for _, q := range []string{"sort=created&direction=desc", "sort=created&direction=bogus", "sort=bogus&direction=desc"} {
			if got := idsOf(t, f.get(alice, path+"?"+q)); !slices.Equal(got, reversed(all)) {
				t.Errorf("%s?%s: %v", path, q, got)
			}
		}
	}

	// sort=updated orders by updated_at, then ID.
	items := f.get(alice, "/repos/acme/api/issues/comments?sort=updated").list(t)
	for i := 1; i < len(items); i++ {
		a, b := str(t, items[i-1], "updated_at"), str(t, items[i], "updated_at")
		if a > b || (a == b && num(t, items[i-1], "id") > num(t, items[i], "id")) {
			t.Errorf("sort=updated: %v before %v", items[i-1]["id"], items[i]["id"])
		}
	}
}

func TestCommentsSince(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	all := f.get(alice, "/repos/acme/api/issues/comments").list(t)
	pick := all[len(all)/2]
	at := str(t, pick, "updated_at")
	keep := func(since string) []int {
		var out []int
		for _, c := range all {
			if str(t, c, "updated_at") >= since {
				out = append(out, num(t, c, "id"))
			}
		}
		return out
	}
	// Inclusive at the second; a fraction past it leaves that second out (observed).
	frac := strings.TrimSuffix(at, "Z") + ".5Z"
	next := keep(at + "\x00") // strictly after
	for q, want := range map[string][]int{"since=" + at: keep(at), "since=" + frac: next, "since=" + at[:10]: keep(at[:10])} {
		if got := idsOf(t, f.get(alice, "/repos/acme/api/issues/comments?"+q)); !slices.Equal(got, want) {
			t.Errorf("?%s: %v, want %v", q, got, want)
		}
	}
	for _, path := range []string{"/repos/acme/api/issues/comments", "/repos/acme/api/issues/3/comments", "/repos/acme/api/pulls/comments", "/repos/acme/api/pulls/3/comments"} {
		r := f.get(alice, path+"?since=yesterday")
		// An issue's own list says it as the issue lists do (captured:
		// issues-rest 116); the rest are believed.
		want := errSince
		if strings.HasSuffix(path, "/issues/3/comments") {
			want = errIssuesSince
		}
		if r.Status != http.StatusUnprocessableEntity || r.object(t)["message"] != want {
			t.Errorf("%s?since=yesterday: %d %s", path, r.Status, r.Raw)
		}
	}
}

func TestByIDBelongsToThePath(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	review := f.get(alice, "/repos/acme/api/pulls/3/reviews").list(t)[0]
	id := num(t, review, "id")
	if r := f.get(alice, fmt.Sprintf("/repos/acme/api/pulls/3/reviews/%d", id)); r.Status != http.StatusOK || r.object(t)["id"] != review["id"] {
		t.Errorf("the review: %d %s", r.Status, r.Raw)
	}
	for _, p := range []string{
		fmt.Sprintf("/repos/acme/api/pulls/2/reviews/%d", id),
		fmt.Sprintf("/repos/acme/api/pulls/2/reviews/%d/comments", id),
	} {
		if r := f.get(alice, p); r.Status != http.StatusNotFound {
			t.Errorf("%s, a review of another pull request: %d (observed: 404)", p, r.Status)
		}
	}
	ic := num(t, f.get(alice, "/repos/acme/api/issues/3/comments").list(t)[0], "id")
	rc := num(t, f.get(alice, "/repos/acme/api/pulls/3/comments").list(t)[0], "id")
	for _, p := range []string{
		fmt.Sprintf("/repos/acme/billing/issues/comments/%d", ic), fmt.Sprintf("/repos/acme/billing/issues/comments/%d/reactions", ic),
		fmt.Sprintf("/repos/acme/billing/pulls/comments/%d", rc), fmt.Sprintf("/repos/acme/billing/pulls/comments/%d/reactions", rc),
		"/repos/acme/api/issues/comments/1", "/repos/acme/api/pulls/comments/1",
	} {
		if r := f.get(alice, p); r.Status != http.StatusNotFound {
			t.Errorf("%s, a comment of another repository: %d (observed: 404)", p, r.Status)
		}
	}
	if r := f.get(alice, fmt.Sprintf("/repos/acme/api/issues/comments/%d", ic)); r.Status != http.StatusOK {
		t.Errorf("the comment: %d %s", r.Status, r.Raw)
	}
}

func TestReactionsAndBots(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	all := f.get(alice, "/repos/acme/api/issues/3/reactions").list(t)
	if len(all) == 0 {
		t.Fatal("acme/api#3 has reactions")
	}
	if got := f.get(alice, "/repos/acme/api/issues/3/reactions?content=bogus").list(t); len(got) != len(all) {
		t.Errorf("content=bogus is ignored (observed): %d of %d", len(got), len(all))
	}
	first := str(t, all[0], "content")
	for _, r := range f.get(alice, "/repos/acme/api/issues/3/reactions?content="+plusEscaped(first)).list(t) {
		if r["content"] != first {
			t.Errorf("content=%s kept %v", first, r["content"])
		}
	}
	var bot map[string]any
	for _, r := range all {
		if u := sub(t, r, "user"); u["type"] == "Bot" {
			bot = u
		}
	}
	if bot == nil {
		t.Fatal("the App's bot reacts on acme/api#3 (base world)")
	}
	id := strconv.Itoa(num(t, bot, "id"))
	for k, want := range map[string]any{
		"login": world.AppBot, "url": "http://twin.test/users/acme-reader%5Bbot%5D",
		"html_url": "https://github.com/apps/acme-reader", "avatar_url": "https://avatars.githubusercontent.com/in/" + id + "?v=4",
	} {
		if bot[k] != want {
			t.Errorf("bot %s = %v, want %v (observed on copilot-pull-request-reviewer[bot])", k, bot[k], want)
		}
	}
}

func plusEscaped(s string) string { return strings.ReplaceAll(s, "+", "%2B") }

func TestCapped(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		page, perPage int64
		total         int
		offset, size  int
		linkTotal     int
	}{
		{1, 100, 300, 0, 100, 250},
		{3, 100, 300, 200, 50, 250},
		{4, 100, 300, 250, 0, 250},
		{1, 30, 10, 0, 30, 10},
	} {
		a, total := capped(pagination{page: tc.page, perPage: tc.perPage}, tc.total, maxPullCommits)
		if a.Offset != tc.offset || a.Size != tc.size || total != tc.linkTotal {
			t.Errorf("page %d of %d: %+v, %d", tc.page, tc.perPage, a, total)
		}
	}
}
