package rest

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// statusHead is acme/api#3's head, where the base world's CI reported
// (world.tellStatuses).
func statusHead(t *testing.T, f *fixture) string {
	t.Helper()
	head, _ := f.get(alice, "/repos/acme/api/pulls/3").object(t)["head"].(map[string]any)
	return str(t, head, "sha")
}

// The base world's statuses read back over REST (card 139): newest first,
// the superseded ci/build kept in the list, and the combined state failure
// from ci/lint, by a ref as well as by SHA.
func TestCommitStatusReads(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	head := statusHead(t, f)
	for _, ref := range []string{head, "rework-config"} {
		list := f.get(dana, "/repos/acme/api/commits/"+ref+"/statuses")
		if list.Status != http.StatusOK {
			t.Fatalf("%d: %s", list.Status, list.Raw)
		}
		got := []string{}
		for _, s := range list.list(t) {
			got = append(got, str(t, s, "context")+"="+str(t, s, "state"))
			if s["created_at"] != s["updated_at"] || s["url"] != "https://twin.test/api/v3/repos/acme/api/statuses/"+head && !strings.HasSuffix(str(t, s, "url"), "/repos/acme/api/statuses/"+head) {
				t.Errorf("status %v", s)
			}
			if u, _ := s["creator"].(map[string]any); u["login"] != world.Bob {
				t.Errorf("creator %v", s["creator"])
			}
		}
		if want := "ci/build=success ci/lint=failure ci/build=pending"; strings.Join(got, " ") != want {
			t.Errorf("%s: statuses %q, want %q", ref, got, want)
		}
		c := f.get(dana, "/repos/acme/api/commits/"+ref+"/status").object(t)
		if c["state"] != "failure" || c["sha"] != head || c["total_count"] != float64(2) {
			t.Errorf("%s: combined %v", ref, c)
		}
		latest, _ := c["statuses"].([]any)
		first := map[string]any{}
		if len(latest) > 0 {
			first, _ = latest[0].(map[string]any)
		}
		if len(latest) != 2 || first["context"] != "ci/build" || first["state"] != "success" {
			t.Errorf("%s: latest %v", ref, latest)
		}
		if _, ok := first["creator"]; ok {
			t.Error("a combined status's entry has no creator")
		}
	}
	page := f.get(dana, "/repos/acme/api/commits/"+head+"/statuses?per_page=1")
	if link := page.Header.Get("Link"); !strings.Contains(link, "/repositories/") || !strings.Contains(link, `/statuses?per_page=1&page=2>; rel="next"`) {
		t.Errorf("Link: %q", link)
	}
	// A commit without statuses is pending, with none; an unknown ref 422.
	main := f.get(dana, "/repos/acme/api/commits/main/status").object(t)
	if main["state"] != "pending" || main["total_count"] != float64(0) {
		t.Errorf("main: %v", main)
	}
	wantStatus(t, f.get(dana, "/repos/acme/api/commits/nope/status"), http.StatusUnprocessableEntity, msgNoCommitFound+"nope")
	// A private repository is hidden from who can't see it.
	wantStatus(t, f.get(world.Erin, "/repos/acme/ops/commits/main/statuses"), http.StatusNotFound, "Not Found")
}

