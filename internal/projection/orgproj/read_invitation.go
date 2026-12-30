package orgproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// RepoInvitation is a pending invitation to collaborate on a repository
// (card 036).
type RepoInvitation struct {
	ID int64
	// Repo is the repository as the reader's viewer sees it; an invitee who
	// can't read it yet still gets its identity (captured: org-reads, charlie's
	// /user/repository_invitations names the private repository).
	Repo             Repo
	Invitee, Inviter Account
	Permission       orgdomain.Permission
	CreatedAt        time.Time
	// Expired is whether the read is made InvitationLifetime or more after
	// the invitation (believed: see orgdomain.InvitationLifetime).
	Expired bool
}

// RepoInvitations lists a repository's pending invitations, oldest first (by
// ID; believed beyond the one captured). ErrNotFound if the viewer can't read
// the repository, and ErrForbidden unless they administer it (captured:
// org-reads, a member with read gets a 403).
func (r *Reader) RepoInvitations(ctx context.Context, v Viewer, fullName string, page projection.PageArgs) (projection.Paged[RepoInvitation], error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return projection.Paged[RepoInvitation]{}, err
	}
	if !repo.Permission.AtLeast(orgdomain.Admin) {
		return projection.Paged[RepoInvitation]{}, fmt.Errorf("%w: invitations of %q", ErrForbidden, fullName)
	}
	return r.repoInvitations(ctx, v, `i.repo_id = ?`, repo.ID, page)
}

// ViewerRepoInvitations lists the viewer's own pending repository
// invitations, oldest first (believed beyond the one captured), expired ones
// included (believed: the representation has an expired flag).
func (r *Reader) ViewerRepoInvitations(ctx context.Context, v Viewer, page projection.PageArgs) (projection.Paged[RepoInvitation], error) {
	return r.repoInvitations(ctx, v, `i.invitee_id = (SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`, key(string(v)), page)
}

// RepoInvitationByID is the pending repository invitation with the given ID,
// whoever the viewer is (the write that names it decides who may), with its
// repository as the viewer sees it: ErrNotFound if there is none, as after
// it was accepted, declined or cancelled (card 075).
func (r *Reader) RepoInvitationByID(ctx context.Context, v Viewer, id int64) (RepoInvitation, error) {
	page, err := r.repoInvitations(ctx, v, `i.id = ?`, id, projection.PageArgs{Size: 1})
	if err != nil {
		return RepoInvitation{}, err
	}
	if len(page.Items) == 0 {
		return RepoInvitation{}, fmt.Errorf("%w: repository invitation %d", ErrNotFound, id)
	}
	return page.Items[0], nil
}

// VisibleRepoInvitation is the repository invitation with the ID, on the
// repository with repoID, for those REST shows it to (card 085: node(id:) of
// a RepositoryInvitation): an admin of the repository, as RepoInvitations,
// and the invitee, as ViewerRepoInvitations. Anyone else, an installation
// token included unless the repository's admin permission is its, gets
// ErrNotFound, as does an invitation that was accepted, declined or
// cancelled. readable is the repository as the viewer sees it (RepoByID,
// binding AccessKey), nil if they can't read it, as an invitee to a private
// one can't yet.
func (r *Reader) VisibleRepoInvitation(ctx context.Context, v Viewer, repoID, id int64) (in RepoInvitation, readable *Repo, err error) {
	in, err = r.RepoInvitationByID(ctx, v, id)
	if err != nil {
		return RepoInvitation{}, nil, err
	}
	if in.Repo.ID != repoID {
		return RepoInvitation{}, nil, fmt.Errorf("%w: repository invitation %d", ErrNotFound, id)
	}
	repo, err := r.RepoByID(ctx, v, repoID)
	switch {
	case err == nil:
		readable = &repo
	case !errors.Is(err, ErrNotFound):
		return RepoInvitation{}, nil, err
	}
	invitee := v != "" && CredentialFrom(ctx).Installation == nil && key(string(v)) == key(in.Invitee.Login)
	if !invitee && (readable == nil || !readable.Permission.AtLeast(orgdomain.Admin)) {
		return RepoInvitation{}, nil, fmt.Errorf("%w: repository invitation %d", ErrNotFound, id)
	}
	return in, readable, nil
}

