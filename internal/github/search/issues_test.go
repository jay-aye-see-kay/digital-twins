package search

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// issue is a plain issue of acme/api for the tests of issue search.
func issue(id int64, title string, mod func(*prproj.SearchIssue)) prproj.SearchIssue {
	d := prproj.SearchIssue{
		ID: id, Number: int(id),
		Repository: orgproj.Repo{Name: "api", Owner: orgproj.Actor{Login: "acme"}},
		Author:     orgproj.Account{Actor: orgproj.Actor{Login: "dana"}},
		Title:      title, State: prdomain.Open,
		CreatedAt: time.Date(2026, 1, 1, 0, int(id), 0, 0, time.UTC)}
	d.UpdatedAt = d.CreatedAt
	if mod != nil {
		mod(&d)
	}
	return d
}

// qualifierFixture is three items: an open issue with labels, an assignee
// and comments, a closed one with a milestone and a mention, and a merged
// pull request.
func qualifierFixture() []prproj.SearchIssue {
	body := "Crashes when the cache is cold"
	closed := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	return []prproj.SearchIssue{
		issue(1, "Fix the cache", func(d *prproj.SearchIssue) {
			d.Body, d.Labels, d.Assignees = &body, []string{"Bug", "help wanted"}, []string{"bob"}
			d.Comments, d.CommentBodies = 2, []string{"seen in staging", "also on prod"}
		}),
		issue(2, "Document the API", func(d *prproj.SearchIssue) {
			d.State, d.StateReason, d.ClosedAt = prdomain.Closed, prdomain.NotPlanned, &closed
			d.Milestone = &prproj.Milestone{Title: "v1.0"}
			d.Mentions = []string{"erin"}
		}),
		issue(3, "A pull request", func(d *prproj.SearchIssue) { d.State, d.Pull = prdomain.Merged, &prproj.Pull{} }),
	}
}

type queryCase struct{ q, want string }

func runQueryCases(t *testing.T, cases []queryCase) {
	t.Helper()
	all := qualifierFixture()
	for _, c := range cases {
		q, err := ParseIssues(c.q, "bob")
		if err != nil {
			t.Errorf("%s: %v", c.q, err)
			continue
		}
		var got []int64
		for _, d := range all {
			if q.matchFields(d) {
				got = append(got, d.ID)
			}
		}
		if s := formatIDs(got); s != c.want {
			t.Errorf("%s: %s, want %s", c.q, s, c.want)
		}
	}
}

func TestIssueQualifiers(t *testing.T) {
	runQueryCases(t, []queryCase{
		{"is:issue", "[1 2]"},
		{"is:pr", "[3]"},
		{"is:open", "[1]"},
		{"is:closed", "[2 3]"},
		{"is:merged", "[3]"},
		{"is:unmerged", "[]"},
		{"state:closed type:issue", "[2]"},
		{"label:bug", "[1]"},
		{`label:"help wanted"`, "[1]"},
		{"label:bug,docs", "[1]"},
		{"label:bug label:docs", "[]"},
		{"-label:bug", "[2 3]"},
		{"no:label", "[2 3]"},
		{"no:milestone", "[1 3]"},
		{"milestone:V1.0", "[2]"},
		{"assignee:BOB", "[1]"},
		{"no:assignee", "[2 3]"},
		{"author:dana", "[1 2 3]"},
		{"mentions:erin", "[2]"},
		{"reason:\"not planned\"", "[2]"},
	})
}

func TestIssueNumbersDatesAndText(t *testing.T) {
	runQueryCases(t, []queryCase{
		{"comments:>=2", "[1]"},
		{"comments:0..1", "[2 3]"},
		{"closed:2026-01-05", "[2]"},
		{"closed:<2026-01-05", "[]"},
		{"created:>2026-01-01T00:01:00Z", "[2 3]"},
		{"cache", "[1]"},
		{"cache in:title", "[1]"},
		{"cold in:title", "[]"},
		{"cold in:body", "[1]"},
		{"staging", "[1]"},
		{"staging in:title,body", "[]"},
		{"-cache", "[2 3]"},
		{"\"the cache\"", "[1]"},
		{"document api", "[2]"},
	})
}

func formatIDs(ids []int64) string { return fmt.Sprint(ids) }

func TestIssueScopes(t *testing.T) {
	q, err := ParseIssues("repo:acme/api user:frank is:issue", "bob")
	if err != nil {
		t.Fatal(err)
	}
	d := issue(1, "x", nil)
	if !q.matchFields(d) || len(q.Scopes) != 2 {
		t.Errorf("scopes %v", q.Scopes)
	}
	d.Repository.Name = "ops"
	if q.matchFields(d) {
		t.Error("another repository matched repo:acme/api")
	}
	d.Repository.Owner.Login = "Frank"
	if !q.matchFields(d) {
		t.Error("user: should match its owner, ignoring case")
	}
}

