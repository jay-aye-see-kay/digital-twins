package world_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/seedfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The boundary stories (card 015), each through both APIs, as a consumer
// meets them. Evidence for each rule is cited where it is asserted: a capture
// file (observed on the test org), or "believed" where only GitHub's docs or
// the rule's arithmetic back it.

func TestStorySeedsAreCurrent(t *testing.T) {
	t.Parallel()

	for _, s := range world.Stories() {
		w, err := world.Tell(s.Name)
		if err != nil {
			t.Fatalf("%s: %v", s.Name, err)
		}
		want, err := w.JSONL()
		if err != nil {
			t.Fatal(err)
		}
		got, err := world.StoryJSONL(s.Name)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("internal/world/stories/%s.jsonl is stale (%v): run `mise run gen` and commit the result", s.Name, err)
		}
		// Layered on the base world: it starts with the base seed.
		if !bytes.HasPrefix(got, world.BaseJSONL()) {
			t.Errorf("%s doesn't start with the base world", s.Name)
		}
		// The file itself is the story's own events, as the generator writes
		// them, and the binary's way of reading it gives the same seed.
		file := filepath.Join("stories", s.Name+".jsonl")
		committed, err := os.ReadFile(file) //nolint:gosec // G304: the package's own generated file
		if err != nil {
			t.Fatal(err)
		}
		if fresh, err := world.StoryFile(s.Name); err != nil || !bytes.Equal(committed, fresh) {
			t.Errorf("%s isn't what the generator writes (%v): run `mise run gen` and commit the result", file, err)
		}
		if read, err := seedfile.Read(file); err != nil || !bytes.Equal(read, want) {
			t.Errorf("%s read from the disk isn't what its story tells (%v)", file, err)
		}
	}
}

