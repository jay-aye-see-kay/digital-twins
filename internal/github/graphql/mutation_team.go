package graphql

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
)

// The team mutations (card 077): updateTeamsRepository, REST's PUT
// /orgs/{org}/teams/{team_slug}/repos/{owner}/{repo} for several teams at
// once, and updateTeamReviewAssignment, a team's code review settings
// (stored and read back on Team; who is assigned is milestone 4's).
// Believed, none recorded: a team or repository the viewer can't see is
// NOT_FOUND as node(id:) words it; a viewer who isn't an owner or the team's
// maintainer (and, for a repository, its admin) is FORBIDDEN (noPermission);
// a team of another organisation, or more than ten, is UNPROCESSABLE.

// maintainedTeam is the team a mutation's ID names that the viewer may
// administer, for a mutation past its write gate: NOT_FOUND if the viewer
// can't see it, FORBIDDEN unless they are an owner or its maintainer (REST's
// is teamAdmin; its gatedTeam has no such check).
func (r *Resolver) maintainedTeam(ctx context.Context, id, mutation string) (orgdb.Team, error) {
	t, err := r.teamByNode(ctx, id)
	if err != nil {
		return orgdb.Team{}, err
	}
	if !t.CanAdminister() {
		return orgdb.Team{}, noPermission(viewerOf(ctx), mutation)
	}
	return t, nil
}

// UpdateTeamsRepository gives each team the permission on the repository,
// or changes theirs, in one TeamsRepoGranted. Teams that have it already
// keep it; if all do, nothing is written.
func (m mutationResolver) UpdateTeamsRepository(ctx context.Context, input model.UpdateTeamsRepositoryInput) (*model.UpdateTeamsRepositoryPayload, error) {
	const mutation = "UpdateTeamsRepository"
	repo, err := m.r.writableRepo(ctx, input.RepositoryID, mutation, orgdomain.Read)
	if err != nil {
		return nil, err
	}
	if len(input.TeamIds) == 0 || len(input.TeamIds) > orgdomain.MaxTeamsPerGrant {
		return nil, unprocessable("Between 1 and %d teams can be given access at once.", orgdomain.MaxTeamsPerGrant)
	}
	perm := orgdomain.Permission(strings.ToLower(string(input.Permission)))
	var teams []orgdb.Team
	var slugs []string
	for _, id := range input.TeamIds {
		t, err := m.r.maintainedTeam(ctx, id, mutation)
		if err != nil {
			return nil, err
		}
		if t.Org.ID != repo.Owner.ID {
			return nil, unprocessable("Team %s is not in the organization that owns %s.", t.Slug, repo.FullName())
		}
		if !t.ViewerIsOwner && !repo.CanAdminister() {
			return nil, noPermission(viewerOf(ctx), mutation)
		}
		if slices.ContainsFunc(teams, func(o orgdb.Team) bool { return o.ID == t.ID }) {
			continue
		}
		teams = append(teams, t)
		own, err := m.r.reader.TeamGrant(ctx, t, repo.ID)
		if err != nil {
			return nil, fmt.Errorf("twin: %w", err)
		}
		if own != perm {
			slugs = append(slugs, t.Slug)
		}
	}
	if len(slugs) > 0 {
		p := orgdomain.TeamsRepoGranted{Org: repo.Owner.Login, Teams: slugs, Repo: repo.FullName(), Permission: perm}
		if err := m.r.command(ctx, "Mutation.updateTeamsRepository", p, refusals{
			notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
			invalid:    func() error { return unprocessable("Could not give the teams access to %s.", repo.FullName()) },
		}); err != nil {
			return nil, err
		}
	}
	return m.r.teamsRepositoryPayload(ctx, input.ClientMutationID, repo, teams)
}

// teamsRepositoryPayload reads the repository and the teams back.
func (r *Resolver) teamsRepositoryPayload(ctx context.Context, clientID *string, repo orgdb.Repo, teams []orgdb.Team) (*model.UpdateTeamsRepositoryPayload, error) {
	v := viewerOf(ctx)
	repo, err := r.reader.RepoByID(ctx, v, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("twin: the repository just written: %w", err)
	}
	out, err := repoModel(repo, v)
	if err != nil {
		return nil, err
	}
	models := make([]*model.Team, len(teams))
	for i, t := range teams {
		if t, err = r.reader.TeamByID(ctx, v, t.ID); err != nil {
			return nil, fmt.Errorf("twin: a team just written: %w", err)
		}
		models[i] = teamModel(t)
	}
	return &model.UpdateTeamsRepositoryPayload{ClientMutationID: clientID, Repository: out, Teams: models}, nil
}

// UpdateTeamReviewAssignment sets the team's review assignment settings,
// each the input's value or its default (gqlgen fills the schema's in).
// An excluded user who isn't in the team or one of its child teams is
// UNPROCESSABLE (believed). Settings the team has already write nothing,
// as updateTeamsRepository's grants a team has.
func (m mutationResolver) UpdateTeamReviewAssignment(ctx context.Context, input model.UpdateTeamReviewAssignmentInput) (*model.UpdateTeamReviewAssignmentPayload, error) {
	const mutation = "UpdateTeamReviewAssignment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	t, err := m.r.maintainedTeam(ctx, input.ID, mutation)
	if err != nil {
		return nil, err
	}
	p := orgdomain.TeamReviewAssignmentChanged{
		Org: t.Org.Login, Team: t.Slug, Enabled: input.Enabled, MemberCount: input.TeamMemberCount,
		NotifyTeam: input.NotifyTeam, CountMembersAlreadyRequested: input.CountMembersAlreadyRequested,
		IncludeChildTeamMembers: input.IncludeChildTeamMembers, RemoveTeamRequest: input.RemoveTeamRequest,
	}
	if input.Algorithm != nil {
		p.Algorithm = orgdomain.TeamReviewAlgorithm(strings.ToLower(string(*input.Algorithm)))
	}
	for _, id := range input.ExcludedTeamMemberIds {
		u, err := m.r.nodeUser(ctx, id)
		if err != nil {
			return nil, err
		}
		p.Excluded = append(p.Excluded, u.Login)
	}
	same, err := m.r.sameReviewAssignment(ctx, t, p)
	if err != nil {
		return nil, err
	}
	if !same {
		if err := m.r.command(ctx, "Mutation.updateTeamReviewAssignment", p, refusals{
			notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
			invalid:    func() error { return unprocessable("Invalid review assignment settings for %s.", t.Slug) },
			reference:  func() error { return unprocessable("Excluded members must be members of %s.", t.Slug) },
		}); err != nil {
			return nil, err
		}
	}
	if t, err = m.r.reader.TeamByID(ctx, viewerOf(ctx), t.ID); err != nil {
		return nil, fmt.Errorf("twin: the team just written: %w", err)
	}
	return &model.UpdateTeamReviewAssignmentPayload{ClientMutationID: input.ClientMutationID, Team: teamModel(t)}, nil
}

// sameReviewAssignment reports whether the team's review assignment is
// already p's: every setting, and the same members excluded.
func (r *Resolver) sameReviewAssignment(ctx context.Context, t orgdb.Team, p orgdomain.TeamReviewAssignmentChanged) (bool, error) {
	own, excluded, err := r.reader.TeamReviewAssignment(ctx, t)
	if err != nil {
		return false, fmt.Errorf("twin: %w", err)
	}
	if own != p.Settings() {
		return false, nil
	}
	sent := make([]string, len(p.Excluded))
	for i, login := range p.Excluded {
		sent[i] = orgdomain.Fold(login)
	}
	slices.Sort(sent)
	return slices.Equal(sent, excluded), nil
}
