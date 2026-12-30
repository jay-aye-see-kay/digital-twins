package webhook

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutMember is what a member payload is about: the collaborator, by login,
// with the permission they had before an edit and the one they have now, None
// for a removal.
type AboutMember struct {
	Login    string
	Was, Now orgdomain.Permission
}

// Why the twin can't make a member delivery.
const (
	wasAdded   = "added"
	wasRemoved = "removed"

	memberUninvited = "GitHub's docs say that added is for an invitation accepted, and not whether access given without one is announced (open question W140)"
	memberWords     = "which words changes has for the maintain and triage roles isn't documented (open question W141)"
	memberSwept     = "whether each repository is announced when a user loses their access to several, or is blocked, isn't documented (open question W142)"
)

// member is the member event: who may reach a repository as a collaborator, not
// who is in an organisation, which is organization's.
func member() Family {
	return Family{Event: "member", Causes: map[write.Type]Rule{
		orgdomain.TypeCollaboratorInvitationAccepted: after(func(ctx context.Context, c *Cause, p orgdomain.CollaboratorInvitationAccepted) error {
			id, err := c.Orgs.RepoID(ctx, p.Repo)
			if err != nil {
				return fmt.Errorf("%s: %w", c.event, err)
			}
			now, err := c.Orgs.UserGrants(ctx, p.User)
			if err != nil {
				return fmt.Errorf("%s: %w", c.event, err)
			}
			return c.Owe(ctx, Notice{Action: wasAdded, To: Repository(id), About: AboutMember{Login: p.User, Now: grantOn(now, id)}})
		}),
		orgdomain.TypeCollaboratorAdded: withheld(wasAdded, memberUninvited),
		orgdomain.TypeCollaboratorPermissionChanged: before(func(ctx context.Context, c *Cause, p orgdomain.CollaboratorPermissionChanged) (After, error) {
			id, err := c.Orgs.RepoID(ctx, p.Repo)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.event, err)
			}
			held, err := c.Orgs.UserGrants(ctx, p.User)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", c.event, err)
			}
			was := grantOn(held, id)
			if was == p.Permission {
				return nil, nil // the same again, which no API makes an event of
			}
			n := Notice{Action: edited, To: Repository(id), About: AboutMember{Login: p.User, Was: was, Now: p.Permission}}
			if !plainPermission(was) || !plainPermission(p.Permission) {
				n.Withheld = memberWords
			}
			return func(ctx context.Context) error { return c.Owe(ctx, n) }, nil
		}),
		orgdomain.TypeCollaboratorRemoved: after(func(ctx context.Context, c *Cause, p orgdomain.CollaboratorRemoved) error {
			return c.oweIn(ctx, p.Repo, Notice{Action: wasRemoved, About: AboutMember{Login: p.User}})
		}),
		orgdomain.TypeOutsideCollaboratorRemoved: grantsMoved(func(_ *Cause, p orgdomain.OutsideCollaboratorRemoved) string { return p.User }),
		// A user who blocks another loses their own access to the other's repositories too.
		orgdomain.TypeUserBlocked: both(
			grantsMoved(func(_ *Cause, p orgdomain.UserBlocked) string { return p.User }),
			grantsMoved(func(_ *Cause, p orgdomain.UserBlocked) string { return p.Blocker })),
		orgdomain.TypeMemberConvertedToOutsideCollaborator: grantsMoved(
			func(_ *Cause, p orgdomain.MemberConvertedToOutsideCollaborator) string { return p.Member }),
		// A member who isn't an owner gets admin on what they create.
		orgdomain.TypeRepoCreated:   grantsMoved(func(c *Cause, _ orgdomain.RepoCreated) string { return c.Write.Actor }),
		orgdomain.TypeRepoGenerated: grantsMoved(func(c *Cause, _ orgdomain.RepoGenerated) string { return c.Write.Actor }),
	}}
}

// plainPermission reports whether a level has one name everywhere in REST.
func plainPermission(p orgdomain.Permission) bool {
	return p == orgdomain.Read || p == orgdomain.Write || p == orgdomain.Admin
}

// grantOn is the permission given on a repository, None for none.
func grantOn(grants []orgdb.GrantState, repo int64) orgdomain.Permission {
	for _, g := range grants {
		if g.Repo == repo {
			return g.Permission
		}
	}
	return orgdomain.None
}

// grantsMoved withholds a notice for each repository on which the event gives
// the user access of their own, or takes it, besides doing something else.
func grantsMoved[P write.Payload](user func(*Cause, P) string) Rule {
	return before(func(ctx context.Context, c *Cause, p P) (After, error) {
		was, err := c.Orgs.UserGrants(ctx, user(c, p))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.event, err)
		}
		return func(ctx context.Context) error {
			now, err := c.Orgs.UserGrants(ctx, user(c, p))
			if err != nil {
				return fmt.Errorf("%s: %w", c.event, err)
			}
			for _, repo := range reposOnlyIn(was, now) {
				if err := c.Owe(ctx, Notice{Action: wasRemoved, To: Repository(repo), Withheld: memberSwept}); err != nil {
					return err
				}
			}
			for _, repo := range reposOnlyIn(now, was) {
				if err := c.Owe(ctx, Notice{Action: wasAdded, To: Repository(repo), Withheld: memberUninvited}); err != nil {
					return err
				}
			}
			return nil
		}, nil
	})
}

// reposOnlyIn are the repositories of a's grants that b has none on.
func reposOnlyIn(a, b []orgdb.GrantState) []int64 {
	var out []int64
	for _, g := range a {
		if !slices.ContainsFunc(b, func(o orgdb.GrantState) bool { return o.Repo == g.Repo }) {
			out = append(out, g.Repo)
		}
	}
	return out
}
