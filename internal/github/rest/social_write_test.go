package rest

import (
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestStarWrites (card 079): bob stars and unstars acme/api through REST,
// each one event read back by the check and the count; a second star and
// an unstar of nothing are 204s with nothing appended.
func TestStarWrites(t *testing.T) {
	f := newBase(t)
	wantStatus(t, f.get("bob", "/user/starred/acme/ops"), http.StatusNotFound, "Not Found")
	before := num(t, f.get("bob", "/repos/acme/ops").object(t), "stargazers_count")

	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, "bob", "/user/starred/acme/OPS", "") },
		twintest.Want{Actor: "bob", Payload: orgdomain.RepoStarred{Repo: "acme/ops"}})
	if r.Status != http.StatusNoContent || r.Raw != "" {
		t.Fatalf("star: %d %q", r.Status, r.Raw)
	}
	if r := f.get("bob", "/user/starred/acme/ops"); r.Status != http.StatusNoContent {
		t.Errorf("check after the star: %d", r.Status)
	}
	if got := num(t, f.get("bob", "/repos/acme/ops").object(t), "stargazers_count"); got != before+1 {
		t.Errorf("stargazers_count %v, want %v", got, before+1)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, "bob", "/user/starred/acme/ops", "") })
	wantStatus(t, r, http.StatusNoContent, "")

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, "bob", "/user/starred/acme/ops", "") },
		twintest.Want{Actor: "bob", Payload: orgdomain.RepoUnstarred{Repo: "acme/ops"}})
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.get("bob", "/user/starred/acme/ops"), http.StatusNotFound, "Not Found")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, "bob", "/user/starred/acme/ops", "") })
	wantStatus(t, r, http.StatusNoContent, "")

	// X-Accepted-OAuth-Scopes: repo alone on a private repository, and
	// public_repo too on a public one (captured: org-writes repo-1, search
	// 082 and 086).
	for path, want := range map[string]string{"/user/starred/acme/ops": "repo", "/user/starred/acme/api": "public_repo, repo"} {
		for _, method := range []string{http.MethodPut, http.MethodDelete} {
			if got := f.send(method, "bob", path, "").Header.Get("X-Accepted-Oauth-Scopes"); got != want {
				t.Errorf("%s %s: accepted scopes %q, want %q", method, path, got, want)
			}
		}
	}
}

// TestSubscriptionWrites (card 079): erin watches acme/api, then ignores it,
// then stops: each answer is the subscription as GET reads it.
func TestSubscriptionWrites(t *testing.T) {
	f := newBase(t)
	wantStatus(t, f.get("erin", "/repos/acme/api/subscription"), http.StatusNotFound, "Not Found")

	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, "erin", "/repos/acme/api/subscription", `{"subscribed":true}`) },
		twintest.Want{Actor: "erin", Payload: orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: orgdomain.Subscribed}})
	if r.Status != http.StatusOK {
		t.Fatalf("watch: %d %s", r.Status, r.Raw)
	}
	if read := f.get("erin", "/repos/acme/api/subscription"); read.Status != http.StatusOK || read.Raw != r.Raw {
		t.Errorf("the PUT's answer isn't the read's:\n%s\n%s", r.Raw, read.Raw)
	}
	if o := r.object(t); o["subscribed"] != true || o["ignored"] != false || o["url"] != "http://twin.test/repos/acme/api/subscription" {
		t.Errorf("watch's body: %s", r.Raw)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.send(http.MethodPut, "erin", "/repos/acme/api/subscription", `{"subscribed":true,"ignored":false}`)
	})
	wantStatus(t, r, http.StatusOK, "")

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, "erin", "/repos/acme/api/subscription", `{"ignored":true}`) },
		twintest.Want{Actor: "erin", Payload: orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: orgdomain.Ignored}})
	if o := r.object(t); o["subscribed"] != false || o["ignored"] != true {
		t.Errorf("ignore's body: %s", r.Raw)
	}

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, "erin", "/repos/acme/api/subscription", "") },
		twintest.Want{Actor: "erin", Payload: orgdomain.RepoSubscriptionSet{Repo: "acme/api", State: orgdomain.Unsubscribed}})
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.get("erin", "/repos/acme/api/subscription"), http.StatusNotFound, "Not Found")
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, "erin", "/repos/acme/api/subscription", "") })
	wantStatus(t, r, http.StatusNoContent, "")
}

