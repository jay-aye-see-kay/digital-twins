package orgproj_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// fiveRepos adds acme/r1..r5, all in the same second when step is 0.
func fiveRepos(w *world) {
	for i := 1; i <= 5; i++ {
		vis := orgdomain.Public
		if i%2 == 0 {
			vis = orgdomain.Private
		}
		w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: fmt.Sprintf("r%d", i), Visibility: vis})
	}
}

func repoNames(page projection.Paged[orgproj.Repo]) []string {
	out := make([]string, 0, len(page.Items))
	for _, r := range page.Items {
		out = append(out, r.Name)
	}
	return out
}

func first(n int) projection.PageArgs { return projection.PageArgs{Size: n} }

func last(n int) projection.PageArgs { return projection.PageArgs{Size: n, Backward: true} }

func rq(sort orgproj.Sort, page projection.PageArgs) orgproj.RepoQuery {
	return orgproj.RepoQuery{Sort: sort, Page: page}
}

// pageAll reads every page of acme's repositories and returns the names in order.
func pageAll(t *testing.T, rd *orgproj.Reader, v orgproj.Viewer, q orgproj.RepoQuery) []string {
	t.Helper()
	var all []string
	for range 50 {
		page, err := rd.OwnerRepos(context.Background(), v, "acme", q)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, repoNames(page)...)
		if !page.HasNext {
			return all
		}
		q.Page.After = page.EndCursor
	}
	t.Fatal("pagination did not end")
	return nil
}

func TestOwnerReposKeysetPagination(t *testing.T) {
	t.Parallel()

	// Step 0 puts every repository in one second, so the ID tie-break decides.
	w := newWorld(t, 0).base()
	fiveRepos(w)
	rd := orgproj.NewReader(w.proj)
	ctx := context.Background()

	if got, want := pageAll(t, rd, "alice", rq(orgproj.SortCreated, first(2))), []string{"api", "web", "r1", "r2", "r3", "r4", "r5"}; !slices.Equal(got, want) {
		t.Errorf("created asc, one second: %v, want %v", got, want)
	}
	if got, want := pageAll(t, rd, "alice", rq(orgproj.SortID, first(2))), []string{"api", "web", "r1", "r2", "r3", "r4", "r5"}; !slices.Equal(got, want) {
		t.Errorf("default order: %v, want %v", got, want)
	}
	desc := rq(orgproj.SortCreated, first(3))
	desc.Descending = true
	if got, want := pageAll(t, rd, "alice", desc), []string{"r5", "r4", "r3", "r2", "r1", "web", "api"}; !slices.Equal(got, want) {
		t.Errorf("created desc: %v, want %v", got, want)
	}
	if got, want := pageAll(t, rd, "alice", rq(orgproj.SortFullName, first(100))), []string{"api", "r1", "r2", "r3", "r4", "r5", "web"}; !slices.Equal(got, want) {
		t.Errorf("full name: %v, want %v", got, want)
	}
	// Nothing was pushed, so the pushed sort falls back to the ID tie-break.
	pushed := rq(orgproj.SortPushed, first(4))
	pushed.Descending = true
	if got, want := pageAll(t, rd, "alice", pushed), []string{"r5", "r4", "r3", "r2", "r1", "web", "api"}; !slices.Equal(got, want) {
		t.Errorf("pushed desc: %v, want %v", got, want)
	}

	// Viewers see their own subset, with correct page edges.
	if got, want := pageAll(t, rd, "carol", rq(orgproj.SortCreated, first(2))), []string{"web", "r1", "r3", "r5"}; !slices.Equal(got, want) {
		t.Errorf("carol sees %v, want %v", got, want)
	}
	if got := pageAll(t, rd, "", rq(orgproj.SortCreated, first(1))); len(got) != 4 {
		t.Errorf("anonymous sees %v, want the four public repositories", got)
	}
	page, err := rd.OwnerRepos(ctx, "alice", "ACME", rq(orgproj.SortCreated, first(7)))
	if err != nil || page.HasNext || len(page.Items) != 7 || page.Total != 7 {
		t.Errorf("exactly one full page: %v, hasNext %v, %d repos of %d", err, page.HasNext, len(page.Items), page.Total)
	}
	page, err = rd.OwnerRepos(ctx, "alice", "nobody", rq(orgproj.SortCreated, first(7)))
	if err != nil || page.HasNext || len(page.Items) != 0 || page.EndCursor != "" || page.Total != 0 {
		t.Errorf("unknown owner: %v %+v", err, page)
	}
}

