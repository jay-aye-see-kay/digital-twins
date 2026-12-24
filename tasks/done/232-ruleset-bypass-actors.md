# 232: Bypass actors

Depends on: 230.

## Goal

Bypass actors, as [the design](../../docs/rulesets.md) has it.

## Context

[Rulesets](../../docs/rulesets.md) is the design this card builds and updates: it turns its part from "will" to "does", and says there what it found otherwise. It takes its refusals from the design's open questions by number (R1 to R19), registers a [contract](../../docs/contracts.md) for the workflow it serves, and takes what it builds off `ErrRulesetUnmodelled`'s one list and nothing else. Everything about rulesets is believed, not captured. In this card's text a bare card number below 16 that was missed in renumbering is the design's own numbering: add 223.

## In scope

`always` and `pull_request`, for each kind of actor: at the merge, at each door, beside protection's own exemptions; the notice after a bypassed push; `viewerCanMergeAsAdmin`; `merge-async`.

## Out of scope

What the design gives to another card.

## Done when

- [x] One table test has each actor and mode against each block, at a merge and at an update, with one ruleset and with a second that doesn't list them.
- [x] New concurrent code is run once with `-race`, scoped by `-run`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained. Never run `mise run mutants`: if what the agreement suite selects, samples or skips changed, the Outcome says so.

## Outcome

A ruleset with rules takes its bypass actors, in `always` and `pull_request`. Everything is believed, not captured.

- **Who gets past.** `WhoPasses` reads a ruleset's own list and nothing else. `always` gets past every block, at a merge, an update, a creation and a deletion; `pull_request` at a merge alone. A role lets past those with exactly it, `OrganizationAdmin` the owners, a team its child teams' members too. Someone above the listed role (R4), and an App where only a role would let it past (R40), are refused by name, only where that decides. Each source's exemption lifts that source alone.
- **The number of approvals** in a refusal is the highest of the layers that hold the merger.
- **Methods** (R7): refused by name where only rulesets the merger gets past disallow the method, plainly where another holds them.
- **`merge-async`** without `bypass_rules` is worked out layer by layer: refused by name as a bypass where the viewer gets past a layer that isn't met, else in the words of what holds them.
- **`viewerCanMergeAsAdmin`** is false for a `pull_request` bypass, for a non-admin a ruleset holds and where protection holds them; refused by name (R17) for an `always` bypass, and for an admin a ruleset holds.
- **The push notice** is the pre-receive hook's, once the log has the push:

  ```
  remote: Bypassed rule violations for refs/heads/main:
  remote:
  remote: - Changes must be made through a pull request.
  ```

  One block per branch. Its spacing, the counted checks, and that a creation and a deletion print it are guesses: R120, new. Protection's own bypass prints nothing (R11).

- **A rename** goes through for someone always past every ruleset that matches either name; for the rest it is still R9. REST refuses first by name where only a ruleset would match the new name, as its answer has `protected` (R18).
- **Dismissing a review** as a listed bypass actor, where the ruleset says who may, is refused by name (R30).
- **Tests.** `TestWhoGetsPastARuleset` is the table: every kind and mode against every block, at a merge and an update, under one ruleset and two. `TestRulesetBypassAgrees` compares the domain and the projection after every event, `TestPushPastRulesets` is real pushes, `TestDoorsPastARuleset` the APIs' doors, and the contract is `TestConsumerBypassesARuleset`.
- **The agreement suite** is unchanged: what it selects, samples and skips is as it was, and its rulesets with bypass actors still have no rules. No new concurrent code, so nothing for `-race`.

For later cards:

- **234 (signatures):** `Bypassed` words the notice from `BranchChange.against`, so a signature violation, at a creation too, has to come out of there; one that can't be verified needs its answer there as well.
- **237 (exempt):** still refused, in `refusedParts`. `BypassMode.passes` says an exempt actor doesn't get past, so `WhoPasses`, `Bypassed` (they aren't told) and `asAdminUnderRulesets` each need it.
- **238 (end to end):** a REST rename by a bypass actor is a 501 (R18) unless a protection rule matches the new name; over GraphQL it goes through.

`mise run verify` passes, with card 246 merged; fidelity, as before: `total 95.8% (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