// Posting statuses (card 139): a writer's 201, read back by the combined
// status; and every refusal appends nothing.
func TestCreateCommitStatus(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := statusHead(t, f)
	r := f.send(http.MethodPost, alice, "/repos/acme/api/statuses/"+head, `{"state":"success","context":"CI/Lint","target_url":"https://ci.acme.test/lint/42"}`)
	wantStatus(t, r, http.StatusCreated, "")
	o := r.object(t)
	if o["context"] != "CI/Lint" || o["state"] != "success" || o["description"] != nil || o["target_url"] != "https://ci.acme.test/lint/42" ||
		!strings.HasSuffix(r.Header.Get("Location"), "/repos/acme/api/statuses/"+head) {
		t.Errorf("201: %v %v", o, r.Header)
	}
	c := f.get(alice, "/repos/acme/api/commits/"+head+"/status").object(t)
	if c["state"] != "success" || c["total_count"] != float64(2) {
		t.Errorf("after lint passed: %v", c)
	}
	d := f.send(http.MethodPost, alice, "/repos/acme/api/statuses/"+head, `{"state":"pending"}`)
	wantStatus(t, d, http.StatusCreated, "")
	if d.object(t)["context"] != "default" {
		t.Errorf("no context: %v", d.object(t))
	}

	cases := []struct {
		name, login, path, body string
		status                  int
	}{
		{"anonymous", "", "/repos/acme/api/statuses/" + head, `{"state":"success"}`, http.StatusUnauthorized},
		{"the read-only App", world.AppBot, "/repos/acme/api/statuses/" + head, `{"state":"success"}`, http.StatusForbidden},
		{"an unknown SHA", alice, "/repos/acme/api/statuses/0123456789012345678901234567890123456789", `{"state":"success"}`, http.StatusUnprocessableEntity},
		{"a branch name", alice, "/repos/acme/api/statuses/rework-config", `{"state":"success"}`, http.StatusNotImplemented},
		// A body the description refuses isn't answered as GitHub would yet.
		{"an unknown state", alice, "/repos/acme/api/statuses/" + head, `{"state":"passed"}`, http.StatusNotImplemented},
		{"a reader of a private repository", dana, "/repos/acme/ops/statuses/" + head, `{"state":"success"}`, http.StatusNotFound},
		{"a reader of a public repository", dana, "/repos/acme/api/statuses/" + head, `{"state":"success"}`, http.StatusNotImplemented},
	}
	for _, c := range cases {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPost, c.login, c.path, c.body) })
		if r.Status != c.status {
			t.Errorf("%s: %d, want %d: %s", c.name, r.Status, c.status, r.Raw)
		}
	}
}

// An App's installation with statuses write may post; its bot is the
// creator, with the App's avatar (card 139).
func TestAppPostsCommitStatus(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	head := statusHead(t, f)
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "ci", Name: "CI", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "ci", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"metadata": "read", "statuses": "write"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "ci-token", Login: "ci[bot]"}))
	r := f.send(http.MethodPost, "token:ci-token", "/repos/acme/api/statuses/"+head, `{"state":"failure","context":"ci/test","description":"3 failed"}`)
	wantStatus(t, r, http.StatusCreated, "")
	o := r.object(t)
	if u, _ := o["creator"].(map[string]any); u["login"] != "ci[bot]" || u["type"] != "Bot" || !strings.Contains(str(t, o, "avatar_url"), "/in/") {
		t.Errorf("an App's status: %v", o)
	}
}

// A combined status's required (card 144, believed, docs/domain-checks.md
// C6): by a branch with a rule, whether the rule requires each context; by
// a SHA, a tag or a branch without a rule, left out, as GitHub's example.
func TestCombinedStatusRequired(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "CI/Build"}}}}}))
	main := str(t, f.get(alice, "/repos/acme/api/commits/main").object(t), "sha")
	for _, c := range []string{"ci/build", "ci/lint"} {
		wantStatus(t, f.send(http.MethodPost, alice, "/repos/acme/api/statuses/"+main, `{"state":"success","context":"`+c+`"}`), http.StatusCreated, "")
	}
	required := func(ref, version string) string {
		r := f.get(dana, "/repos/acme/api/commits/"+url.PathEscape(ref)+"/status", "X-GitHub-Api-Version", version)
		wantStatus(t, r, http.StatusOK, "")
		c := r.object(t)
		statuses, _ := c["statuses"].([]any)
		got := make([]string, 0, len(statuses))
		for _, s := range statuses {
			s, _ := s.(map[string]any)
			r, ok := s["required"]
			if !ok {
				got = append(got, str(t, s, "context")+"=absent")
				continue
			}
			got = append(got, str(t, s, "context")+"="+fmt.Sprint(r))
		}
		return strings.Join(got, " ")
	}
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		for _, tc := range []struct{ ref, want string }{
			{"main", "ci/lint=false ci/build=true"},
			{"heads/main", "ci/lint=false ci/build=true"},
			{"refs/heads/main", "ci/lint=false ci/build=true"},
			{main, "ci/lint=absent ci/build=absent"},
			{"rework-config", "ci/build=absent ci/lint=absent"},
		} {
			if got := required(tc.ref, version); got != tc.want {
				t.Errorf("%s %s: got %q, want %q", version, tc.ref, got, tc.want)
			}
		}
	}
	// A same-named tag wins over the bare branch name in revision
	// resolution. Even at the same SHA, the tag doesn't pick up its rule.
	wantStatus(t, f.send(http.MethodPost, alice, refsPath, `{"ref":"refs/tags/main","sha":"`+main+`"}`), http.StatusCreated, "")
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		if got := required("main", version); got != "ci/lint=absent ci/build=absent" {
			t.Errorf("%s by tag: %s", version, got)
		}
	}
}
