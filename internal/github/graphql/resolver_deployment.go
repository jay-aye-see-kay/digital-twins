package graphql

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/exec"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Deployments and their statuses (card 370, docs/domain-deployments.md), from
// the rows REST's deployments are. Believed, from the schema's descriptions:
// no capture has a deployment.

func (r *Resolver) Deployment() exec.DeploymentResolver { return deploymentResolver{r: r} }

type deploymentResolver struct {
	UnimplementedDeployment
	r *Resolver
}

// deploymentModel is a deployment as GraphQL shows it. Its payload is JSON
// text: an object's, "{}" for a deployment made without one, and a string
// payload as it is (believed). environment and latestEnvironment are both
// the latest status's ("The latest environment to which this deployment was
// made", of each).
func deploymentModel(d prproj.Deployment) (*model.Deployment, error) {
	state := model.DeploymentState(prproj.DeploymentState(d))
	if !state.IsValid() {
		return nil, fmt.Errorf("%w: deployment state %q", ErrUnexpected, state)
	}
	payload := "{}"
	if len(d.Payload) > 0 {
		payload = string(d.Payload)
		var text string
		if json.Unmarshal(d.Payload, &text) == nil {
			payload = text
		}
	}
	m := &model.Deployment{
		ID: d.NodeID(), DatabaseID: intp(d.ID), CommitOid: d.SHA, CreatedAt: timestamp(d.CreatedAt), UpdatedAt: timestamp(d.UpdatedAt),
		Creator: actorModel(d.Creator), Description: d.Description, Environment: &d.Environment, LatestEnvironment: &d.Environment,
		OriginalEnvironment: &d.OriginalEnvironment, Payload: &payload, State: &state, Task: &d.Task,
	}
	if d.Latest != nil {
		st, err := deploymentStatusModel(*d.Latest, m)
		if err != nil {
			return nil, err
		}
		m.LatestStatus = st
	}
	return m, nil
}

// deploymentStatusModel is a status as GraphQL shows it, on its deployment:
// updatedAt is its createdAt, as a status never changes, and a URL it was
// made without is null.
func deploymentStatusModel(st prproj.DeploymentStatus, of *model.Deployment) (*model.DeploymentStatus, error) {
	state := model.DeploymentStatusState(strings.ToUpper(string(st.State)))
	if !state.IsValid() {
		return nil, fmt.Errorf("%w: deployment status state %q", ErrUnexpected, st.State)
	}
	return &model.DeploymentStatus{
		ID: st.NodeID(), State: state, Description: st.Description, Environment: &st.Environment, EnvironmentURL: st.EnvironmentURL, LogURL: st.LogURL,
		Creator: actorModel(st.Creator), CreatedAt: timestamp(st.CreatedAt), UpdatedAt: timestamp(st.CreatedAt), Deployment: of,
	}, nil
}

// deploymentOf is the deployment a model of it holds, read again.
func (r *Resolver) deploymentOf(ctx context.Context, nodeID string) (prproj.Deployment, error) {
	kind, repoID, id, err := ids.ParseRepoNode(nodeID)
	if err != nil || kind != ids.Deployment {
		return prproj.Deployment{}, fmt.Errorf("%w: %q is not a deployment's node ID", ErrUnexpected, nodeID)
	}
	d, err := r.pulls.Deployment(ctx, viewerOf(ctx), repoID, id)
	if err != nil {
		return d, fail(err, "Could not resolve to a Deployment.")
	}
	return d, nil
}

// deployments is a connection of a repository's deployments: by when they
// were made, oldest first unless asked otherwise (the schema's default).
func (r *Resolver) deployments(ctx context.Context, repoID int64, f prproj.DeploymentFilter, after, before *string, first, last *int, orderBy *model.DeploymentOrder) (*model.DeploymentConnection, error) {
	newest := orderBy != nil && orderBy.Direction == model.OrderDirectionDesc
	return serveConn(ctx, prArgs(first, last, after, before, "deployments"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.Deployment], error) {
			page, err := r.pulls.Deployments(ctx, viewerOf(ctx), repoID, f, newest, p)
			if err != nil {
				err = fail(err, "Could not resolve to a Repository.")
			}
			return page, err
		},
		plainConn[model.DeploymentEdge, model.DeploymentConnection](deploymentModel))
}

// Deployments are the repository's deployments, of the environments named
// if any are.
func (rr repositoryResolver) Deployments(ctx context.Context, obj *model.Repository, after, before *string, environments []string, first, last *int, orderBy *model.DeploymentOrder) (*model.DeploymentConnection, error) {
	if obj.DatabaseID == nil {
		return nil, fmt.Errorf("%w: a repository without its database ID", ErrUnexpected)
	}
	if environments != nil && len(environments) == 0 {
		return nil, notImplementedArg("Repository.deployments(environments: [])")
	}
	return rr.r.deployments(ctx, int64(*obj.DatabaseID), prproj.DeploymentFilter{Environments: environments}, after, before, first, last, orderBy)
}

