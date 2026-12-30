package prdb_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The issue reads (card 089, docs/domain-issues.md#shape) on the base world's
// plain issues: acme/api#13 and #14, and acme/ops#4 in the private
// repository.

func TestIssueReads(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	owen := prdb.Viewer(world.Owner)

	plain := must(r.Issue(ctx, owen, world.RepoAPI, 13))(t)
	if plain.IsPull() || plain.Pull != nil || plain.Author.Login != world.Erin || plain.State != prdomain.Closed || plain.StateReason != prdomain.Completed {
		t.Errorf("api#13: pull %v, author %s, state %s, reason %q", plain.Pull, plain.Author.Login, plain.State, plain.StateReason)
	}
	if plain.ClosedBy == nil || plain.ClosedBy.Login != world.Bob || plain.Milestone == nil || plain.Comments != 1 {
		t.Errorf("api#13: closed by %v, milestone %v, comments %d", plain.ClosedBy, plain.Milestone, plain.Comments)
	}
	if byID := must(r.IssueByID(ctx, owen, plain.ID))(t); byID.Number != 13 {
		t.Errorf("by ID: #%d", byID.Number)
	}

	// A pull request's issue is its facet, with the pull request.
	pr := must(r.Issue(ctx, owen, world.RepoAPI, 3))(t)
	pull := mustPull(t, r, owen, world.RepoAPI, 3)
	if pr.Pull == nil || pr.ID != pull.IssueID() || pr.NodeID() != pull.NodeID() || pr.Title != pull.Title || pr.UpdatedAt != pull.UpdatedAt {
		t.Errorf("api#3 as an issue: %+v", pr.IssueRef)
	}

	// The list has both kinds, by number when by ID.
	all := must(r.Issues(ctx, owen, world.RepoAPI, prdb.PullQuery{Page: everything()}))(t)
	numbers := make([]int, 0, len(all.Items))
	for _, is := range all.Items {
		numbers = append(numbers, is.Number)
	}
	if !slices.Equal(numbers, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}) {
		t.Errorf("acme/api's issues: %v", numbers)
	}
	if _, err := r.Issues(ctx, owen, world.RepoAPI, prdb.PullQuery{Base: "main"}); err == nil {
		t.Error("an issue list refuses a pull request's filters")
	}
}

// TestPlainIssuesFollowTheRepository: a plain issue in a private repository,
// and everything on it, is not found by a viewer who can't read the
// repository, the same as a missing one.
func TestPlainIssuesFollowTheRepository(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	errOf := func(_ any, err error) error { return err }
	ops4 := must(r.Issue(ctx, prdb.Viewer(world.Tom), world.RepoOps, 4))(t)
	if ops4.StateReason != prdomain.NotPlanned {
		t.Errorf("ops#4: %q", ops4.StateReason)
	}
	for _, v := range []prdb.Viewer{prdb.Viewer(world.Erin), ""} {
		for name, err := range map[string]error{
			"Issue":        errOf(r.Issue(ctx, v, world.RepoOps, 4)),
			"IssueByID":    errOf(r.IssueByID(ctx, v, ops4.ID)),
			"Issues":       errOf(r.Issues(ctx, v, world.RepoOps, prdb.PullQuery{Page: everything()})),
			"Labels":       errOf(r.Labels(ctx, v, ops4.ID, prdb.LabelsByCreated, false, everything())),
			"Assignees":    errOf(r.Assignees(ctx, v, ops4.ID, everything())),
			"Comments":     errOf(r.IssueComments(ctx, v, ops4.ID, everything())),
			"CommentsOf":   errOf(r.IssueCommentsOf(ctx, v, ops4.ID, prdb.CommentQuery{Page: everything()})),
			"Reactions":    errOf(r.Reactions(ctx, v, ops4.ID, prdomain.OnIssue, 0, prdb.ReactionQuery{Page: everything()})),
			"ReactionsSum": errOf(r.ReactionGroups(ctx, v, ops4.ID, prdomain.OnIssue, 0)),
		} {
			if !errors.Is(err, prdb.ErrNotFound) {
				t.Errorf("%s as %q: %v, want ErrNotFound", name, v, err)
			}
		}
	}
}

// TestParticipantsIncludePlainIssues (review fixes for 091): who opened or
// commented on a plain issue took part in the repository, as a pull
// request's author and commenters do, except to an installation token
// without issues, which can't read plain issues.
func TestParticipantsIncludePlainIssues(t *testing.T) {
	t.Parallel()
	b := world.Base()
	b.Repo(world.RepoAPI).OpenIssue("frank", "From frank").Number()
	b.Repo(world.RepoAPI).Issue(15).By("mia").Comment("Mia's comment")
	writes, err := b.Writes()
	if err != nil {
		t.Fatal(err)
	}
	w := newTwin(t)
	w.redo(writes, nil)
	org := orgdb.NewReader(w.state)
	r := prdb.NewReader(w.state, org)
	ctx := t.Context()
	idOf := func(l string) int64 { return must(org.User(ctx, l))(t).ID }
	frank, mia := idOf("frank"), idOf("mia")

	all := must(r.Participants(ctx, prdb.Viewer(world.Owner), world.RepoAPI))(t)
	if !slices.Contains(all, frank) || !slices.Contains(all, mia) {
		t.Errorf("participants %v leave out frank (%d) or mia (%d)", all, frank, mia)
	}
	prsOnly := orgdb.WithCredential(ctx, orgdb.Credential{Viewer: world.Owner,
		Installation: &orgdb.Grant{Permissions: map[string]string{"pull_requests": "read"}}})
	pulls := must(r.Participants(prsOnly, prdb.Viewer(world.Owner), world.RepoAPI))(t)
	if slices.Contains(pulls, frank) || slices.Contains(pulls, mia) || len(pulls) != len(all)-2 {
		t.Errorf("participants to a pull_requests token %v, all %v", pulls, all)
	}
}