func TestIssueQueryErrors(t *testing.T) {
	for q, want := range map[string]error{
		"":                       ErrMissing,
		"   ":                    ErrMissing,
		"involves:alice":         ErrNotImplemented,
		"status:":                ErrNotImplemented,
		"status:error":           ErrNotImplemented,
		"status:success,pending": ErrNotImplemented,
		"is:draft":               ErrNotImplemented,
		"reactions:>3":           ErrNotImplemented,
		"-in:title x":            ErrNotImplemented,
		"in:reactions x":         ErrNotImplemented,
		"no:project":             ErrNotImplemented,
		"is:open OR is:closed":   ErrNotImplemented,
		"created:yesterday":      ErrNotImplemented,
		"comments:lots":          ErrNotImplemented,
		"reason:wontfix":         ErrNotImplemented,
		"sort:reactions-desc x":  ErrNotImplemented,
		"sort:created-up x":      ErrNotImplemented,
		"repo:acme":              ErrNotImplemented,
		"-repo:acme/api":         ErrNotImplemented,
		`"unclosed`:              ErrNotImplemented,
	} {
		if _, err := ParseIssues(q, "bob"); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", q, err, want)
		}
	}
}

func TestIssueStatusQualifier(t *testing.T) {
	for _, c := range []struct {
		query string
		state prproj.RollupState
		want  bool
	}{
		{"STATUS:Success", prproj.RollupSuccess, true},
		{"status:failure", prproj.RollupFailure, true},
		{"status:pending", prproj.RollupPending, true},
		{"status:failure", prproj.RollupError, false},
		{"status:pending", "", false},
		{"-status:success", "", true},
		{"-status:success", prproj.RollupSuccess, false},
		{"status:success -status:pending", prproj.RollupSuccess, true},
		{"status:success status:pending", prproj.RollupSuccess, false},
	} {
		q, err := ParseIssues(c.query, "bob")
		if err != nil {
			t.Fatal(err)
		}
		if got := q.matchStatus(c.state); got != c.want {
			t.Errorf("%s with state %q: %t, want %t", c.query, c.state, got, c.want)
		}
	}
}

func TestSortQualifier(t *testing.T) {
	for q, want := range map[string][2]string{
		"x sort:comments-asc": {"comments", "asc"},
		"x sort:Updated":      {"updated", ""},
		"x sort:created-desc": {"created", "desc"},
		"x":                   {"", ""},
	} {
		p, err := ParseIssues(q, "bob")
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if s, o := p.Sort(); s != want[0] || o != want[1] {
			t.Errorf("%s: %s %s, want %v", q, s, o, want)
		}
	}
}

func TestSortIssues(t *testing.T) {
	mk := func() []prproj.SearchIssue {
		return []prproj.SearchIssue{
			issue(1, "a", func(d *prproj.SearchIssue) { d.TotalComments = 3 }),
			issue(2, "b", func(d *prproj.SearchIssue) { d.TotalComments = 1 }),
			issue(3, "c", func(d *prproj.SearchIssue) { d.TotalComments = 3 }),
		}
	}
	ids := func(s []prproj.SearchIssue) []int64 {
		return slices.Collect(func(yield func(int64) bool) {
			for _, d := range s {
				if !yield(d.ID) {
					return
				}
			}
		})
	}
	for _, c := range []struct{ sort, order, want string }{
		{"", "", "[3 2 1]"},         // best match: newest first
		{"", "asc", "[3 2 1]"},      // order is ignored without a sort
		{"comments", "", "[1 3 2]"}, // descending, the lower ID first among equals (issues-rest 667)
		{"comments", "asc", "[2 1 3]"},
		{"created", "asc", "[1 2 3]"},
		{"created", "desc", "[3 2 1]"},
		{"updated", "", "[3 2 1]"},
	} {
		s := mk()
		if err := SortIssues(s, c.sort, c.order); err != nil {
			t.Fatal(err)
		}
		if got := formatIDs(ids(s)); got != c.want {
			t.Errorf("sort=%q order=%q: %s, want %s", c.sort, c.order, got, c.want)
		}
	}
	if err := SortIssues(mk(), "reactions", ""); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("sort=reactions: %v", err)
	}
}

func TestLabelSearch(t *testing.T) {
	desc := "A capture label"
	labels := []prproj.Label{
		{ID: 1, Name: "cap-a-a", Description: &desc},
		{ID: 2, Name: "bug"},
		{ID: 3, Name: "cap-new-a"},
		{ID: 4, Name: "docs", Description: &desc},
	}
	for q, want := range map[string]string{
		"cap":               "[1 3]",
		"capture":           "[1 4]",
		"cap new":           "[3]", // both keywords
		"bug":               "[2]",
		"\"capture label\"": "[1 4]",
	} {
		p, err := ParseLabels(q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		var got []int64
		for _, l := range labels {
			if p.Match(l) {
				got = append(got, l.ID)
			}
		}
		if s := formatIDs(got); s != want {
			t.Errorf("%s: %s, want %s", q, s, want)
		}
	}
	for q, want := range map[string]error{"": ErrMissing, "is:open": ErrNotImplemented, "-bug": ErrNotImplemented} {
		if _, err := ParseLabels(q); !errors.Is(err, want) {
			t.Errorf("%q: %v", q, err)
		}
	}
	s := slices.Clone(labels)
	if err := SortLabels(s, "", ""); err != nil || s[0].ID != 1 {
		t.Errorf("best match: %v %v", err, s)
	}
	if err := SortLabels(s, "reactions", ""); !errors.Is(err, ErrNotImplemented) {
		t.Errorf("sort=reactions: %v", err)
	}
}
