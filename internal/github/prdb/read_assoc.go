package prdb

import (
	"context"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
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
func (e *env) associations(ctx context.Context, repoID int64, authors []int64) map[int64]Association {
	out := make(map[int64]Association, len(authors))
	if len(authors) == 0 {
		return out
	}
	rs := e.assocSets(ctx, repoID)
	for _, id := range authors {
		if _, done := out[id]; done {
			continue
		}
		a := e.account(ctx, id)
		out[id] = rs.association(ctx, e, id, a.Login)
	}
	return out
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
func (e *env) assocSets(ctx context.Context, repoID int64) *repoSets {
	return kept(&e.assoc, repoID, func() *repoSets { return e.readAssocSets(repoID) })
}

func (e *env) readAssocSets(repoID int64) *repoSets {
	rs := &repoSets{repoID: repoID}
	rs.owner, rs.ownerIsUser = e.owner(repoID)
	// A membership the viewer can't see doesn't make MEMBER: a concealed
	// member with a grant reads COLLABORATOR to an anonymous viewer
	// (observed, captures/20261201T083900Z-limits). Visible as everywhere
	// else: public, the member themself, or the viewer a member too.
	const viewer = `(SELECT id FROM actors WHERE login_key = ? AND kind = 'User')`
	rs.members = e.idSet(`SELECT m.user_id FROM memberships m WHERE m.org_id = ? AND m.state = 'active'
		AND (m.public = 1 OR m.user_id = `+viewer+` OR EXISTS (SELECT 1 FROM memberships vm
			WHERE vm.org_id = m.org_id AND vm.user_id = `+viewer+` AND vm.state = 'active'))`,
		rs.owner, key(string(e.v)), key(string(e.v)))
	rs.collaborators = e.idSet(`SELECT user_id FROM collaborations WHERE repo_id = ?`, repoID)
	return rs
}

// association is the first rule (associations) that matches the author.
func (rs *repoSets) association(ctx context.Context, e *env, id int64, login string) Association {
	switch {
	case rs.ownerIsUser && id == rs.owner:
		return AssociationOwner
	case rs.members[id]:
		return AssociationMember
	case rs.collaborators[id]:
		return AssociationCollaborator
	}
	if rs.committers == nil {
		rs.committers = e.committerEmails(rs.repoID)
	}
	if rs.committers[strings.ToLower(gitmodel.NoReplyEmail(id, login))] {
		return AssociationContributor
	}
	if rs.openers == nil {
		rs.openers = e.idSet(`SELECT DISTINCT author_id FROM issues WHERE repo_id = ? AND pull_id IS NOT NULL`, rs.repoID)
	}
	if rs.openers[id] {
		return AssociationFirstTimeContributor
	}
	return AssociationNone
}

// owner is the ID of the account that owns a repository, and whether it is a
// user.
func (e *env) owner(repoID int64) (id int64, isUser bool) {
	e.db.Row(`SELECT o.id, o.kind = 'User' FROM repos r JOIN actors o ON o.id = r.owner_id WHERE r.id = ?`, []any{repoID}, &id, &isUser)
	return id, isUser
}

func (e *env) idSet(query string, args ...any) map[int64]bool {
	set := map[int64]bool{}
	for _, id := range statedb.All(e.db, statedb.Column[int64], query, args...) {
		set[id] = true
	}
	return set
}

// committerEmails are the author emails of every commit reachable from the
// repository's default branch, lower case. They are kept for the branch's last
// commit, whose history never changes.
func (e *env) committerEmails(repoID int64) (emails map[string]bool) {
	var tip string
	if !e.db.Get(`SELECT b.tip_sha FROM git_branches b JOIN repos r ON r.id = b.repo_id AND b.name = r.default_branch WHERE b.repo_id = ?`, []any{repoID}, &tip) {
		return map[string]bool{}
	}
	statedb.KeptBy(e.db, committersKey(repoID), func() *committers { return &committers{} }, func(k *committers) {
		if k.tip != tip {
			all := statedb.All(e.db, statedb.Column[string], `WITH RECURSIVE reach(sha) AS (
					SELECT ?1
					UNION
					SELECT p.parent_sha FROM git_parents p JOIN reach ON p.sha = reach.sha WHERE p.repo_id = ?2
				)
				SELECT DISTINCT lower(c.author_email) FROM git_commits c JOIN reach ON reach.sha = c.sha WHERE c.repo_id = ?2`, tip, repoID)
			*k = committers{tip: tip, emails: make(map[string]bool, len(all))}
			for _, s := range all {
				k.emails[s] = true
			}
		}
		emails = k.emails
	})
	return emails
}

// committers are who has a commit in a branch's history, by the branch's last commit.
type committers struct {
	tip    string
	emails map[string]bool
}

type committersKey int64
