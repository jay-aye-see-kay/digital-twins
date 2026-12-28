package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Environments (card 375, docs/domain-deployments.md#environments), from the
// rows REST's environments are. Believed, from the schema's descriptions.

func (r *Resolver) Environment() exec.EnvironmentResolver { return environmentResolver{r: r} }

func (r *Resolver) DeploymentProtectionRule() exec.DeploymentProtectionRuleResolver {
	return protectionRuleResolver{r: r}
}

type environmentResolver struct {
	UnimplementedEnvironment
	r *Resolver
}

type protectionRuleResolver struct {
	UnimplementedDeploymentProtectionRule
	r *Resolver
}

func environmentModel(e prproj.Environment) *model.Environment {
	return &model.Environment{ID: e.NodeID(), DatabaseID: intp(e.ID), Name: e.Name}
}

// environmentOf is the environment a model of it holds, read again.
func (r *Resolver) environmentOf(ctx context.Context, nodeID string) (prproj.Environment, error) {
	kind, repoID, id, err := ids.ParseRepoNode(nodeID)
	if err != nil || kind != ids.Environment {
		return prproj.Environment{}, fmt.Errorf("%w: %q is not an environment's node ID", ErrUnexpected, nodeID)
	}
	e, err := r.pulls.EnvironmentByID(ctx, viewerOf(ctx), repoID, id)
	if err != nil {
		return e, fail(err, "Could not resolve to an Environment.")
	}
	return e, nil
}

// Environment is the repository's environment of the name, ignoring case as
// its names do, or null.
func (rr repositoryResolver) Environment(ctx context.Context, obj *model.Repository, name string) (*model.Environment, error) {
	if obj.DatabaseID == nil {
		return nil, fmt.Errorf("%w: a repository without its database ID", ErrUnexpected)
	}
	e, err := rr.r.pulls.Environment(ctx, viewerOf(ctx), int64(*obj.DatabaseID), name)
	if errors.Is(err, prproj.ErrNotFound) {
		if _, gone := rr.r.reader.RepoByID(ctx, viewerOf(ctx), int64(*obj.DatabaseID)); gone == nil {
			return nil, nil //nolint:nilnil // no such environment is null
		}
	}
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
	}
	return environmentModel(e), nil
}

// Environments are the repository's environments by name, those named if any
// are. Pinning isn't modelled, so a filter that asks about it is refused.
func (rr repositoryResolver) Environments(ctx context.Context, obj *model.Repository, after, before *string, first, last *int, names []string, orderBy *model.Environments, pinned *model.EnvironmentPinnedFilterField) (*model.EnvironmentConnection, error) {
	if obj.DatabaseID == nil {
		return nil, fmt.Errorf("%w: a repository without its database ID", ErrUnexpected)
	}
	if pinned != nil && *pinned != model.EnvironmentPinnedFilterFieldAll {
		return nil, notImplementedArg("Repository.environments(pinnedEnvironmentFilter:) other than ALL")
	}
	descending := orderBy != nil && orderBy.Direction == model.OrderDirectionDesc
	return serveConn(ctx, prArgs(first, last, after, before, "environments"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.Environment], error) {
			page, err := rr.r.pulls.Environments(ctx, viewerOf(ctx), int64(*obj.DatabaseID), names, descending, p)
			if err != nil {
				err = fail(err, "Could not resolve to a Repository with the name '"+obj.NameWithOwner+"'.")
			}
			return page, err
		},
		plainConn[model.EnvironmentEdge, model.EnvironmentConnection](infallible(environmentModel)))
}

// LatestCompletedDeployment is "the latest completed deployment with status
// success, failure, or error if it exists".
func (er environmentResolver) LatestCompletedDeployment(ctx context.Context, obj *model.Environment) (*model.Deployment, error) {
	e, err := er.r.environmentOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	d, ok, err := er.r.pulls.LatestCompletedDeployment(ctx, viewerOf(ctx), e.RepoID, e.Name)
	if err != nil {
		return nil, fail(err, "Could not resolve to an Environment.")
	}
	if !ok {
		return nil, nil //nolint:nilnil // none has completed
	}
	return deploymentModel(d)
}

