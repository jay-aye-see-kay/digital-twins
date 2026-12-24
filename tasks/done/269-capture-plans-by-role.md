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

- [x] What "In scope" says is served or refused by name, with a workflow test as a consumer and a [contract](../../docs/contracts.md) row.
- [x] The home doc says what is built, how sure we are, and the open questions.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

[Capture plans](../../docs/capture-plans.md) is the home doc: 31 plans in `scripts/capture/plans/`, 3 that only read (at most 24 requests each) and 28 that create (at most 62 writes each, at 30 s a write). No call was made to GitHub, so nothing here is evidence.

- **Written by role**: owner, author, reviewer, reader, outsider, anon and two Apps, from the file `CAPTURE_CONFIG` names. Rehearsed as the base world's people, not the lab's.
- **Held to their budget**: a plan stops before it would pass its requests or writes, undoes what it made, and sends nothing more after an answer that looks like a limit or a flag. It doesn't call GitHub without `PLAN_GO=<its name>`.
- **Questions**: `list.sh questions` maps every open R, Q and W number to its step. `unplanned.txt` has the 10 that no plan settles (Q40, Q41, Q45, W14, W41, W116, W133, W182, W183, W204), with why. Some steps are by hand, for a person at the website.
- **Rehearsal**: every plan runs to its end on a twin, within its budget, and leaves nothing behind but what the twin itself won't undo. Steps the twin refuses by name are only partly rehearsed. This found two things for the backlog's reader: a repository's own webhook can't have `merge_group`, and the twin can't delete a branch that was a pull request's base.
- **Moved to configuration**: the organisation, repositories, App slugs, 1Password vault, gh directories and some logins, in the older scenario scripts. Persona logins inside bodies, paths and queries stay ([which](../../docs/capture-plans.md#configuration)). Their dry run still passes 27 of them pass, and `issues`, `media-types` and `git-push` stop where they did before the change, two at an answer the twin refuses by name.
- The mutation gate is untouched: what the agreement suite selects, samples and skips is as it was.
