package rest

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Commit search over REST (card 112), on the base world: dana reads acme's
// repositories, erin is outside acme.

func searchCommits(t *testing.T, f *fixture, v, q string, extra ...string) []string {
	t.Helper()
	path := "/search/commits?q=" + url.QueryEscape(q)
	if len(extra) > 0 {
		path += "&" + strings.Join(extra, "&")
	}
	return searchNames(t, f.get(v, path), "sha")
}

// TestSearchCommits: a repo: scope finds its default branch's history,
// newest first; a keyword its messages; hash:, author-date sorts and the
// item's shape; scopes the viewer can't read are the 422, and what isn't
// modelled is a 501.
func TestSearchCommits(t *testing.T) {
	f := readBase(t)
	log := f.get(world.Dana, "/repos/acme/api/commits?per_page=100")
	wantStatus(t, log, http.StatusOK, "")
	commits := log.list(t)
	shas := make([]string, 0, len(commits))
	for _, c := range commits {
		shas = append(shas, str(t, c, "sha"))
	}
	if got := searchCommits(t, f, world.Dana, "repo:acme/api"); !slices.Equal(got, shas) {
		t.Errorf("repo:acme/api: %v, want %v", got, shas)
	}
	first := commits[0]
	word := strings.Fields(str(t, sub(t, first, "commit"), "message"))[0]
	if got := searchCommits(t, f, world.Dana, "repo:acme/api "+word); !slices.Contains(got, shas[0]) {
		t.Errorf("keyword %q: %v", word, got)
	}
	if got := searchCommits(t, f, world.Dana, "repo:acme/api -"+word); slices.Contains(got, shas[0]) {
		t.Errorf("-keyword %q: %v", word, got)
	}
	if got := searchCommits(t, f, world.Dana, "hash:"+shas[0][:10]); !slices.Equal(got, shas[:1]) {
		t.Errorf("hash: %v", got)
	}
	asc := searchCommits(t, f, world.Dana, "repo:acme/api", "sort=author-date", "order=asc")
	if len(asc) != len(shas) || asc[len(asc)-1] != shas[0] {
		t.Errorf("author-date asc: %v", asc)
	}
	r := f.get(world.Dana, "/search/commits?q=hash:"+shas[0])
	item, ok := subs(t, r.object(t), "items")[0].(map[string]any)
	if !ok {
		t.Fatalf("items: %s", r.Raw)
	}
	if str(t, sub(t, item, "repository"), "full_name") != "acme/api" || item["score"] == nil || str(t, item, "node_id") != str(t, first, "node_id") {
		t.Errorf("item: %s", r.Raw)
	}
	ops := f.get(world.Alice, "/repos/acme/ops/commits")
	wantStatus(t, ops, http.StatusOK, "")
	opsSHA := str(t, ops.list(t)[0], "sha")
	if got := searchCommits(t, f, world.Alice, "hash:"+opsSHA); !slices.Contains(got, opsSHA) {
		t.Errorf("alice doesn't find acme/ops's commit: %v", got)
	}
	if got := searchCommits(t, f, world.Erin, "hash:"+opsSHA); len(got) != 0 {
		t.Errorf("erin finds a private commit: %v", got)
	}
	if r := f.get(world.Erin, "/search/commits?q=repo:acme/ops"); r.Status != http.StatusUnprocessableEntity {
		t.Errorf("erin's repo:acme/ops: %d %s", r.Status, r.Raw)
	}
	for _, q := range []string{"path:README.md", "hash:abc", "merge:maybe"} {
		if r := f.get(world.Dana, "/search/commits?q="+url.QueryEscape(q)); r.Status != http.StatusNotImplemented {
			t.Errorf("%s: %d %s", q, r.Status, r.Raw)
		}
	}
	if r := f.get(world.Dana, "/search/commits?q=api&sort=stars"); r.Status != http.StatusNotImplemented {
		t.Errorf("sort=stars: %d %s", r.Status, r.Raw)
	}
}
