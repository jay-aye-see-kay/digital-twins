# 370: Deployments and their statuses over REST and GraphQL

Depends on: none

## Goal

A deploy tool can ask the twin to deploy a commit, report how it goes and read which deployment an environment has, over REST and GraphQL from one projection, and a webhook hears each.

## Context

The first part of a domain of its own, [deployments](../../docs/domain-deployments.md), which [Actions](../../docs/actions.md#later) left for later. No capture can be made: implement from the pinned specs, GitHub's documentation and what people report of its answers, label every rule believed, and leave a capture task. The owner's rule: do exactly what GitHub does, or answer "not implemented".

## In scope

- Events `deployment_created`, `deployment_status_created` and `deployment_deleted`, their projection, story builder and a place in the projection's story.
- REST `repos/create-deployment` (the ref's commit, the defaults, `required_contexts` against the commit's statuses and check runs, the 409), `list-deployments`, `get-deployment`, `delete-deployment` (only one that isn't active, the 422), `create-deployment-status` (`auto_inactive`, the environment a status renames), `list-deployment-statuses`, `get-deployment-status`; both API versions.
- GraphQL `Deployment`, `DeploymentStatus`, `Repository.deployments`, `Commit.deployments`, `node(id:)`, and `createDeployment`, `createDeploymentStatus`, `deleteDeployment`.
- Webhooks `deployment` and `deployment_status`.
- The agreement suite compares all of it; a consumer workflow registered as a contract.

## Out of scope

Environments and their API, a job's `environment:`, the merge `auto_merge` makes (refused by name), a pull request's deployment events, required deployments, workflows that a deployment starts.

## Done when

- [x] `TestConsumerDeploysBehindAGate` passes and is registered in `cmd/contracts`.
- [x] docs/domain-deployments.md has each rule with its source, what is refused by name and the open questions; linked from AGENTS.md.
- [x] The scope rules and tables have the operations, fields and mutations.
- [x] `mise run verify` passes.

## Outcome

Deployments and their statuses are served over REST and GraphQL from three events, `deployment_created`, `deployment_status_created` and `deployment_deleted`, in `prdomain` beside the git store and the checks they read. Anyone with write, or an App with `deployments: write`, makes and reports on one; nothing names a deployment system. The rules, each with its source, are in [docs/domain-deployments.md](../../docs/domain-deployments.md).

- **REST**: the seven operations of `deployments/deployments` and `deployments/statuses`, both versions. A deployment verifies its commit's statuses and check runs (the 409, listing every context), a success makes the earlier successful deployments to its environment inactive unless they are transient or production ones or `auto_inactive` is false, and only a deployment that isn't active is deleted while there are others (the 422).
- **GraphQL**: `Deployment` and `DeploymentStatus` whole, `Repository.deployments`, `Commit.deployments`, `node(id:)`, and `createDeployment`, `createDeploymentStatus` and `deleteDeployment`. `Deployment.state` is derived, `ABANDONED` after 30 minutes by the read's clock.
- **Webhooks**: `deployment` and `deployment_status`, `created`.
- **The inactive status** a success brings on is an event the twin makes (`Follow`), by who posted the success: it has an ID, is listed and is announced.
- **Believed, all of it.** Nothing is captured: the pinned specs, GitHub's pages read on 2026-12-28, and what people quote of its answers in public issues (the 409's body, the 422's words, that a running job refuses a deployment). The capture task is `tasks/backlog/capture-deployments.md`, which lists the twelve open questions, DP1 to DP12.
- **Refused by name** (501, or NOT_IMPLEMENTED): the merge `auto_merge` would make of a ref behind the default branch (send `"auto_merge": false`); a required context the commit doesn't have; deleting a deployment with no status, or an active one that is the only one of its environment and not of its repository; a description over 140 characters; an empty task or environment; a ref named with its prefix; an abbreviated SHA; a reader's write on a public repository; over GraphQL also a failed context, `state: WAITING`, a payload that isn't an object's JSON text, and a ref of another repository. `performed_via_github_app` isn't served.

**Decisions**, recorded in the doc:

- The scope rules put the domain in milestone 9, Actions', which uses it, until it has a milestone of its own: for the owner to say.
- The base world has no deployment. Its seed's length is in the README's commands and in a published release note, so the checks shard of the agreement suite and the tests tell their own.
- A production deployment is never made inactive by a later one, as the documentation says, though GitHub's own page shows one active deployment for an environment (DP2).
- A webhook's status leaves out a URL it hasn't got, as the webhook's schema takes a URI alone (DP8).

**The card changes what the agreement suite selects**: five entities in the checks shard ("deployment", "deployments", "commit deployments", "deployment statuses", "deployment status"), told by a fixture of that shard; a writes test (`TestDeploymentWritesReadBackAcrossAPIs`); three bump cases; two `gqlUnmatched` lines (`Deployment.state`, `Deployment.latestStatus`). The privacy lab (`internal/github/hidden`) has a `deployments` grant and a mark of its own.

**Not done, in the backlog**: workflows that are `on: deployment` or `on: deployment_status` aren't started (`deployment-workflow-triggers.md`: the triggers are another agent's today). docs/actions.md's "other events" still lists both among the events the twin hasn't got.

**Next cards**: environments (their API, protection rules, branch policies, what a deployment creates), then a job's `environment:`.
