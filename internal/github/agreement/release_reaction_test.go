package agreement

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// releaseReactionBumpCases are a reaction to a release, made and taken back (card 356):
// it moves nothing, as on any subject.
func releaseReactionBumpCases() []bumpCase {
	reacted := func(b *bumpRun) float64 {
		return num(obj(list(b.cl.get(b.owner, "/repos/acme/api/releases").body)[0])["id"])
	}
	return []bumpCase{
		{
			name: "a release reacted to", typ: "release_reaction_added",
			setup: []eventlog.Draft{eventlog.By("alice", prdomain.ReleaseCreated{Repo: "acme/api", TagName: "bump-reacted"})},
			event: func(b *bumpRun) []eventlog.Draft {
				return []eventlog.Draft{eventlog.By("dana", prdomain.ReleaseReactionAdded{Repo: "acme/api", Release: int64(reacted(b)), Content: prdomain.Hooray})}
			}, want: nothing,
		},
		{name: "and the reaction taken back", typ: "release_reaction_removed", event: func(b *bumpRun) []eventlog.Draft {
			return []eventlog.Draft{eventlog.By("dana", prdomain.ReleaseReactionRemoved{Repo: "acme/api", Release: int64(reacted(b)), Content: prdomain.Hooray})}
		}, want: nothing},
	}
}

// TestReleaseReactionWritesReadBack (card 356): a reaction to a release made and taken
// back over REST. GraphQL has no release yet, so what must agree is REST with itself:
// the list of reactions and the rollup in each read of the release.
func TestReleaseReactionWritesReadBack(t *testing.T) {
	t.Parallel()
	w := newRefWriter(t)
	releases := "/repos/" + refRepo + "/releases"
	send := func(step, method, path, body string, status int) map[string]any {
		t.Helper()
		r := w.cl.send(method, path, w.owen.Token, "", body)
		if r.status != status {
			t.Fatalf("%s: %d %s", step, r.status, r.raw)
		}
		return obj(r.body)
	}
	rel := send("a release", http.MethodPost, releases, `{"tag_name":"w-reacted"}`, http.StatusCreated)
	one := fmt.Sprintf("%s/%.0f", releases, num(rel["id"]))
	agrees := func(step string, want int) {
		t.Helper()
		listed := len(list(w.cl.get(w.owen, one+"/reactions").body))
		for _, path := range []string{one, releases + "/latest", releases + "/tags/w-reacted"} {
			got := obj(w.cl.get(w.owen, path).body)
			_, has := got["reactions"]
			if n := int(num(obj(got["reactions"])["total_count"])); n != want || listed != want || has != (want > 0) {
				t.Errorf("%s: %s counts %d and the list has %d, want %d", step, path, n, listed, want)
			}
		}
	}
	agrees("before", 0)
	rc := send("react", http.MethodPost, one+"/reactions", `{"content":"rocket"}`, http.StatusCreated)
	send("react again", http.MethodPost, one+"/reactions", `{"content":"rocket"}`, http.StatusOK)
	send("another", http.MethodPost, one+"/reactions", `{"content":"heart"}`, http.StatusCreated)
	agrees("two reactions", 2)
	if r := w.cl.send(http.MethodDelete, fmt.Sprintf("%s/reactions/%.0f", one, num(rc["id"])), w.owen.Token, "", ""); r.status != http.StatusNoContent {
		t.Fatalf("unreact: %d %s", r.status, r.raw)
	}
	agrees("one taken back", 1)
}