// ProtectionRules are the environment's rules in REST's order: a wait timer,
// the reviewers and the branch policy, each only if it has it.
// preventSelfReview is the reviewers rule's alone, and null on the others
// (believed).
func (er environmentResolver) ProtectionRules(ctx context.Context, obj *model.Environment, after, before *string, first, last *int) (*model.DeploymentProtectionRuleConnection, error) {
	e, err := er.r.environmentOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	var rules []*model.DeploymentProtectionRule
	if e.WaitTimer > 0 {
		rules = append(rules, &model.DeploymentProtectionRule{DatabaseID: intp(e.RuleID(prproj.RuleWaitTimer)), Type: model.DeploymentProtectionRuleTypeWaitTimer})
	}
	if len(e.Reviewers) > 0 {
		listed := make([]int64, len(e.Reviewers))
		for i, rv := range e.Reviewers {
			listed[i] = rv.UserID - rv.TeamID
		}
		rules = append(rules, &model.DeploymentProtectionRule{
			DatabaseID: intp(e.RuleID(prproj.RuleReviewers)), Type: model.DeploymentProtectionRuleTypeRequiredReviewers,
			PreventSelfReview: &e.PreventSelfReview, Listed: listed,
		})
	}
	if e.Policy != prdomain.BranchPolicyAll {
		rules = append(rules, &model.DeploymentProtectionRule{DatabaseID: intp(e.RuleID(prproj.RuleBranchPolicy)), Type: model.DeploymentProtectionRuleTypeBranchPolicy})
	}
	return serveConn(ctx, prArgs(first, last, after, before, "protectionRules"), true,
		func(p projection.PageArgs) (projection.Paged[*model.DeploymentProtectionRule], error) {
			return projection.PaginatePositions(rules, p)
		},
		plainConn[model.DeploymentProtectionRuleEdge, model.DeploymentProtectionRuleConnection](func(rule *model.DeploymentProtectionRule) (*model.DeploymentProtectionRule, error) {
			return rule, nil
		}))
}

// Reviewers are who a reviewers rule lists, in its order; none for another
// rule. A team that the viewer can't see isn't shown, by name, as over REST.
func (pr protectionRuleResolver) Reviewers(ctx context.Context, obj *model.DeploymentProtectionRule, after, before *string, first, last *int) (*model.DeploymentReviewerConnection, error) {
	return serve(ctx, prArgs(first, last, after, before, "reviewers"), true,
		func(p projection.PageArgs) (projection.Paged[int64], error) {
			return projection.PaginatePositions(obj.Listed, p)
		},
		func(p projection.Paged[int64], fault bool) (*model.DeploymentReviewerConnection, error) {
			out := &model.DeploymentReviewerConnection{TotalCount: p.Total, PageInfo: pageInfo(p)}
			if fault {
				return out, nil
			}
			for i, id := range p.Items {
				node, err := pr.r.deploymentReviewer(ctx, id)
				if err != nil {
					return nil, err
				}
				out.Nodes = append(out.Nodes, node)
				out.Edges = append(out.Edges, &model.DeploymentReviewerEdge{Cursor: p.Cursors[i], Node: node})
			}
			return out, nil
		})
}

func (r *Resolver) deploymentReviewer(ctx context.Context, id int64) (model.DeploymentReviewer, error) {
	if id > 0 {
		a, err := r.reader.AccountByID(ctx, id, orgproj.KindUser)
		if err != nil {
			return nil, fmt.Errorf("twin: an environment's reviewer: %w", err)
		}
		return userModel(a), nil
	}
	t, err := r.reader.TeamByID(ctx, viewerOf(ctx), -id)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, notImplementedArg("DeploymentProtectionRule.reviewers with a team the viewer can't see")
	}
	if err != nil {
		return nil, fmt.Errorf("twin: an environment's reviewer: %w", err)
	}
	return teamModel(t), nil
}