// TestFollowWrites (card 079): erin follows and unfollows frank, read back
// by the check and the counts; following twice and unfollowing nobody
// followed are 204s with nothing appended.
func TestFollowWrites(t *testing.T) {
	f := newBase(t)
	before := num(t, f.get("", "/users/frank").object(t), "followers")

	var r reply
	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodPut, "erin", "/user/following/Frank", "") },
		twintest.Want{Actor: "erin", Payload: orgdomain.UserFollowed{Login: "erin", Target: "frank"}})
	if r.Status != http.StatusNoContent || r.Raw != "" {
		t.Fatalf("follow: %d %q", r.Status, r.Raw)
	}
	if r := f.get("erin", "/user/following/frank"); r.Status != http.StatusNoContent {
		t.Errorf("check after the follow: %d", r.Status)
	}
	if got := num(t, f.get("", "/users/frank").object(t), "followers"); got != before+1 {
		t.Errorf("followers %v, want %v", got, before+1)
	}
	twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPut, "erin", "/user/following/frank", "") })
	wantStatus(t, r, http.StatusNoContent, "")

	twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, "erin", "/user/following/frank", "") },
		twintest.Want{Actor: "erin", Payload: orgdomain.UserUnfollowed{Login: "erin", Target: "frank"}})
	wantStatus(t, r, http.StatusNoContent, "")
	wantStatus(t, f.get("erin", "/user/following/frank"), http.StatusNotFound, "Not Found")
}

// TestSocialWriteRefusals (card 079): every refusal appends nothing.
func TestSocialWriteRefusals(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("erin", orgdomain.TokenIssued{Token: "erin-gist", Login: "erin", Scopes: []string{"gist"}}),
		eventlog.By("frank", orgdomain.UserBlocked{Blocker: "frank", User: "erin"}))
	cases := []struct {
		name, method, login, path, body string
		status                          int
		message                         string
	}{
		{"star anonymously", http.MethodPut, "", "/user/starred/acme/api", "", http.StatusUnauthorized, "Requires authentication"},
		{"star as the App's bot", http.MethodPut, world.AppBot, "/user/starred/acme/api", "", http.StatusForbidden, "Resource not accessible by integration"},
		{"star without repo", http.MethodPut, "token:erin-gist", "/user/starred/acme/api", "", http.StatusNotFound, "Not Found"},
		{"star a private repository unseen", http.MethodPut, "erin", "/user/starred/acme/billing", "", http.StatusNotFound, "Not Found"},
		{"star no repository", http.MethodPut, "erin", "/user/starred/acme/nothing", "", http.StatusNotFound, "Not Found"},
		{"star a blocker's repository", http.MethodPut, "erin", "/user/starred/frank/dotfiles", "", http.StatusForbidden, "Forbidden"},
		{"unstar unseen", http.MethodDelete, "erin", "/user/starred/acme/billing", "", http.StatusNotFound, "Not Found"},
		{"watch unseen", http.MethodPut, "erin", "/repos/acme/billing/subscription", `{"subscribed":true}`, http.StatusNotFound, "Not Found"},
		{"watch without repo", http.MethodPut, "token:erin-gist", "/repos/acme/api/subscription", `{"subscribed":true}`, http.StatusNotFound, "Not Found"},
		{"watch a blocker's repository", http.MethodPut, "erin", "/repos/frank/dotfiles/subscription", `{"subscribed":true}`, http.StatusForbidden, "Forbidden"},
		{"neither watched nor ignored", http.MethodPut, "erin", "/repos/acme/api/subscription", `{"subscribed":false}`, http.StatusNotImplemented, ""},
		{"no body", http.MethodPut, "erin", "/repos/acme/api/subscription", "", http.StatusNotImplemented, ""},
		{"both", http.MethodPut, "erin", "/repos/acme/api/subscription", `{"subscribed":true,"ignored":true}`, http.StatusNotImplemented, ""},
		{"stop watching unseen", http.MethodDelete, "erin", "/repos/acme/billing/subscription", "", http.StatusNotFound, "Not Found"},
		{"follow anonymously", http.MethodPut, "", "/user/following/frank", "", http.StatusUnauthorized, "Requires authentication"},
		{"follow as the App's bot", http.MethodPut, world.AppBot, "/user/following/frank", "", http.StatusForbidden, "Resource not accessible by integration"},
		{"follow without user:follow", http.MethodPut, "token:erin-gist", "/user/following/alice", "", http.StatusNotFound, "Not Found"},
		{"follow no one", http.MethodPut, "erin", "/user/following/nobody", "", http.StatusNotFound, "Not Found"},
		{"follow an organisation", http.MethodPut, "erin", "/user/following/acme", "", http.StatusNotFound, "Not Found"},
		{"follow yourself", http.MethodPut, "erin", "/user/following/erin", "", http.StatusUnprocessableEntity, orgdomain.FollowSelfMessage},
		{"follow a blocker", http.MethodPut, "erin", "/user/following/frank", "", http.StatusForbidden, "Forbidden"},
		{"unfollow yourself", http.MethodDelete, "erin", "/user/following/erin", "", http.StatusNoContent, ""},
		{"unfollow no one", http.MethodDelete, "erin", "/user/following/nobody", "", http.StatusNotFound, "Not Found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(c.method, c.login, c.path, c.body) })
			wantStatus(t, r, c.status, c.message)
		})
	}
	// Unstarring and dropping a subscription stay allowed when blocked,
	// though the block took them: nothing to undo.
	for _, path := range []string{"/user/starred/frank/dotfiles", "/repos/frank/dotfiles/subscription"} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodDelete, "erin", path, "") })
		wantStatus(t, r, http.StatusNoContent, "")
	}
}
