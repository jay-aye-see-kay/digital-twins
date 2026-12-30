package orgdb

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// CollaboratorAffiliation says which collaborators to list, as GraphQL's
// CollaboratorAffiliation and REST's affiliation.
type CollaboratorAffiliation string

// Affiliations. All lists everyone with access beyond reading a public
// repository: direct collaborators, and for an organisation's repository its
// owners and the members its base permission lets in (observed 2026-11-29: an
// owner is listed as admin under All and absent under Direct, and every
// member appears with at least their base permission). Direct lists
// the direct grants only. Outside lists the direct grants of users who aren't
// members of the owning organisation, so none for a user's repository
// (believed).
const (
	CollaboratorsAll     CollaboratorAffiliation = "all"
	CollaboratorsDirect  CollaboratorAffiliation = "direct"
	CollaboratorsOutside CollaboratorAffiliation = "outside"
)

// Collaborator is a user with access to a repository, at their effective
// permission on it, and where that access comes from.
type Collaborator struct {
	Account
	Permission orgdomain.Permission
	// Sources are where the access comes from (GraphQL's permissionSources).
	Sources []PermissionSource
}

// PermissionSource is one grant behind a collaborator's access: the owning
// organisation's (ownership or the base permission), a team's, or the
// repository's own (a direct grant).
type PermissionSource struct {
	Permission orgdomain.Permission
	// Org is true for the organisation's grant, false for the repository's.
	Org bool
	// Team is the ID of the team whose grant it is, 0 if it isn't a team's.
	Team int64
}

// permissionSources is GraphQL's permissionSources rule. Captured (org-reads)
// on an organisation's repositories: an owner has the organisation's admin and
// the repository's admin, though no direct grant shows under
// affiliation=direct; a member has the organisation's base permission, then
// their direct grant if any; an outside collaborator has their direct grant.
// Believed: a user's own repository gives its owner the repository's admin,
// and a member under a base permission of none has only their grant. Each
// team that gives the user access, themselves or through a child team, is one
// more source after these (withTeamSources; believed: no team was captured).
func permissionSources(ownerIsOrg bool, role orgdomain.Role, base, direct orgdomain.Permission, isOwner bool) []PermissionSource {
	var out []PermissionSource
	switch {
	case ownerIsOrg && role == orgdomain.RoleAdmin:
		return []PermissionSource{{Permission: orgdomain.Admin, Org: true}, {Permission: orgdomain.Admin}}
	case ownerIsOrg && role != "" && base != orgdomain.None:
		out = append(out, PermissionSource{Permission: base, Org: true})
	case !ownerIsOrg && isOwner:
		return []PermissionSource{{Permission: orgdomain.Admin}}
	}
	if direct != "" {
		out = append(out, PermissionSource{Permission: direct})
	}
	return out
}

// CollaboratorQuery is one page of a repository's collaborators.
type CollaboratorQuery struct {
	// Affiliation defaults to All.
	Affiliation CollaboratorAffiliation
	// Login keeps only the collaborator with this login, and Query only those
	// whose login or name contains it (case-insensitive).
	Login, Query string
	// MinPermission keeps only collaborators whose permission is at least
	// this (REST's permission filter, observed 2026-11-29 to include every
	// higher role: push lists writers, maintainers and admins). Empty keeps all.
	MinPermission orgdomain.Permission
	Page          statedb.PageArgs
}

