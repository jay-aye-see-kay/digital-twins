# 131: Check milestone 4

Depends on: 130, 130b, 132, 133, 133b, 133c, 134, 134b, 135, 136, 137

Needs test org: for the recaptures the check finds it needs; the offline part does not.

## Goal

Milestone 4 reads MET in `mise run fidelity`, as [milestone scopes](../../docs/milestones-scope.md#how-a-milestone-is-scored) defines it, or this card's Progress names each shortfall with its owner, as cards 084, 103 and 115 do for milestones 1 to 3.

## In scope

- Offline: audit milestone 4's declarations and fixable divergences, fix what the twin can, declare the rest by root cause; gather every milestone 4 capture task left in `backlog/` by cards 120 to 137 into one runbook section in [test org](../../docs/test-org.md), grouped into as few sittings and personas as possible (accounts get flagged: prefer read-only probes of existing fixtures and one throwaway repository).
- Update [milestones.md](../milestones.md) if the milestone's status changed, and the domain's doc if its shape did.

## Done when

- [ ] Offline part done: 0 unexplained, every shortfall owned, the capture runbook ready to run.
- [ ] `mise run verify` passes.

## Progress

2026-12-20 (offline; the recordings need the test org, and admin is flagged):

- **Audit.** Milestone 4's one scored scenario, `pr-metadata`, has nothing fixable or unexplained: its 7 diverged values are the comments of the flagged charlie, which GitHub hides and leaves out of counts. Of the pull request divergences in the milestone 0 scenarios, one was the twin's to fix:
  - Fixed: a path parameter that isn't a number, or doesn't fit 64 bits (`pulls/abc`, `pulls/comments/abc`, `reviews/abc`), was ogen's decoding error as a 500; it is now the operation's 404 with its `documentation_url`, as captured (`media-types` 041). `causeMalformed` and backlog rest-malformed-path-params are gone.
  - Left declared, each with its owner: the binary patch's 501 (GitHub's deflate bytes, [rest-media-type-extras](../backlog/rest-media-type-extras.md)), the version error under a diff Accept (one capture, same card), parallel arrival numbering ([replay-parallel-arrival](../backlog/replay-parallel-arrival.md)), GitHub's late and asynchronous bumps and dates (nothing to fix, [consistency](../../docs/consistency.md)), branch protection (milestone 6).
  - Replay: 0 unexplained, no stale declaration; `media-types` diverged 1,763 → 1,758 values.
- **Runbook:** [milestone 4's captures](../../docs/test-org.md#runbook-milestone-4s-captures): four sittings over the 13 backlog capture cards, which keep their step lists. A: read-only probes (no writes), the field-by-field read `scope queries 4`, both versions' reads, `ls-remote`. B: REST writes in `sandbox-a`, about 150. C: GraphQL mutations and one timeline read, about 170. D: the cases that need admin's repository settings, about 60, after admin is cleared. Personas: alpha and bravo write; charlie, the reader App and anonymous read or are refused; no new account, no writer App. The scripts are not written yet.
- `mise run fidelity`'s milestone 4 block: REST 34 of 34 implemented, recorded 29 in `2022-11-28` and 0 in `2026-03-10`; GraphQL 471 of 472 fields (128 recorded), 30 of 30 mutations (4 recorded); 0 unsupported requests; values 69 compared, 62 matched, 0 not implemented, 0 fixable, 7 nothing to fix, 0 unexplained. Not MET.
- **Shortfalls, with their owners:**
  - Recordings: every operation in `2026-03-10`, and `pulls/merge-async`, `pulls/get-merge-async-result`, `pulls/rerequest-reviewers`, `pulls/update-branch` and `repos/list-pull-requests-associated-with-commit` in both (sittings A and B; [update-branch-merge-async-captures](../backlog/update-branch-merge-async-captures.md), [rest-rerequest-and-associated-captures](../backlog/rest-rerequest-and-associated-captures.md)).
  - 344 GraphQL fields and 26 mutations unrecorded (sittings A and C, the capture cards named per row of the runbook).
  - `PullRequestTimelineItemsConnection.updatedAt` not implemented: no capture says what it is ([capture-pull-timeline](../backlog/capture-pull-timeline.md)).
  - Scoring: the pull request scenarios recorded before milestone 4 carry no `Milestone`, so their values aren't scored under it; the capture card gives them `Milestone: 4` (the runbook's After).
  - Cases needing admin, the writer App or a new persona (repository settings, auto-merge, archived repositories, default-branch renames, installation-token writes, a clean outsider): sitting D and [capture-new-personas](../backlog/capture-new-personas.md).