func TestOwnerReposSortsByTimestamps(t *testing.T) {
	t.Parallel()

	w := newWorld(t, time.Second).base()
	fiveRepos(w)
	// Wait for the last repository's set-up (orgdomain.SetupTime), which is
	// its updated_at; then touching r2 makes it the most recently updated.
	w.do("bob", orgdomain.UserProfileChanged{Login: "bob", Name: new("Bob")})
	w.do("bob", orgdomain.UserProfileChanged{Login: "bob", Name: new("Robert")})
	w.do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/r2", Description: new("touched")})
	w.do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/api", Description: new("touched")})
	rd := orgproj.NewReader(w.proj)
	q := rq(orgproj.SortUpdated, first(3))
	q.Descending = true
	got := pageAll(t, rd, "alice", q)
	if want := []string{"api", "r2", "r5", "r4", "r3", "r1", "web"}; !slices.Equal(got, want) {
		t.Errorf("updated desc: %v, want %v", got, want)
	}
}

// TestPaginationUnderChange exercises the keyset property: a repository
// created after the first page appears on a later page, one made private
// disappears, and none is duplicated or skipped otherwise.
func TestPaginationUnderChange(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	fiveRepos(w)
	rd := orgproj.NewReader(w.proj)
	q := rq(orgproj.SortCreated, first(3))
	page1, err := rd.OwnerRepos(ctx, "carol", "acme", q) // sees web, r1, r3, r5
	if err != nil {
		t.Fatal(err)
	}
	if got, want := repoNames(page1), []string{"web", "r1", "r3"}; !slices.Equal(got, want) || !page1.HasNext {
		t.Fatalf("first page %v, hasNext %v", got, page1.HasNext)
	}
	w.do("alice", orgdomain.RepoCreated{Owner: "acme", Name: "late", Visibility: orgdomain.Public})
	w.do("alice", orgdomain.RepoVisibilityChanged{Repo: "acme/r5", Visibility: orgdomain.Private})
	w.do("alice", orgdomain.RepoVisibilityChanged{Repo: "acme/r1", Visibility: orgdomain.Private}) // already read: no gap, no repeat
	q.Page.After = page1.EndCursor
	page2, err := rd.OwnerRepos(ctx, "carol", "acme", q)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := repoNames(page2), []string{"late"}; !slices.Equal(got, want) || page2.HasNext || !page2.HasPrevious {
		t.Errorf("second page %v, %+v; want just the new repository", got, page2.PageInfo)
	}
	if page2.Total != 3 { // web, r3 and late: r1 and r5 went private
		t.Errorf("total %d, want 3 (web, r3 and late)", page2.Total)
	}
}

