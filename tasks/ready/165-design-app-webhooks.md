# 165: Design webhooks, and card what an App reviewer needs

Depends on: none (believed work: no capture or check card blocks it)

## Goal

How the twin delivers webhooks is decided and written down, and the slice of milestone 7 that a pull request reviewer App needs is carded: numbered cards in `ready/` that end with an App driven by deliveries alone.

## Context

Jack's target (2026-12-23): develop a GitHub App at work, an AI reviewer, against the twin. A real App waits to be told "pull request opened", "commits pushed" or "re-run requested"; the twin never calls anything today. Order agreed: branch protection ([card 164](164-scope-branch-protection.md), running at the same time in another worktree), then this slice of webhooks, then the whole scenario, then release v0.0.6. The rest of milestone 7 (every other domain's payloads, organisation and repository hooks if they aren't needed here) stays in milestone 7.

Start from backlog [webhooks](../backlog/webhooks.md), [App writers](../../docs/app-writers.md), [server](../../docs/server.md#apps) and [the event log](../../docs/event-log.md). Precedent for a scoping card: [138](../done/138-scope-checks-milestone.md). Jack authorised the main session (2026-12-23) to move and prioritise cards in `ready/`; this card writes its implementation cards there directly.

This is the twin's first outbound call, so the delivery design is the real decision. AGENTS.md's rules hold: a deterministic simulation, a single writer, no goroutine-order dependence, no wall clock outside `internal/clock`, any run replays exactly from its seed and event log, and outbound access stays under the test's control.

No GitHub calls: the lab's admin is flagged and an appeal is open, so every lab account stays quiet. Everything is **believed**, from GitHub's public docs (cite the page and the date read) and its published webhook schemas. The pinned OpenAPI descriptions in `specs/github/` have no `webhooks` section; GitHub publishes one in its 3.1 descriptions (the public `github/rest-api-description` repository). Decide whether to pin it (`specs/github/pins.env`, `refresh.sh`) and generate payload shapes from it; fetching that public file is fine.

## In scope

- **The delivery design**, as a decision in a new `docs/webhooks.md` (a `#` heading, a one-line `>` summary, mermaid for the flow), covering at least:
  - what a delivery is in the event log: a webhook is a view of the event stream, so which events cause which deliveries, in which order, and whether a delivery, its attempts and its response are events, a projection, or an outbox the harness drains. A replay must not call the consumer again unless asked;
  - the consumer's reaction: its handler calls the twin's API **during** the delivery, and its writes cause more deliveries. Say how that works with a single writer and no deadlock, in each clock mode (manual, fixed step, wall), and how a test waits for "everything delivered and settled" without sleeping;
  - timing on the simulated clock: GitHub's 10 second timeout, what counts as failure, that GitHub does **not** retry failed deliveries automatically (check the docs), manual redelivery, and delivery order (not guaranteed on GitHub: an inconsistency a test turns on, as [consistency](../../docs/consistency.md) does);
  - faults through `/_twin/faults` only: a delivery dropped, delayed, duplicated, reordered, or the consumer down; and outbound access forbidden by default beyond the configured targets;
  - the request: headers (`X-GitHub-Event`, `X-GitHub-Delivery`, `X-GitHub-Hook-ID`, `X-Hub-Signature-256`, `X-GitHub-Hook-Installation-Target-*`, the user agent), the signature, content types, the payload cap, and deterministic delivery GUIDs;
  - configuration: an App's webhook URL, secret and subscribed events (and which events need which permission), seeded with the App and through `apps/webhooks` (config, deliveries, redeliver); whether repository and organisation hooks (`repos/webhooks`, `orgs/webhooks`) are needed for this slice or stay later;
  - payloads: how a payload is built from the projection (the same objects REST serves, plus `action`, `sender`, `installation`, `changes`), from which moment's state, and how shapes are generated or checked against GitHub's schemas. Anything not modelled is refused or left out honestly, never a plausible default.
- **Which events the slice covers**, each with its actions and what causes it: `pull_request` (opened, synchronize, edited, closed, reopened, ready_for_review, converted_to_draft, review_requested and removed, labeled if cheap), `pull_request_review`, `pull_request_review_comment`, `pull_request_review_thread`, `issue_comment`, `check_run` (created, completed, rerequested, requested_action), `check_suite` (requested, rerequested, completed), `status`, `push`, `installation`, `installation_repositories`, `ping`, and `branch_protection_rule` if card 164's model lands in time (otherwise a later card). Say which are in, which are later, and why.
- **Cards**, numbered **180 to 194** (don't use numbers outside that range; fewer is fine), in dependency order, each sized for one implementer session, each naming its Done-when, the doc section it updates, and the consumer workflow test or contract it adds. Mark which pairs could be built at the same time without touching the same files. The first card adds milestone 7's scope rules (`internal/scope`, `docs/scope/`, the scope section, `scope.Milestones`) and depends on 164's cards having set milestone 6, so this card doesn't touch `internal/scope`. The last card is the whole scenario: a small example reviewer App in the repo, driven only by deliveries, that blocks, unblocks, handles new pushes, re-runs, late and duplicate deliveries and a crashed reviewer, sees a bypass attempt refused, and merges; it depends on 164's cards too (name the ones you can, or say "the branch protection cards").
- Capture needs go in a backlog idea (`Needs test org:`), not a numbered card.

## Out of scope

- Implementing any of it.
- `internal/scope`, `docs/milestones-scope.md`, `AGENTS.md` and `tasks/milestones.md`: card 164 or the main session edits them. Say in the Outcome what line each needs.
- Branch protection's own model: card 164.

## Done when

- [ ] `docs/webhooks.md` written: the delivery design decided with the alternatives it rejected, every rule labelled believed with its source, open questions numbered.
- [ ] Cards in `ready/` within 180 to 194; a backlog idea for the captures; backlog `webhooks.md` trimmed to what is left for milestone 7.
- [ ] `mise run verify` passes and `mise run fidelity` has 0 unexplained.
