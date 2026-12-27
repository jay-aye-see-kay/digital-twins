package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Reaction writes over REST (card 096), on the base world's acme/api: #14 is
// dana's open plain issue, #3 alice's pull request, which has a review
// comment. Anyone who can see the issue reacts, erin (outside acme) too.

func TestReactionWrites(t *testing.T) {
	f := newBase(t)
	const path = "/repos/acme/api/issues/14"
	reactions := func() []map[string]any { return f.get(world.Bob, path+"/reactions").list(t) }
	updated := func() string { return str(t, f.get(world.Bob, path).object(t), "updated_at") }
	before := updated()

	// A new reaction is 201 with the reaction; the same again is 200 with
	// the first (captured: issues-rest 185 and 186).
	r := f.send(http.MethodPost, world.Alice, path+"/reactions", `{"content":"+1"}`)
	wantStatus(t, r, http.StatusCreated, "")
	first := r.object(t)
	if first["content"] != "+1" || mapField(t, first, "user")["login"] != "alice" || !strings.HasPrefix(str(t, first, "node_id"), "REA_") || r.Header.Get("ETag") == "" {
		t.Errorf("created %s", r.Raw)
	}
	again := f.send(http.MethodPost, world.Alice, path+"/reactions", `{"content":"+1"}`)
	wantStatus(t, again, http.StatusOK, "")
	if got := again.object(t); got["id"] != first["id"] {
		t.Errorf("the same reaction again: %s, was %s", again.Raw, r.Raw)
	}
	bobs := f.send(http.MethodPost, world.Bob, path+"/reactions", `{"content":"heart"}`).object(t)
	wantStatus(t, f.send(http.MethodPost, world.Erin, path+"/reactions", `{"content":"eyes"}`), http.StatusCreated, "")
	if got := reactions(); len(got) != 3 {
		t.Errorf("the reactions: %d", len(got))
	}
	if roll := mapField(t, f.get(world.Bob, path).object(t), "reactions"); roll["total_count"] != float64(3) || roll["+1"] != float64(1) || roll["eyes"] != float64(1) {
		t.Errorf("the rollup: %v", roll)
	}
	// A reaction bumps nothing (captured).
	if got := updated(); got != before {
		t.Errorf("reacting moved updated_at from %s to %s", before, got)
	}

	// A content outside the eight is GitHub's schema error (captured); no
	// content, a missing issue, no credentials.
	r = f.refused(t, http.MethodPost, world.Alice, path+"/reactions", `{"content":"bogus"}`, http.StatusUnprocessableEntity)
	want := "Invalid request.\n\nbogus is not a member of [\"+1\", \"-1\", \"laugh\", \"confused\", \"heart\", \"hooray\", \"rocket\", \"eyes\"]."
	if got := str(t, r.object(t), "message"); got != want {
		t.Errorf("the message %q, want %q", got, want)
	}
	f.refused(t, http.MethodPost, world.Alice, path+"/reactions", `{}`, http.StatusUnprocessableEntity)
	f.refused(t, http.MethodPost, world.Alice, "/repos/acme/api/issues/9999/reactions", `{"content":"+1"}`, http.StatusNotFound)
	f.refused(t, http.MethodPost, world.Erin, "/repos/acme/ops/issues/1/reactions", `{"content":"+1"}`, http.StatusNotFound)
	f.refused(t, http.MethodPost, "", path+"/reactions", `{"content":"+1"}`, http.StatusUnauthorized)

	// Taking one back: another's is 403, one's own 204, once it's gone 404,
	// and one named under another issue isn't there (captured: 197 to 200).
	byID := func(id any) string { return fmt.Sprintf("%s/reactions/%v", path, id) }
	f.refused(t, http.MethodDelete, world.Dana, byID(bobs["id"]), "", http.StatusForbidden)
	f.refused(t, http.MethodDelete, world.Bob, "/repos/acme/api/issues/3/reactions/"+fmt.Sprint(bobs["id"]), "", http.StatusNotFound)
	wantStatus(t, f.send(http.MethodDelete, world.Bob, byID(bobs["id"]), ""), http.StatusNoContent, "")
	f.refused(t, http.MethodDelete, world.Bob, byID(bobs["id"]), "", http.StatusNotFound)
	if got := reactions(); len(got) != 2 {
		t.Errorf("after bob took his back: %d", len(got))
	}
}