func (r *Reader) repoInvitations(ctx context.Context, v Viewer, cond string, arg any, page projection.PageArgs) (projection.Paged[RepoInvitation], error) {
	type row struct {
		inv              RepoInvitation
		invitee, inviter int64
	}
	spec := projection.Spec[row]{
		Select: `i.id, i.invitee_id, i.inviter_id, i.permission, i.created_at, ` + projection.ReadNow + `, ` + repoColumns,
		From:   `FROM repo_invitations i JOIN repos r ON r.id = i.repo_id JOIN actors o ON o.id = r.owner_id` + ViewerJoin,
		Where:  []string{cond}, Args: []any{AccessKey(ctx, v), arg}, ID: "i.id", Page: page,
		Scan: func(scan func(dest ...any) error) (row, error) {
			var (
				rw            row
				perm, at, now string
				err           error
			)
			rw.inv.Repo, err = scanRepo(func(dest ...any) error {
				return scan(append([]any{&rw.inv.ID, &rw.invitee, &rw.inviter, &perm, &at, &now}, dest...)...)
			})
			if err != nil {
				return row{}, err
			}
			rw.inv.Permission = orgdomain.Permission(perm)
			created, err := projection.ParseTime(at)
			if err != nil {
				return row{}, fmt.Errorf("%w: invitation %d created_at: %w", projection.ErrDatabase, rw.inv.ID, err)
			}
			readAt, err := projection.ParseTime(now)
			if err != nil {
				return row{}, fmt.Errorf("%w: the read clock: %w", projection.ErrDatabase, err)
			}
			rw.inv.CreatedAt = created
			rw.inv.Expired = !readAt.Before(created.Add(orgdomain.InvitationLifetime))
			return rw, nil
		},
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[RepoInvitation]{}, fmt.Errorf("read repository invitations: %w", err)
	}
	raw, err := projection.Paginate(ctx, db, spec)
	if err != nil {
		return projection.Paged[RepoInvitation]{}, fmt.Errorf("list repository invitations: %w", err)
	}
	out := projection.Paged[RepoInvitation]{Cursors: raw.Cursors, Total: raw.Total, PageInfo: raw.PageInfo}
	for _, rw := range raw.Items {
		inv := rw.inv
		if inv.Invitee, err = r.AccountByID(ctx, rw.invitee, KindUser); err != nil {
			return projection.Paged[RepoInvitation]{}, err
		}
		// An App's bot adds collaborators too (repos/add-collaborator is
		// BotAllowed), so it can be the inviter.
		if inv.Inviter, err = r.AccountByID(ctx, rw.inviter, KindUser, KindBot); err != nil {
			return projection.Paged[RepoInvitation]{}, err
		}
		out.Items = append(out.Items, inv)
	}
	return out, nil
}

// Standing is a user's place on a repository as the collaborator writes need
// it (card 075): what decides whether adding them grants, changes, invites
// or does nothing.
type Standing struct {
	// Direct is the user's direct grant on the repository, or None.
	Direct orgdomain.Permission
	// Invitation is the ID of the user's pending invitation to it, or 0.
	Invitation int64
	// Member is whether the user is an active member of the organisation
	// that owns it (never, for a user's repository).
	Member bool
	// Base is the organisation's base permission for a Member, else None: they
	// can't be given less (orgdomain.BelowBase).
	Base orgdomain.Permission
}

// Standing is the user's Standing on the repository with the database ID,
// whoever asks: the write that needs it has already checked the viewer.
func (r *Reader) Standing(ctx context.Context, repoID int64, user Account) (Standing, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return Standing{}, fmt.Errorf("read standing: %w", err)
	}
	return standingOf(ctx, db, repoID, user.ID)
}

func standingOf(ctx context.Context, db projection.Querier, repoID, user int64) (Standing, error) {
	out, err := queryAll(ctx, db, func(rows *sql.Rows) (Standing, error) {
		var (
			s      Standing
			direct string
		)
		err := rows.Scan(&direct, &s.Invitation, &s.Base)
		s.Direct = orgdomain.Permission(direct)
		s.Member = s.Base != ""
		return s, scanErr(err)
	}, `SELECT
		coalesce((SELECT permission FROM collaborations WHERE repo_id = ?1 AND user_id = ?2), ''),
		coalesce((SELECT id FROM repo_invitations WHERE repo_id = ?1 AND invitee_id = ?2), 0),
		coalesce((SELECT o.base_permission FROM memberships m JOIN repos r ON r.owner_id = m.org_id JOIN orgs o ON o.actor_id = m.org_id
			WHERE r.id = ?1 AND m.user_id = ?2 AND m.state = 'active'), '')`, repoID, user)
	if err != nil {
		return Standing{}, err
	}
	if out[0].Direct == "" {
		out[0].Direct = orgdomain.None
	}
	if out[0].Base == "" {
		out[0].Base = orgdomain.None
	}
	return out[0], nil
}