func TestOwnerReposRejectsBadInput(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	rd := orgproj.NewReader(newWorld(t, time.Second).base().proj)
	timeCursor := projection.Cursor{Key: "2026-01-01T00:00:00Z", HasKey: true, ID: 3}.Encode()
	idCursor := projection.Cursor{ID: 3}.Encode()
	for _, c := range []struct {
		name string
		q    orgproj.RepoQuery
		want error
	}{
		{"negative", rq(orgproj.SortCreated, first(-1)), projection.ErrPageSize},
		{"bad sort", rq("nonsense", first(1)), orgproj.ErrSort},
		{"garbage cursor", rq(orgproj.SortCreated, projection.PageArgs{Size: 1, After: "!!"}), projection.ErrCursor},
		{"garbage before", rq(orgproj.SortCreated, projection.PageArgs{Size: 1, Backward: true, Before: "!!"}), projection.ErrCursor},
		{"an id cursor for a keyed sort", rq(orgproj.SortCreated, projection.PageArgs{Size: 1, After: idCursor}), projection.ErrCursor},
		{"a keyed cursor for the default order", rq(orgproj.SortID, projection.PageArgs{Size: 1, After: timeCursor}), projection.ErrCursor},
		{"a name cursor for a time sort", rq(orgproj.SortUpdated, projection.PageArgs{Size: 1, After: projection.Cursor{Key: "web", HasKey: true, ID: 3}.Encode()}), projection.ErrCursor},
	} {
		if _, err := rd.OwnerRepos(ctx, "alice", "acme", c.q); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	// A cursor of another keyed sort is accepted and read as a position in
	// this one, as GitHub does for cursors of the same shape (observed
	// 2026-11-29 with a name cursor under CREATED_AT, which GitHub accepts).
	if _, err := rd.OwnerRepos(ctx, "alice", "acme", rq(orgproj.SortUpdated, projection.PageArgs{Size: 1, After: timeCursor})); err != nil {
		t.Errorf("a created cursor under the updated sort: %v", err)
	}
}

func TestCursorIsGitHubs(t *testing.T) {
	t.Parallel()

	// Observed 2026-11-29 on api.github.com: the cursors of the test org's
	// first repository, sandbox-a (database ID 1475519025, created
	// 2026-11-28T11:44:42Z, listed by NAME as "sandbox-a"), by default order and by
	// CREATED_AT and NAME.
	for _, c := range []struct {
		cursor projection.Cursor
		want   string
	}{
		{projection.Cursor{ID: 1475519025}, "Y3Vyc29yOnYyOpHOV_KiMQ=="},
		{projection.Cursor{Key: "2026-11-28T11:44:42Z", HasKey: true, ID: 1475519025}, "Y3Vyc29yOnYyOpK0MjAyNi0xMS0yOFQxMTo0NDo0MlrOV_KiMQ=="},
		{projection.Cursor{Key: "sandbox-a", HasKey: true, ID: 1475519025}, "Y3Vyc29yOnYyOpKpc2FuZGJveC1hzlfyojE="},
		{projection.Cursor{ID: 362305765}, "Y3Vyc29yOnYyOpHOFZhY5Q=="}, // ghtwin-admin, the first member
	} {
		if got := c.cursor.Encode(); got != c.want {
			t.Errorf("%+v encodes to %s, GitHub's is %s", c.cursor, got, c.want)
		}
		if got, err := projection.DecodeCursor(c.want); err != nil || got != c.cursor {
			t.Errorf("decoding GitHub's %s: %+v, %v", c.want, got, err)
		}
	}
}

func TestCursorRoundTrips(t *testing.T) {
	t.Parallel()

	long := string(make([]byte, 120))
	for _, c := range []projection.Cursor{
		{ID: 1}, {ID: 1 << 40},
		{Key: "2026-01-01T00:00:00Z", HasKey: true, ID: 42},
		{Key: "", HasKey: true, ID: 7},
		{Key: "a:b", HasKey: true, ID: 8},
		{Key: long, HasKey: true, ID: 9},
	} {
		got, err := projection.DecodeCursor(c.Encode())
		if err != nil || got != c {
			t.Errorf("round trip of %+v: %+v, %v", c, got, err)
		}
	}
	for _, bad := range []string{"", "!!", "bm9jb2xvbg==", "YTpi", "Y3Vyc29yOnYyOg==", "Y3Vyc29yOnYyOpOAgA=="} {
		if _, err := projection.DecodeCursor(bad); !errors.Is(err, projection.ErrCursor) {
			t.Errorf("DecodeCursor(%q): %v, want ErrCursor", bad, err)
		}
	}
}

// pageInfo is the flags GitHub reports (observed 2026-11-29 for each of the
// forms below on the test org's four repositories: see docs/domain.md
// "Pagination").
func TestPageInfoFollowsGitHub(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	fiveRepos(w) // api web r1 r2 r3 r4 r5
	rd := orgproj.NewReader(w.proj)
	all, err := rd.OwnerRepos(ctx, "alice", "acme", rq(orgproj.SortID, first(100)))
	if err != nil {
		t.Fatal(err)
	}
	c := all.Cursors // c[0] is api ... c[6] is r5

	for _, tc := range []struct {
		name       string
		page       projection.PageArgs
		want       []string
		next, prev bool
	}{
		{"first 2", projection.PageArgs{Size: 2}, []string{"api", "web"}, true, false},
		{"first 7", projection.PageArgs{Size: 7}, []string{"api", "web", "r1", "r2", "r3", "r4", "r5"}, false, false},
		{"first 0", projection.PageArgs{Size: 0}, nil, true, false},
		{"last 0", projection.PageArgs{Size: 0, Backward: true}, nil, false, true},
		{"last 2", last(2), []string{"r4", "r5"}, false, true},
		{"first 2 after the first", projection.PageArgs{Size: 2, After: c[0]}, []string{"web", "r1"}, true, true},
		{"first 2 before the third", projection.PageArgs{Size: 2, Before: c[2]}, []string{"api", "web"}, false, false},
		{"last 2 after the first", projection.PageArgs{Size: 2, Backward: true, After: c[0]}, []string{"r4", "r5"}, false, true},
		{"last 6 after the first", projection.PageArgs{Size: 6, Backward: true, After: c[0]}, []string{"web", "r1", "r2", "r3", "r4", "r5"}, false, false},
		{"last 2 before the third", projection.PageArgs{Size: 2, Backward: true, Before: c[2]}, []string{"api", "web"}, true, false},
		{"last 1 before the third", projection.PageArgs{Size: 1, Backward: true, Before: c[2]}, []string{"web"}, true, true},
		{"first 1 after and before", projection.PageArgs{Size: 1, After: c[0], Before: c[4]}, []string{"web"}, true, false},
		{"first 3 after and before", projection.PageArgs{Size: 3, After: c[0], Before: c[4]}, []string{"web", "r1", "r2"}, false, false},
		{"last 1 after and before", projection.PageArgs{Size: 1, Backward: true, After: c[0], Before: c[4]}, []string{"r2"}, false, true},
		{"first after the last", projection.PageArgs{Size: 2, After: c[6]}, nil, false, true},
		{"last before the first", projection.PageArgs{Size: 2, Backward: true, Before: c[0]}, nil, true, false},
	} {
		page, err := rd.OwnerRepos(ctx, "alice", "acme", rq(orgproj.SortID, tc.page))
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		got := repoNames(page)
		if len(got) == 0 {
			got = nil
		}
		if !slices.Equal(got, tc.want) || page.HasNext != tc.next || page.HasPrevious != tc.prev {
			t.Errorf("%s: %v next %v prev %v; want %v next %v prev %v", tc.name, got, page.HasNext, page.HasPrevious, tc.want, tc.next, tc.prev)
		}
		if (len(got) == 0) != (page.StartCursor == "" && page.EndCursor == "") {
			t.Errorf("%s: cursors %q %q for %d items", tc.name, page.StartCursor, page.EndCursor, len(got))
		}
		if page.Total != 7 {
			t.Errorf("%s: total %d, want 7 whatever the window", tc.name, page.Total)
		}
	}
}

func TestBackwardPaging(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, 0).base()
	fiveRepos(w) // api web r1 r2 r3 r4 r5, one second
	rd := orgproj.NewReader(w.proj)

	for _, desc := range []bool{false, true} {
		q := orgproj.RepoQuery{Sort: orgproj.SortCreated, Descending: desc, Page: last(3)}
		fwd := orgproj.RepoQuery{Sort: orgproj.SortCreated, Descending: desc, Page: first(100)}
		forward := pageAll(t, rd, "alice", fwd)
		// Page backward from the end with last 3; the pages, put back in
		// order, must rebuild the whole listing with no gap or repeat.
		var got []string
		for range 10 {
			page, err := rd.OwnerRepos(ctx, "alice", "acme", q)
			if err != nil {
				t.Fatal(err)
			}
			got = append(repoNames(page), got...)
			if !page.HasPrevious {
				break
			}
			q.Page.Before = page.StartCursor
		}
		if !slices.Equal(got, forward) {
			t.Errorf("descending %v: backward gave %v, forward %v", desc, got, forward)
		}
	}
}

