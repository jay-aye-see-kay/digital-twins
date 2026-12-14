package graphql

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
)

// MergeBranch merges a head (a branch or a commit) into a base branch
// (card 110, docs/domain-git.md#branches): the branches_merged event REST's
// POST /merges appends, a merge commit authored by the viewer and
// committed by GitHub. It isn't recorded (git-graphql, card 051), so only
// what every mutation shares is believed: FORBIDDEN without write. What
// GitHub answers a base or head that isn't there, nothing to merge, a
// conflict or an authorEmail (one of the viewer's verified addresses) isn't
// known, so each is not implemented rather than a guessed message.
func (m mutationResolver) MergeBranch(ctx context.Context, input model.MergeBranchInput) (*model.MergeBranchPayload, error) {
	const mutation = "MergeBranch"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, err := m.r.repoOfNode(ctx, input.RepositoryID)
	if err != nil {
		return nil, err
	}
	if err := refWriteRepo(ctx, repo, mutation); err != nil {
		return nil, err
	}
	if input.AuthorEmail != nil {
		return nil, notImplementedArg("Mutation.mergeBranch with an authorEmail")
	}
	unknown := func(what string) func() error {
		return func() error { return notImplementedArg("Mutation.mergeBranch " + what) }
	}
	p := prdomain.BranchesMerged{Repo: repo.FullName(), Base: input.Base, Head: input.Head}
	if input.CommitMessage != nil {
		p.CommitMessage = *input.CommitMessage
	}
	err = m.r.command(ctx, "Mutation.mergeBranch", p, refusals{
		cases: []refusalCase{
			{err: prdomain.ErrRefUnmodelled, answer: unknown("into a protected branch")},
			{err: prdomain.ErrNothingToMerge, answer: unknown("with nothing to merge")},
			{err: prdomain.ErrBaseMissing, answer: unknown("into a base that isn't there")},
			{err: prdomain.ErrHeadMissing, answer: unknown("of a head that isn't there")},
			{err: prdomain.ErrBranchConflict, answer: unknown("that conflicts")},
		},
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		invalid:    unknown("that the domain refuses"),
		reference:  unknown("naming what the repository doesn't have"),
	})
	if err != nil {
		return nil, err
	}
	g, err := m.r.pulls.GitObjects(ctx, viewerOf(ctx), repo.FullName())
	if err != nil {
		return nil, fmt.Errorf("twin: the objects of %s: %w", repo.FullName(), err)
	}
	tip, ok := g.Store.Tip(input.Base)
	if !ok {
		return nil, fmt.Errorf("%w: refs/heads/%s", errRefGone, input.Base)
	}
	c, err := m.r.commit(ctx, g.RepoID, tip.SHA)
	if err != nil {
		return nil, err
	}
	return &model.MergeBranchPayload{ClientMutationID: input.ClientMutationID, MergeCommit: c}, nil
}
