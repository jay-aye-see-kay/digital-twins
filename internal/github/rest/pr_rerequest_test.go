package rest

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Reviews asked again over REST (card 127: pulls/rerequest-reviewers), in
// the base world: dana reviewed acme/api#7 and isn't asked; bob hasn't.
// Believed throughout: no capture sends it.

const rerequest7 = "/repos/acme/api/pulls/7/requested_reviewers/rerequest"

// TestPullRequestRerequest: asking a user who has reviewed to review again
// is the domain's pr_review_requested, as GraphQL's rerequestReviews
// appends it, answered 201 with the pull request as pulls/request-reviewers
// answers it and its URL in Location; dana is then asked.
func TestPullRequestRerequest(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.send(http.MethodPost, world.Alice, rerequest7, `{"reviewers":["DANA","dana"]}`)
	}, twintest.Want{Actor: world.Alice, Payload: prdomain.PRReviewRequested{Repo: "acme/api", Number: 7, Reviewer: "dana"}})
	wantStatus(t, r, http.StatusCreated, "")
	o := r.object(t)
	if got := requestedLogins(t, o["requested_reviewers"]); len(got) != 1 || got[0] != "dana" {
		t.Errorf("requested_reviewers %v", got)
	}
	if loc := r.Header.Get("Location"); !strings.HasSuffix(loc, "/repos/acme/api/pulls/7") {
		t.Errorf("Location %q", loc)
	}
	listed := f.get(world.Alice, reviewers7).object(t)
	if got := requestedLogins(t, listed["users"]); len(got) != 1 || got[0] != "dana" {
		t.Errorf("the list: %v", got)
	}
}

// TestPullRequestRerequestRefusals: each case GitHub's answer to isn't
// captured, refused with a 501 naming it before anything is appended; no
// write and an unknown pull request answer as pulls/request-reviewers does.
func TestPullRequestRerequestRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	for _, c := range []struct {
		name, login, path, body, says string
		status                        int
	}{
		{"a user who hasn't reviewed", world.Alice, rerequest7, `{"reviewers":["bob"]}`, "hasn't reviewed", http.StatusNotImplemented},
		{"one of two who hasn't reviewed", world.Alice, rerequest7, `{"reviewers":["dana","bob"]}`, "hasn't reviewed", http.StatusNotImplemented},
		{"a team no review was made for", world.Alice, rerequest7, `{"reviewers":["dana"],"team_reviewers":["engineering"]}`, "the team engineering, who hasn't reviewed", http.StatusNotImplemented},
		{"nobody", world.Alice, rerequest7, `{}`, "naming no reviewer", http.StatusNotImplemented},
		{"no body", world.Alice, rerequest7, ``, "naming no reviewer", http.StatusNotImplemented},
		{"a caller without write", world.Dana, rerequest7, `{"reviewers":["dana"]}`, "without write", http.StatusNotImplemented},
		{"a pull request that isn't", world.Alice, "/repos/acme/api/pulls/999/requested_reviewers/rerequest", `{"reviewers":["dana"]}`, "", http.StatusNotFound},
		{"a private repository erin can't see", world.Erin, "/repos/acme/ops/pulls/2/requested_reviewers/rerequest", `{"reviewers":["bob"]}`, "", http.StatusNotFound},
	} {
		r := f.refused(t, http.MethodPost, c.login, c.path, c.body, c.status)
		if c.says != "" && !strings.Contains(str(t, r.object(t), "message"), c.says) {
			t.Errorf("%s: %s", c.name, r.Raw)
		}
	}
	// Asked already: once rerequested, again is refused.
	wantStatus(t, f.send(http.MethodPost, world.Alice, rerequest7, `{"reviewers":["dana"]}`), http.StatusCreated, "")
	r := f.refused(t, http.MethodPost, world.Alice, rerequest7, `{"reviewers":["dana"]}`, http.StatusNotImplemented)
	if !strings.Contains(str(t, r.object(t), "message"), "already asked") {
		t.Errorf("asked again: %s", r.Raw)
	}
}
