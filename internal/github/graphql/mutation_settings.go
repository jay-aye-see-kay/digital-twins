package graphql

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The settings mutations (card 073), command handlers as createRepository
// is, appending the events REST's PATCH /repos/{owner}/{repo} and PATCH
// /orgs/{org} do. Nothing here is recorded: org-writes.sh's GraphQL block
// will confirm the errors and payloads. Believed until then: a repository
// or organisation the viewer can't see is NOT_FOUND as node(id:) words it, one
// it sees but may not change FORBIDDEN (noPermission), and a change to an
// archived repository FORBIDDEN with REST's message. Archiving an archived
// repository (or unarchiving one that isn't) and an update that sets nothing
// append nothing and answer the repository as it is. The three setting
// payloads' message (card 085) is believed wording: GitHub's isn't recorded
// (org-writes.sh asks for it).

// The setting payloads' messages, "confirming the result of updating" the
// setting (the schema's words; believed wording, card 085: GitHub's
// enterprise setting mutations answer in this form, and none is recorded).
// The same whichever value was set, and when it was already set.
const (
	msgSignoffUpdated = "Web commit signoff setting was successfully updated."
	msgForkingUpdated = "Allow private repository forking setting was successfully updated."
)

// msgArchived is GitHub's refusal of a change to an archived repository
// (believed, as REST's).
const msgArchived = "Repository was archived so is read-only."

// adminRepo is the repository a mutation's repositoryId names, as the viewer
// sees it, after the write gate: NOT_FOUND if it can't, FORBIDDEN unless an
// admin.
func (r *Resolver) adminRepo(ctx context.Context, id, mutation string) (orgproj.Repo, error) {
	return r.writableRepo(ctx, id, mutation, orgdomain.Admin)
}

// writableRepo is adminRepo for a mutation that needs least on the
// repository (updateTopics: maintain).
func (r *Resolver) writableRepo(ctx context.Context, id, mutation string, least orgdomain.Permission) (orgproj.Repo, error) {
	if err := r.writeGate(ctx); err != nil {
		return orgproj.Repo{}, err
	}
	v := viewerOf(ctx)
	kind, n, err := ids.ParseNode(id)
	var repo orgproj.Repo
	if err == nil && kind == ids.Repository {
		repo, err = r.repoByNode(ctx, id, n)
	} else {
		err = orgproj.ErrNotFound
	}
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return orgproj.Repo{}, notFound("Could not resolve to a node with the global id of '%s'.", id)
	case err != nil:
		return orgproj.Repo{}, fmt.Errorf("twin: %w", err)
	case !repo.Permission.AtLeast(least):
		return orgproj.Repo{}, noPermission(v, mutation)
	}
	return repo, nil
}

// ownedOrg is the organisation a mutation's organizationId names, after the
// write gate: NOT_FOUND if there is none, FORBIDDEN unless the viewer owns
// it.
func (r *Resolver) ownedOrg(ctx context.Context, id, mutation string) (orgproj.Org, error) {
	if err := r.writeGate(ctx); err != nil {
		return orgproj.Org{}, err
	}
	v := viewerOf(ctx)
	kind, n, err := ids.ParseNode(id)
	var o orgproj.Org
	if err == nil && kind == ids.Organization {
		o, err = r.reader.OrgByID(ctx, v, n)
	} else {
		err = orgproj.ErrNotFound
	}
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return orgproj.Org{}, notFound("Could not resolve to a node with the global id of '%s'.", id)
	case err != nil:
		return orgproj.Org{}, fmt.Errorf("twin: %w", err)
	case !o.ViewerIsOwner:
		return orgproj.Org{}, noPermission(v, mutation)
	}
	return o, nil
}

