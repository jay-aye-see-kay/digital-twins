package rest

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// pullMergeRefs reads each pull request of acme/api, in number order.
func (f *fixture) pullMergeRefs(t *testing.T) []map[string]any {
	t.Helper()
	pulls := f.get(world.Dana, "/repos/acme/api/pulls?state=all&per_page=100").list(t)
	out := make([]map[string]any, 0, len(pulls))
	for _, p := range pulls {
		out = append(out, f.get(world.Dana, "/repos/acme/api/pulls/"+strconv.Itoa(num(t, p, "number"))).object(t))
	}
	slices.SortFunc(out, func(a, b map[string]any) int { return num(t, a, "number") - num(t, b, "number") })
	return out
}

// checkTestMerge checks an open pull request's merge ref: in the refs API
// and the listing, and as a revision and by SHA, the test merge commit with
// the head as its second parent.
func (f *fixture) checkTestMerge(t *testing.T, p map[string]any, sha string, listed map[string]string) {
	t.Helper()
	n := num(t, p, "number")
	ref := fmt.Sprintf("refs/pull/%d/merge", n)
	r := f.get(world.Dana, "/repos/acme/api/git/ref/"+ref[len("refs/"):])
	wantStatus(t, r, http.StatusOK, "")
	if got := str(t, sub(t, r.object(t), "object"), "sha"); got != sha || listed[ref] != sha {
		t.Errorf("#%d: %s = %s, listed %s, merge_commit_sha %s", n, ref, got, listed[ref], sha)
	}
	head := str(t, sub(t, p, "head"), "sha")
	for _, rev := range []string{ref, sha} {
		c := f.get(world.Dana, "/repos/acme/api/commits/"+rev)
		wantStatus(t, c, http.StatusOK, "")
		m := c.object(t)
		var parents []string
		for _, x := range subs(t, m, "parents") {
			o, ok := x.(map[string]any)
			if !ok {
				t.Fatalf("a parent: %v", x)
			}
			parents = append(parents, str(t, o, "sha"))
		}
		if str(t, m, "sha") != sha || len(parents) != 2 || parents[1] != head {
			t.Errorf("#%d commits/%s: sha %s parents %v, want %s with head %s", n, rev, str(t, m, "sha"), parents, sha, head)
		}
	}
}

// TestPullMergeRefs: refs/pull/N/merge is an open pull request's test merge,
// REST's merge_commit_sha, in the refs API and as a revision, with parents
// the base's tip and the head; a closed or merged pull request, or one that
// conflicts, has none; a close drops it and a reopen makes it again (card
// 137, believed).
func TestPullMergeRefs(t *testing.T) {
	f := newBase(t)
	listed := map[string]string{}
	for _, g := range f.get(world.Dana, "/repos/acme/api/git/matching-refs/pull/").list(t) {
		listed[str(t, g, "ref")] = str(t, sub(t, g, "object"), "sha")
	}
	var clean, without int
	for _, p := range f.pullMergeRefs(t) {
		n := num(t, p, "number")
		sha, _ := p["merge_commit_sha"].(string)
		if p["state"] == "open" && sha != "" {
			f.checkTestMerge(t, p, sha, listed)
			if clean == 0 {
				clean = n
			}
			continue
		}
		without++
		wantStatus(t, f.get(world.Dana, fmt.Sprintf("/repos/acme/api/git/ref/pull/%d/merge", n)), http.StatusNotFound, "Not Found")
		if _, ok := listed[fmt.Sprintf("refs/pull/%d/merge", n)]; ok {
			t.Errorf("#%d (%v, merge_commit_sha %q): its merge ref is listed", n, p["state"], sha)
		}
	}
	if clean == 0 || without == 0 {
		t.Fatalf("acme/api: first pull request with a test merge #%d, %d without; want some of each", clean, without)
	}

	// Closed: gone. Reopened: back, made again (mergeable reads null at
	// first after a reopen, so the ref waits for the test merge as
	// merge_commit_sha does: with the base world's delays of 0, at once).
	path := fmt.Sprintf("/repos/acme/api/pulls/%d", clean)
	refPath := fmt.Sprintf("/repos/acme/api/git/ref/pull/%d/merge", clean)
	wantStatus(t, f.send(http.MethodPatch, world.Owner, path, `{"state":"closed"}`), http.StatusOK, "")
	wantStatus(t, f.get(world.Dana, refPath), http.StatusNotFound, "Not Found")
	if refs := f.get(world.Dana, "/repos/acme/api/git/matching-refs/pull/").list(t); slices.ContainsFunc(refs, func(g map[string]any) bool {
		return g["ref"] == fmt.Sprintf("refs/pull/%d/merge", clean)
	}) {
		t.Errorf("#%d closed: its merge ref is still listed", clean)
	}
	wantStatus(t, f.send(http.MethodPatch, world.Owner, path, `{"state":"open"}`), http.StatusOK, "")
	sha := str(t, f.get(world.Dana, path).object(t), "merge_commit_sha")
	r := f.get(world.Dana, refPath)
	wantStatus(t, r, http.StatusOK, "")
	if got := str(t, sub(t, r.object(t), "object"), "sha"); got != sha {
		t.Errorf("#%d reopened: refs/pull/%d/merge = %s, merge_commit_sha %s", clean, clean, got, sha)
	}
}
