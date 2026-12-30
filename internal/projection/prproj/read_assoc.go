package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Association is how an author relates to the repository a pull request, a
// comment or a review is in: GitHub's authorAssociation, the same string on
// both APIs.
type Association string

// The associations the twin can produce. FIRST_TIMER (no commit anywhere on
// GitHub) and MANNEQUIN have no cause in the model.
const (
	AssociationOwner                Association = "OWNER"
	AssociationMember               Association = "MEMBER"
	AssociationCollaborator         Association = "COLLABORATOR"
	AssociationContributor          Association = "CONTRIBUTOR"
	AssociationFirstTimeContributor Association = "FIRST_TIME_CONTRIBUTOR"
	AssociationNone                 Association = "NONE"
)

// associations works out the association of each author with a repository,
// from the rows the permissions are made of, so it is live: a comment's
// association changes when its author joins the organisation (believed,
// docs/domain-pull-requests.md "authorAssociation"). The first rule that
// matches wins:
//
//  1. OWNER: the account owns the repository (a user-owned one: whether an
//     organisation's owners read OWNER or MEMBER is open, and MEMBER is what
//     was observed for its staff);
//  2. MEMBER: an active member of the organisation that owns it, if the
//     viewer can see the membership (public, their own, or the viewer is a
//     member too);
//  3. COLLABORATOR: a direct grant;
//  4. CONTRIBUTOR: the author of a commit in the default branch's history
//     (identified by the account's noreply address);
//  5. FIRST_TIME_CONTRIBUTOR: has opened a pull request here;
//  6. NONE.
//
// The sets are read once per read (env) and repository, and the last two only
// if an author gets that far: a page of pull requests asks for each one's
// association, and walking the default branch's history for every row was a
// fifth of the agreement tests' time (card 055).
func (e *env) associations(ctx context.Context, repoID int64, authors []int64) (map[int64]Association, error) {
	out := make(map[int64]Association, len(authors))
	if len(authors) == 0 {
		return out, nil
	}
	rs, err := e.assocSets(ctx, repoID)
	if err != nil {
		return nil, err
	}
	for _, id := range authors {
		if _, done := out[id]; done {
			continue
		}
		a, err := e.account(ctx, id)
		if err != nil {
			return nil, err
		}
		if out[id], err = rs.association(ctx, e, id, a.Login); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// repoSets are what associations reads of one repository, for one read.
// committers and openers stay nil until an author needs them.
type repoSets struct {
	repoID                 int64
	owner                  int64
	ownerIsUser            bool
	members, collaborators map[int64]bool
	committers             map[string]bool
	openers                map[int64]bool
}

// assocSets reads (once per read) the owner, members and collaborators of a
// repository.
func (e *env) assocSets(ctx context.Context, repoID int64) (*repoSets, error) {
	if rs, ok := e.assoc[repoID]; ok {
		return rs, nil
	}
	rs := &repoSets{repoID: repoID}
	var err error
	if rs.owner, rs.ownerIsUser, err = e.owner(ctx, repoID); err != nil {
		return nil, err
	}
	// A membership the viewer can't see doesn't make MEMBER: a concealed
	// member with a grant reads COLLABORATOR to an anonymous viewer
	// (observed, captures/20261201T083900Z-limits). Visible as everywhere
	// else: public, the member themself, or the viewer a member too.
	const viewer = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
	if rs.members, err = e.idSet(ctx, `SELECT m.user_id FROM memberships m WHERE m.org_id = ? AND m.state = 'active'
		AND (m.public = 1 OR m.user_id = `+viewer+` OR EXISTS (SELECT 1 FROM memberships vm
			WHERE vm.org_id = m.org_id AND vm.user_id = `+viewer+` AND vm.state = 'active'))`,
		rs.owner, key(string(e.v)), key(string(e.v))); err != nil {
		return nil, err
	}
	if rs.collaborators, err = e.idSet(ctx, `SELECT user_id FROM collaborations WHERE repo_id = ?`, repoID); err != nil {
		return nil, err
	}
	if e.assoc == nil {
		e.assoc = map[int64]*repoSets{}
	}
	e.assoc[repoID] = rs
	return rs, nil
}

// association is the first rule (associations) that matches the author.
func (rs *repoSets) association(ctx context.Context, e *env, id int64, login string) (Association, error) {
	switch {
	case rs.ownerIsUser && id == rs.owner:
		return AssociationOwner, nil
	case rs.members[id]:
		return AssociationMember, nil
	case rs.collaborators[id]:
		return AssociationCollaborator, nil
	}
	if rs.committers == nil {
		var err error
		if rs.committers, err = e.committerEmails(ctx, rs.repoID); err != nil {
			return "", err
		}
	}
	if rs.committers[strings.ToLower(gitmodel.NoReplyEmail(id, login))] {
		return AssociationContributor, nil
	}
	if rs.openers == nil {
		var err error
		if rs.openers, err = e.idSet(ctx, `SELECT DISTINCT author_id FROM issues WHERE repo_id = ? AND pull_id IS NOT NULL`, rs.repoID); err != nil {
			return "", err
		}
	}
	if rs.openers[id] {
		return AssociationFirstTimeContributor, nil
	}
	return AssociationNone, nil
}

// owner is the ID of the account that owns a repository, and whether it is a
// user.
func (e *env) owner(ctx context.Context, repoID int64) (id int64, isUser bool, err error) {
	type row struct {
		id   int64
		kind string
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.id, &x.kind))
	}, `SELECT o.id, o.kind FROM repos r JOIN actors o ON o.id = r.owner_id WHERE r.id = ?`, repoID)
	if err != nil {
		return 0, false, err
	}
	if len(rows) == 0 {
		return 0, false, fmt.Errorf("%w: repository %d", ErrInconsistent, repoID)
	}
	return rows[0].id, rows[0].kind == kindUser, nil
}

