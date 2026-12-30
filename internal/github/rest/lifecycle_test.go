package rest

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// A repository's lifecycle (card 033): its default labels, a label deleted,
// an empty repository's times and a repository deleted, as new-repos captured
// them (docs/domain.md "Repository", docs/domain-pull-requests.md "Labels
// and milestones").

func TestRepositoryLabels(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	r := f.get(alice, "/repos/acme/api/labels?per_page=100")
	if r.Status != http.StatusOK {
		t.Fatalf("%d: %s", r.Status, r.Raw)
	}
	names := make([]string, 0, 14)
	defaults := 0
	for _, l := range r.list(t) {
		names = append(names, str(t, l, "name"))
		if l["default"] == true {
			defaults++
		}
	}
	// By name, ignoring case (captured: issues-rest 160 and 161), the defaults
	// and the repository's own interleaved.
	want := []string{"accessibility", "bug", "docs", "documentation", "duplicate", "enhancement", "feature", "good first issue", "help wanted", "invalid", "question", "release", "wip", "wontfix"}
	if !slices.Equal(names, want) || defaults != 10 {
		t.Errorf("labels %q (%d default), want %q (10 default)", names, defaults, want)
	}

	page := f.get(alice, "/repos/acme/api/labels?per_page=2")
	if link := page.Header.Get("Link"); !strings.Contains(link, "/repositories/") || !strings.Contains(link, `/labels?per_page=2&page=2>; rel="next"`) {
		t.Errorf("Link: %q", link)
	}

	one := f.get(alice, "/repos/acme/api/labels/good%20first%20issue")
	if one.Status != http.StatusOK {
		t.Fatalf("%d: %s", one.Status, one.Raw)
	}
	if l := one.object(t); l["name"] != "good first issue" || l["color"] != "7057ff" || l["default"] != true {
		t.Errorf("good first issue: %v", l)
	}
	if got := f.get(alice, "/repos/acme/api/labels/nope"); got.Status != http.StatusNotFound || !strings.Contains(got.Raw, `"Not Found"`) {
		t.Errorf("an unknown label: %d %s", got.Status, got.Raw)
	}

	// Deleted, it is gone from the list, its own read and every pull
	// request that carried it.
	f.append(eventlog.By("alice", prdomain.IssueLabeled{Repo: "acme/api", Number: 3, Label: "wip"}),
		eventlog.By("alice", prdomain.LabelDeleted{Repo: "acme/api", Label: "wip"}))
	if got := f.get(alice, "/repos/acme/api/labels/wip"); got.Status != http.StatusNotFound {
		t.Errorf("a deleted label: %d %s", got.Status, got.Raw)
	}
	for _, l := range f.get(alice, "/repos/acme/api/labels?per_page=100").list(t) {
		if l["name"] == "wip" {
			t.Error("a deleted label is still listed")
		}
	}
	for _, l := range subs(t, f.get(alice, "/repos/acme/api/pulls/3").object(t), "labels") {
		if m, ok := l.(map[string]any); ok && m["name"] == "wip" {
			t.Error("a pull request still carries a deleted label")
		}
	}
}

func TestEmptyRepository(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "empty", Visibility: orgdomain.Public}))
	f.setUp()
	r := f.get("owen", "/repos/acme/empty")
	if r.Status != http.StatusOK {
		t.Fatalf("%d: %s", r.Status, r.Raw)
	}
	repo := r.object(t)
	created, err := time.Parse(time.RFC3339, str(t, repo, "created_at"))
	if err != nil {
		t.Fatal(err)
	}
	// GitHub finishes creating it 2 s later: its pushed_at and updated_at,
	// with no push (captured 2026-12-02).
	setUp := created.Add(2 * time.Second).Format(time.RFC3339)
	if repo["pushed_at"] != setUp || repo["updated_at"] != setUp {
		t.Errorf("pushed_at %v, updated_at %v, want %s", repo["pushed_at"], repo["updated_at"], setUp)
	}
	if n := len(f.get("owen", "/repos/acme/empty/labels").list(t)); n != 10 {
		t.Errorf("%d labels, want GitHub's ten defaults", n)
	}
	// contents/ is the root's contents, which an empty repository doesn't
	// have (captured new-repos 007).
	wantStatus(t, f.get("owen", "/repos/acme/empty/contents/"), http.StatusNotFound, "This repository is empty.")
}

func TestRepositoryDeleted(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	before := num(t, f.get("owen", "/orgs/acme").object(t), "public_repos")
	f.append(eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "gone", Visibility: orgdomain.Public, AutoInit: true}),
		eventlog.By("owen", prdomain.LabelCreated{Repo: "acme/gone", Name: "temporary"}),
		eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/gone", User: "erin", Permission: orgdomain.Write}))
	if got := num(t, f.get("owen", "/orgs/acme").object(t), "public_repos"); got != before+1 {
		t.Fatalf("public_repos %d after creating, want %d", got, before+1)
	}
	f.append(eventlog.By("owen", orgdomain.RepoDeleted{Repo: "acme/gone"}))
	for _, p := range []string{"/repos/acme/gone", "/repos/acme/gone/labels", "/repos/acme/gone/labels/temporary"} {
		if got := f.get("owen", p); got.Status != http.StatusNotFound {
			t.Errorf("%s after the delete: %d %s", p, got.Status, got.Raw)
		}
	}
	if got := num(t, f.get("owen", "/orgs/acme").object(t), "public_repos"); got != before {
		t.Errorf("public_repos %d after deleting, want %d", got, before)
	}
	for _, r := range f.get("owen", "/orgs/acme/repos?per_page=100").list(t) {
		if r["name"] == "gone" {
			t.Error("a deleted repository is still listed")
		}
	}
	// The name is free again, and the new repository starts afresh.
	f.append(eventlog.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "gone", Visibility: orgdomain.Public}))
	if got := f.get("owen", "/repos/acme/gone/labels/temporary"); got.Status != http.StatusNotFound {
		t.Errorf("the old repository's label in the new one: %d %s", got.Status, got.Raw)
	}
}