// Collaborators lists a repository's collaborators, ordered by user ID.
// ErrNotFound if the viewer can't read the repository, and ErrForbidden if
// they lack write access to it (observed 2026-11-29: GraphQL answers FORBIDDEN
// and a null connection to a member with read, and to a non-member on a
// public repository).
func (r *Reader) Collaborators(ctx context.Context, v Viewer, fullName string, q CollaboratorQuery) (statedb.Paged[Collaborator], error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return statedb.Paged[Collaborator]{}, err
	}
	if !repo.Permission.AtLeast(orgdomain.Write) {
		return statedb.Paged[Collaborator]{}, fmt.Errorf("%w: collaborators of %q", ErrForbidden, fullName)
	}
	conds, args, err := collaboratorConds(repo.ID, q)
	if err != nil {
		return statedb.Paged[Collaborator]{}, err
	}
	ownerIsOrg := repo.Owner.Kind == KindOrganization
	spec := statedb.Spec[Collaborator]{
		Select: accountColumns + `, rp.permission,
			COALESCE((SELECT c.permission FROM collaborations c WHERE c.repo_id = rp.repo_id AND c.user_id = a.id), ''),
			COALESCE((SELECT m.role FROM memberships m WHERE m.org_id = ? AND m.user_id = a.id AND m.state = 'active'), ''),
			COALESCE((SELECT o.base_permission FROM orgs o WHERE o.actor_id = ?), 'none'),
			` + teamSources,
		SelectArgs: []any{repo.Owner.ID, repo.Owner.ID},
		From:       `FROM actors a JOIN repo_permissions rp ON rp.actor_id = a.id AND rp.repo_id = ?`,
		Where:      conds, Args: args, ID: accountID, Page: q.Page,
		Scan: func(scan func(dest ...any) error) (Collaborator, error) {
			var perm, direct, role, base, teams string
			a, err := scanAccount(scan, &perm, &direct, &role, &base, &teams)
			if err != nil {
				return Collaborator{}, err
			}
			sources, err := withTeamSources(permissionSources(ownerIsOrg, orgdomain.Role(role), orgdomain.Permission(base),
				orgdomain.Permission(direct), a.ID == repo.Owner.ID), teams)
			return Collaborator{Account: a, Permission: orgdomain.Permission(perm), Sources: sources}, err
		},
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return statedb.Paged[Collaborator]{}, fmt.Errorf("read collaborators: %w", err)
	}
	out, err := statedb.Paginate(ctx, db, spec)
	if err != nil {
		return statedb.Paged[Collaborator]{}, fmt.Errorf("list collaborators: %w", err)
	}
	return out, nil
}

// collaboratorConds are the conditions on repo_permissions rp and actors a
// that pick a collaborator query's rows, and their arguments after the
// repository's ID.
func collaboratorConds(repoID int64, q CollaboratorQuery) ([]string, []any, error) {
	const (
		direct = `EXISTS (SELECT 1 FROM collaborations c WHERE c.repo_id = rp.repo_id AND c.user_id = a.id)`
		// A user's own repository, or an organisation's that the user owns or
		// is let into by the base permission or a team.
		access = `EXISTS (SELECT 1 FROM repos r WHERE r.id = rp.repo_id AND r.owner_id = a.id)
			OR EXISTS (SELECT 1 FROM repos r JOIN orgs o ON o.actor_id = r.owner_id
				JOIN memberships m ON m.org_id = o.actor_id AND m.user_id = a.id AND m.state = 'active'
				WHERE r.id = rp.repo_id AND (m.role = 'admin' OR o.base_permission <> 'none'))
			OR ` + teamAccess
		outside = direct + ` AND EXISTS (SELECT 1 FROM repos r JOIN actors o ON o.id = r.owner_id AND o.kind = 'Organization'
			WHERE r.id = rp.repo_id AND NOT EXISTS (SELECT 1 FROM memberships m
				WHERE m.org_id = o.id AND m.user_id = a.id AND m.state = 'active'))`
	)
	conds := []string{isUser}
	switch q.Affiliation {
	case CollaboratorsDirect:
		conds = append(conds, direct)
	case CollaboratorsOutside:
		conds = append(conds, outside)
	case CollaboratorsAll, "":
		conds = append(conds, direct+` OR `+access)
	default:
		return nil, nil, fmt.Errorf("%w: collaborator affiliation %q", ErrFilter, q.Affiliation)
	}
	args := []any{repoID}
	if q.Login != "" {
		conds, args = append(conds, `a.login_key = ?`), append(args, key(q.Login))
	}
	if q.MinPermission != "" {
		conds, args = append(conds, `rp.rank >= ?`), append(args, q.MinPermission.Rank())
	}
	if q.Query != "" {
		conds = append(conds, `instr(a.login_key, ?) > 0 OR instr(lower(COALESCE(a.name, '')), ?) > 0`)
		args = append(args, key(q.Query), key(q.Query))
	}
	return conds, args, nil
}
