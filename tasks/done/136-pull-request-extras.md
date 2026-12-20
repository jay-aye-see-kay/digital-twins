# 136: Smaller pull request leftovers

Depends on: 128b

## Goal

Squash merges carry `Co-authored-by:` trailers; the diff's 300-file limit answers GitHub's documented error rather than a 501; REST's `rebaseable` is derived from a real test rebase (as `mergeable` is from a test merge); and whatever of the REST extras below can be done without a capture is done. Items that truly need a recording first stay in a backlog capture card, named.

## Context

Milestone 4 (pull requests, [scope](../../docs/milestones-scope.md#milestone-4-pull-requests)) serves every REST operation and mutation, but some pull request behaviour is still refused by name (`NOT_IMPLEMENTED` or a 501) because it was waiting on captures. The approach is now pragmatic ([contracts](../../docs/contracts.md), [evidence and readiness](../milestones.md#evidence-and-readiness)): implement from GitHub's pinned specs and docs, the model and existing captures; label unobserved rules **believed**; never serve a plausible default for state the twin does not model; register a contract; leave concrete capture tasks in `backlog/`. No live GitHub calls. Follow the pattern of cards 120 to 128 in `done/`.

From the backlog card `squash-co-authors` (folded in here):

GitHub's squash merge adds a `Co-authored-by:` trailer for each other author of the squashed commits (believed, from GitHub's docs on squash merging), so GraphQL's `Commit.authors` (card 041) lists them on the squash commit. The twin's `prdomain.PlanMerge` writes the squash body from the commits' messages only. Add the trailers (and check the order and dedup against a capture), then `Commit.authors` of a squash follows by itself.

Also unconfirmed for `Commit.authors` itself: whether GitHub dedups by email, whether a trailer outside the last paragraph counts, and a co-author's `date`. Card 045's gh comparison, or a capture of a commit with trailers, settles them.

From the backlog card `diff-file-limit` (folded in here):

Card 042 found GitHub serves a pull request's diff and patch whole at 66,598 lines of diff (17 files; `sandbox-a` #8) and 23,212 added lines in 27 files (#7), so the twin's 20,000-line 501 was removed. The 300-file limit ("Sorry, the diff exceeded the maximum number of files (300)", as gh users report) is still believed, not captured, and the twin still answers 501 from 300 files. Record it with a pull request of 299, 300 and 301 tiny files (a Git Data API tree), reading the diff, the patch and `/files`, and the status and body GitHub answers past it (406 is believed).

From the backlog card `rest-pull-request-extras` (folded in here):

Needs test org: for the items marked "record first".

Left by card 019 ([REST pull requests](../../docs/rest-pull-requests.md#deferred)), roughly by how often consumers ask:

- `rebaseable` on `GET /pulls/{n}` (card 031 served `mergeable_state` and the test merge's `merge_commit_sha`): no rule shows in the captures; record one first (a rebase that conflicts where a merge doesn't).
- `stack` on pull requests. (`issues/get`, `performed_via_github_app` and `minimized` were card 026; GitHub sends no `pin`.)
- Label `archived_at`: GitHub sends it, its description doesn't have it, so `fields.txt` can't list it; needs a description patch in `gen`.
- `sort=long-running` with open pull requests (record first): GitHub's docs say it keeps those open more than a month with activity in the last month; card 035's capture had none open and kept every closed one, so the twin keeps all. `cli/cli`'s open pull requests would show it.
- The deep-page cap beyond `issues/comments` (record first): whether `issues/{n}/comments`, `pulls/comments` and the other lists have it, whether a short list 422s past row 30000 too, and the rule for a `per_page` that doesn't divide 30000 (card 035 believes the page that starts before the cap answers).

## Done when

- [x] Served over both APIs where GitHub serves it, agreeing (agreement suite where REST and GraphQL overlap); refusals that remain are named; tests and contract registered; docs updated; `mise run verify` passes; fidelity 0 unexplained; milestone 4 row updated.

## Outcome

Squash trailers, the diff's file limit and `rebaseable` are served. `long-running` over open pull requests is now refused by name. The rest is named in [capture-pull-extras](../backlog/capture-pull-extras.md).

- **`rebaseable` and `canBeRebased`** come from a real test rebase, made in the tick with the test merge ([mergeability](../../docs/domain-pull-requests.md#mergeability)).
  - `gitmodel.Store.TestRebase` replays each commit onto the base by the three-way merge. It answers false if a commit conflicts, if the result isn't the merge's tree, or if the merge conflicts (believed).
  - The value is hidden with `mergeable` (null; captured), including during the push lag through `before_rebaseable`. It is null once merged.
  - It is false after a base move until the head moves (captured: merge-gate 049 to 076, cause unknown), and false a moment after a close (captured: pr-bumps 367 and 368).
  - `canBeRebased` is false where REST says null (believed).
  - A rebase merge that can't rebase is refused with REST 405 "This branch can't be rebased" or GraphQL `UNPROCESSABLE` (believed).
- **Squash merges** end the generated body with a `Co-authored-by:` trailer for each other commit author, once per email in commit order, after `---------` (believed). `viewerMergeBodyText`'s `NOT_IMPLEMENTED` for co-authored squashes is gone.
- **The diff and patch** of more than 300 files answer GitHub's 406 body as gh users report it (believed). 300 files are served.
- **`sort=long-running`** answers 501 while the list could include an open pull request. Closed ones are kept as captured.
- **Still refused or left out, waiting on a capture:** `stack` (in `X-Twin-Omitted-Fields`), and the deep-page cap beyond `issues/comments`. Label `archived_at` was already served through `overlay.txt`.
- **Fidelity:** 0 unexplained. The [unsupported request baseline](../../docs/fidelity.md#whole-requests-and-regressions) only shrank, by about 300 steps across 20 scenarios: those were single pull request GETs that had omitted `rebaseable`. No step was added. `body.rebaseable` joins five existing mergeable-window declarations. The offline total is 95.8% (was 95.7%), writes 98.1%.
- **Tests:**
  - `TestTestRebase`.
  - `TestPullRebaseable`.
  - `TestPullDiffPastThreeHundredFiles`.
  - `TestPullsLongRunning`.
  - `TestSquashCoAuthors`.
  - The workflow `TestConsumerChoosesMergeMethod`, registered as a contract.

The agreement suite gains one compared column on the pull request entity (`rebaseable` against `canBeRebased`). It is left out of REST list rows (pull-request-simple) like `mergeable`. Its selection, sampling and skipping are unchanged.
