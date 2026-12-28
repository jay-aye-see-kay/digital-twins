# 372: A job's environment, designed

Depends on: 371

## Goal

The design that docs/actions.md left for "later": what a workflow job's `environment:` does, on the deployments and environments that cards 370 and 371 built, short and in the domain doc, with the cards that build it.

## Context

[Actions](../../docs/actions.md#later) named environments and deployments "a design of their own". The run engine it lands in is being changed by another agent today, so this card writes the design and changes no code.

## In scope

- The design, in docs/domain-deployments.md: causes, derived state, who may review, what ends a wait, what is read and announced.
- The cards that build it, in the backlog, in order.

## Out of scope

Building any of it.

## Done when

- [x] docs/domain-deployments.md has the design, each rule with its source or marked inferred.
- [x] tasks/backlog/job-environment-cards.md has the build order.
- [x] `mise run verify` passes.

## Outcome

The design is [a section of the deployments doc](../../docs/domain-deployments.md#a-jobs-environment-the-design): one new event (`deployments_reviewed`), one new member of a planned job (`environment`), and everything else as events the twin makes with what the log has already: a job made `waiting`, let go by `letting` as a pending one is, a wait timer as a deadline, and a deployment with a status for each change of the job. docs/actions.md's "later" links to it.

**Nothing is built**: a file whose job has `environment:` is still not started, as `unplanned-environment`. The seven cards are in `tasks/backlog/job-environment-cards.md`; the first is to read, without a token, what public repositories show of a job's deployment, which settles the two questions (DP17, DP18) the design couldn't.

**Why no code**: the change is in `actions_plan.go`, `actions_concurrency.go` and the planner, which the Actions work of the same day has in hand. The main session was told before this card; the design names the functions to change so that the two don't have to be untangled later.
