package rest

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Issue and label search (card 098, docs/domain-issues.md#search) on the
// base world: acme/api has plain issues #13 (erin's, closed, assigned to
// bob) and #14 (dana's, open, labelled docs) and pull requests #1 to #12;
// acme/ops is private; erin isn't in acme.

// searchIssues is the "repo#number" of each item of an issue search, in
// order.
func searchIssues(t *testing.T, f *fixture, viewer, q string, extra ...string) []string {
	t.Helper()
	path := "/search/issues?per_page=100&q=" + url.QueryEscape(q)
	if len(extra) > 0 {
		path += "&" + strings.Join(extra, "&")
	}
	r := f.get(viewer, path)
	if r.Status != http.StatusOK {
		t.Fatalf("%s: %d %s", q, r.Status, r.Raw)
	}
	items := subs(t, r.object(t), "items")
	out := make([]string, 0, len(items))
	for _, it := range items {
		m, _ := it.(map[string]any)
		out = append(out, fmt.Sprintf("%s#%d", strings.TrimPrefix(str(t, m, "repository_url"), "http://twin.test/repos/"), num(t, m, "number")))
	}
	return out
}

func TestSearchIssuesQualifiers(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, c := range []struct{ q, want string }{
		{"repo:acme/api is:issue", "[acme/api#14 acme/api#13]"},
		{"repo:acme/api is:issue is:open", "[acme/api#14]"},
		{"repo:acme/api is:issue state:closed", "[acme/api#13]"},
		{"repo:acme/api is:pr is:open", "[acme/api#11 acme/api#7 acme/api#4 acme/api#3]"},
		{"repo:acme/api label:docs", "[acme/api#14 acme/api#10 acme/api#8 acme/api#6]"},
		{"repo:acme/api label:docs -is:pr", "[acme/api#14]"},
		{"repo:acme/api no:label", "[acme/api#11 acme/api#7 acme/api#5]"},
		{"repo:acme/api is:issue author:dana", "[acme/api#14]"},
		{"repo:acme/api is:issue assignee:bob", "[acme/api#13]"},
		{"repo:acme/api is:issue -assignee:bob", "[acme/api#14]"},
		{"repo:acme/api no:assignee is:issue", "[acme/api#14]"},
		{"repo:acme/api is:issue health", "[acme/api#13]"},
		{"repo:acme/api is:issue health in:body", "[]"},
		{`repo:acme/api is:issue "rate limits"`, "[acme/api#14]"},
		{"repo:acme/api is:issue -rate", "[acme/api#13]"},
		{"repo:acme/api is:issue comments:0", "[acme/api#14]"},
		{"repo:acme/api is:issue comments:>0", "[acme/api#13]"},
		{"repo:acme/api is:issue created:>2099-01-01", "[]"},
		{"repo:acme/api is:issue closed:<2099-01-01", "[acme/api#13]"},
		{"repo:acme/api is:issue reason:completed", "[acme/api#13]"},
		{"repo:acme/api is:issue type:issue", "[acme/api#14 acme/api#13]"},
		{"repo:acme/api type:pr is:merged", "[acme/api#12 acme/api#10 acme/api#9 acme/api#8 acme/api#6 acme/api#2 acme/api#1]"},
		{"org:acme is:issue", "[acme/ops#4 acme/api#14 acme/api#13]"},
		// Scopes widen the search (believed: GitHub's docs).
		{"user:acme repo:acme/api is:issue", "[acme/ops#4 acme/api#14 acme/api#13]"},
		{"repo:acme/api repo:acme/ops is:issue", "[acme/ops#4 acme/api#14 acme/api#13]"},
	} {
		if got := fmt.Sprint(searchIssues(t, f, world.Alice, c.q)); got != c.want {
			t.Errorf("%s: %s, want %s", c.q, got, c.want)
		}
	}
}

// TestSearchReviewRequested exercises direct and team requests from the live
// projection (believed: GitHub's Searching issues and pull requests docs).
func TestSearchReviewRequested(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	want := func(viewer, query, expected string) {
		t.Helper()
		if got := fmt.Sprint(searchIssues(t, f, viewer, query)); got != expected {
			t.Errorf("%q as %q: %s, want %s", query, viewer, got, expected)
		}
	}
	const direct = "repo:acme/api is:open review-requested:@me"
	const team = "repo:acme/api review-requested:MIA"
	wantStatus(t, f.send(http.MethodPost, world.Alice, "/repos/acme/api/pulls/3/requested_reviewers", `{"reviewers":["bob"]}`), http.StatusCreated, "")
	want(world.Bob, direct, "[acme/api#3]")
	want(world.Bob, "repo:acme/api is:pr is:open -review-requested:@me", "[acme/api#11 acme/api#7 acme/api#4]")
	want(world.Alice, "repo:acme/api is:open -review-requested:bob is:pr", "[acme/api#11 acme/api#7 acme/api#4]")
	want(world.Alice, team, "[]")
	wantStatus(t, f.send(http.MethodPost, world.Alice, reviewers7, `{"team_reviewers":["engineering"]}`), http.StatusCreated, "")
	want(world.Alice, team, "[acme/api#7]") // Mia is on the child team.
	want(world.Bob, direct, "[acme/api#7 acme/api#3]")
	want(world.Alice, direct, "[]") // Alice is on the requested team, but wrote #7.
	want(world.Frank, team, "[]")   // An outsider can't see the team request.
	wantStatus(t, f.send(http.MethodDelete, world.Alice, reviewers7, `{"reviewers":[],"team_reviewers":["engineering"]}`), http.StatusOK, "")
	want(world.Alice, team, "[]")
	wantStatus(t, f.send(http.MethodPost, world.Bob, "/repos/acme/api/pulls/3/reviews", `{"event":"APPROVE"}`), http.StatusOK, "")
	want(world.Bob, direct, "[]") // A submitted review ends the individual request.
}

// A visible repo does not make its secret team requests searchable.
func TestSearchSecretTeamReviewRequested(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.TeamRepoAdded{Org: "acme", Team: "security", Repo: "acme/api", Permission: orgdomain.Read}))
	wantStatus(t, f.send(http.MethodPost, world.Owner, reviewers7, `{"team_reviewers":["security"]}`), http.StatusCreated, "")
	const scope = "repo:acme/api is:pr is:open "
	for _, c := range []struct{ viewer, query, want string }{
		{world.Mia, "review-requested:@me", "[acme/api#7]"},
		{world.Owner, "review-requested:mia", "[acme/api#7]"},
		{world.Alice, "review-requested:mia", "[]"},
		{world.Alice, "-review-requested:mia", "[acme/api#11 acme/api#7 acme/api#4 acme/api#3]"},
	} {
		if got := fmt.Sprint(searchIssues(t, f, c.viewer, scope+c.query)); got != c.want {
			t.Errorf("%q as %q: %s, want %s", c.query, c.viewer, got, c.want)
		}
	}
}