// environmentNode is node(id:) of an environment ("EN_", observed):
// [0, repository, database ID]. An installation token needs actions read, as
// REST's repos/get-environment, asked before the node is looked up.
func (r *Resolver) environmentNode(ctx context.Context, id string) (model.Node, error) {
	_, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	if err := r.requirePermissions(ctx, repoID, needEnvironments); err != nil {
		return nil, err
	}
	e, err := r.pulls.EnvironmentByID(ctx, viewerOf(ctx), repoID, n)
	if err != nil {
		return nil, fail(err, "Could not resolve to a node with the global id of '"+id+"'.")
	}
	return environmentModel(e), nil
}

// The environment mutations (card 375): createEnvironment, updateEnvironment
// and deleteEnvironment over the events REST's environment writes append.
// None is recorded: someone who doesn't administer the repository is
// FORBIDDEN as for the other mutations, and what the domain refuses is not
// implemented, as REST's 422s are.

func (r *Resolver) environmentAdmin(ctx context.Context, repo orgproj.Repo, mutation string) error {
	if !isBot(viewerOf(ctx)) && !repo.Permission.AtLeast(orgdomain.Admin) {
		return noPermission(viewerOf(ctx), mutation)
	}
	if repo.Archived {
		return notImplementedArg("Mutation." + lowerFirst(mutation) + " on an archived repository")
	}
	return nil
}

func environmentRefusals(ctx context.Context, mutation string) refusals {
	field := "Mutation." + lowerFirst(mutation)
	unknown := func() error {
		return notImplementedArg(field + " that the environment's rules refuse: GitHub's answer isn't known")
	}
	return refusals{
		cases: []refusalCase{{err: prdomain.ErrEnvironmentUnmodelled, detail: func(err error) error {
			return notImplementedArg(field + ": " + prdomain.EnvironmentCase(err))
		}}},
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
		invalid:    unknown, reference: unknown,
	}
}

// configured is the event that says an environment as it is.
func (r *Resolver) configured(ctx context.Context, repo orgproj.Repo, e prproj.Environment) (prdomain.EnvironmentConfigured, error) {
	p := prdomain.EnvironmentConfigured{Repo: repo.FullName(), Name: e.Name, WaitTimer: e.WaitTimer, PreventSelfReview: e.PreventSelfReview, BranchPolicy: e.Policy}
	for _, rv := range e.Reviewers {
		named, err := r.namedReviewer(ctx, rv)
		if err != nil {
			return p, err
		}
		p.Reviewers = append(p.Reviewers, named)
	}
	return p, nil
}

func (r *Resolver) namedReviewer(ctx context.Context, rv prproj.EnvironmentReviewer) (prdomain.EnvironmentReviewer, error) {
	if rv.UserID != 0 {
		a, err := r.reader.AccountByID(ctx, rv.UserID, orgproj.KindUser)
		if err != nil {
			return prdomain.EnvironmentReviewer{}, notImplementedArg("an environment reviewer that names no user")
		}
		return prdomain.EnvironmentReviewer{User: a.Login}, nil
	}
	t, err := r.reader.TeamByID(ctx, viewerOf(ctx), rv.TeamID)
	if err != nil {
		return prdomain.EnvironmentReviewer{}, notImplementedArg("an environment reviewer that names no team the viewer can see")
	}
	return prdomain.EnvironmentReviewer{Team: t.Slug}, nil
}

func (r *Resolver) writtenEnvironment(ctx context.Context, repo orgproj.Repo, name string) (*model.Environment, error) {
	e, err := r.pulls.Environment(ctx, viewerOf(ctx), repo.ID, name)
	if err != nil {
		return nil, fmt.Errorf("twin: the environment just written: %w", err)
	}
	return environmentModel(e), nil
}