func TestEdgeCursorsResumePaging(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	fiveRepos(w)
	w.do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/r1", Description: new("touched")})
	rd := orgproj.NewReader(w.proj)
	for _, s := range []orgproj.Sort{orgproj.SortID, orgproj.SortCreated, orgproj.SortUpdated, orgproj.SortPushed, orgproj.SortName, orgproj.SortFullName, orgproj.SortStars} {
		page, err := rd.OwnerRepos(ctx, "alice", "acme", rq(s, first(100)))
		if err != nil {
			t.Fatal(err)
		}
		// The cursor of every edge, used as After, gives exactly the edges after it.
		for i, cursor := range page.Cursors {
			rest, err := rd.OwnerRepos(ctx, "alice", "acme", rq(s, projection.PageArgs{Size: 100, After: cursor}))
			if err != nil {
				t.Fatal(err)
			}
			if got, want := repoNames(rest), repoNames(projection.Paged[orgproj.Repo]{Items: page.Items[i+1:]}); !slices.Equal(got, want) {
				t.Errorf("sort %s after %s: %v, want %v", s, page.Items[i].Name, got, want)
			}
		}
		if page.StartCursor != page.Cursors[0] || page.EndCursor != page.Cursors[len(page.Cursors)-1] {
			t.Errorf("sort %s: start and end cursors don't match the edges", s)
		}
	}
}