// TestSearchStatusRESTInstallationPermissions checks that a status search
// refuses an incomplete grant before checking scope, page or media type.
func TestSearchStatusRESTInstallationPermissions(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	in := f.installationOn(world.CIApp, world.Org)
	for _, g := range []string{"checks", "statuses"} {
		f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "status-search-" + g, Login: world.CIApp + "[bot]", Installation: in, Permissions: map[string]string{g: "read"}}))
	}

	const base = "/search/issues?q="
	valid := base + url.QueryEscape("repo:"+world.RepoAPI+" status:failure")
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		r := f.get("token:"+world.CIAppToken, valid, "X-GitHub-Api-Version", version)
		if r.Status != http.StatusOK || r.object(t)["total_count"] != 1.0 {
			t.Errorf("%s full grant: %d %s", version, r.Status, r.Raw)
		}
		for _, grant := range []struct {
			viewer  string
			status  int
			message string
		}{
			{world.AppBot, http.StatusForbidden, "Resource not accessible by integration"},
			{"token:status-search-checks", http.StatusNotImplemented, "not implemented: status: qualifier with only one of checks:read and statuses:read"},
			{"token:status-search-statuses", http.StatusNotImplemented, "not implemented: status: qualifier with only one of checks:read and statuses:read"},
		} {
			for _, req := range []struct{ path, accept string }{
				{valid, "application/vnd.github+json"},
				{base + url.QueryEscape("repo:acme/missing status:failure"), "application/vnd.github+json"},
				{valid + "&page=101&per_page=10", "application/vnd.github+json"},
				{base + url.QueryEscape("repo:"+world.RepoAPI+" -status:failure"), "application/vnd.github.text-match+json"},
			} {
				r := f.get(grant.viewer, req.path, "X-GitHub-Api-Version", version, "Accept", req.accept)
				if r.Status != grant.status || r.object(t)["message"] != grant.message {
					t.Errorf("%s %s %s (Accept %s): %d %s, want %d %q", version, grant.viewer, req.path, req.accept,
						r.Status, r.Raw, grant.status, grant.message)
				}
			}
		}
	}
}