func TestCommentAndReviewCommentReactions(t *testing.T) {
	f := newBase(t)
	// An issue comment, on the plain issue and on the pull request.
	c := f.send(http.MethodPost, world.Bob, "/repos/acme/api/issues/14/comments", `{"body":"React here"}`).object(t)
	cp := fmt.Sprintf("/repos/acme/api/issues/comments/%v", c["id"])
	r := f.send(http.MethodPost, world.Alice, cp+"/reactions", `{"content":"laugh"}`)
	wantStatus(t, r, http.StatusCreated, "")
	rid := r.object(t)["id"]
	wantStatus(t, f.send(http.MethodPost, world.Alice, cp+"/reactions", `{"content":"laugh"}`), http.StatusOK, "")
	if got := f.get(world.Bob, cp+"/reactions").list(t); len(got) != 1 {
		t.Errorf("the comment's reactions: %d", len(got))
	}
	if roll := mapField(t, f.get(world.Bob, cp).object(t), "reactions"); roll["laugh"] != float64(1) {
		t.Errorf("the rollup: %v", roll)
	}
	f.refused(t, http.MethodDelete, world.Dana, fmt.Sprintf("%s/reactions/%v", cp, rid), "", http.StatusForbidden)
	wantStatus(t, f.send(http.MethodDelete, world.Alice, fmt.Sprintf("%s/reactions/%v", cp, rid), ""), http.StatusNoContent, "")
	f.refused(t, http.MethodPost, world.Alice, "/repos/acme/api/issues/comments/999999/reactions", `{"content":"laugh"}`, http.StatusNotFound)

	// A pull request's review comment (pulled forward from milestone 4).
	items := f.get(world.Bob, "/repos/acme/api/pulls/3/comments").list(t)
	if len(items) == 0 {
		t.Fatal("acme/api#3 has no review comments")
	}
	rp := fmt.Sprintf("/repos/acme/api/pulls/comments/%v", items[0]["id"])
	r = f.send(http.MethodPost, world.Dana, rp+"/reactions", `{"content":"hooray"}`)
	wantStatus(t, r, http.StatusCreated, "")
	wantStatus(t, f.send(http.MethodPost, world.Dana, rp+"/reactions", `{"content":"hooray"}`), http.StatusOK, "")
	if got := f.get(world.Bob, rp+"/reactions").list(t); len(got) != 1 || got[0]["content"] != "hooray" {
		t.Errorf("the review comment's reactions: %v", got)
	}
	del := fmt.Sprintf("%s/reactions/%v", rp, r.object(t)["id"])
	f.refused(t, http.MethodDelete, world.Bob, del, "", http.StatusForbidden)
	wantStatus(t, f.send(http.MethodDelete, world.Dana, del, ""), http.StatusNoContent, "")
	f.refused(t, http.MethodDelete, world.Dana, del, "", http.StatusNotFound)
}

// TestReactionInLockedConversation (card 352): GitHub's docs say reactions
// are disabled for all users in a locked conversation, and nothing shows its
// answer, so making one and taking one back are not implemented, by name,
// for a reader and for someone with write, on the issue, its comment and a
// pull request's review comment. The lists still read.
func TestReactionInLockedConversation(t *testing.T) {
	f := newBase(t)
	c := f.send(http.MethodPost, world.Bob, "/repos/acme/api/issues/14/comments", `{"body":"React here"}`).object(t)
	cp := fmt.Sprintf("/repos/acme/api/issues/comments/%v", c["id"])
	mine := f.send(http.MethodPost, world.Erin, "/repos/acme/api/issues/14/reactions", `{"content":"+1"}`).object(t)
	items := f.get(world.Bob, "/repos/acme/api/pulls/3/comments").list(t)
	rp := fmt.Sprintf("/repos/acme/api/pulls/comments/%v", items[0]["id"])
	for _, n := range []string{"14", "3"} {
		wantStatus(t, f.send(http.MethodPut, world.Owner, "/repos/acme/api/issues/"+n+"/lock", ""), http.StatusNoContent, "")
	}
	const want = "not implemented: GitHub's answer to a reaction made or taken back in a locked conversation (GitHub's docs: reactions are disabled there for all users)"
	twintest.WantNothingAppended(t, f.tw, func() {
		for _, who := range []string{world.Erin, world.Alice, world.Owner} {
			for _, path := range []string{"/repos/acme/api/issues/14/reactions", cp + "/reactions", "/repos/acme/api/issues/3/reactions", rp + "/reactions"} {
				r := f.send(http.MethodPost, who, path, `{"content":"+1"}`)
				wantStatus(t, r, http.StatusNotImplemented, want)
			}
		}
		r := f.send(http.MethodDelete, world.Erin, fmt.Sprintf("/repos/acme/api/issues/14/reactions/%v", mine["id"]), "")
		wantStatus(t, r, http.StatusNotImplemented, want)
	})
	if got := f.get(world.Erin, "/repos/acme/api/issues/14/reactions").list(t); len(got) != 1 {
		t.Errorf("a locked issue's reactions: %d", len(got))
	}
	// Unlocked, it takes them again.
	wantStatus(t, f.send(http.MethodDelete, world.Owner, "/repos/acme/api/issues/14/lock", ""), http.StatusNoContent, "")
	wantStatus(t, f.send(http.MethodPost, world.Erin, "/repos/acme/api/issues/14/reactions", `{"content":"eyes"}`), http.StatusCreated, "")
}
