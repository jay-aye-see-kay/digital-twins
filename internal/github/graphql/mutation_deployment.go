package graphql

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The deployment mutations (card 370, docs/domain-deployments.md):
// createDeployment, createDeploymentStatus and deleteDeployment over the
// events REST's deployment writes append. None is recorded, so what they
// answer is believed: someone without write is FORBIDDEN as for the other
// mutations, an ID that names nothing is NOT_FOUND, and deleting an active
// deployment is UNPROCESSABLE with REST's words (inferred). What GitHub
// answers a commit whose contexts aren't successful isn't known for GraphQL,
// so the twin says not implemented rather than guess a message.

// msgDeploymentActive is REST's 422 for deleting an active deployment
// (reported; rest.msgDeploymentActive).
const msgDeploymentActive = "We cannot delete an active deployment unless it is the only deployment in a given environment."

// deploymentWriteRepo is the repository a deployment mutation writes to, once
// the viewer may: write permission, which an App has as deployments write
// (the domain checks it), else FORBIDDEN.
func deploymentWriteRepo(ctx context.Context, repo orgproj.Repo, mutation string) error {
	if !isBot(viewerOf(ctx)) && !repo.Permission.AtLeast(orgdomain.Write) {
		return noPermission(viewerOf(ctx), mutation)
	}
	if repo.Archived {
		return notImplementedArg("Mutation." + lowerFirst(mutation) + " on an archived repository")
	}
	return nil
}

func deploymentRefusals(ctx context.Context, mutation string, cases ...refusalCase) refusals {
	field := "Mutation." + lowerFirst(mutation)
	return refusals{
		cases: append(cases,
			refusalCase{err: prdomain.ErrDeploymentUnmodelled, detail: func(err error) error {
				return notImplementedArg(field + ": " + prdomain.DeploymentCase(err))
			}},
			refusalCase{err: prdomain.ErrDeploymentContexts, answer: func() error {
				return notImplementedArg(field + " of a commit whose required contexts aren't all successful: GitHub's answer over GraphQL isn't known")
			}},
		),
		notAllowed: func() error { return noPermission(viewerOf(ctx), mutation) },
	}
}

// writableDeployment is the deployment a mutation names by ID, once the
// viewer may write it.
func (r *Resolver) writableDeployment(ctx context.Context, id, mutation string) (orgproj.Repo, prproj.Deployment, error) {
	kind, repoID, n, err := ids.ParseRepoNode(id)
	if err != nil || kind != ids.Deployment {
		return orgproj.Repo{}, prproj.Deployment{}, nodeMissing(id)
	}
	missing := "Could not resolve to a node with the global id of '" + id + "'."
	repo, err := r.reader.RepoByID(ctx, viewerOf(ctx), repoID)
	if err != nil {
		return repo, prproj.Deployment{}, fail(err, missing)
	}
	d, err := r.pulls.Deployment(ctx, viewerOf(ctx), repoID, n)
	if err != nil {
		return repo, d, fail(err, missing)
	}
	return repo, d, deploymentWriteRepo(ctx, repo, mutation)
}

// CreateDeployment is REST's repos/create-deployment, of a ref named by its
// ID: the deployment's ref is the branch's or the tag's short name
// (believed). The payload is JSON text of an object, "{}" unless told.
func (m mutationResolver) CreateDeployment(ctx context.Context, input model.CreateDeploymentInput) (*model.CreateDeploymentPayload, error) {
	const mutation = "CreateDeployment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, err := m.r.repoOfNode(ctx, input.RepositoryID)
	if err != nil {
		return nil, err
	}
	refRepo, g, ok, err := m.r.refOfNode(ctx, input.RefID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nodeMissing(input.RefID)
	}
	if refRepo.ID != repo.ID {
		return nil, notImplementedArg("Mutation.createDeployment with a ref of another repository")
	}
	if err := deploymentWriteRepo(ctx, repo, mutation); err != nil {
		return nil, err
	}
	prefix, name := refSplit(g.Name)
	if prefix != headsPrefix && prefix != tagsPrefix {
		return nil, notImplementedArg("Mutation.createDeployment of a ref that is neither a branch nor a tag")
	}
	objects, err := m.r.pulls.GitObjects(ctx, viewerOf(ctx), repo.FullName())
	if err != nil {
		return nil, fmt.Errorf("twin: the git objects of %s: %w", repo.FullName(), err)
	}
	c, ok := objects.Commit(g.Name)
	if !ok {
		return nil, notImplementedArg("Mutation.createDeployment of a ref that names no commit")
	}
	p, err := createDeploymentEvent(input, repo.FullName(), name, c.SHA)
	if err != nil {
		return nil, err
	}
	ev, err := m.r.commandEvent(ctx, "Mutation.createDeployment", p, deploymentRefusals(ctx, mutation))
	if err != nil {
		return nil, err
	}
	d, err := m.r.pulls.Deployment(ctx, viewerOf(ctx), repo.ID, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("twin: the deployment just created: %w", err)
	}
	out, err := deploymentModel(d)
	if err != nil {
		return nil, err
	}
	merged := false // the twin makes no merge: one that GitHub would make is refused
	return &model.CreateDeploymentPayload{ClientMutationID: input.ClientMutationID, Deployment: out, AutoMerged: &merged}, nil
}