func (e *env) idSet(ctx context.Context, query string, args ...any) (map[int64]bool, error) {
	ids, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, query, args...)
	if err != nil {
		return nil, err
	}
	set := make(map[int64]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

// committerEmails are the author emails of every commit reachable from the
// repository's default branch, lower case. They are kept for the branch's last
// commit, whose history never changes.
func (e *env) committerEmails(ctx context.Context, repoID int64) (emails map[string]bool, err error) {
	tips, err := queryAll(ctx, e.db, scanOne[string], `SELECT b.tip_sha FROM git_branches b JOIN repos r ON r.id = b.repo_id AND b.name = r.default_branch WHERE b.repo_id = ?`, repoID)
	if err != nil || len(tips) == 0 {
		return map[string]bool{}, err
	}
	err = projection.KeptBy(e.db, committersKey(repoID), func() *committers { return &committers{} }, func(k *committers) error {
		if k.tip != tips[0] {
			all, err := queryAll(ctx, e.db, scanOne[string], `WITH RECURSIVE reach(sha) AS (
					SELECT ?1
					UNION
					SELECT p.parent_sha FROM git_parents p JOIN reach ON p.sha = reach.sha WHERE p.repo_id = ?2
				)
				SELECT DISTINCT lower(c.author_email) FROM git_commits c JOIN reach ON reach.sha = c.sha WHERE c.repo_id = ?2`, tips[0], repoID)
			if err != nil {
				return err
			}
			*k = committers{tip: tips[0], emails: make(map[string]bool, len(all))}
			for _, s := range all {
				k.emails[s] = true
			}
		}
		emails = k.emails
		return nil
	})
	return emails, err //nolint:wrapcheck // queryAll's
}

// committers are who has a commit in a branch's history, by the branch's last commit.
type committers struct {
	tip    string
	emails map[string]bool
}

type committersKey int64
