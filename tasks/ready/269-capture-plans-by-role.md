# 269: Capture plans by role, for any account

## Goal

Capture plans for rulesets, the merge queue and webhooks that are ready to run the day there are accounts to run them on, and coupled to none: the lab's accounts may not come back, and the captures may run on new accounts with much less traffic, or on existing real ones.

## Context

[The lab](../../docs/test-org.md), [raw captures](../../docs/raw-captures.md) and the capture scripts name the `ghtwin` org and its personas in places. The backlog's `capture-*.md` notes list what each domain needs. No call to GitHub is made by this card: scripts, runbooks, and dry runs against the twin only (a dry run is never evidence).

## In scope

- Plans written by role and precondition (an owner, a member, an outsider, an App with these permissions, a repository in this state), with the org and accounts read from configuration. Move existing hard-coded names into that configuration where it is a small change; otherwise list them.
- Each plan states its budget: requests, how many are writes, what state it creates and leaves, pacing. Plans that only read existing state are separate from those that create it; order them read-only first, smallest first.
- Plans for `capture-rulesets.md`, `capture-merge-queue.md` and `capture-app-webhooks.md`, each open question (R, Q, W numbers) mapped to the step that settles it.
- A dry run of each plan against the twin, to check the plan itself runs.

## Out of scope

Any call to GitHub. Creating accounts. Changing recordings or fidelity declarations.

## Done when

- [ ] What "In scope" says is served or refused by name, with a workflow test as a consumer and a [contract](../../docs/contracts.md) row.
- [ ] The home doc says what is built, how sure we are, and the open questions.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.