// writeRepo appends a repository mutation's event (none for nil) and reads
// the repository back for its payload.
func (r *Resolver) writeRepo(ctx context.Context, field, mutation string, repo orgproj.Repo, p eventlog.Payload) (*model.Repository, error) {
	v := viewerOf(ctx)
	if p != nil {
		if _, unarchive := p.(orgdomain.RepoUnarchived); repo.Archived && !unarchive {
			return nil, forbidden(msgArchived)
		}
		if err := r.command(ctx, field, p, refusals{notAllowed: func() error { return noPermission(v, mutation) }}); err != nil {
			return nil, err
		}
	}
	after, err := r.reader.RepoByID(ctx, v, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: the repository just written: %w", err)
	}
	return repoModel(after, v)
}

// writeOrg appends an organisation mutation's event and reads it back.
func (r *Resolver) writeOrg(ctx context.Context, field, mutation string, o orgproj.Org, p eventlog.Payload) (*model.Organization, error) {
	v := viewerOf(ctx)
	if err := r.command(ctx, field, p, refusals{notAllowed: func() error { return noPermission(v, mutation) }}); err != nil {
		return nil, err
	}
	after, err := r.reader.OrgByID(ctx, v, o.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: the organisation just written: %w", err)
	}
	return orgModel(after), nil
}

// UpdateRepository changes a repository's profile and features, as REST's
// PATCH does: one RepoSettingsChanged with what the input sets. A rename,
// sponsorships and the issue creation policy aren't modelled.
func (m mutationResolver) UpdateRepository(ctx context.Context, input model.UpdateRepositoryInput) (*model.UpdateRepositoryPayload, error) {
	const mutation = "UpdateRepository"
	repo, err := m.r.adminRepo(ctx, input.RepositoryID, mutation)
	if err != nil {
		return nil, err
	}
	switch {
	case input.Name != nil && *input.Name != repo.Name:
		return nil, notImplementedArg("Mutation.updateRepository(input: {name}): renaming a repository")
	case input.HasSponsorshipsEnabled != nil:
		return nil, notImplementedArg("Mutation.updateRepository(input: {hasSponsorshipsEnabled})")
	case input.IssueCreationPolicy != nil:
		return nil, notImplementedArg("Mutation.updateRepository(input: {issueCreationPolicy})")
	}
	p := orgdomain.RepoSettingsChanged{
		Repo: repo.FullName(), Description: input.Description, Homepage: input.HomepageURL,
		HasIssues: input.HasIssuesEnabled, HasWiki: input.HasWikiEnabled, HasProjects: input.HasProjectsEnabled,
		HasDiscussions: input.HasDiscussionsEnabled, HasPullRequests: input.HasPullRequestsEnabled, IsTemplate: input.Template,
	}
	if pol := input.PullRequestCreationPolicy; pol != nil {
		policy := orgdomain.PullRequestsByAll
		if *pol == model.PullRequestCreationPolicyCollaboratorsOnly {
			policy = orgdomain.PullRequestsByCollaborators
		}
		p.PullRequestCreationPolicy = &policy
	}
	var change eventlog.Payload
	if orgdomain.AnySet(p) {
		change = p
	}
	out, err := m.r.writeRepo(ctx, "Mutation.updateRepository", mutation, repo, change)
	if err != nil {
		return nil, err
	}
	return &model.UpdateRepositoryPayload{ClientMutationID: input.ClientMutationID, Repository: out}, nil
}

// ArchiveRepository archives a repository (RepoArchived).
func (m mutationResolver) ArchiveRepository(ctx context.Context, input model.ArchiveRepositoryInput) (*model.ArchiveRepositoryPayload, error) {
	const mutation = "ArchiveRepository"
	repo, err := m.r.adminRepo(ctx, input.RepositoryID, mutation)
	if err != nil {
		return nil, err
	}
	var p eventlog.Payload
	if !repo.Archived {
		p = orgdomain.RepoArchived{Repo: repo.FullName()}
	}
	out, err := m.r.writeRepo(ctx, "Mutation.archiveRepository", mutation, repo, p)
	if err != nil {
		return nil, err
	}
	return &model.ArchiveRepositoryPayload{ClientMutationID: input.ClientMutationID, Repository: out}, nil
}