// createDeploymentEvent is the event a createDeployment input asks for, with
// the schema's defaults filled in by gqlgen but for a null.
func createDeploymentEvent(input model.CreateDeploymentInput, repo, ref, sha string) (prdomain.DeploymentCreated, error) {
	p := prdomain.DeploymentCreated{
		Repo: repo, Ref: ref, SHA: sha, Task: prdomain.DefaultDeploymentTask, Environment: prdomain.DefaultDeploymentEnvironment,
		Description: input.Description, AutoMerge: input.AutoMerge, RequiredContexts: input.RequiredContexts,
	}
	if input.Task != nil {
		p.Task = *input.Task
	}
	if input.Environment != nil {
		p.Environment = *input.Environment
	}
	if p.Task == "" || p.Environment == "" {
		return p, notImplementedArg("Mutation.createDeployment with an empty task or environment")
	}
	if input.Payload != nil {
		var object map[string]any
		if json.Unmarshal([]byte(*input.Payload), &object) != nil || object == nil {
			return p, notImplementedArg("Mutation.createDeployment with a payload that isn't the JSON text of an object")
		}
		var err error
		if p.Payload, err = prdomain.CompactDeploymentPayload([]byte(*input.Payload)); err != nil {
			return p, fmt.Errorf("twin: %w", err)
		}
	}
	return p, nil
}

// CreateDeploymentStatus is REST's repos/create-deployment-status. WAITING is
// a state of an Actions job that waits for its environment, which no caller
// may give (REST's enum hasn't got it).
func (m mutationResolver) CreateDeploymentStatus(ctx context.Context, input model.CreateDeploymentStatusInput) (*model.CreateDeploymentStatusPayload, error) {
	const mutation = "CreateDeploymentStatus"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, d, err := m.r.writableDeployment(ctx, input.DeploymentID, mutation)
	if err != nil {
		return nil, err
	}
	if input.State == model.DeploymentStatusStateWaiting {
		return nil, notImplementedArg("Mutation.createDeploymentStatus(state: WAITING)")
	}
	p := prdomain.DeploymentStatusCreated{
		Repo: repo.FullName(), Deployment: d.ID, State: prdomain.DeploymentStatusState(strings.ToLower(string(input.State))),
		Description: input.Description, AutoInactive: input.AutoInactive,
	}
	if input.Description != nil && len([]rune(*input.Description)) > prdomain.MaxDeploymentStatusDescription {
		return nil, notImplementedArg("Mutation.createDeploymentStatus with a description over 140 characters")
	}
	if input.Environment != nil {
		if *input.Environment == "" {
			return nil, notImplementedArg("Mutation.createDeploymentStatus with an empty environment")
		}
		p.Environment = input.Environment
	}
	if input.EnvironmentURL != nil && *input.EnvironmentURL != "" {
		p.EnvironmentURL = input.EnvironmentURL
	}
	if input.LogURL != nil && *input.LogURL != "" {
		p.LogURL = input.LogURL
	}
	ev, err := m.r.commandEvent(ctx, "Mutation.createDeploymentStatus", p, deploymentRefusals(ctx, mutation))
	if err != nil {
		return nil, err
	}
	v := viewerOf(ctx)
	if d, err = m.r.pulls.Deployment(ctx, v, repo.ID, d.ID); err != nil {
		return nil, fmt.Errorf("twin: the deployment of the status just created: %w", err)
	}
	of, err := deploymentModel(d)
	if err != nil {
		return nil, err
	}
	st, err := m.r.pulls.DeploymentStatus(ctx, v, repo.ID, d.ID, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("twin: the deployment status just created: %w", err)
	}
	out, err := deploymentStatusModel(st, of)
	if err != nil {
		return nil, err
	}
	return &model.CreateDeploymentStatusPayload{ClientMutationID: input.ClientMutationID, DeploymentStatus: out}, nil
}

// DeleteDeployment is REST's repos/delete-deployment.
func (m mutationResolver) DeleteDeployment(ctx context.Context, input model.DeleteDeploymentInput) (*model.DeleteDeploymentPayload, error) {
	const mutation = "DeleteDeployment"
	if err := m.r.writeGate(ctx); err != nil {
		return nil, err
	}
	repo, d, err := m.r.writableDeployment(ctx, input.ID, mutation)
	if err != nil {
		return nil, err
	}
	err = m.r.command(ctx, "Mutation.deleteDeployment", prdomain.DeploymentDeleted{Repo: repo.FullName(), Deployment: d.ID},
		deploymentRefusals(ctx, mutation, refusalCase{err: prdomain.ErrDeploymentActive, answer: func() error { return unprocessable("%s", msgDeploymentActive) }}))
	if err != nil {
		return nil, err
	}
	return &model.DeleteDeploymentPayload{ClientMutationID: input.ClientMutationID}, nil
}
