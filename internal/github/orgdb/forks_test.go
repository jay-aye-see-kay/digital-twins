package orgdb_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// TestForksAreCountedAndKeepTheirSourcesVisibility is the oracle for fork
// rules both APIs render from the same reads of the state, which the
// agreement tests can't see: a bug here makes REST and GraphQL wrong the same
// way (card 061). The rules are from the docs and captures, not the code:
//
//   - a fork of a private repository is private, and a fork of a public
//     one public (GitHub's docs, "About permissions and visibility of
//     forks"; believed: no private fork is captured);
//   - forks_count and forkCount count every fork, whether or not the viewer
//     can see it (docs/graphql-organisation.md; captured: forks, for a
//     public fork).
func TestForksAreCountedAndKeepTheirSourcesVisibility(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	w := newWorld(t, time.Second).base() // acme/api private, acme/web public; bob a member, carol none
	w.do("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"})
	w.do("bob", orgdomain.RepoForked{Source: "acme/web", Owner: "bob", Name: "web"})
	rd := orgdb.NewReader(w.state)

	for _, c := range []struct {
		fork    string
		private bool
	}{{"bob/api", true}, {"bob/web", false}} {
		r, err := rd.Repo(ctx, "bob", c.fork)
		if err != nil {
			t.Fatalf("bob reading his fork %s: %v", c.fork, err)
		}
		want := orgdomain.Public
		if c.private {
			want = orgdomain.Private
		}
		if !r.Fork || r.Private() != c.private || r.Visibility != want {
			t.Errorf("%s: fork %v, private %v, visibility %q; want a fork, private %v, %q", c.fork, r.Fork, r.Private(), r.Visibility, c.private, want)
		}
	}
	// The private fork is hidden from someone who can't read its source.
	if _, err := rd.Repo(ctx, "carol", "bob/api"); !errors.Is(err, orgdb.ErrNotFound) {
		t.Errorf("carol reading bob/api: %v, want not found", err)
	}
	if r, err := rd.Repo(ctx, "carol", "bob/web"); err != nil || r.Private() {
		t.Errorf("carol reading bob/web: %+v, %v; want it public", r, err)
	}

	for _, source := range []string{"acme/api", "acme/web"} {
		r, err := rd.Repo(ctx, "alice", source)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := rd.ForkCount(ctx, r.ID); err != nil || n != 1 {
			t.Errorf("%s's fork count: %d, %v; want 1, its fork whatever its visibility", source, n, err)
		}
		forks, err := rd.Forks(ctx, "bob", source, orgdb.RepoQuery{Sort: orgdb.SortID, Page: first(10)})
		if err != nil || len(forks.Items) != 1 || forks.Items[0].Private() != r.Private() {
			t.Errorf("%s's forks as bob: %+v, %v; want its one fork, private as it is", source, forks.Items, err)
		}
	}
}