// TestSearchIssuesBody: what an item and the body hold (captured: issues-rest
// 340, 341, 666 and 667): the issue as the list gives it without closed_by
// and with score "1.0", the body's search_type, and a pull request's
// pull_request and draft.
func TestSearchIssuesBody(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.get(world.Alice, "/search/issues?q=repo:acme/api+is:issue")
	if r.Status != http.StatusOK {
		t.Fatalf("%d: %s", r.Status, r.Raw)
	}
	body := r.object(t)
	if body["total_count"] != 2.0 || body["incomplete_results"] != false || body["search_type"] != "lexical" {
		t.Errorf("body: %v", body)
	}
	if !strings.Contains(r.Raw, `"score":1.0`) || strings.Contains(r.Raw, "closed_by") {
		t.Errorf("score or closed_by: %s", r.Raw)
	}
	if got := r.Header.Get("Cache-Control"); got != "no-cache" || r.Header.Get("ETag") != "" || r.Header.Get("X-Ratelimit-Resource") != "search" {
		t.Errorf("headers: %v", r.Header)
	}
	if r.Header.Get("X-Accepted-Oauth-Scopes") != "" {
		t.Errorf("accepted scopes %q", r.Header.Get("X-Accepted-Oauth-Scopes"))
	}
	pr := subs(t, f.get(world.Alice, "/search/issues?q=repo:acme/api+is:pr+is:open").object(t), "items")[0].(map[string]any) //nolint:forcetypeassert // a test
	if pr["pull_request"] == nil || pr["draft"] == nil {
		t.Errorf("a pull request's item: %v", pr)
	}
	plain := subs(t, body, "items")[0].(map[string]any) //nolint:forcetypeassert // a test
	if _, ok := plain["pull_request"]; ok {
		t.Errorf("a plain issue's pull_request: %v", plain["pull_request"])
	}
}

// TestSearchIssuesVisibility: a search finds only what the viewer can read
// (a private repository only for those who can), and a scope they can't see
// is the 422 of the other searches.
func TestSearchIssuesVisibility(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	if got := searchIssues(t, f, world.Erin, "org:acme is:issue"); slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "acme/ops") }) {
		t.Errorf("erin found a private repository's issues: %v", got)
	}
	if got := searchIssues(t, f, "", "org:acme is:issue"); slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "acme/ops") }) {
		t.Errorf("anonymous found a private repository's issues: %v", got)
	}
	if got := searchIssues(t, f, world.Alice, "repo:acme/ops is:pr"); len(got) == 0 {
		t.Errorf("alice found nothing in acme/ops")
	}
	r := f.get(world.Erin, "/search/issues?q=repo:acme/ops+is:pr")
	wantStatus(t, r, http.StatusUnprocessableEntity, "Validation Failed")
	if e := errorsOf(t, r); len(e) != 1 || e[0]["code"] != "invalid" || e[0]["field"] != "q" {
		t.Errorf("errors: %v", e)
	}
}