// UnarchiveRepository unarchives a repository (RepoUnarchived).
func (m mutationResolver) UnarchiveRepository(ctx context.Context, input model.UnarchiveRepositoryInput) (*model.UnarchiveRepositoryPayload, error) {
	const mutation = "UnarchiveRepository"
	repo, err := m.r.adminRepo(ctx, input.RepositoryID, mutation)
	if err != nil {
		return nil, err
	}
	var p eventlog.Payload
	if repo.Archived {
		p = orgdomain.RepoUnarchived{Repo: repo.FullName()}
	}
	out, err := m.r.writeRepo(ctx, "Mutation.unarchiveRepository", mutation, repo, p)
	if err != nil {
		return nil, err
	}
	return &model.UnarchiveRepositoryPayload{ClientMutationID: input.ClientMutationID, Repository: out}, nil
}

// UpdateRepositoryWebCommitSignoffSetting sets whether a repository
// requires sign-off on web commits.
func (m mutationResolver) UpdateRepositoryWebCommitSignoffSetting(ctx context.Context, input model.UpdateRepositoryWebCommitSignoffSettingInput) (*model.UpdateRepositoryWebCommitSignoffSettingPayload, error) {
	const mutation = "UpdateRepositoryWebCommitSignoffSetting"
	repo, err := m.r.adminRepo(ctx, input.RepositoryID, mutation)
	if err != nil {
		return nil, err
	}
	p := orgdomain.RepoSettingsChanged{Repo: repo.FullName(), WebCommitSignoffRequired: &input.WebCommitSignoffRequired}
	out, err := m.r.writeRepo(ctx, "Mutation.updateRepositoryWebCommitSignoffSetting", mutation, repo, p)
	if err != nil {
		return nil, err
	}
	return &model.UpdateRepositoryWebCommitSignoffSettingPayload{ClientMutationID: input.ClientMutationID, Repository: out, Message: new(msgSignoffUpdated)}, nil
}

// UpdateOrganizationWebCommitSignoffSetting sets whether an organisation
// requires sign-off on web commits in all its repositories.
func (m mutationResolver) UpdateOrganizationWebCommitSignoffSetting(ctx context.Context, input model.UpdateOrganizationWebCommitSignoffSettingInput) (*model.UpdateOrganizationWebCommitSignoffSettingPayload, error) {
	const mutation = "UpdateOrganizationWebCommitSignoffSetting"
	o, err := m.r.ownedOrg(ctx, input.OrganizationID, mutation)
	if err != nil {
		return nil, err
	}
	out, err := m.r.writeOrg(ctx, "Mutation.updateOrganizationWebCommitSignoffSetting", mutation, o,
		orgdomain.OrgSettingChanged{Org: o.Login, WebCommitSignoffRequired: &input.WebCommitSignoffRequired})
	if err != nil {
		return nil, err
	}
	return &model.UpdateOrganizationWebCommitSignoffSettingPayload{ClientMutationID: input.ClientMutationID, Organization: out, Message: new(msgSignoffUpdated)}, nil
}

// UpdateOrganizationAllowPrivateRepositoryForkingSetting sets whether
// members may fork the organisation's private repositories.
func (m mutationResolver) UpdateOrganizationAllowPrivateRepositoryForkingSetting(ctx context.Context, input model.UpdateOrganizationAllowPrivateRepositoryForkingSettingInput) (*model.UpdateOrganizationAllowPrivateRepositoryForkingSettingPayload, error) {
	const mutation = "UpdateOrganizationAllowPrivateRepositoryForkingSetting"
	o, err := m.r.ownedOrg(ctx, input.OrganizationID, mutation)
	if err != nil {
		return nil, err
	}
	out, err := m.r.writeOrg(ctx, "Mutation.updateOrganizationAllowPrivateRepositoryForkingSetting", mutation, o,
		orgdomain.OrgSettingChanged{Org: o.Login, MembersCanForkPrivateRepos: &input.ForkingEnabled})
	if err != nil {
		return nil, err
	}
	return &model.UpdateOrganizationAllowPrivateRepositoryForkingSettingPayload{
		ClientMutationID: input.ClientMutationID, Organization: out, Message: new(msgForkingUpdated),
	}, nil
}