// TestNameAndFullNameSortsDiffer: GraphQL NAME orders by repository name and
// REST full_name by owner/name, which differ once a listing crosses owners
// (see TestUserRepos). OwnerRepos lists one owner, where they agree, but the
// keys are different expressions.
func TestNameAndFullNameSortsDiffer(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	rd := orgproj.NewReader(newWorld(t, time.Second).base().proj)
	byName, err := rd.OwnerRepos(ctx, "alice", "acme", rq(orgproj.SortName, first(2)))
	if err != nil {
		t.Fatal(err)
	}
	byFull, err := rd.OwnerRepos(ctx, "alice", "acme", rq(orgproj.SortFullName, first(2)))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(repoNames(byName), repoNames(byFull)) || byName.EndCursor == byFull.EndCursor {
		t.Errorf("within one owner the orders agree and the cursors differ: %v %v", repoNames(byName), repoNames(byFull))
	}
	c, err := projection.DecodeCursor(byName.EndCursor)
	if err != nil || c.Key != "web" && c.Key != "api" {
		t.Errorf("a name cursor holds the lowercase name, got %+v (%v)", c, err)
	}
	c, err = projection.DecodeCursor(byFull.EndCursor)
	if err != nil || c.Key != "acme/web" && c.Key != "acme/api" {
		t.Errorf("a full-name cursor holds owner/name, got %+v (%v)", c, err)
	}
}

func TestOwnerReposFilters(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base()
	fiveRepos(w) // api(private) web(public) r1 r3 r5 public, r2 r4 private
	w.do("bob", orgdomain.RepoForked{Source: "acme/web", Owner: "bob", Name: "web-fork"})
	w.do("alice", orgdomain.RepoArchived{Repo: "acme/r1"})
	w.do("alice", orgdomain.RepoSettingsChanged{Repo: "acme/r3", HasIssues: new(false)})
	rd := orgproj.NewReader(w.proj)
	yes, no := true, false
	list := func(f orgproj.RepoFilter) []string {
		t.Helper()
		page, err := rd.OwnerRepos(ctx, "alice", "acme", orgproj.RepoQuery{Sort: orgproj.SortID, Filter: f, Page: first(100)})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != len(page.Items) {
			t.Errorf("total %d for %d items", page.Total, len(page.Items))
		}
		return repoNames(page)
	}
	for _, tc := range []struct {
		name string
		f    orgproj.RepoFilter
		want []string
	}{
		{"all", orgproj.RepoFilter{}, []string{"api", "web", "r1", "r2", "r3", "r4", "r5"}},
		{"public", orgproj.RepoFilter{Visibility: orgdomain.Public}, []string{"web", "r1", "r3", "r5"}},
		{"private", orgproj.RepoFilter{Visibility: orgdomain.Private}, []string{"api", "r2", "r4"}},
		{"no forks in acme", orgproj.RepoFilter{IsFork: &yes}, nil},
		{"not forks", orgproj.RepoFilter{IsFork: &no}, []string{"api", "web", "r1", "r2", "r3", "r4", "r5"}},
		{"archived", orgproj.RepoFilter{IsArchived: &yes}, []string{"r1"}},
		{"not archived and public", orgproj.RepoFilter{IsArchived: &no, Visibility: orgdomain.Public}, []string{"web", "r3", "r5"}},
		{"issues off", orgproj.RepoFilter{HasIssues: &no}, []string{"r3"}},
	} {
		if got := list(tc.f); !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	forks, err := rd.OwnerRepos(ctx, "bob", "bob", orgproj.RepoQuery{Sort: orgproj.SortID, Filter: orgproj.RepoFilter{IsFork: &yes}, Page: first(10)})
	if err != nil || !slices.Equal(repoNames(forks), []string{"web-fork"}) {
		t.Errorf("bob's forks: %v, %v", repoNames(forks), err)
	}
}
