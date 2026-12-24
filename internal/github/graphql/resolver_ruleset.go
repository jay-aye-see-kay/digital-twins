package graphql

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rulewrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Rulesets (card 231, docs/rulesets.md#graphql): Repository.ruleset and
// rulesets, and Ref.rules, of the rulesets REST serves, to the same viewers. A
// ruleset's rules as GraphQL has them are in resolver_ruleset_rules.go, and who
// gets past one in resolver_ruleset_bypass.go. Nothing about rulesets is
// captured: all believed.

// RepositoryRuleset implements exec.ResolverRoot.
func (r *Resolver) RepositoryRuleset() exec.RepositoryRulesetResolver { return rulesetResolver{r: r} }

type rulesetResolver struct {
	UnimplementedRepositoryRuleset
	r *Resolver
}

// rulesetReader is a repository as someone who reads its rulesets sees it.
type rulesetReader struct {
	repo orgproj.Repo
	// writes says they may write a ruleset too, so they see who gets past one
	// and the disabled ones.
	writes bool
}

// readsRulesets finds the repository for a read of its rulesets, or answers why
// it can't, as REST does: anyone who can read it may ask, if its plan has
// rulesets, but an App needs administration:read (R13).
func (r *Resolver) readsRulesets(ctx context.Context, repoID int64, missing string) (rulesetReader, error) {
	if err := appReadsRulesets(ctx); err != nil {
		return rulesetReader{}, err
	}
	repo, err := r.reader.RepoByID(ctx, viewerOf(ctx), repoID)
	if err != nil {
		return rulesetReader{}, fail(err, missing)
	}
	if err := r.planHasRulesets(ctx, repo); err != nil {
		return rulesetReader{}, err
	}
	writes, err := r.writesRulesets(ctx, repo)
	return rulesetReader{repo: repo, writes: writes}, err
}

// appReadsRulesets refuses by name an App's token without administration:read:
// what GitHub asks of one isn't settled (R13).
func appReadsRulesets(ctx context.Context) error {
	if g := auth.CredentialFrom(ctx).Installation; g != nil && !needAdministration.Permits(g.Permissions) {
		return viewerNI(ctx, "to an App without administration:read (R13)")
	}
	return nil
}

// writesRulesets is whether the viewer may write the repository's rulesets: an
// admin whose token has its scope, or an App with administration:write whose
// installation covers it.
func (r *Resolver) writesRulesets(ctx context.Context, repo orgproj.Repo) (bool, error) {
	c := auth.CredentialFrom(ctx)
	if g := c.Installation; g != nil {
		if !adminWrite.Permits(g.Permissions) {
			return false, nil
		}
		covers, err := r.reader.GrantCovers(ctx, g, repo)
		if err != nil {
			return false, fmt.Errorf("twin: %w", err)
		}
		return covers, nil
	}
	need := repoScopes
	if repo.Private() {
		need = []orgdomain.Scope{scopeRepo}
	}
	return repo.Permission.AtLeast(orgdomain.Admin) && (!c.OAuth || granted(c.Scopes, need)), nil
}

// planHasRulesets answers for a private repository whose plan has no rulesets,
// as REST does (R90).
func (r *Resolver) planHasRulesets(ctx context.Context, repo orgproj.Repo) error {
	info := orgdomain.RepoInfo{FullName: repo.FullName(), OwnerIsOrg: repo.Owner.Kind == orgproj.KindOrganization, Private: repo.Private()}
	if info.Private && info.OwnerIsOrg {
		var err error
		if info.Plan, err = r.reader.OrgPlanName(ctx, repo.Owner.Login); err != nil {
			return fmt.Errorf("twin: %w", err)
		}
	}
	err := prdomain.CheckPlan(info)
	switch {
	case errors.Is(err, prdomain.ErrProtectionPlan):
		return forbidden(msgProtectionPlan)
	case errors.Is(err, prdomain.ErrProtectionUnmodelled):
		return viewerNI(ctx, "for "+prdomain.RulesetCase(err))
	case err != nil:
		return fmt.Errorf("twin: %w", err)
	}
	return nil
}

// disabledHidden refuses by name a read that turns on a disabled ruleset, for
// someone who can't write one: whether they see it isn't known (R14).
func (who rulesetReader) disabledHidden(ctx context.Context, all ...prproj.Ruleset) error {
	if !who.writes && slices.ContainsFunc(all, func(rs prproj.Ruleset) bool { return rs.Says.Enforcement != prdomain.EnforcementActive }) {
		return viewerNI(ctx, "that turns on whether someone who can't write a disabled ruleset sees it (R14)")
	}
	return nil
}

// enumOf is a value of the domain's as GraphQL spells it, in capitals.
func enumOf[E interface {
	~string
	IsValid() bool
}, S ~string](s S) (E, error) {
	e := E(strings.ToUpper(string(s)))
	if !e.IsValid() {
		return "", fmt.Errorf("%w: %q is no %T", ErrUnexpected, s, e)
	}
	return e, nil
}

// rulesetModel is a ruleset as GraphQL shows it, but for what depends on the
// viewer: its resolver reads that.
func rulesetModel(rs prproj.Ruleset) (*model.RepositoryRuleset, error) {
	enforcement, err := enumOf[model.RuleEnforcement](rs.Says.Enforcement)
	if err != nil {
		return nil, err
	}
	target, err := enumOf[model.RepositoryRulesetTarget](rs.Says.Target)
	if err != nil {
		return nil, err
	}
	return &model.RepositoryRuleset{
		ID: ids.NodeRuleset(rs.RepoID, rs.ID), DatabaseID: intp(rs.ID), Name: rs.Says.Name,
		Enforcement: enforcement, Target: &target,
		Conditions: &model.RepositoryRuleConditions{RefName: &model.RefNameConditionTarget{
			Include: append([]string{}, rs.Says.Include...), Exclude: append([]string{}, rs.Says.Exclude...),
		}},
		CreatedAt: timestamp(rs.CreatedAt), UpdatedAt: timestamp(rs.UpdatedAt),
	}, nil
}

// Ruleset is a repository's ruleset by its database ID, null for none (R91).
// includeParents changes nothing: the twin has no organisation's rulesets.
func (rr repositoryResolver) Ruleset(ctx context.Context, obj *model.Repository, databaseID int, _ *bool) (*model.RepositoryRuleset, error) {
	if obj.DatabaseID == nil {
		return nil, fmt.Errorf("%w: a repository without its database ID", ErrUnexpected)
	}
	missing := "Could not resolve to a Repository with the name '" + obj.NameWithOwner + "'."
	who, err := rr.r.readsRulesets(ctx, int64(*obj.DatabaseID), missing)
	if err != nil {
		return nil, err
	}
	rs, ok, err := rr.r.pulls.RulesetByID(ctx, viewerOf(ctx), who.repo.ID, int64(databaseID))
	if err != nil {
		return nil, fail(err, missing)
	}
	if !ok {
		return nil, nil //nolint:nilnil // no such ruleset is null
	}
	if err := who.disabledHidden(ctx, rs); err != nil {
		return nil, err
	}
	return rulesetModel(rs)
}

// Rulesets are a repository's rulesets by ID, as REST lists them, with
// positional cursors (believed: the order isn't documented, R12).
func (rr repositoryResolver) Rulesets(ctx context.Context, obj *model.Repository, after, before *string, first *int, _ *bool, last *int, targets []model.RepositoryRulesetTarget) (*model.RepositoryRulesetConnection, error) {
	if obj.DatabaseID == nil {
		return nil, fmt.Errorf("%w: a repository without its database ID", ErrUnexpected)
	}
	if targets != nil && len(targets) == 0 {
		return nil, notImplementedArg("Repository.rulesets(targets: [])")
	}
	missing := "Could not resolve to a Repository with the name '" + obj.NameWithOwner + "'."
	who, err := rr.r.readsRulesets(ctx, int64(*obj.DatabaseID), missing)
	if err != nil {
		return nil, err
	}
	all, err := rr.r.pulls.Rulesets(ctx, viewerOf(ctx), who.repo.ID)
	if err != nil {
		return nil, fail(err, missing)
	}
	if targets != nil {
		all = slices.DeleteFunc(all, func(rs prproj.Ruleset) bool {
			return !slices.ContainsFunc(targets, func(t model.RepositoryRulesetTarget) bool {
				return strings.EqualFold(string(t), string(rs.Says.Target))
			})
		})
	}
	if err := who.disabledHidden(ctx, all...); err != nil {
		return nil, err
	}
	return serveConn(ctx, prArgs(first, last, after, before, "rulesets"), true,
		func(p projection.PageArgs) (projection.Paged[prproj.Ruleset], error) {
			return projection.PaginatePositions(all, p)
		},
		plainConn[model.RepositoryRulesetEdge, model.RepositoryRulesetConnection](rulesetModel))
}

// rulesetOf reads the ruleset a model holds again.
func (r *Resolver) rulesetOf(ctx context.Context, nodeID string) (prproj.Ruleset, error) {
	repoID, id, err := ids.ParseRulesetNode(nodeID)
	if err != nil {
		return prproj.Ruleset{}, fmt.Errorf("%w: %q is not a ruleset's node ID", ErrUnexpected, nodeID)
	}
	rs, ok, err := r.pulls.RulesetByID(ctx, viewerOf(ctx), repoID, id)
	if err != nil {
		return prproj.Ruleset{}, fail(err, "Could not resolve to a Repository.")
	}
	if !ok {
		return prproj.Ruleset{}, fmt.Errorf("%w: the ruleset %q is gone", ErrUnexpected, nodeID)
	}
	return rs, nil
}

// Source is the ruleset's repository: the twin has no organisation's.
func (rr rulesetResolver) Source(ctx context.Context, obj *model.RepositoryRuleset) (model.RuleSource, error) {
	repoID, _, err := ids.ParseRulesetNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a ruleset's node ID", ErrUnexpected, obj.ID)
	}
	v := viewerOf(ctx)
	repo, err := rr.r.reader.RepoByID(ctx, v, repoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	return repoModel(repo, v)
}

// Rules are the ruleset's rules in the order REST shows them, all or those of
// one type.
func (rr rulesetResolver) Rules(ctx context.Context, obj *model.RepositoryRuleset, after, before *string, first, last *int, typeArg *model.RepositoryRuleType) (*model.RepositoryRuleConnection, error) {
	rs, err := rr.r.rulesetOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	rules := rulesIn(rs)
	if typeArg != nil {
		rules = slices.DeleteFunc(rules, func(x ruleIn) bool { return !strings.EqualFold(x.rule.Type, string(*typeArg)) })
	}
	return serveRules(ctx, prArgs(first, last, after, before, "rules"), rules)
}

// Rules are every rule of every active ruleset that matches the branch,
// uncombined, as REST's rules/branches, for anyone who sees the branch.
// Another kind of ref has none, since every ruleset is about branches, and one
// that is gone null.
func (rr refResolver) Rules(ctx context.Context, obj *model.Ref, after, before *string, first, last *int, orderBy *model.RepositoryRuleOrder) (*model.RepositoryRuleConnection, error) {
	repo, g, ok, err := rr.r.refOfNode(ctx, obj.ID)
	if err != nil || !ok {
		return nil, err
	}
	if err := rr.r.planHasRulesets(ctx, repo); err != nil {
		return nil, err
	}
	var matching []prproj.Ruleset
	if branch, isBranch := strings.CutPrefix(g.Name, headsPrefix); isBranch {
		if matching, err = rr.r.pulls.MatchingRulesets(ctx, viewerOf(ctx), repo.ID, branch); err != nil {
			return nil, fail(err, "Could not resolve to a Repository.")
		}
	}
	if err := orderRulesets(matching, orderBy); err != nil {
		return nil, err
	}
	var rules []ruleIn
	for _, rs := range matching {
		rules = append(rules, rulesIn(rs)...)
	}
	return serveRules(ctx, prArgs(first, last, after, before, "rules"), rules)
}

// orderRulesets puts the rulesets in the order their rules are asked for. A
// rule's own times aren't known, so it goes by its ruleset's, and rules of the
// same time as REST lists them (I, R93). A null order is REST's.
func orderRulesets(all []prproj.Ruleset, by *model.RepositoryRuleOrder) error {
	if by == nil {
		return nil
	}
	at := func(rs prproj.Ruleset) time.Time { return rs.UpdatedAt }
	switch by.Field {
	case model.RepositoryRuleOrderFieldUpdatedAt:
	case model.RepositoryRuleOrderFieldCreatedAt:
		at = func(rs prproj.Ruleset) time.Time { return rs.CreatedAt }
	case model.RepositoryRuleOrderFieldType:
		return notImplementedArg("Ref.rules(orderBy: TYPE): by the type's name or its place in the enum isn't known (R93)")
	}
	slices.SortStableFunc(all, func(a, b prproj.Ruleset) int {
		if by.Direction == model.OrderDirectionDesc {
			a, b = b, a
		}
		return at(a).Compare(at(b))
	})
	return nil
}

// rulesetNode is node(id:) of an RRS_ ID: NOT_FOUND for one that is gone or in a
// repository the viewer can't see.
func (r *Resolver) rulesetNode(ctx context.Context, id string) (model.Node, error) {
	repoID, n, err := ids.ParseRulesetNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	_, rs, err := r.rulesetNodeOf(ctx, id, repoID, n)
	if err != nil {
		return nil, err
	}
	return rulesetModel(rs)
}

// rulesetNodeOf is the ruleset a node ID is of, or in, as readsRulesets lets it
// be read.
func (r *Resolver) rulesetNodeOf(ctx context.Context, id string, repoID, n int64) (rulesetReader, prproj.Ruleset, error) {
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	who, err := r.readsRulesets(ctx, repoID, missing)
	if err != nil {
		return who, prproj.Ruleset{}, err
	}
	rs, ok, err := r.pulls.RulesetByID(ctx, viewerOf(ctx), repoID, n)
	if err != nil {
		return who, rs, fail(err, missing)
	}
	if !ok {
		return who, rs, notFound("%s", missing)
	}
	return who, rs, who.disabledHidden(ctx, rs)
}

// ruleIn is one rule and the ruleset it is in.
type ruleIn struct {
	set  prproj.Ruleset
	rule rulewrite.Rule
}

func rulesIn(rs prproj.Ruleset) []ruleIn {
	list := rulewrite.RuleList(rs.Says.Rules)
	out := make([]ruleIn, len(list))
	for i, rule := range list {
		out[i] = ruleIn{rs, rule}
	}
	return out
}

func serveRules(ctx context.Context, a connArgs, rules []ruleIn) (*model.RepositoryRuleConnection, error) {
	return serveConn(ctx, a, true,
		func(p projection.PageArgs) (projection.Paged[ruleIn], error) {
			return projection.PaginatePositions(rules, p)
		},
		plainConn[model.RepositoryRuleEdge, model.RepositoryRuleConnection](ruleModel))
}
