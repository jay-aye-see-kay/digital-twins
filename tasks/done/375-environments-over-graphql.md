# 375: Environments over GraphQL

Depends on: 371

## Goal

GraphQL serves a repository's environments from the rows REST's are, reads and writes, so that the two APIs are held against each other.

## Context

Card 371 served environments over REST alone and left this in the backlog. The schema's descriptions are the source; nothing is captured.

## In scope

`Repository.environment` and `environments`, `Environment`, its protection rules and who they list, `node(id:)`, and `createEnvironment`, `updateEnvironment`, `deleteEnvironment`. The agreement suite's entities for both reads.

## Out of scope

Pinning, a rule's `timeout`, and a workflow run's deployment requests and reviews.

## Done when

- [x] `TestEnvironments` (graphql) passes.
- [x] The agreement suite compares `repos/get-environment` and `repos/get-all-environments` with GraphQL.
- [x] `mise run verify` passes.

## Outcome

Environments are served over GraphQL: the two fields of `Repository`, `Environment` with its rules, reviewers and latest completed deployment, a node by its ID, and the three mutations, over the events card 371 made. The rules are a line of [the environments section](../../docs/domain-deployments.md#environments).

- `updateEnvironment` reads the environment and says it anew with what the input names changed, since the event carries all of an environment; the branch policy, which GraphQL can't set, is kept.
- `createEnvironment` of a name there is answers that environment and appends nothing.
- REST's list now sends a `Link` header, which its description doesn't declare (believed), so that its pages can be followed.
- **Refused by name**: pinning in every form, a rule's `timeout`, a reviewer team the viewer can't see, and whatever the domain refuses (GitHub's words aren't known).
- An installation token needs `actions: read`, as REST's reads, but for a public repository.

**The card changes what the agreement suite selects**: two entities in the checks shard ("environment", "environments") in place of two `restUnmatched` lines, a writes test for the mutations, and sixteen `gqlUnmatched` lines for what a rule says, which REST has in another shape. `tasks/backlog/environments-graphql.md` is done and removed.
