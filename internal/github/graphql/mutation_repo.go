package graphql

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
)

// Repository mutations (card 072): createRepository, a command handler as
// mutation.go describes, appending the RepoCreated REST's creates append.

// CreateRepository creates a repository in the viewer's account or, with
// ownerId, an organisation's, as REST's creates do (the same RepoCreated,
// refused by the same rule). The input has no autoInit: the repository
// starts empty. All of its answers but success are believed until
// org-writes.sh's GraphQL block runs: a name taken is UNPROCESSABLE "Name
// already exists on this account", an organisation the viewer may not create
// in FORBIDDEN, an ownerId that finds nothing NOT_FOUND as node(id:) words it.
func (m mutationResolver) CreateRepository(ctx context.Context, input model.CreateRepositoryInput) (*model.CreateRepositoryPayload, error) {
	const mutation = "CreateRepository"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	owner := string(v)
	if input.OwnerID != nil {
		o, err := m.r.ownerOf(ctx, *input.OwnerID)
		if err != nil {
			return nil, err
		}
		owner = o
	}
	// The rule REST's creates share (orgdomain.NewRepoVisibility).
	vis, err := orgdomain.NewRepoVisibility(string(input.Visibility))
	if err != nil {
		return nil, notImplementedArg("Mutation.createRepository(input: {visibility: " + string(input.Visibility) + "})")
	}
	if input.TeamID != nil {
		return nil, notImplementedArg("Mutation.createRepository(input: {teamId})")
	}
	// The rule REST's creates share (orgdomain.CheckNewRepoName). An empty
	// name is UNPROCESSABLE in REST's words, capitalised as for a taken
	// name (believed).
	if err := orgdomain.CheckNewRepoName(input.Name); errors.Is(err, orgdomain.ErrNameTooShort) {
		return nil, unprocessable("%s", capitalise(orgdomain.NameTooShort))
	} else if err != nil {
		return nil, notImplementedArg("Mutation.createRepository(input: {name}) with a name GitHub would rewrite")
	}
	// A scripted repository creation limit (faults.InApp), as GitHub
	// answered admin's createRepository hours after the last of many
	// creates (captured: org-writes-graphql 044). Where it falls among the
	// refusals is believed: after the input's own checks, before the event.
	if rule, ok := faults.Deferred(ctx); ok && rule.Effect == faultdomain.RepositoryCreationLimit {
		return nil, newError(ErrRateLimited, typeRateLimited, "You have created too many repositories, too quickly. Please try again later.")
	}
	p := orgdomain.RepoCreated{
		Owner: owner, Name: input.Name, Visibility: vis,
		Description: deref(input.Description), Homepage: deref(input.HomepageURL),
		// The schema's defaults (hasIssuesEnabled true, hasWikiEnabled
		// false) arrive filled in, as the GraphQL spec has an omitted input
		// field take its default (so GitHub can't tell them apart either):
		// the event records what differs from REST's defaults, so a GraphQL
		// create has no wiki unless asked.
		HasIssues: unlessDefault(input.HasIssuesEnabled, true), HasWiki: unlessDefault(input.HasWikiEnabled, true),
		IsTemplate: input.Template != nil && *input.Template,
	}
	if err := m.r.command(ctx, "Mutation.createRepository", p, refusals{
		notAllowed: func() error { return noPermission(v, mutation) },
		exists:     func() error { return unprocessable("Name already exists on this account") },
	}); err != nil {
		return nil, err
	}
	repo, err := m.r.reader.Repo(ctx, v, owner+"/"+input.Name)
	if err != nil {
		return nil, fmt.Errorf("twin: the repository just created: %w", err)
	}
	out, err := repoModel(repo.AsSetUp(), v) // as REST's 201 (believed)
	if err != nil {
		return nil, err
	}
	return &model.CreateRepositoryPayload{ClientMutationID: input.ClientMutationID, Repository: out}, nil
}
