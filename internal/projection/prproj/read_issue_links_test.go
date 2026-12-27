package prproj_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
)

// The link reads (card 097), on the story's linkedIssues: Epic has the
// private repository's "Secret part" and the closed "Second part" as
// sub-issues ("First part" moved to Another epic, "Soon gone" was deleted and
// "Soon moved" transferred, each leaving its links); "First part" is blocked
// by those two and is the one pinned issue.
// linkRead is the story's linked issues, read as alice.
type linkRead struct {
	t       *testing.T
	r       *prproj.Reader
	byTitle map[string]prproj.Issue
}

func newLinkRead(t *testing.T) linkRead {
	t.Helper()
	events, err := prtest.Story(time.Second).Events()
	if err != nil {
		t.Fatal(err)
	}
	w := newTwin(t)
	w.replay(events, nil)
	r := prproj.NewReader(w.proj, orgproj.NewReader(w.proj))
	byTitle := map[string]prproj.Issue{}
	for _, repo := range []string{"acme/api", "acme/ops"} {
		all, err := r.Issues(t.Context(), prproj.Viewer("alice"), repo, prproj.PullQuery{Page: everything()})
		if err != nil {
			t.Fatal(err)
		}
		for _, is := range all.Items {
			byTitle[is.Title] = is
		}
	}
	return linkRead{t: t, r: r, byTitle: byTitle}
}

func (lr linkRead) titles(p projection.Paged[prproj.Issue], err error) []string {
	lr.t.Helper()
	if err != nil {
		lr.t.Fatal(err)
	}
	out := make([]string, len(p.Items))
	for i, is := range p.Items {
		out[i] = is.Title
	}
	return out
}

// Sub-issues are in priority order, erin can't read the private
// repository's, and the summary counts every one.
func TestSubIssueReads(t *testing.T) {
	t.Parallel()
	lr := newLinkRead(t)
	ctx := t.Context()
	alice, erin := prproj.Viewer("alice"), prproj.Viewer("erin")
	epic, another, first := lr.byTitle["Epic"], lr.byTitle["Another epic"], lr.byTitle["First part"]
	if got := lr.titles(lr.r.SubIssues(ctx, alice, epic.ID, everything())); !slices.Equal(got, []string{"Secret part", "Second part"}) {
		t.Errorf("Epic's sub-issues as alice: %v", got)
	}
	if got := lr.titles(lr.r.SubIssues(ctx, erin, epic.ID, everything())); !slices.Equal(got, []string{"Second part"}) {
		t.Errorf("Epic's sub-issues as erin: %v", got)
	}
	if got := lr.titles(lr.r.SubIssues(ctx, alice, another.ID, everything())); !slices.Equal(got, []string{"First part"}) {
		t.Errorf("Another epic's sub-issues: %v", got)
	}
	l, err := lr.r.IssueLinks(ctx, erin, epic.ID)
	if err != nil || l.SubTotal != 2 || l.SubCompleted != 1 || l.PercentCompleted() != 50 {
		t.Errorf("Epic's links as erin: %+v, %v", l, err)
	}
	if p, err := lr.r.ParentIssue(ctx, alice, first.ID); err != nil || p.Title != "Another epic" {
		t.Errorf("First part's parent: %v, %v", p.Title, err)
	}
	if _, err := lr.r.ParentIssue(ctx, alice, epic.ID); err == nil {
		t.Error("Epic has a parent")
	}
}

// Blocked by two, one of them closed; in either order; and what was deleted
// or transferred left no link or pin behind.
func TestDependencyAndPinReads(t *testing.T) {
	t.Parallel()
	lr := newLinkRead(t)
	ctx := t.Context()
	alice, erin := prproj.Viewer("alice"), prproj.Viewer("erin")
	epic, another, first, second := lr.byTitle["Epic"], lr.byTitle["Another epic"], lr.byTitle["First part"], lr.byTitle["Second part"]
	l, err := lr.r.IssueLinks(ctx, alice, first.ID)
	if err != nil || l.TotalBlockedBy != 2 || l.BlockedBy != 1 || l.Blocking != 0 || l.TotalBlocking != 0 {
		t.Errorf("First part's links: %+v, %v", l, err)
	}
	if got := lr.titles(lr.r.Blockers(ctx, alice, first.ID, prproj.DependencyOrder{}, everything())); !slices.Equal(got, []string{"Secret part", "Second part"}) {
		t.Errorf("blocked by, newest first: %v", got)
	}
	if got := lr.titles(lr.r.Blockers(ctx, alice, first.ID, prproj.DependencyOrder{Ascending: true}, everything())); !slices.Equal(got, []string{"Second part", "Secret part"}) {
		t.Errorf("blocked by, oldest first: %v", got)
	}
	if got := lr.titles(lr.r.Blocking(ctx, alice, second.ID, prproj.DependencyOrder{}, everything())); !slices.Equal(got, []string{"First part"}) {
		t.Errorf("Second part blocks: %v", got)
	}
	pins, err := lr.r.PinnedIssues(ctx, erin, first.RepoID, everything())
	if err != nil || len(pins.Items) != 1 || pins.Items[0].Issue.Title != "First part" || pins.Items[0].PinnedBy.Login != "alice" {
		t.Errorf("pinned issues: %+v, %v", pins.Items, err)
	}
	if _, ok, err := lr.r.PinOf(ctx, alice, epic.ID); err != nil || ok {
		t.Errorf("Epic is pinned: %v, %v", ok, err)
	}
	if _, ok, err := lr.r.PinOf(ctx, alice, first.ID); err != nil || !ok {
		t.Errorf("First part isn't pinned: %v, %v", ok, err)
	}
	l, err = lr.r.IssueLinks(ctx, alice, lr.byTitle["Soon moved"].ID)
	if err != nil || l.TotalBlockedBy != 0 {
		t.Errorf("the transferred issue's links: %+v, %v", l, err)
	}
	if got := lr.titles(lr.r.Blocking(ctx, alice, another.ID, prproj.DependencyOrder{}, everything())); len(got) != 0 {
		t.Errorf("Another epic still blocks %v", got)
	}
}
