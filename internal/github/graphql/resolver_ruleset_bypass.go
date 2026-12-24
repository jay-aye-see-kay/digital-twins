package graphql

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Who gets past a ruleset, over GraphQL (card 231, docs/rulesets.md#graphql).

// RepositoryRulesetBypassActor implements exec.ResolverRoot.
func (r *Resolver) RepositoryRulesetBypassActor() exec.RepositoryRulesetBypassActorResolver {
	return rulesetBypassResolver{r: r}
}

type rulesetBypassResolver struct {
	UnimplementedRepositoryRulesetBypassActor
	r *Resolver
}

// bypassIn is one entry of a ruleset's bypass list, with the database ID of who
// it names, 0 for nobody in particular.
type bypassIn struct {
	set prproj.Ruleset
	who prdomain.BypassActor
	id  int64
}

func bypassesIn(rs prproj.Ruleset) []bypassIn {
	out := make([]bypassIn, len(rs.Says.Bypass))
	for i, b := range rs.Says.Bypass {
		out[i] = bypassIn{rs, b, rs.BypassIDs[i]}
	}
	return out
}

// roleID is GitHub's ID of the role the entry names, 0 for none.
func (b bypassIn) roleID() int64 {
	for _, r := range prdomain.RulesetRoles() {
		if b.who.Role == r.Role {
			return r.ID
		}
	}
	return 0
}

// key is which of the ruleset's entries it is, as its node ID has it.
func (b bypassIn) key() string {
	switch {
	case b.who.Role != "":
		return fmt.Sprintf("role:%d", b.roleID())
	case b.who.OrgAdmins:
		return "org_admins"
	case b.who.DeployKeys:
		return "deploy_keys"
	case b.who.Team != "":
		return fmt.Sprintf("team:%d", b.id)
	case b.who.App != "":
		return fmt.Sprintf("app:%d", b.id)
	}
	return fmt.Sprintf("user:%d", b.id)
}

func bypassModel(b bypassIn) (*model.RepositoryRulesetBypassActor, error) {
	mode, err := enumOf[model.RepositoryRulesetBypassActorBypassMode](b.who.Mode)
	if err != nil {
		return nil, err
	}
	rs, err := rulesetModel(b.set)
	if err != nil {
		return nil, err
	}
	id := ids.InRuleset{Kind: ids.RulesetBypassActor, RepoID: b.set.RepoID, RulesetID: b.set.ID, Key: b.key()}
	out := &model.RepositoryRulesetBypassActor{
		ID: id.Node(), BypassMode: &mode, RepositoryRuleset: rs,
		OrganizationAdmin: b.who.OrgAdmins, DeployKey: b.who.DeployKeys,
	}
	if b.who.Role != "" {
		name := string(b.who.Role)
		out.RepositoryRoleDatabaseID, out.RepositoryRoleName = intp(b.roleID()), &name
	}
	return out, nil
}

// BypassActors are who gets past the ruleset, in the order given, and null for
// someone who can't write it (R14).
func (rr rulesetResolver) BypassActors(ctx context.Context, obj *model.RepositoryRuleset, after, before *string, first, last *int) (*model.RepositoryRulesetBypassActorConnection, error) {
	rs, err := rr.r.rulesetOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	who, err := rr.r.readsRulesets(ctx, rs.RepoID, "Could not resolve to a Repository.")
	if err != nil || !who.writes {
		return nil, err
	}
	return serveConn(ctx, prArgs(first, last, after, before, "bypassActors"), true,
		func(p projection.PageArgs) (projection.Paged[bypassIn], error) {
			return projection.PaginatePositions(bypassesIn(rs), p)
		},
		plainConn[model.RepositoryRulesetBypassActorEdge, model.RepositoryRulesetBypassActorConnection](bypassModel))
}

// bypassOf is the entry a node ID names, as it is now: false for one that is
// gone.
func bypassOf(rs prproj.Ruleset, key string) (bypassIn, bool) {
	all := bypassesIn(rs)
	i := slices.IndexFunc(all, func(b bypassIn) bool { return b.key() == key })
	if i < 0 {
		return bypassIn{}, false
	}
	return all[i], true
}

// Actor is the team, the App or the user that gets past, and null for an entry
// that is a role or the organisation's owners.
func (b rulesetBypassResolver) Actor(ctx context.Context, obj *model.RepositoryRulesetBypassActor) (model.BypassActor, error) {
	n, err := ids.ParseInRuleset(obj.ID, ids.RulesetBypassActor)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a bypass actor's node ID", ErrUnexpected, obj.ID)
	}
	rs, err := b.r.rulesetOf(ctx, ids.NodeRuleset(n.RepoID, n.RulesetID))
	if err != nil {
		return nil, err
	}
	entry, ok := bypassOf(rs, n.Key)
	if !ok {
		return nil, fmt.Errorf("%w: the bypass actor %q is gone", ErrUnexpected, obj.ID)
	}
	var kind prproj.AllowedKind
	switch {
	case entry.who.Team != "":
		kind = prproj.AllowedTeam
	case entry.who.App != "":
		kind = prproj.AllowedApp
	case entry.who.User != "":
		kind = prproj.AllowedUser
	default:
		return nil, nil //nolint:nilnil // a role, the owners and deploy keys are nobody
	}
	return b.r.actorNamed(ctx, kind, entry.id)
}

// rulesetBypassNode is node(id:) of a bypass actor, which is not found for
// someone who can't write the ruleset, as its list is null to them.
func (r *Resolver) rulesetBypassNode(ctx context.Context, id string) (model.Node, error) {
	n, err := ids.ParseInRuleset(id, ids.RulesetBypassActor)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	who, rs, err := r.rulesetNodeOf(ctx, id, n.RepoID, n.RulesetID)
	if err != nil {
		return nil, err
	}
	entry, ok := bypassOf(rs, n.Key)
	if !ok || !who.writes {
		return nil, nodeMissing(id)
	}
	return bypassModel(entry)
}