// TestSearchIssuesSortsAndPages: sorts and orders with the ID as the
// tie-break, best match newest first, the page and the Link header.
func TestSearchIssuesSortsAndPages(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	q := "repo:acme/api is:pr"
	best := searchIssues(t, f, world.Alice, q)
	created := searchIssues(t, f, world.Alice, q, "sort=created")
	asc := searchIssues(t, f, world.Alice, q, "sort=created&order=asc")
	if !slices.Equal(best, created) || len(asc) != 12 {
		t.Fatalf("best match %v, created %v", best, created)
	}
	if slices.Equal(best, asc) || !slices.Equal(slices.Clone(best), reversed(asc)) {
		t.Errorf("order=asc isn't the reverse of desc:\n%v\n%v", best, asc)
	}
	if got := searchIssues(t, f, world.Alice, q, "order=asc"); !slices.Equal(got, best) {
		t.Errorf("order without sort is ignored: %v", got)
	}
	for _, sort := range []string{"updated", "comments"} {
		if got := searchIssues(t, f, world.Alice, q, "sort="+sort); len(got) != 12 {
			t.Errorf("sort=%s: %v", sort, got)
		}
	}
	r := f.get(world.Alice, "/search/issues?per_page=5&page=2&q="+url.QueryEscape(q))
	if got := len(subs(t, r.object(t), "items")); got != 5 || r.object(t)["total_count"] != 12.0 {
		t.Errorf("page 2: %d items, total %v", got, r.object(t)["total_count"])
	}
	link := r.Header.Get("Link")
	for _, rel := range []string{`rel="prev"`, `rel="next"`, `rel="last"`, `rel="first"`} {
		if !strings.Contains(link, rel) {
			t.Errorf("Link %q lacks %s", link, rel)
		}
	}
	if !strings.Contains(link, "/search/issues?per_page=5&page=3&q=") {
		t.Errorf("Link %q", link)
	}
}

func reversed[T any](s []T) []T {
	out := slices.Clone(s)
	slices.Reverse(out)
	return out
}

// TestSearchIssuesRefusals: a query GitHub refuses or the twin doesn't
// model. No q is captured (a 422, code missing, repo in the accepted scopes);
// the rest are the twin's 501, naming what isn't implemented.
func TestSearchIssuesRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.get(world.Alice, "/search/issues")
	wantStatus(t, r, http.StatusUnprocessableEntity, "Validation Failed")
	if e := errorsOf(t, r); len(e) != 1 || e[0]["code"] != "missing" || e[0]["resource"] != "Search" {
		t.Errorf("errors: %v", e)
	}
	if got := r.Header.Get("X-Accepted-Oauth-Scopes"); got != "repo" {
		t.Errorf("accepted scopes %q", got)
	}
	for q, want := range map[string]string{
		"involves:alice":      "the involves: qualifier",
		"is:draft":            "is:draft",
		"reactions:>1":        "the reactions: qualifier",
		"repo:acme/api OR is": "the OR operator",
		"language:go":         "the language: qualifier",
	} {
		r := f.get(world.Alice, "/search/issues?q="+url.QueryEscape(q))
		wantStatus(t, r, http.StatusNotImplemented, "")
		if got := str(t, r.object(t), "message"); !strings.Contains(got, want) {
			t.Errorf("%s: %q", q, got)
		}
	}
	for _, extra := range []string{"sort=reactions", "advanced_search=true", "search_type=semantic"} {
		wantStatus(t, f.get(world.Alice, "/search/issues?q=is:open&"+extra), http.StatusNotImplemented, "")
	}
	wantStatus(t, f.get(world.Alice, "/search/issues?q=is:open&search_type=lexical"), http.StatusOK, "")
}

