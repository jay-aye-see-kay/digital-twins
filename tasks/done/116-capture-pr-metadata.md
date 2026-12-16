# 116: Capture pull request metadata

Depends on: none

Needs test org: yes, for the real capture on the machine with the existing persona credentials. Preparation and dry runs need no credentials.

## Goal

Verify the 20 newly implemented pull request, review and review-comment GraphQL metadata fields against real GitHub, then replay the evidence against the lab world. Until then their mappings remain believed, not known.

## Context

`scripts/capture/pr-metadata.graphql` selects all 20 fields, with identifiers, authors, review state and pagination indicators for interpretation. It uses one read-only GraphQL request and no setup writes. The target is the standing `ghtwin-lab/sandbox-a` PR #10: the existing `review-extras` capture and `internal/fidelity/lab/review_extras.go` describe its history, including submitted line and file comments and a dismissed review. The branch was deleted, not the PR. Its current GitHub state may have changed since that capture; check rather than assume it still matches the lab. Use the existing `alpha` persona; no new account or credential is needed.

## Offline preparation

From the repository root in the dev shell:

```bash
go test ./internal/fidelity -run TestMetadataCaptureQuery
scripts/capture/dry-run.sh scripts/capture/pr-metadata.sh
```

Inspect the exchange and its pagination flags in the printed dry-run directory. The dry run uses only a local twin and fixture tokens, not GitHub or 1Password. The final REST coverage report is unrelated to these GraphQL fields.

## Operator handoff: real capture, only with explicit approval

On the other machine, from the repository root, confirm the target and that the existing `alpha` gh persona is already available in `~/.config/gh-ghtwin/alpha`; do not log in, create accounts, mint App tokens or change permissions. Review the query and command before opting in. Then, **only after approval**, run:

```bash
env -u CAPTURE_TWIN -u GH_TOKEN -u GITHUB_TOKEN -u GH_ENTERPRISE_TOKEN -u GITHUB_ENTERPRISE_TOKEN \
  CAPTURE_PR_METADATA=YES scripts/capture/pr-metadata.sh
```

This sends exactly one GraphQL query to GitHub and writes a timestamped directory under `captures/`; it makes no GitHub mutations or setup calls. The library retrieves the existing persona token in memory and redacts the saved authorization header; it does not store credentials. Review the resulting raw capture for sensitive content and any identifying values not covered by `scripts/capture/redact.jq` before sharing it. A failure may leave a partial capture; keep it separate, investigate, and do not treat it as evidence of field values.

Check HTTP status **and** GraphQL `errors` (including partial data), a non-null PR, and nonempty reviews and comments. Check all `hasNextPage` values: if true, this single first page is incomplete; record the limitation rather than claiming complete history. Compare the returned metadata and object identities to the lab and previous `review-extras` exchanges, including the actual captured time and viewer. A successful selection alone does not establish correctness or prove every possible value.

## Add as replay when data is available

- Preserve the unmodified raw exchange and note; do not turn dry-run output into a recording. Add the real capture directory to `Scenarios()` in `internal/fidelity/scenarios.go`, choosing the appropriate milestone.
- Reconcile PR #10's state at the new response `Date` with `internal/fidelity/lab`: the existing read-only scenario needs no new chapter **if** the existing history still matches. If it has changed, obtain evidence of the missing causes and model them in a named chapter at their observed times, or document the gap; do not invent events or change a capture to fit.
- Follow `docs/fidelity.md`'s adding-a-scenario and normalisation procedure: generate the recording from the registered capture, replay it, inspect `fidelity diff` and fix or declare justified divergences with root causes. Normalisation and replay can affect generated recordings; run them only when authorised, not during this preparation. Confirm the GraphQL coverage report counts the new recording; selection coverage is not a value assertion.
- Promote only behaviours actually demonstrated by a passing replay from believed to known; document residual gaps.

## Gaps and done when

- [x] A real, successful, reviewed capture and replay cover the selected 20 fields, or unavailable fields and GraphQL errors are explicitly reported.
- [x] Compare both `fullDatabaseId` and `databaseId`, `publishedAt` and `createdAt`, and each editor/edit flag and comment state/subject type with the available history; investigate differences, not just HTTP success.
- [x] Document unobserved values: the final state of #10 cannot establish pending visibility, edits by a different actor, minimized or email-created content, merge queue membership, or a review author without push access. A single viewer and bounded pages do not establish permission or pagination behaviour. Do not create these states or accounts as part of this read-only card.
- [x] Record any drift, missing history, schema differences, rate-limit or permission failures, and fields that remain believed rather than known.

## Preparation status

The query validates against the pinned schema. The capture script dry-ran successfully against the local lab twin: one exchange, four reviews, line and file comments, no next pages, and zero invitation changes. No live capture was run; twin answers are not GitHub evidence.

## Outcome

The real capture ran on 2026-12-16 with Jack's approval: one GraphQL query as alpha, `captures/20261216T141422Z-pr-metadata`. It returned HTTP 200 with no `errors` and a non-null PR #10. Every `hasNextPage` was false, so this first page is the whole history GitHub shows alpha. It is registered as the `pr-metadata` scenario (milestone 4), with its recording generated and replayed. Nothing was edited to make it pass.

- **What matched.** 62 of 69 values match, all of them for what the lab tells. They cover the pull request's `createdAt` and `publishedAt` (both 04:08:40), its `createdViaEmail`, `includesCreatedEdit` and `isInMergeQueue` (false) and `editor` (null). They cover bravo's `COMMENTED` and `DISMISSED` reviews: the same `databaseId`s as `review-extras`, `fullDatabaseId` the same number as a string, `authorCanPushToRepository` true, not minimized, never edited. And they cover bravo's line comment, `SUBMITTED` and `LINE`. The flags for edits, email creation and minimization were false and null, as the lab predicts.
- **Drift.** GitHub now hides admin's two single-comment reviews and their file-level and multi-line comments (`review-extras` 038 and 052): `totalCount` is 2, not 4. This fits the flag GitHub put on `ghtwin-admin` on 2026-12-13 (docs/test-org.md, now noted there), and card 094 saw the same with admin's issue comments. The 7 values are declared under the existing `causeHiddenAccounts` (`declarations_116_pr_metadata.go`), and the lab is unchanged: no event explains the loss, and the twin doesn't model flagged accounts. Because of it, a review comment's `subjectType` `FILE` and admin's `authorCanPushToRepository` (owner) were not observed.
- **Coverage.** `MILESTONE=4 graphql-coverage` counts all 20 fields as recorded. 15 returned non-null data. `editor` (all three types) and `minimizedReason` (both) were only null.
- **Still believed.** An edit's `editor` and `includesCreatedEdit` (including an edit by someone else), a pending review's visibility and a pending comment's `state`, minimization, email creation, merge queue membership, and a review author without push access. One viewer and a single bounded page show nothing about permissions or pagination. docs/graphql-pull-requests.md says which are known.
- **No failures.** No rate-limit, permission or schema problem: the GraphQL budget used was 1.

Milestone 4's row: its values are now 69 compared, 62 matched and 7 nothing to fix.