// CreateEnvironment makes an environment with no protection, or answers the
// one of that name there is ("The new or existing environment"), appending
// nothing.
func (m mutationResolver) CreateEnvironment(ctx context.Context, input model.CreateEnvironmentInput) (*model.CreateEnvironmentPayload, error) {
	const mutation = "CreateEnvironment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, err := m.r.repoOfNode(ctx, input.RepositoryID)
	if err != nil {
		return nil, err
	}
	if err := m.r.environmentAdmin(ctx, repo, mutation); err != nil {
		return nil, err
	}
	if _, err := m.r.pulls.Environment(ctx, viewerOf(ctx), repo.ID, input.Name); errors.Is(err, prproj.ErrNotFound) {
		p := prdomain.EnvironmentConfigured{Repo: repo.FullName(), Name: input.Name}
		if err := m.r.command(ctx, "Mutation.createEnvironment", p, environmentRefusals(ctx, mutation)); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("twin: environment: %w", err)
	}
	out, err := m.r.writtenEnvironment(ctx, repo, input.Name)
	if err != nil {
		return nil, err
	}
	return &model.CreateEnvironmentPayload{ClientMutationID: input.ClientMutationID, Environment: out}, nil
}

// writableEnvironment is the environment a mutation names by ID, once the
// viewer may write it.
func (r *Resolver) writableEnvironment(ctx context.Context, id, mutation string) (orgproj.Repo, prproj.Environment, error) {
	kind, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil || kind != ids.Environment {
		return orgproj.Repo{}, prproj.Environment{}, nodeMissing(id)
	}
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	repo, err := r.reader.RepoByID(ctx, viewerOf(ctx), repoID)
	if err != nil {
		return repo, prproj.Environment{}, fail(err, missing)
	}
	e, err := r.pulls.EnvironmentByID(ctx, viewerOf(ctx), repoID, n)
	if err != nil {
		return repo, e, fail(err, missing)
	}
	return repo, e, r.environmentAdmin(ctx, repo, mutation)
}

// UpdateEnvironment changes what its input names of an environment's wait
// timer, reviewers and self-review, and keeps the rest, its branch policy
// too: a mutation's null is "not sent" (docs/event-log.md#writes).
func (m mutationResolver) UpdateEnvironment(ctx context.Context, input model.UpdateEnvironmentInput) (*model.UpdateEnvironmentPayload, error) {
	const mutation = "UpdateEnvironment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, e, err := m.r.writableEnvironment(ctx, input.EnvironmentID, mutation)
	if err != nil {
		return nil, err
	}
	if input.Reviewers != nil {
		e.Reviewers = nil
		for _, id := range input.Reviewers {
			if strings.HasPrefix(id, string(ids.Team)+"_") {
				t, err := m.r.teamByNode(ctx, id)
				if err != nil {
					return nil, err
				}
				e.Reviewers = append(e.Reviewers, prproj.EnvironmentReviewer{TeamID: t.ID})
				continue
			}
			kind, n, err := ids.ParseNode(id)
			if err != nil || kind != ids.User {
				return nil, nodeMissing(id)
			}
			e.Reviewers = append(e.Reviewers, prproj.EnvironmentReviewer{UserID: n})
		}
	}
	if input.WaitTimer != nil {
		e.WaitTimer = *input.WaitTimer
	}
	if input.PreventSelfReview != nil {
		e.PreventSelfReview = *input.PreventSelfReview
	}
	p, err := m.r.configured(ctx, repo, e)
	if err != nil {
		return nil, err
	}
	if err := m.r.command(ctx, "Mutation.updateEnvironment", p, environmentRefusals(ctx, mutation)); err != nil {
		return nil, err
	}
	out, err := m.r.writtenEnvironment(ctx, repo, e.Name)
	if err != nil {
		return nil, err
	}
	return &model.UpdateEnvironmentPayload{ClientMutationID: input.ClientMutationID, Environment: out}, nil
}

// DeleteEnvironment is REST's repos/delete-an-environment.
func (m mutationResolver) DeleteEnvironment(ctx context.Context, input model.DeleteEnvironmentInput) (*model.DeleteEnvironmentPayload, error) {
	const mutation = "DeleteEnvironment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, e, err := m.r.writableEnvironment(ctx, input.ID, mutation)
	if err != nil {
		return nil, err
	}
	if err := m.r.command(ctx, "Mutation.deleteEnvironment", prdomain.EnvironmentDeleted{Repo: repo.FullName(), Name: e.Name}, environmentRefusals(ctx, mutation)); err != nil {
		return nil, err
	}
	return &model.DeleteEnvironmentPayload{ClientMutationID: input.ClientMutationID}, nil
}