// TestSearchLabels: the labels of one repository by keyword (captured:
// issues-rest 343, 344, 669 and 670), with score, Link, and the 422 without
// repository_id.
func TestSearchLabels(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	repo := f.get(world.Alice, "/repos/acme/api").object(t)
	id := num(t, repo, "id")
	path := func(q string, extra ...string) string {
		return fmt.Sprintf("/search/labels?repository_id=%d&q=%s&%s", id, url.QueryEscape(q), strings.Join(extra, "&"))
	}
	all := f.get(world.Alice, "/repos/acme/api/labels?per_page=100").list(t)
	if len(all) < 3 {
		t.Fatalf("labels: %v", all)
	}
	name := str(t, all[0], "name")
	r := f.get(world.Alice, path(name))
	if r.Status != http.StatusOK {
		t.Fatalf("%d: %s", r.Status, r.Raw)
	}
	found := subs(t, r.object(t), "items")
	if len(found) == 0 || str(t, found[0].(map[string]any), "name") != name { //nolint:forcetypeassert // a test
		t.Errorf("%q: %v", name, found)
	}
	for _, key := range []string{"id", "node_id", "url", "name", "color", "default", "description", "archived_at", "archived_by", "score"} {
		if _, ok := found[0].(map[string]any)[key]; !ok {
			t.Errorf("an item lacks %s: %v", key, found[0])
		}
	}
	if !strings.Contains(r.Raw, `"score":1.0`) || r.Header.Get("X-Accepted-Oauth-Scopes") != "repo" {
		t.Errorf("score or scopes: %s %q", r.Raw, r.Header.Get("X-Accepted-Oauth-Scopes"))
	}
	// A page of the labels sharing a word, with the Link GitHub sends (next and last).
	desc := f.get(world.Alice, path("bug", "per_page=1"))
	if desc.Status != http.StatusOK {
		t.Fatalf("%d: %s", desc.Status, desc.Raw)
	}
	if total := desc.object(t)["total_count"]; total != 1.0 {
		t.Errorf("bug: total %v", total)
	}
	wantStatus(t, f.get(world.Alice, "/search/labels?q=bug"), http.StatusUnprocessableEntity, "Validation Failed")
	if e := errorsOf(t, f.get(world.Alice, "/search/labels?q=bug")); len(e) != 0 {
		t.Errorf("no repository_id has no errors list (captured): %v", e)
	}
	wantStatus(t, f.get(world.Alice, fmt.Sprintf("/search/labels?repository_id=%d", id)), http.StatusUnprocessableEntity, "Validation Failed")
	wantStatus(t, f.get(world.Alice, "/search/labels?repository_id=999999&q=bug"), http.StatusNotFound, "")
	wantStatus(t, f.get(world.Alice, path("is:open")), http.StatusNotImplemented, "")
	// A private repository's labels are for those who can read it.
	ops := num(t, f.get(world.Alice, "/repos/acme/ops").object(t), "id")
	wantStatus(t, f.get(world.Erin, fmt.Sprintf("/search/labels?repository_id=%d&q=bug", ops)), http.StatusNotFound, "")
}

// TestSearchIssuesDelay: with search_delay set, an issue opened since isn't
// found until the clock has moved that many seconds past its opening; the
// delay is fixed when the issue is opened, and an edit is searchable at once.
func TestSearchIssuesDelay(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("twin", consistdomain.ConsistencySet{SearchDelay: new(30)}))
	r := f.send(http.MethodPost, world.Alice, "/repos/acme/api/issues", `{"title":"Searchable later"}`)
	wantStatus(t, r, http.StatusCreated, "")
	number := num(t, r.object(t), "number")
	find := func() []string { return searchIssues(t, f, world.Alice, "repo:acme/api is:issue later") }
	if got := find(); len(got) != 0 {
		t.Fatalf("found at once: %v", got)
	}
	if got := fmt.Sprint(numbers(t, f.get(world.Alice, "/repos/acme/api/issues?state=all&direction=asc&per_page=100"))); !strings.Contains(got, strconv.Itoa(number)) {
		t.Errorf("the list lacks the issue: %s", got)
	}
	f.append(eventlog.By("twin", consistdomain.ConsistencySet{SearchDelay: new(0)}))
	if _, err := f.tw.AdvanceClock(26 * time.Second); err != nil {
		t.Fatal(err)
	}
	if got := find(); len(got) != 0 {
		t.Errorf("found before the delay, though it was set to 0 since: %v", got)
	}
	if _, err := f.tw.AdvanceClock(3 * time.Second); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(find()); got != fmt.Sprintf("[acme/api#%d]", number) {
		t.Errorf("after the delay: %s", got)
	}
}
