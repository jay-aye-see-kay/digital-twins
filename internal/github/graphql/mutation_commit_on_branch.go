package graphql

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// CreateCommitOnBranch makes one commit on a branch (card 111,
// docs/domain-git.md#contents): the branch_committed event, the files added
// and deleted on the tip expectedHeadOid names, authored by the viewer and
// committed by GitHub. It isn't recorded (git-graphql, card 051 part 2), so
// only what every mutation shares is believed: FORBIDDEN without write. What
// GitHub answers a branch that isn't there, a head that moved, a repeated
// path or a deletion of a file that isn't there isn't known, so each is not
// implemented rather than a guessed message.
func (m mutationResolver) CreateCommitOnBranch(ctx context.Context, input model.CreateCommitOnBranchInput) (*model.CreateCommitOnBranchPayload, error) {
	const mutation = "CreateCommitOnBranch"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	unknown := func(what string) error { return notImplementedArg("Mutation.createCommitOnBranch " + what) }
	repo, branch, err := m.r.committableBranch(ctx, input.Branch)
	if err != nil {
		return nil, err
	}
	if err := refWriteRepo(ctx, repo, mutation); err != nil {
		return nil, err
	}
	if err := checkOid(mutation, input.ExpectedHeadOid); err != nil {
		return nil, err
	}
	p := prdomain.BranchCommitted{Repo: repo.FullName(), Branch: branch, ExpectedHeadID: input.ExpectedHeadOid, Headline: input.Message.Headline}
	if input.Message.Body != nil {
		p.Body = *input.Message.Body
	}
	if fc := input.FileChanges; fc != nil {
		for _, a := range fc.Additions {
			p.Additions = append(p.Additions, prdomain.File{Path: a.Path, ContentBase64: a.Contents})
		}
		for _, d := range fc.Deletions {
			p.Deletions = append(p.Deletions, d.Path)
		}
	}
	err = m.r.command(ctx, "Mutation.createCommitOnBranch", p, refusals{
		cases: append(protectedChange("Mutation.createCommitOnBranch"), []refusalCase{
			{err: prdomain.ErrHeadMoved, answer: func() error { return unknown("whose expectedHeadOid isn't the branch's head") }},
			{err: prdomain.ErrBranchMissing, answer: func() error { return unknown("on a branch that isn't there") }},
			{err: prdomain.ErrNotSetUp, detail: func(err error) error {
				return notImplementedArg("Mutation.createCommitOnBranch: " + prdomain.NotSetUpCase(err))
			}},
			{err: prdomain.ErrContentsUnmodelled, answer: func() error { return unknown("that the twin doesn't model (docs/domain-git.md#contents)") }},
		}...),
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		invalid:    func() error { return unknown("that the domain refuses") },
		reference:  func() error { return unknown("naming what the repository doesn't have") },
	})
	if err != nil {
		return nil, err
	}
	g, err := m.r.pulls.GitObjects(ctx, viewerOf(ctx), repo.FullName())
	if err != nil {
		return nil, fmt.Errorf("twin: the objects of %s: %w", repo.FullName(), err)
	}
	tip, ok := g.Store.Tip(branch)
	if !ok {
		return nil, fmt.Errorf("%w: refs/heads/%s", errRefGone, branch)
	}
	c, err := m.r.commit(ctx, g.RepoID, tip.SHA)
	if err != nil {
		return nil, err
	}
	return &model.CreateCommitOnBranchPayload{ClientMutationID: input.ClientMutationID, Commit: c, Ref: defaultBranchModel(g.RepoID, branch)}, nil
}

// committableBranch is the repository and branch a CommittableBranch names:
// a ref's node ID, or a repository's nameWithOwner and a branch's name.
func (r *Resolver) committableBranch(ctx context.Context, b *model.CommittableBranch) (orgproj.Repo, string, error) {
	switch {
	case b.ID != nil && b.RepositoryNameWithOwner == nil && b.BranchName == nil:
		repo, g, ok, err := r.refOfNode(ctx, *b.ID)
		if err != nil {
			return orgproj.Repo{}, "", err
		}
		name, isBranch := strings.CutPrefix(g.Name, headsPrefix)
		if !ok || !isBranch {
			return orgproj.Repo{}, "", notImplementedArg("Mutation.createCommitOnBranch on a ref that isn't a branch")
		}
		return repo, name, nil
	case b.ID == nil && b.RepositoryNameWithOwner != nil && b.BranchName != nil:
		repo, err := r.reader.Repo(ctx, viewerOf(ctx), *b.RepositoryNameWithOwner)
		if err != nil {
			return orgproj.Repo{}, "", fail(err, "Could not resolve to a Repository with the name '"+*b.RepositoryNameWithOwner+"'.")
		}
		return repo, strings.TrimPrefix(*b.BranchName, headsPrefix), nil
	}
	return orgproj.Repo{}, "", notImplementedArg("Mutation.createCommitOnBranch with a branch named by neither its ID nor a repository and a name, or by both")
}
