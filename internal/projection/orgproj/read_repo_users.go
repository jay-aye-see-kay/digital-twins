package orgproj

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// A repository's assignable and mentionable users (card 082): GraphQL's
// assignableUsers, mentionableUsers and suggestedActors.

// RepoUserKind says which of a repository's users RepoUsers lists.
type RepoUserKind int

// The kinds.
const (
	// Assignable are the users an issue or a pull request of the repository
	// can be assigned to: everyone with write access or above, and the owning organisation's
	// members who can read it (believed, from GitHub's docs on assigning: "anyone with write
	// permissions to the repository, and organization members with read permissions to the
	// repository"; an issue's own commenters, the rest of that rule, are the issue's, not the
	// repository's). REST's assignees and the check of one user use it too.
	Assignable RepoUserKind = iota + 1
	// Mentionable are the users with access to the repository beyond
	// reading it as the public may, and those who took part in it
	// (RepoUserQuery.Participants; believed: not recorded).
	Mentionable
)

// RepoUserQuery is one page of a repository's assignable or mentionable
// users.
type RepoUserQuery struct {
	Kind RepoUserKind
	// Query keeps only those whose login or name contains it
	// (case-insensitive), as the collaborators' query does.
	Query string
	// Logins, if not nil, keeps only the users with these logins.
	Logins []string
	// Participants are the accounts that took part in the repository
	// (prproj.Reader.Participants), which Mentionable adds.
	Participants []int64
	Page         projection.PageArgs
}

// RepoUsers lists a repository's assignable or mentionable users, ordered
// by user ID (believed: GitHub's order wasn't recorded), or ErrNotFound if
// the viewer can't read the repository. Every viewer who can read it may
// list them (believed: gh's `pr create` reads them with read access), but
// not everyone in them: see repoUserVisible.
func (r *Reader) RepoUsers(ctx context.Context, v Viewer, fullName string, q RepoUserQuery) (projection.Paged[Account], error) {
	repo, err := r.Repo(ctx, v, fullName)
	if err != nil {
		return projection.Paged[Account]{}, err
	}
	visible, visibleArgs, err := r.repoUserVisible(ctx, v, repo, q.Kind)
	if err != nil {
		return projection.Paged[Account]{}, err
	}
	conds, args, err := repoUserKind(repo, q, visible, visibleArgs)
	if err != nil {
		return projection.Paged[Account]{}, err
	}
	if q.Logins != nil {
		keys := make([]string, len(q.Logins))
		for i, l := range q.Logins {
			keys[i] = key(l)
		}
		list, err := json.Marshal(keys)
		if err != nil {
			return projection.Paged[Account]{}, fmt.Errorf("repository users: %w", err)
		}
		conds, args = append(conds, `a.login_key IN (SELECT value FROM json_each(?))`), append(args, string(list))
	}
	if q.Query != "" {
		conds = append(conds, `instr(a.login_key, ?) > 0 OR instr(lower(COALESCE(a.name, '')), ?) > 0`)
		args = append(args, key(q.Query), key(q.Query))
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return projection.Paged[Account]{}, fmt.Errorf("read repository users: %w", err)
	}
	out, err := projection.Paginate(ctx, db, projection.Spec[Account]{
		Select: accountColumns, From: fromActors, Where: conds, Args: args, ID: accountID, Page: q.Page,
		Scan: func(scan func(dest ...any) error) (Account, error) { return scanAccount(scan) },
	})
	if err != nil {
		return projection.Paged[Account]{}, fmt.Errorf("list repository users: %w", err)
	}
	return out, nil
}

// repoUserVisible is the condition on actors a (and its binds) keeping the
// repository's users the viewer may see in the lists: believed, and the
// conservative reading, as no recording lists them for a viewer who can't
// see everyone. A viewer with write access or above sees them all, as they
// may list the repository's collaborators (Collaborators). Anyone else
// sees themselves, the repository's owner, and those of the owning
// organisation's active members whose membership they could see in its
// member list: the public ones, or all of them for a viewer who sees
// concealed members (seesConcealedMembers, which binds AccessKey). So a
// reader doesn't learn of a concealed member or an outside collaborator
// from who may be assigned or mentioned. A participant, whom
// RepoUserQuery.Participants adds to the mentionable users, took part in
// public and isn't narrowed.
//
// The assignable users add the repository's direct collaborators, whom any
// viewer who can read the repository sees (card 096, captured: issues-rest
// 168 to 170, where charlie, who has read, and an anonymous reader saw the
// one direct collaborator, bravo, and not admin and alpha, who are members
// without a public membership; the rule beyond that datum is believed).
func (r *Reader) repoUserVisible(ctx context.Context, v Viewer, repo Repo, kind RepoUserKind) (string, []any, error) {
	if repo.Permission.AtLeast(orgdomain.Write) {
		return `1`, nil, nil
	}
	seeAll := false
	if repo.Owner.Kind == KindOrganization {
		var err error
		if seeAll, err = r.seesConcealedMembers(ctx, v, repo.Owner.Login); err != nil {
			return "", nil, err
		}
	}
	cond := `a.login_key = ? OR a.id = ? OR EXISTS (SELECT 1 FROM memberships vm
		WHERE vm.org_id = ? AND vm.user_id = a.id AND vm.state = 'active' AND (vm.public = 1 OR ?))`
	args := []any{key(string(v)), repo.Owner.ID, repo.Owner.ID, seeAll}
	if kind == Assignable {
		cond += ` OR EXISTS (SELECT 1 FROM collaborations c WHERE c.repo_id = ? AND c.user_id = a.id)`
		args = append(args, repo.ID)
	}
	return `(` + cond + `)`, args, nil
}

// repoUserKind is the condition (and its binds) keeping the users of the
// query's kind, each narrowed by visible, and the participants for the
// mentionable.
func repoUserKind(repo Repo, q RepoUserQuery, visible string, visibleArgs []any) ([]string, []any, error) {
	conds := []string{isUser}
	var args []any
	switch q.Kind {
	case Assignable:
		conds = append(conds, `EXISTS (SELECT 1 FROM repo_permissions rp WHERE rp.repo_id = ? AND rp.actor_id = a.id
			AND (rp.rank >= ? OR EXISTS (SELECT 1 FROM memberships m
				WHERE m.org_id = ? AND m.user_id = a.id AND m.state = 'active')))`, visible)
		args = append(args, repo.ID, orgdomain.AssignableAtLeast.Rank(), repo.Owner.ID)
		args = append(args, visibleArgs...)
	case Mentionable:
		ids, err := json.Marshal(append([]int64{}, q.Participants...))
		if err != nil {
			return nil, nil, fmt.Errorf("mentionable users: %w", err)
		}
		if repo.Visibility == orgdomain.Public {
			// Everyone can read a public repository, so its mentionable
			// users are every user: narrowing them would tell by who was
			// missing who has more than read.
			visible, visibleArgs = `1`, nil
		}
		conds = append(conds, `(EXISTS (SELECT 1 FROM repo_permissions rp WHERE rp.repo_id = ? AND rp.actor_id = a.id) AND `+visible+`)
			OR a.id IN (SELECT value FROM json_each(?))`)
		args = append(args, repo.ID)
		args = append(args, visibleArgs...)
		args = append(args, string(ids))
	default:
		return nil, nil, fmt.Errorf("%w: repository user kind %d", ErrFilter, q.Kind)
	}
	return conds, args, nil
}
