package rest

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The base world's stars (docs/base-world.md): alice, bob, erin and frank
// star acme/api (dana starred it and took it back), alice acme/ops, dave
// acme/billing, erin and alice frank/dotfiles. Alice and dave watch, bob
// ignores acme/api, frank watches frank/dotfiles.

const starMedia = "application/vnd.github.star+json"

func TestStargazers(t *testing.T) { // GET /repos/{owner}/{repo}/stargazers
	f := newBase(t)
	for _, v := range []string{anon, erin, owen} {
		if got := logins(t, f.get(v, "/repos/acme/api/stargazers"), "login"); !slices.Equal(got, []string{alice, "bob", erin, "frank"}) {
			t.Errorf("as %q: %v", v, got)
		}
	}
	// A private repository's, to those who can read it; 404 to the rest.
	if got := logins(t, f.get(dana, "/repos/acme/ops/stargazers"), "login"); !slices.Equal(got, []string{alice}) {
		t.Errorf("ops: %v", got)
	}
	for _, v := range []string{anon, erin} {
		if r := f.get(v, "/repos/acme/ops/stargazers"); r.Status != 404 {
			t.Errorf("ops as %q: %d", v, r.Status)
		}
	}
	// Pages: the Link is the repository's by ID.
	r := f.get(anon, "/repos/acme/api/stargazers?per_page=3")
	if got := logins(t, r, "login"); !slices.Equal(got, []string{alice, "bob", erin}) {
		t.Errorf("page 1: %v", got)
	}
	if l := r.Header.Get("Link"); !strings.Contains(l, "/repositories/") || !strings.Contains(l, `page=2>; rel="next"`) {
		t.Errorf("Link: %s", l)
	}
	// The star media type wraps each user with when they starred, and says
	// so in X-GitHub-Media-Type.
	r = f.get(anon, "/repos/acme/api/stargazers", "Accept", starMedia)
	items := r.list(t)
	if len(items) != 4 || items[0]["starred_at"] != "2025-06-03T10:30:49Z" || sub(t, items[0], "user")["login"] != alice {
		t.Errorf("star media: %s", trunc(r.Raw))
	}
	if got := r.Header.Get("X-Github-Media-Type"); got != "github.v3; param=star; format=json" {
		t.Errorf("media type: %q", got)
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || r.Header.Get("ETag") == "" {
		t.Errorf("headers: %v", r.Header)
	}
	// Anywhere else it is not implemented, never the default JSON.
	if r := f.get(anon, "/repos/acme/api", "Accept", starMedia); r.Status != 501 {
		t.Errorf("star media on a repository: %d", r.Status)
	}
}

func TestStargazerCount(t *testing.T) { // GET /repos/{owner}/{repo}/stargazers/count
	f := readBase(t)
	for path, want := range map[string]float64{"/repos/acme/api": 4, "/repos/frank/dotfiles": 2, "/repos/frank/notes": 0} {
		viewer := owen
		if strings.HasPrefix(path, "/repos/frank") {
			viewer = alice
		}
		if got := f.get(viewer, path+"/stargazers/count").object(t)["count"]; got != want {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
		// The repository's counts agree: REST's watchers are its stargazers.
		repo := f.get(viewer, path).object(t)
		for _, k := range []string{"stargazers_count", "watchers_count", "watchers"} {
			if repo[k] != want {
				t.Errorf("%s %s: %v, want %v", path, k, repo[k], want)
			}
		}
	}
	if r := f.get(erin, "/repos/acme/ops/stargazers/count"); r.Status != 404 {
		t.Errorf("hidden: %d", r.Status)
	}
	// subscribers_count is the watchers proper, on the full representation:
	// alice subscribed to acme/api, bob ignores it.
	if got := f.get(anon, "/repos/acme/api").object(t)["subscribers_count"]; got != 1.0 {
		t.Errorf("subscribers_count: %v", got)
	}
}

func TestStargazerHistory(t *testing.T) { // GET /repos/{owner}/{repo}/stargazers/history
	f := readBase(t)
	r := f.get(anon, "/repos/acme/api/stargazers/history")
	weeks := r.list(t)
	if len(weeks) != historyPerPage {
		t.Fatalf("%d weeks on page 1", len(weeks))
	}
	// Newest first, each a Sunday at 00:00 UTC, a week apart.
	at := func(w map[string]any) int64 { n, _ := w["week"].(float64); return int64(n) }
	for i, w := range weeks {
		start := time.Unix(at(w), 0).UTC()
		if start.Weekday() != time.Sunday || start.Hour() != 0 {
			t.Fatalf("week %d starts %s", i, start)
		}
		if i > 0 && at(weeks[i-1])-at(w) != int64(week/time.Second) {
			t.Fatalf("weeks %d and %d aren't a week apart", i-1, i)
		}
	}
	if !strings.Contains(r.Header.Get("Link"), `rel="last"`) {
		t.Errorf("Link: %s", r.Header.Get("Link"))
	}
	// The last page ends with the week acme/api was made (Tuesday
	// 2025-04-08: the week of Sunday 04-06); the stars, all on Tuesday
	// 2025-06-03, are in the week of 06-01: five made, one taken back.
	var all []map[string]any
	for page := 1; ; page++ {
		got := f.get(anon, "/repos/acme/api/stargazers/history?page="+strconv.Itoa(page)).list(t)
		if len(got) == 0 {
			break
		}
		all = append(all, got...)
	}
	last := time.Unix(at(all[len(all)-1]), 0).UTC()
	if want := time.Date(2025, 4, 6, 0, 0, 0, 0, time.UTC); !last.Equal(want) {
		t.Errorf("oldest week %s, want %s", last, want)
	}
	total := 0.0
	for _, w := range all {
		n, _ := w["total"].(float64)
		total += n
		if time.Unix(at(w), 0).UTC().Equal(time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)) {
			if days, _ := w["days"].([]any); len(days) != 7 || days[2] != 4.0 || n != 4.0 {
				t.Errorf("the week of the stars: %v", w)
			}
		}
	}
	if total != 4 {
		t.Errorf("total %v", total)
	}
	if r := f.get(anon, "/repos/acme/api/stargazers/history?per_page=100"); len(r.list(t)) != historyPerPage {
		t.Errorf("per_page is capped at 30")
	}
	if r := f.get(anon, "/repos/acme/api/stargazers/history?page=101"); r.Status != 501 {
		t.Errorf("page 101: %d", r.Status)
	}
}

func TestStarredRepos(t *testing.T) { // GET /user/starred, /users/{username}/starred
	f := readBase(t)
	// Newest star first by default; oldest with direction=asc.
	if got := fullNames(t, f, alice, "/user/starred"); !slices.Equal(got, []string{"frank/dotfiles", "acme/ops", "acme/api"}) {
		t.Errorf("alice's: %v", got)
	}
	if got := fullNames(t, f, alice, "/user/starred?direction=asc"); !slices.Equal(got, []string{"acme/api", "acme/ops", "frank/dotfiles"}) {
		t.Errorf("alice's, asc: %v", got)
	}
	// Someone else's, as each viewer sees them: acme/ops only to acme's members.
	for v, want := range map[string][]string{
		anon:  {"frank/dotfiles", "acme/api"},
		erin:  {"frank/dotfiles", "acme/api"},
		dana:  {"frank/dotfiles", "acme/ops", "acme/api"},
		alice: {"frank/dotfiles", "acme/ops", "acme/api"},
	} {
		if got := fullNames(t, f, v, "/users/alice/starred"); !slices.Equal(got, want) {
			t.Errorf("alice's, as %q: %v, want %v", v, got, want)
		}
	}
	if r := f.get(anon, "/users/nobody/starred"); r.Status != 404 {
		t.Errorf("an unknown user: %d", r.Status)
	}
	if r := f.get(anon, "/user/starred"); r.Status != 401 {
		t.Errorf("anonymous: %d", r.Status)
	}
	// The star media type: {starred_at, repo}.
	r := f.get(erin, "/user/starred", "Accept", starMedia)
	items := r.list(t)
	if len(items) != 2 || items[0]["starred_at"] != "2025-06-03T10:30:57Z" || sub(t, items[0], "repo")["full_name"] != "frank/dotfiles" {
		t.Errorf("star media: %s", trunc(r.Raw))
	}
	if r := f.get(erin, "/users/erin/starred?per_page=1"); !strings.Contains(r.Header.Get("Link"), "/user/") {
		t.Errorf("Link: %s", r.Header.Get("Link"))
	}
}

func TestStarredCheck(t *testing.T) { // GET /user/starred/{owner}/{repo}
	f := readBase(t)
	for _, c := range []struct {
		viewer, repo string
		want         int
	}{
		{alice, "acme/api", 204}, {alice, "acme/billing", 404}, {dana, "acme/api", 404}, // dana took hers back
		{erin, "acme/ops", 404}, {anon, "acme/api", 401},
	} {
		if r := f.get(c.viewer, "/user/starred/"+c.repo); r.Status != c.want {
			t.Errorf("%q on %s: %d, want %d", c.viewer, c.repo, r.Status, c.want)
		}
	}
}

func TestWatching(t *testing.T) { // the watching reads
	f := readBase(t)
	// Watchers: subscribed, not ignoring.
	if got := logins(t, f.get(anon, "/repos/acme/api/subscribers"), "login"); !slices.Equal(got, []string{alice}) {
		t.Errorf("api's watchers: %v", got)
	}
	if r := f.get(erin, "/repos/acme/ops/subscribers"); r.Status != 404 {
		t.Errorf("hidden: %d", r.Status)
	}
	// The viewer's subscription: watching, ignoring, or a 404.
	s := f.get(alice, "/repos/acme/api/subscription").object(t)
	if s["subscribed"] != true || s["ignored"] != false || s["reason"] != nil ||
		s["url"] != "http://twin.test/repos/acme/api/subscription" || s["repository_url"] != "http://twin.test/repos/acme/api" {
		t.Errorf("alice's: %v", s)
	}
	if s := f.get("bob", "/repos/acme/api/subscription").object(t); s["subscribed"] != false || s["ignored"] != true {
		t.Errorf("bob's: %v", s)
	}
	for _, v := range []string{erin, dana} {
		if r := f.get(v, "/repos/acme/api/subscription"); r.Status != 404 {
			t.Errorf("%q: %d", v, r.Status)
		}
	}
	// The watched lists: the viewer's own a 200, someone else's a 204 when
	// it has none to show (captured).
	if got := fullNames(t, f, alice, "/user/subscriptions"); !slices.Equal(got, []string{"acme/api", "acme/ops"}) {
		t.Errorf("alice's: %v", got)
	}
	if r := f.get(erin, "/user/subscriptions"); r.Status != 200 || r.Raw != "[]" {
		t.Errorf("erin's own: %d %s", r.Status, r.Raw)
	}
	if got := fullNames(t, f, dana, "/users/alice/subscriptions"); !slices.Equal(got, []string{"acme/api", "acme/ops"}) {
		t.Errorf("alice's, as dana: %v", got)
	}
	if got := fullNames(t, f, erin, "/users/alice/subscriptions"); !slices.Equal(got, []string{"acme/api"}) {
		t.Errorf("alice's, as erin: %v", got)
	}
	r := f.get(anon, "/users/erin/subscriptions")
	if r.Status != 204 || r.Raw != "" || r.Header.Get("Content-Type") != "" || r.Header.Get("ETag") != "" {
		t.Errorf("erin's, none: %d %q %v", r.Status, r.Raw, r.Header)
	}
}