// Deployments are the deployments of the commit.
func (cr commitResolver) Deployments(ctx context.Context, obj *model.Commit, after, before *string, environments []string, first, last *int, orderBy *model.DeploymentOrder) (*model.DeploymentConnection, error) {
	repoID, sha, err := ids.ParseCommitNode(obj.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is not a commit's node ID", ErrUnexpected, obj.ID)
	}
	if environments != nil && len(environments) == 0 {
		return nil, notImplementedArg("Commit.deployments(environments: [])")
	}
	return cr.r.deployments(ctx, repoID, prproj.DeploymentFilter{SHA: sha, Environments: environments}, after, before, first, last, orderBy)
}

// Commit is the deployment's commit.
func (dr deploymentResolver) Commit(ctx context.Context, obj *model.Deployment) (*model.Commit, error) {
	d, err := dr.r.deploymentOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	return dr.r.commit(ctx, d.RepoID, d.SHA)
}

// Repository is the deployment's repository.
func (dr deploymentResolver) Repository(ctx context.Context, obj *model.Deployment) (*model.Repository, error) {
	d, err := dr.r.deploymentOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	repo, err := dr.r.reader.RepoByID(ctx, viewerOf(ctx), d.RepoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	return repoModel(repo, viewerOf(ctx))
}

// Ref is the branch or tag the deployment was made by, "if the deployment
// was created by ref": null for one made by a SHA, and for one whose ref has
// since been deleted (believed). A tag is found before a branch of its name,
// as the ref was when the deployment was made.
func (dr deploymentResolver) Ref(ctx context.Context, obj *model.Deployment) (*model.Ref, error) {
	d, err := dr.r.deploymentOf(ctx, obj.ID)
	if err != nil {
		return nil, err
	}
	if d.Ref == d.SHA {
		return nil, nil //nolint:nilnil // made by a SHA
	}
	repo, err := dr.r.reader.RepoByID(ctx, viewerOf(ctx), d.RepoID)
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	refs, err := dr.r.pulls.GitRefs(ctx, viewerOf(ctx), repo.FullName())
	if err != nil {
		return nil, fail(err, "Could not resolve to a Repository.")
	}
	for _, full := range []string{tagsPrefix + d.Ref, headsPrefix + d.Ref} {
		if i := slices.IndexFunc(refs.Refs, func(g prproj.GitRef) bool { return g.Name == full }); i >= 0 {
			return refModel(refs.RepoID, refs.Refs[i], ""), nil
		}
	}
	return nil, nil //nolint:nilnil // the ref is gone
}

// Statuses are the deployment's statuses, oldest first (believed: the
// connection takes no order, and GitHub's are by creation unless they say).
func (dr deploymentResolver) Statuses(ctx context.Context, obj *model.Deployment, after, before *string, first, last *int) (*model.DeploymentStatusConnection, error) {
	kind, repoID, id, err := ids.ParseRepoNode(obj.ID)
	if err != nil || kind != ids.Deployment {
		return nil, fmt.Errorf("%w: %q is not a deployment's node ID", ErrUnexpected, obj.ID)
	}
	return serveConn(ctx, prArgs(first, last, after, before, "statuses"), false,
		func(p projection.PageArgs) (projection.Paged[prproj.DeploymentStatus], error) {
			page, err := dr.r.pulls.DeploymentStatuses(ctx, viewerOf(ctx), repoID, id, false, p)
			if err != nil {
				err = fail(err, "Could not resolve to a Deployment.")
			}
			return page, err
		},
		plainConn[model.DeploymentStatusEdge, model.DeploymentStatusConnection](func(st prproj.DeploymentStatus) (*model.DeploymentStatus, error) {
			return deploymentStatusModel(st, obj)
		}))
}

// deploymentNode is node(id:) of a deployment ("DE_") or one of its statuses
// ("DES_"), believed prefixes (docs/domain-deployments.md, DP9):
// [0, repository, database ID]. An installation token needs deployments read,
// asked before the node is looked up.
func (r *Resolver) deploymentNode(ctx context.Context, kind ids.Kind, id string) (model.Node, error) {
	_, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil {
		return nil, malformedNode(err, id)
	}
	if err := r.requirePermissions(ctx, repoID, needDeployments); err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	deployment := n
	if kind == ids.DeploymentStatus {
		if deployment, err = r.pulls.DeploymentOfStatus(ctx, v, repoID, n); err != nil {
			return nil, fail(err, missing)
		}
	}
	d, err := r.pulls.Deployment(ctx, v, repoID, deployment)
	if err != nil {
		return nil, fail(err, missing)
	}
	m, err := deploymentModel(d)
	if err != nil || kind == ids.Deployment {
		return m, err
	}
	st, err := r.pulls.DeploymentStatus(ctx, v, repoID, deployment, n)
	if err != nil {
		return nil, fail(err, missing)
	}
	return deploymentStatusModel(st, m)
}
