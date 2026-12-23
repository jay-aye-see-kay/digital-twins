package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
)

// ReposCodeownersErrors is GET /repos/{owner}/{repo}/codeowners/errors: what
// is wrong with the CODEOWNERS file of a branch, tag or commit, the default
// branch's if left out (card 178,
// docs/domain-branch-protection.md#codeowners). All of it is believed, from
// GitHub's description: a 404 where there is no file, or nothing by that name.
func (s *service) ReposCodeownersErrors(ctx context.Context, params oas.ReposCodeownersErrorsParams) (oas.ReposCodeownersErrorsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	commit, ok := g.Commit(params.Ref.Or(r.DefaultBranch))
	if !ok {
		return nil, x.notFound()
	}
	path, _, ok := prdomain.FindCodeOwners(commit)
	if !ok {
		return nil, x.notFound()
	}
	owners, err := s.pulls.CodeOwners(ctx, r.ID, commit)
	if err == nil && owners == nil {
		return nil, x.notImplemented("CODEOWNERS: the errors of a file that has no effect (3 MB or more, or a plan without code owners)")
	}
	if err != nil {
		return nil, x.ownersError(err)
	}
	found, err := owners.Errors()
	if err != nil {
		return nil, x.ownersError(err)
	}
	out := &oas.CodeownersErrors{Errors: make([]oas.CodeownersErrorsErrorsItem, len(found))}
	for i, e := range found {
		out.Errors[i] = oas.CodeownersErrorsErrorsItem{
			Line: e.Line, Column: e.Column, Source: oas.NewOptString(e.Source), Kind: e.Kind, Message: e.Message(), Path: path,
			Suggestion: oas.NewOptNilString(e.Suggestion),
		}
		if e.Suggestion == "" {
			out.Errors[i].Suggestion.SetToNull()
		}
	}
	return out, nil
}

// ownersError answers a file whose owners GitHub's reading of isn't known.
func (x *exchange) ownersError(err error) error {
	if errors.Is(err, prdomain.ErrOwnersUnmodelled) {
		return x.notImplemented(prdomain.OwnersCase(err))
	}
	return fmt.Errorf("code owners: %w", err)
}
