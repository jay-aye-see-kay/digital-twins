# Milestones

> Where the twin is heading, one GitHub domain at a time, each taken to 100% fidelity for reads and writes over REST (both API versions), GraphQL and git before the next starts.

Decided by Jack on 2026-12-03. A milestone's scope and what "100%" means for it are written down in [milestones-scope](../docs/milestones-scope.md) (card [047](done/047-domain-scopes.md)): a milestone is at 100% when its block in `mise run fidelity` reads MET. When a card finishes, its agent updates its milestone's row: the cards, and the score from `mise run fidelity`.

| # | Milestone | Status | Scope: REST operations, GraphQL fields, mutations in | 100% means | Captures | Cards | Fidelity |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 0 | Foundations: engine, codegen, replay, read-only organisations and pull requests | Done (cards 001 to 045) | not scoped: predates the plan | the fidelity report's total | 20 scenarios | 001–045 | 95.4% over reads (2026-12-03; card 042 added the media-types scenario); with writes sent (card 053): 87.3% over all steps, reads 95.4%, writes 25.9% (the twin implements no write yet) |
| 1 | Organisations and users | Carded (056); capturing | [139, 489, 19](../docs/milestones-scope.md#milestone-1-organisations-and-users) | [MET](../docs/milestones-scope.md#how-a-milestone-is-scored) | [049](ready/049-capture-organisations.md) | [056](done/056-plan-organisations-milestone.md), then [063](done/063-milestone-one-replay-causes.md)–[084](ready/084-milestone-one-check.md) in order: replay causes 063; reads 064–071; writes 072–080; Apps 081; GraphQL fields 082–083; the check 084 | 2026-12-08 ([066](done/066-settings-fields.md), [067](done/067-users.md), [068](done/068-follows-keys-social.md), [069](done/069-stars-and-watching.md), [070](done/070-teams-model-reads.md), [071](done/071-search-users-repos.md), [072](done/072-repository-create-delete.md), [073](done/073-settings-writes.md), [074](done/074-topics.md), [075](done/075-collaborator-writes.md), [076](done/076-membership-writes.md), [077](done/077-teams-writes.md), [078](done/078-blocks.md), [079](done/079-social-writes.md), [080](done/080-profile-writes.md), [081](done/081-apps.md), [082](done/082-repository-graphql-fields.md), [083](done/083-account-graphql-fields.md), [085](done/085-milestone-one-last-fields.md), [086](done/086-milestone-one-fixable.md) and [087](done/087-milestone-one-capture-ready.md) done; captures ready to run, see the runbook in docs/test-org.md): REST 139 of 139 implemented, recorded 139 in both versions (049's captures, 2026-12-13); GraphQL 489 of 489 fields (12 moved out by 083), 19 of 19 mutations; on 2026-12-14, values 189,270 of 190,310 matched, 8 not implemented (user search's `language:`, backlog search-extras), 119 fixable (reads trailing writes, backlog more-consistency-toggles' `read_lag`), 913 nothing to fix, 0 unexplained; not MET. `org-lifecycle`'s recapture waits on the admin flag (049). Declarations audited the same day: each narrowed to its reason (user search's items compared one by one, weak ETags modelled, a private repository's delete scopes, `size` and `temp_clone_token` scoped, documentation URLs normalised as text), which moved 24 values of user-search order to fixable |
| 2 | Issues | Carded (088); capturing; 089 to 102 done (REST 65 of 65, GraphQL 551 of 563 fields, 38 of 38 mutations; values 72,602 of 86,207 matched, 0 unexplained); 2026-12-14: `causeM2` removed by [103](ready/103-milestone-two-check.md)'s offline part, leaving 14 not implemented, 13,016 fixable and 575 nothing to fix, with owners and a reclassification question in its Progress; card 102 made the remaining captures ready to run: four sittings, [the runbook](../docs/test-org.md#runbook-milestone-2s-captures), dry-run green, coverage 0 missing | [65, 563, 38](../docs/milestones-scope.md#milestone-2-issues) | MET | [050](ready/050-capture-issues.md) | [088](done/088-plan-issues-milestone.md), then [089](ready/089-issues-domain-shape.md)–[103](ready/103-milestone-two-check.md), two at a time: the domain shape 089 with issue types 090; the issue lifecycle over REST 091 with GraphQL 092; lists 093 with comments 094; labels and milestones 095 with assignees and reactions 096; sub-issues, dependencies and pins 097 with search 098; events over REST 099 with the remaining fields 101; the GraphQL timeline 100 with the captures made ready 102; the check 103 | 2026-12-09, at planning: REST 9 of 65 implemented, recorded 65 in `2022-11-28` and 64 in `2026-03-10`; GraphQL 67 of 563 fields, 0 of 38 mutations; values 16,805 of 86,931 matched, 0 not implemented, 70,122 fixable (all `causeM2`), 4 nothing to fix, 0 unexplained; writes 9,197 of 23,167 (39.7%); not MET |
| 3 | Git database (REST blobs, trees, commits, refs, tags; git over HTTP, not SSH) | Carded (105); 106 to 114 done; [local downloads](done/118-local-content-downloads.md) | [35, 192, 6](../docs/milestones-scope.md#milestone-3-the-git-database) | MET | [051](ready/051-capture-git-database.md) | [105](done/105-plan-git-milestone.md), then [106](done/106-git-objects-model.md)–[115](ready/115-milestone-three-check.md): git objects 106 first and alone; then refs 107, commits 109 and contents 111; the Git Data API 108 and branches 110; extras 112, GraphQL 113, pushes 114; the check 115 | 2026-12-14, after 114 and 115's progress (`causeM3` gone): REST 34 of 35 implemented, recorded 33 in `2022-11-28` and 32 in `2026-03-10`; GraphQL 143 of 192 fields, 6 of 6 mutations; values 23,865 of 25,349 matched, 1,364 fixable, 0 not implemented, 120 nothing to fix, 0 unexplained; not MET (shortfalls in [115](ready/115-milestone-three-check.md#progress)) |
| 4 | Pull requests, to 100% | Initial [metadata and workflow](done/119-pull-request-metadata.md); full milestone pending | [34, 522, 30](../docs/milestones-scope.md#milestone-4-pull-requests) | MET | existing, plus [116](ready/116-capture-pr-metadata.md) | [119](done/119-pull-request-metadata.md) | 187/522 fields implemented, 104 selected; no dedicated milestone scenario yet |

The counts are `go run ./cmd/scope summary`'s; the full lists are in [docs/scope/](../docs/scope/). MET is the per-milestone block `mise run fidelity` prints: every in-scope operation and field implemented, every operation recorded in both API versions, and nothing left that the twin could fix.

Later, not planned yet: Actions, packages, checks, webhooks, Copilot data, the Buildkite twin.

## Evidence and readiness

[117](done/117-graphql-query-coverage.md) added selection coverage and original-request scoring. The historical status rows above do not certify capture coverage. Use `mise run fidelity` for current results and `MILESTONE=N go run ./cmd/fidelity graphql-coverage` for missing coordinates. Prefer targeted read-only runs on existing fixtures. A believed implementation can proceed offline, but only real evidence closes the corresponding verification gap.

## Shared work

These cards serve every milestone:

| Card                                        | What                                             |
| ------------------------------------------- | ------------------------------------------------ |
| [046](ready/046-test-org-personas.md)       | The writer App (Jack, by hand); personas on hold |
| [047](done/047-domain-scopes.md)            | Domain scopes and what 100% means                |
| [048](done/048-capture-as-apps.md)          | Capturing as the Apps (writer App blocked)       |
| [052](done/052-writes-decision.md)          | The twin takes writes                            |
| [053](done/053-replay-sends-writes.md)      | The replay sends writes                          |
| [054](done/054-cache-codegen.md)            | Skip codegen when nothing changed                |
| [055](done/055-faster-agreement-suite.md)   | A faster agreement suite                         |
| [057](done/057-agreement-mutation-gate.md)  | Agreement meters and a mutation gate             |
| [058](done/058-agreement-free-wins.md)      | Agreement waste and the step-actor sample        |
| [059](done/059-agreement-process-shards.md) | Agreement in several processes                   |
| [060](done/060-verified-read-traces.md)     | Verified read traces for change steps            |
| [061](done/061-agreement-coverage-gaps.md)  | Agreement coverage gaps                          |
| [062](done/062-faster-check-loop.md)        | The rest of the check loop                       |

## Where the work happens

Captures need the test org's credentials, which only Jack's personal machine has. So each milestone's captures are made as one batch, ahead of its implementation, and everything else can run on any machine. Cards that need the org say so in a `Needs test org:` line.