// TestStoryFilesLoadToTheLogTheWholeSeedGave (card 276): a story's file used
// to be the whole seed, the base world's lines and then its own. Each story is
// told whole here, as it was written then, and loaded; the committed delta is
// loaded both ways it is read (embedded, and from the disk as the binary
// does). The three logs are the same events with the same sequence numbers
// and times, and save to the same bytes.
func TestStoryFilesLoadToTheLogTheWholeSeedGave(t *testing.T) {
	t.Parallel()

	load := func(name string, seed []byte) (*eventlog.Log, []byte) {
		t.Helper()
		l, err := eventlog.Load(bytes.NewReader(seed), nil, domains.All)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var saved bytes.Buffer
		if err := l.Save(&saved); err != nil {
			t.Fatal(err)
		}
		return l, saved.Bytes()
	}
	for _, s := range world.Stories() {
		w, err := world.Tell(s.Name)
		if err != nil {
			t.Fatal(err)
		}
		whole, err := w.JSONL()
		if err != nil {
			t.Fatal(err)
		}
		embedded, err := world.StoryJSONL(s.Name)
		if err != nil {
			t.Fatal(err)
		}
		disk, err := seedfile.Read(filepath.Join("stories", s.Name+".jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		wantLog, want := load(s.Name+", whole", whole)
		for how, seed := range map[string][]byte{"embedded": embedded, "from the disk": disk} {
			gotLog, got := load(s.Name+", "+how, seed)
			if !bytes.Equal(got, want) {
				t.Errorf("%s, %s: the log isn't the one the whole seed gave", s.Name, how)
			}
			a, b := gotLog.Events(), wantLog.Events()
			if len(a) != len(b) {
				t.Fatalf("%s, %s: %d events, want %d", s.Name, how, len(a), len(b))
			}
			for i := range a {
				if a[i].Seq != b[i].Seq || !a[i].At.Equal(b[i].At) || a[i].Actor != b[i].Actor || a[i].Type() != b[i].Type() {
					t.Fatalf("%s, %s: event %d is %d %s %s at %s, want %d %s %s at %s", s.Name, how, i+1,
						a[i].Seq, a[i].Actor, a[i].Type(), a[i].At, b[i].Seq, b[i].Actor, b[i].Type(), b[i].At)
				}
			}
		}
	}
}

// TestAStoryFileFollowsTheBaseWorldOrSaysItCant (card 276): the base world
// gains an event here, as it does in most cards. A story whose events name
// things by name loads on it from the file it has, every event one sequence
// number later, with nothing rewritten. page-edge-nested's replies name the
// comment they answer by ID, and IDs are made from sequence numbers, so its
// file says how many events it was written after and is refused on any other
// number: loaded anyway it would be a valid log whose replies are in the
// wrong threads.
func TestAStoryFileFollowsTheBaseWorldOrSaysItCant(t *testing.T) {
	t.Parallel()

	grown := world.Base()
	grown.Do(world.Owner, orgdomain.TokenIssued{Token: "fake-token-one-more", Login: world.Owner, Scopes: []string{}})
	base, err := grown.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	baseEvents := bytes.Count(world.BaseJSONL(), []byte("\n"))
	bound := map[string]bool{"page-edge-nested": true}
	for _, s := range world.Stories() {
		file := filepath.Join("stories", s.Name+".jsonl")
		committed, err := os.ReadFile(file) //nolint:gosec // G304: the package's own generated file
		if err != nil {
			t.Fatal(err)
		}
		h, _, ok, err := seedfile.Split(committed)
		if err != nil || !ok || h.Extends != world.BaseFile {
			t.Fatalf("%s: header %+v, %v, %v; want one that extends %s", file, h, ok, err, world.BaseFile)
		}
		seed, err := seedfile.Join(file, committed, func(string) ([]byte, error) { return base, nil })
		if bound[s.Name] {
			if h.After != baseEvents {
				t.Errorf("%s: after %d, want the base world's %d events", file, h.After, baseEvents)
			}
			if !errors.Is(err, seedfile.ErrStale) || !strings.Contains(err.Error(), file) {
				t.Errorf("%s on a base world one event longer: %v, want ErrStale naming the file", file, err)
			}
			continue
		}
		if h.After != 0 {
			t.Errorf("%s pins the base world's length (after %d): every change to the base world's events will rewrite it. If its events must hold an ID, list it here", file, h.After)
		}
		if err != nil {
			t.Errorf("%s on a base world one event longer: %v", file, err)
			continue
		}
		l, err := eventlog.Load(bytes.NewReader(seed), nil, domains.All)
		if err != nil {
			t.Errorf("%s on a base world one event longer: %v", file, err)
			continue
		}
		if got, want := len(l.Events()), baseEvents+1+bytes.Count(committed, []byte("\n"))-1; got != want {
			t.Errorf("%s on a base world one event longer: %d events, want %d", file, got, want)
		}
	}
}

// A story that names something the base world no longer has is refused by the
// log, on its line: the header doesn't pin what the base holds.
func TestAStoryFileOnABaseWithoutWhatItNamesIsRefused(t *testing.T) {
	t.Parallel()

	committed, err := os.ReadFile(filepath.Join("stories", "backfill.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := bytes.Cut(world.BaseJSONL(), []byte("\n"))
	seed, err := seedfile.Join("backfill.jsonl", committed, func(string) ([]byte, error) { return append(first, '\n'), nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eventlog.Load(bytes.NewReader(seed), nil, domains.All); !errors.Is(err, eventlog.ErrReference) || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("backfill on a base world of one event: %v, want ErrReference on line 2", err)
	}
}

func TestStoriesCompose(t *testing.T) {
	t.Parallel()

	names := make([]string, 0, len(world.Stories()))
	repos := map[string]bool{}
	for _, s := range world.Stories() {
		names = append(names, s.Name)
		if repos[s.Repo] || !strings.HasPrefix(s.Repo, world.Org+"/") || s.Summary == "" {
			t.Errorf("story %s: repository %q must be its own, in acme, and it needs a summary", s.Name, s.Repo)
		}
		repos[s.Repo] = true
	}
	// All of them at once, in any order of names: each is dated after the
	// one before, so they layer.
	slices.Reverse(names)
	w, err := world.Tell(names...)
	if err != nil {
		t.Fatalf("all stories together: %v", err)
	}
	all, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	total := baseEvents(t)
	for _, s := range world.Stories() {
		one, err := world.Tell(s.Name)
		if err != nil {
			t.Fatal(err)
		}
		events, err := one.Events()
		if err != nil {
			t.Fatal(err)
		}
		total += len(events) - baseEvents(t)
	}
	if len(all) != total {
		t.Errorf("all stories together have %d events, want the base world's and each story's: %d", len(all), total)
	}
	if _, err := world.Tell("no-such-story"); !errors.Is(err, world.ErrUnknownStory) {
		t.Errorf("an unknown story: %v, want ErrUnknownStory", err)
	}
	if _, err := world.StoryJSONL("no-such-story"); !errors.Is(err, world.ErrUnknownStory) {
		t.Errorf("an unknown story's seed: %v, want ErrUnknownStory", err)
	}
}

// ---- page-edge-pulls

const pagesQuery = `query($after: String) { repository(owner: "acme", name: "pages") {
	pullRequests(first: 100, after: $after%s) { totalCount pageInfo { hasNextPage endCursor } nodes { number } } } }`

// Exactly a page of open pull requests, and a page and one in all. A page
// that is exactly full has no next page: REST's last page has no rel="next"
// and GraphQL's hasNextPage is false. That is captured at page sizes 1 and 2
// (captures/20261129T040123Z-ties/024 and 041 for REST, 028 and 045 for
// GraphQL); at 100 it is believed, by the same arithmetic.
func TestPageEdgePullRequests(t *testing.T) {
	t.Parallel()
	s := newStoryTwin(t, "page-edge-pulls")
	pages := "/repos/" + world.RepoPages + "/pulls"
	closed := strconv.Itoa(world.PagesClosed)
	open := without(seq(world.PagesPulls, 1), closed) // created, newest first

	// REST, state=open (the default): one full page, no Link at all.
	p := s.list(pages + "?per_page=100")
	wantList(t, "REST open pull requests", numbersOf(p.items), open)
	if p.link != "" {
		t.Errorf("a single full page has a Link: %s", p.link)
	}

	// REST, state=all: a full page with next and last, then one.
	all := s.listAll(pages + "?state=all&per_page=100")
	if len(all) != 2 || len(all[0].items) != world.PageSize || len(all[1].items) != 1 {
		t.Fatalf("state=all: %d pages, want 100 then 1", len(all))
	}
	wantList(t, "REST all pull requests", numbersOf(items(all)), seq(world.PagesPulls, 1))
	if got, want := all[0].link, `<URL?state=all&per_page=100&page=2>; rel="next", <URL?state=all&per_page=100&page=2>; rel="last"`; got != strings.ReplaceAll(want, "URL", s.srv.URL+"/repositories/"+repoID(t, s, world.RepoPages)+"/pulls") {
		t.Errorf("first page's Link: %s", got)
	}
	if all[1].rel("next") != "" || all[1].rel("last") != "" || all[1].rel("prev") == "" || all[1].rel("first") == "" {
		t.Errorf("last page's Link should be prev and first only: %s", all[1].link)
	}

	// The cap: per_page over 100 is 100, and the Link keeps per_page as
	// sent (captured: captures/20261129T125854Z-page-cap/003 and 004).
	for _, size := range []string{"101", "1000"} {
		p := s.list(pages + "?state=all&per_page=" + size)
		if len(p.items) != world.PageSize || !strings.Contains(p.rel("next"), "per_page="+size+"&page=2") {
			t.Errorf("per_page=%s: %d items, next %q; want 100 and per_page kept", size, len(p.items), p.rel("next"))
		}
	}

	// GraphQL, states: OPEN: one full page, hasNextPage false.
	openPages := s.gqlAll(fmt.Sprintf(pagesQuery, ", states: OPEN"), "repository", "pullRequests")
	if len(openPages) != 1 || openPages[0].totalCount != world.PageSize || openPages[0].hasNextPage {
		t.Errorf("GraphQL open: %d pages, totalCount %d; want one page of 100 and no next", len(openPages), openPages[0].totalCount)
	}
	wantList(t, "GraphQL open pull requests", numbersOf(nodes(openPages)), without(seq(1, world.PagesPulls), closed))

	// GraphQL, every state: a full page with a next page, then one.
	allPages := s.gqlAll(fmt.Sprintf(pagesQuery, ""), "repository", "pullRequests")
	if len(allPages) != 2 || len(allPages[0].nodes) != world.PageSize || len(allPages[1].nodes) != 1 || allPages[0].totalCount != world.PagesPulls {
		t.Errorf("GraphQL all: %d pages; want 100 then 1, totalCount 101", len(allPages))
	}
	wantList(t, "GraphQL all pull requests", numbersOf(nodes(allPages)), seq(1, world.PagesPulls))

	// From the end: last: 100 of 101 has a previous page.
	last := connAt(t, s.gql(`{ repository(owner: "acme", name: "pages") { pullRequests(last: 100) { pageInfo { hasPreviousPage hasNextPage } nodes { number } } } }`, nil), "repository", "pullRequests")
	if !last.hasPreviousPage || last.hasNextPage {
		t.Errorf("last: 100 of 101: hasPreviousPage %v, hasNextPage %v; want true, false", last.hasPreviousPage, last.hasNextPage)
	}
	wantList(t, "GraphQL last 100", numbersOf(last.nodes), seq(2, world.PagesPulls))

	// first: 101 is refused (captured: captures/20261129T034940Z-reads/043).
	_, errs := s.gqlErrors(`{ repository(owner: "acme", name: "pages") { pullRequests(first: 101) { totalCount } } }`, nil)
	if len(errs) != 1 || errs[0]["type"] != "EXCESSIVE_PAGINATION" {
		t.Errorf("first: 101: %v, want EXCESSIVE_PAGINATION", errs)
	}
}

// repoID is a repository's database ID, as REST's Link URLs carry it.
func repoID(t *testing.T, s *storyTwin, fullName string) string {
	t.Helper()
	return scalar(s.get("/repos/" + fullName)["id"])
}

// ---- page-edge-nested

// A nested connection of a pull request: its GraphQL selection (with the
// paged connection as CONN(...)), the path to it, the node field that names
// an item, and the REST list that holds the same items and its field.
type nestedList struct {
	name      string
	gql       string
	path      []string
	gqlKey    func(map[string]any) string
	rest      string
	restKey   string
	restCount func(n int) int
}

func nestedLists(s *storyTwin, number int) []nestedList {
	s.t.Helper()
	key := func(name string) func(map[string]any) string {
		return func(m map[string]any) string { return scalar(m[name]) }
	}
	page := `CONN(first: 100, after: $after) { totalCount pageInfo { hasNextPage endCursor } nodes { %s } }`
	pr := "/repos/" + world.RepoNested + "/pulls/" + strconv.Itoa(number)
	firstReview := scalar(s.list(pr + "/reviews?per_page=1").items[0]["id"])
	same := func(n int) int { return n }
	return []nestedList{
		{"commits", strings.Replace(page, "CONN", "commits", 1), []string{"commits"}, func(m map[string]any) string {
			c, _ := m["commit"].(map[string]any)
			return scalar(c["oid"])
		}, pr + "/commits", "sha", same},
		{"files", strings.Replace(page, "CONN", "files", 1), []string{"files"}, key("path"), pr + "/files", "filename", same},
		{"issue comments", strings.Replace(page, "CONN", "comments", 1), []string{"comments"}, key("databaseId"), "/repos/" + world.RepoNested + "/issues/" + strconv.Itoa(number) + "/comments", "id", same},
		{"reviews", strings.Replace(page, "CONN", "reviews", 1), []string{"reviews"}, key("databaseId"), pr + "/reviews", "id", same},
		// A thread is named by its first comment; REST has no thread list.
		{"review threads", strings.Replace(page, "CONN", "reviewThreads", 1), []string{"reviewThreads"}, func(m map[string]any) string {
			c, _ := m["comments"].(map[string]any)
			list, _ := c["nodes"].([]any)
			first, _ := list[0].(map[string]any)
			return scalar(first["databaseId"])
		}, "", "", nil},
		{"the first review's comments", "reviews(first: 1) { nodes { " + strings.Replace(page, "CONN", "comments", 1) + " } }", []string{"reviews", "nodes", "[0]", "comments"}, key("databaseId"), pr + "/reviews/" + firstReview + "/comments", "id", same},
		{"the first thread's comments", "reviewThreads(first: 1) { nodes { " + strings.Replace(page, "CONN", "comments", 1) + " } }", []string{"reviewThreads", "nodes", "[0]", "comments"}, key("databaseId"), "", "", nil},
		// Every review comment: n on the review and n-1 replies.
		{"review comments", "", nil, nil, pr + "/comments", "id", func(n int) int { return 2*n - 1 }},
	}
}

// Exactly 100 and 101 of every nested connection of a pull request, paged as
// a sync pages them: on GraphQL each connection has its own cap of 100 and
// its own pageInfo (observed, docs/domain-pull-requests.md "Pagination and
// ordering"), on REST each list its own Link. Nothing is lost or repeated
// across the page edge, and the two APIs list the same items in the same
// order.
func TestPageEdgeNestedConnections(t *testing.T) {
	t.Parallel()
	s := newStoryTwin(t, "page-edge-nested")
	for i, n := range world.NestedPulls() {
		number := i + 1
		for _, l := range nestedLists(s, number) {
			what := fmt.Sprintf("#%d (%d of everything) %s", number, n, l.name)
			gqlKeys := nestedOverGraphQL(t, s, number, n, l, what)
			restKeys := nestedOverREST(t, s, n, l, what)
			if gqlKeys != nil && restKeys != nil {
				wantList(t, what+": REST against GraphQL", restKeys, gqlKeys)
			}
		}
	}
}

// nestedOverGraphQL pages a nested connection of pull request number, which
// has n items, and returns their keys (nil if GraphQL has no such list).
func nestedOverGraphQL(t *testing.T, s *storyTwin, number, n int, l nestedList, what string) []string {
	t.Helper()
	if l.gql == "" {
		return nil
	}
	q := fmt.Sprintf(`query($after: String) { repository(owner: "acme", name: "nested") { pullRequest(number: %d) { %s } } }`,
		number, fmt.Sprintf(l.gql, nodeFields(l.name)))
	pages := s.gqlAll(q, append([]string{"repository", "pullRequest"}, l.path...)...)
	wantPages := 1 + (n-1)/world.PageSize
	if len(pages) != wantPages || pages[0].totalCount != n || len(pages[0].nodes) != min(n, world.PageSize) {
		t.Errorf("%s over GraphQL: %d pages, totalCount %d, first page %d; want %d pages, %d, %d",
			what, len(pages), pages[0].totalCount, len(pages[0].nodes), wantPages, n, min(n, world.PageSize))
	}
	keys := make([]string, 0, n)
	for _, node := range nodes(pages) {
		keys = append(keys, l.gqlKey(node))
	}
	if len(keys) != n || duplicate(keys) != "" {
		t.Errorf("%s over GraphQL: %d items (repeated: %q), want %d distinct", what, len(keys), duplicate(keys), n)
	}
	return keys
}

// nestedOverREST follows the Link of a nested list to its end and returns
// the items' keys (nil if REST has no such list).
func nestedOverREST(t *testing.T, s *storyTwin, n int, l nestedList, what string) []string {
	t.Helper()
	if l.rest == "" {
		return nil
	}
	want := l.restCount(n)
	pages := s.listAll(l.rest + "?per_page=100")
	keys := field(items(pages), l.restKey)
	if len(pages) != 1+(want-1)/world.PageSize || len(keys) != want || duplicate(keys) != "" {
		t.Errorf("%s over REST: %d pages, %d items (repeated: %q); want %d distinct", what, len(pages), len(keys), duplicate(keys), want)
	}
	if (pages[0].rel("next") != "") != (want > world.PageSize) {
		t.Errorf("%s over REST: the first page's Link is %q; rel=next only if there are more than 100", what, pages[0].link)
	}
	return keys
}

// nodeFields is what a nested list's nodes select.
func nodeFields(name string) string {
	switch name {
	case "commits":
		return "commit { oid }"
	case "files":
		return "path"
	case "review threads":
		return "comments(first: 1) { nodes { databaseId } }"
	}
	return "databaseId"
}

// ---- sync-window

const syncQuery = `query($after: String) { repository(owner: "acme", name: "sync") {
	pullRequests(first: %d, after: $after, orderBy: {field: UPDATED_AT, direction: %s}) { pageInfo { hasNextPage endCursor } nodes { number updatedAt } } } }`

// Pull requests either side of a sync's edge, and five that tie on the
// same second, walked newest first and oldest first, a page at a time, on
// both APIs. Ties break by ID in the sort's direction, so the order of
// the bumps (#7, #5, #8, #4, #6) doesn't show, and pages that split the tie
// lose and repeat nothing (captured: captures/20261129T040123Z-ties/022–028).
// A sync that stops at the first pull request updated before its edge has
// everything updated at or after it.
func TestSyncWindowEdges(t *testing.T) {
	t.Parallel()
	s := newStoryTwin(t, "sync-window")
	newestFirst := []string{"8", "7", "6", "5", "4", "3", "2", "1"}
	oldestFirst := seq(1, 8)
	wantUpdated := map[string]string{"1": ts(world.SyncEdge().Add(-time.Second)), "2": ts(world.SyncEdge()), "3": ts(world.SyncEdge().Add(time.Second))}
	for _, n := range []string{"4", "5", "6", "7", "8"} {
		wantUpdated[n] = ts(world.SyncTie())
	}
	pulls := "/repos/" + world.RepoSync + "/pulls?state=all&sort=updated"

	for _, size := range []int{1, 2, 3} {
		for _, dir := range []struct {
			rest, gql string
			want      []string
		}{{"desc", "DESC", newestFirst}, {"asc", "ASC", oldestFirst}} {
			what := fmt.Sprintf("%s in pages of %d", dir.rest, size)
			rest := items(s.listAll(fmt.Sprintf("%s&direction=%s&per_page=%d", pulls, dir.rest, size)))
			wantList(t, "REST "+what, numbersOf(rest), dir.want)
			gql := nodes(s.gqlAll(fmt.Sprintf(syncQuery, size, dir.gql), "repository", "pullRequests"))
			wantList(t, "GraphQL "+what, numbersOf(gql), dir.want)
			for _, pr := range rest {
				if n := scalar(pr["number"]); scalar(pr["updated_at"]) != wantUpdated[n] {
					t.Errorf("REST %s: #%s updated %v, want %s", what, n, pr["updated_at"], wantUpdated[n])
				}
			}
			for _, pr := range gql {
				if n := scalar(pr["number"]); scalar(pr["updatedAt"]) != wantUpdated[n] {
					t.Errorf("GraphQL %s: #%s updated %v, want %s", what, n, pr["updatedAt"], wantUpdated[n])
				}
			}
		}
	}

	// The sync: newest first, stopping at the first one before the edge.
	var synced []string
	for _, pr := range items(s.listAll(pulls + "&direction=desc&per_page=2")) {
		if scalar(pr["updated_at"]) < ts(world.SyncEdge()) {
			break
		}
		synced = append(synced, scalar(pr["number"]))
	}
	wantList(t, "REST sync from the edge", synced, newestFirst[:7])
}

// Comments at the edge and in one second. `since` keeps a comment updated
// at the edge and drops one a second before; a fraction of a second rounds up
// (observed, docs/rest-pull-requests.md "Query parameters"). Five comments in
// one second on one pull request come back by ascending ID on the per-PR list
// and in GraphQL, and pages of two split them without loss (captured:
// captures/20261129T040123Z-ties/036–045). On this repository-wide list the
// ID order of same-second comments is the twin's choice: GitHub's follows no
// rule there (captured: captures/20261129T135213Z-edges/116–123; ties/047's
// agreement with ID order was luck), a declared divergence in
// internal/fidelity.
func TestSyncWindowComments(t *testing.T) {
	t.Parallel()
	s := newStoryTwin(t, "sync-window")
	repoComments := "/repos/" + world.RepoSync + "/issues/comments?sort=updated&direction=asc&per_page=100&since="
	sameSecond := make([]string, 0, 9)
	sameSecond = append(sameSecond, "Same second.", "Same second.", "Same second.", "Same second.")
	for _, who := range []string{world.Bob, world.Dana, world.Erin, world.Owner, world.Alice} {
		sameSecond = append(sameSecond, "Same second, same pull request, from "+who+".")
	}
	for _, since := range []string{ts(world.SyncEdge()), "2025-08-04T11:59:59.5Z"} {
		got := s.list(repoComments + since).items
		wantList(t, "comments since "+since, field(got, "body"), append([]string{"Edge comment 2.", "Edge comment 3."}, sameSecond...))
		if ids := field(got, "id"); !slices.IsSortedFunc(ids, cmpNumeric) {
			t.Errorf("comments since %s are not in the twin's ID order: %v", since, ids)
		}
	}
	before := field(s.list(repoComments+ts(world.SyncEdge().Add(-time.Second))).items, "body")
	if len(before) == 0 || before[0] != "Edge comment 1." {
		t.Errorf("comments since a second before the edge: %v, want Edge comment 1. first", before)
	}

	// #6's five same-second comments, two to a page.
	rest := s.listAll("/repos/" + world.RepoSync + "/issues/6/comments?per_page=2")
	gql := s.gqlAll(`query($after: String) { repository(owner: "acme", name: "sync") { pullRequest(number: 6) {
		comments(first: 2, after: $after) { pageInfo { hasNextPage endCursor } nodes { databaseId createdAt } } } } }`, "repository", "pullRequest", "comments")
	restIDs, gqlIDs := field(items(rest), "id"), field(nodes(gql), "databaseId")
	if len(rest) != 3 || len(gql) != 3 || len(restIDs) != 5 || duplicate(restIDs) != "" || !slices.IsSortedFunc(restIDs, cmpNumeric) {
		t.Errorf("#6's comments: %d REST pages, %d GraphQL pages, IDs %v; want 3 pages each of five distinct, ascending", len(rest), len(gql), restIDs)
	}
	wantList(t, "#6's comments, REST against GraphQL", restIDs, gqlIDs)
	for _, c := range nodes(gql) {
		if c["createdAt"] != ts(world.SyncTie()) {
			t.Errorf("#6's comment created %v, want all in %s", c["createdAt"], ts(world.SyncTie()))
		}
	}
}

// cmpNumeric orders decimal strings as numbers.
func cmpNumeric(a, b string) int {
	x, _ := strconv.ParseInt(a, 10, 64)
	y, _ := strconv.ParseInt(b, 10, 64)
	return int(x - y)
}

// ---- backfill

// A backfill pages every pull request by creation and buckets them into
// hourly windows [h, h+1): the empty hours are empty, a pull request at
// 09:59:59 is in 09 and one at 11:00:00 in 11, and two opened in one second
// keep ID order (by ID in the sort's direction: captured for updated, ties
// 022–028; believed for created). Windows by updatedAt differ: #1, commented
// on at 13:30, is in the otherwise empty 13:00 hour.
func TestBackfillWindows(t *testing.T) {
	t.Parallel()
	s := newStoryTwin(t, "backfill")
	byCreated := map[int][]string{9: {"1", "2"}, 10: nil, 11: {"3", "4", "5"}, 12: nil, 13: nil, 14: {"6"}, 15: {"7"}}
	byUpdated := map[int][]string{9: {"2"}, 10: nil, 11: {"3", "4", "5"}, 12: nil, 13: {"1"}, 14: {"6"}, 15: {"7"}}
	pulls := "/repos/" + world.RepoBackfill + "/pulls?state=all&per_page=3&sort="
	q := `query($after: String) { repository(owner: "acme", name: "backfill") {
		pullRequests(first: 3, after: $after, orderBy: {field: %s, direction: ASC}) { pageInfo { hasNextPage endCursor } nodes { number createdAt updatedAt } } } }`
	for _, c := range []struct {
		sort, gqlField, restTime, gqlTime string
		want                              map[int][]string
	}{
		{"created", "CREATED_AT", "created_at", "createdAt", byCreated},
		{"updated", "UPDATED_AT", "updated_at", "updatedAt", byUpdated},
	} {
		rest := items(s.listAll(pulls + c.sort + "&direction=asc"))
		gql := nodes(s.gqlAll(fmt.Sprintf(q, c.gqlField), "repository", "pullRequests"))
		for api, got := range map[string]map[int][]string{"REST": windows(t, rest, c.restTime), "GraphQL": windows(t, gql, c.gqlTime)} {
			for h := 9; h <= 15; h++ {
				wantList(t, fmt.Sprintf("%s by %s, the %02d:00 window", api, c.sort, h), got[h], c.want[h])
			}
		}
	}
	// Newest first, the same-second pair is #4 then #3 (believed: ties by ID
	// in the sort's direction, captured for updated).
	wantList(t, "REST by created, newest first", numbersOf(items(s.listAll("/repos/"+world.RepoBackfill+"/pulls?state=all&per_page=2"))), seq(7, 1))
}

// windows buckets a list into hours of BackfillDay by a time field, failing
// on one outside the day.
func windows(t *testing.T, list []map[string]any, timeField string) map[int][]string {
	t.Helper()
	out := map[int][]string{}
	for _, it := range list {
		at, err := time.Parse(time.RFC3339, scalar(it[timeField]))
		if err != nil || !at.Truncate(24*time.Hour).Equal(world.BackfillDay()) {
			t.Fatalf("#%v %s %v is not on the backfill day", it["number"], timeField, it[timeField])
		}
		out[at.Hour()] = append(out[at.Hour()], scalar(it["number"]))
	}
	return out
}

// ---- pagination-under-change

const churnQuery = `query($after: String) { repository(owner: "acme", name: "churn") {
	pullRequests(first: 2, after: $after, orderBy: {field: UPDATED_AT, direction: ASC}) { pageInfo { hasNextPage endCursor } nodes { number } } } }`

// An incremental sync pages pull requests oldest-updated first, and #1, on
// the page it has already read, is commented on before it reads the next.
// GraphQL's cursor is a key ([updatedAt, id], observed, docs/domain-pull-requests.md
// "Pagination and ordering"), so the sync goes on after #2: it misses
// nothing and meets #1 again at the end. REST's page is an offset (believed:
// its Link carries page=N, and nothing captured yet changes a list between
// pages), so #1 moving to the end shifts the rest back one and the sync
// never sees #3 in this pass. A consumer has to cope with both.
func TestPaginationUnderChangePullRequests(t *testing.T) {
	t.Parallel()
	comment := `{"actor": "bob", "type": "issue_comment_posted", "payload": {"repo": "acme/churn", "number": 1, "body": "Moved."}}`

	t.Run("GraphQL", func(t *testing.T) {
		t.Parallel()
		s := newStoryTwin(t, "pagination-under-change")
		first := connAt(t, s.gql(churnQuery, map[string]any{"after": nil}), "repository", "pullRequests")
		wantList(t, "first page", numbersOf(first.nodes), []string{"1", "2"})
		s.appendEvents(comment)
		var seen []string
		after := first.endCursor
		for {
			c := connAt(t, s.gql(churnQuery, map[string]any{"after": after}), "repository", "pullRequests")
			seen = append(seen, numbersOf(c.nodes)...)
			if !c.hasNextPage {
				break
			}
			after = c.endCursor
		}
		wantList(t, "the pages after the change", seen, []string{"3", "4", "5", "6", "1"})
	})

	t.Run("REST", func(t *testing.T) {
		t.Parallel()
		s := newStoryTwin(t, "pagination-under-change")
		first := s.list("/repos/" + world.RepoChurn + "/pulls?state=all&sort=updated&direction=asc&per_page=2")
		wantList(t, "first page", numbersOf(first.items), []string{"1", "2"})
		s.appendEvents(comment)
		var seen []string
		for p, ok := s.next(first); ok; p, ok = s.next(p) {
			seen = append(seen, numbersOf(p.items)...)
		}
		wantList(t, "the pages after the change", seen, []string{"4", "5", "6", "1"})
	})
}

// The same in a nested connection: #6's comments, two to a page, and the
// first comment (already read) is deleted before the next page. GraphQL's
// keyed cursor goes on after the second comment; REST's offset skips the
// third (believed, as above).
func TestPaginationUnderChangeComments(t *testing.T) {
	t.Parallel()
	q := `query($after: String) { repository(owner: "acme", name: "churn") { pullRequest(number: 6) {
		comments(first: 2, after: $after) { pageInfo { hasNextPage endCursor } nodes { body databaseId } } } } }`
	deleted := func(id string) string {
		return `{"actor": "bob", "type": "issue_comment_deleted", "payload": {"repo": "acme/churn", "number": 6, "comment": ` + id + `}}`
	}

	t.Run("GraphQL", func(t *testing.T) {
		t.Parallel()
		s := newStoryTwin(t, "pagination-under-change")
		first := connAt(t, s.gql(q, map[string]any{"after": nil}), "repository", "pullRequest", "comments")
		wantList(t, "first page", field(first.nodes, "body"), []string{"Comment 1.", "Comment 2."})
		s.appendEvents(deleted(scalar(first.nodes[0]["databaseId"])))
		var seen []string
		after := first.endCursor
		for {
			c := connAt(t, s.gql(q, map[string]any{"after": after}), "repository", "pullRequest", "comments")
			seen = append(seen, field(c.nodes, "body")...)
			if !c.hasNextPage {
				break
			}
			after = c.endCursor
		}
		wantList(t, "the pages after the delete", seen, []string{"Comment 3.", "Comment 4.", "Comment 5."})
	})

	t.Run("REST", func(t *testing.T) {
		t.Parallel()
		s := newStoryTwin(t, "pagination-under-change")
		first := s.list("/repos/" + world.RepoChurn + "/issues/6/comments?per_page=2")
		wantList(t, "first page", field(first.items, "body"), []string{"Comment 1.", "Comment 2."})
		s.appendEvents(deleted(scalar(first.items[0]["id"])))
		var seen []string
		for p, ok := s.next(first); ok; p, ok = s.next(p) {
			seen = append(seen, field(p.items, "body")...)
		}
		wantList(t, "the pages after the delete", seen, []string{"Comment 4.", "Comment 5."})
	})
}

// Changed files are in path order and GraphQL's cursor on them is a position,
// like REST's page (observed, docs/domain-pull-requests.md "Pagination and
// ordering"). A push that adds a.txt, which sorts before everything read, after
// the first page of two makes both APIs repeat c.txt on the next page and lose
// nothing.
func TestPaginationUnderChangeFiles(t *testing.T) {
	t.Parallel()
	push := `{"actor": "alice", "type": "commits_pushed", "payload": {"repo": "acme/churn", "branch": "five-files", "commits": [{"message": "One more", "files": [{"path": "a.txt", "content": "a\n"}]}]}}`
	want := []string{"c.txt", "d.txt", "e.txt", "f.txt"}
	q := `query($after: String) { repository(owner: "acme", name: "churn") { pullRequest(number: 6) {
		files(first: 2, after: $after) { pageInfo { hasNextPage endCursor } nodes { path } } } } }`

	t.Run("GraphQL", func(t *testing.T) {
		t.Parallel()
		s := newStoryTwin(t, "pagination-under-change")
		first := connAt(t, s.gql(q, map[string]any{"after": nil}), "repository", "pullRequest", "files")
		wantList(t, "first page", field(first.nodes, "path"), world.ChurnFiles()[:2])
		s.appendEvents(push)
		var seen []string
		after := first.endCursor
		for {
			c := connAt(t, s.gql(q, map[string]any{"after": after}), "repository", "pullRequest", "files")
			seen = append(seen, field(c.nodes, "path")...)
			if !c.hasNextPage {
				break
			}
			after = c.endCursor
		}
		wantList(t, "the pages after the push", seen, want)
	})

	t.Run("REST", func(t *testing.T) {
		t.Parallel()
		s := newStoryTwin(t, "pagination-under-change")
		first := s.list("/repos/" + world.RepoChurn + "/pulls/6/files?per_page=2")
		wantList(t, "first page", field(first.items, "filename"), world.ChurnFiles()[:2])
		s.appendEvents(push)
		var seen []string
		for p, ok := s.next(first); ok; p, ok = s.next(p) {
			seen = append(seen, field(p.items, "filename")...)
		}
		wantList(t, "the pages after the push", seen, want)
	})
}

// ---- old-commit-dates

// Commits keep their own author and committer dates, years before the push,
// whole seconds in UTC, on both APIs, in push order (not date order), with
// the same SHAs. The pull request's updatedAt is the second push's time, not
// any commit's date (captured: captures/20261129T034738Z-pr-bumps/162–176),
// so a sync by updatedAt finds it.
func TestOldCommitDates(t *testing.T) {
	t.Parallel()
	s := newStoryTwin(t, "old-commit-dates")
	h := world.History()
	first, opened := h.FirstPush, h.Opened
	// [authored, committed] in push order.
	want := [][2]string{
		{ts(h.Imported), ts(h.Imported)},
		{ts(h.Picked), ts(first)},
		{ts(first), ts(h.Skewed)},
		{ts(h.Oldest), ts(h.Oldest)},
	}
	rest := s.list("/repos/" + world.RepoHistory + "/pulls/1/commits?per_page=100").items
	gql := s.gql(`{ repository(owner: "acme", name: "history") { pullRequest(number: 1) { createdAt updatedAt
		commits(first: 100) { nodes { commit { oid authoredDate committedDate } } } } } }`, nil)
	pr := connAt(t, gql, "repository", "pullRequest", "commits")
	if len(rest) != len(want) || len(pr.nodes) != len(want) {
		t.Fatalf("%d REST commits, %d GraphQL; want %d", len(rest), len(pr.nodes), len(want))
	}
	for i, w := range want {
		c, _ := rest[i]["commit"].(map[string]any)
		author, _ := c["author"].(map[string]any)
		committer, _ := c["committer"].(map[string]any)
		node, _ := pr.nodes[i]["commit"].(map[string]any)
		got := [4]string{scalar(author["date"]), scalar(committer["date"]), scalar(node["authoredDate"]), scalar(node["committedDate"])}
		if got != [4]string{w[0], w[1], w[0], w[1]} {
			t.Errorf("commit %d: REST author %s committer %s, GraphQL authored %s committed %s; want %s and %s", i+1, got[0], got[1], got[2], got[3], w[0], w[1])
		}
		if rest[i]["sha"] != node["oid"] {
			t.Errorf("commit %d: REST sha %v, GraphQL oid %v", i+1, rest[i]["sha"], node["oid"])
		}
	}

	pull := s.get("/repos/" + world.RepoHistory + "/pulls/1")
	node := obj(t, gql, "repository", "pullRequest")
	for api, got := range map[string][2]any{"REST": {pull["created_at"], pull["updated_at"]}, "GraphQL": {node["createdAt"], node["updatedAt"]}} {
		if got != [2]any{ts(opened), ts(h.Repush)} {
			t.Errorf("%s: created %v, updated %v; want %s, %s (the second push, not a commit date)", api, got[0], got[1], ts(opened), ts(h.Repush))
		}
	}

	// A sync of what changed since the day after it was opened finds it.
	since := ts(opened.Add(24 * time.Hour))
	recent := s.list("/repos/" + world.RepoHistory + "/pulls?state=all&sort=updated&direction=desc").items
	if len(recent) != 1 || scalar(recent[0]["updated_at"]) < since {
		t.Errorf("REST newest-updated: %v, want #1 updated after %s", numbersOf(recent), since)
	}
	newest := connAt(t, s.gql(`{ repository(owner: "acme", name: "history") { pullRequests(first: 1, orderBy: {field: UPDATED_AT, direction: DESC}) { nodes { number updatedAt } } } }`, nil), "repository", "pullRequests")
	if len(newest.nodes) != 1 || scalar(newest.nodes[0]["updatedAt"]) < since {
		t.Errorf("GraphQL newest-updated: %v, want #1 updated after %s", newest.nodes, since)
	}
}

// obj reads an object at a path of field names.
func obj(t *testing.T, data map[string]any, path ...string) map[string]any {
	t.Helper()
	m := data
	for _, p := range path {
		next, ok := m[p].(map[string]any)
		if !ok {
			t.Fatalf("no object %s in %v", p, m)
		}
		m = next
	}
	return m
}
