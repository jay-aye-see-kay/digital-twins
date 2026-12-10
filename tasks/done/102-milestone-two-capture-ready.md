# 102: Milestone 2's captures, ready to run

Depends on: 099, 101

Needs test org: no. This card makes card 050's remaining run one sitting on the personal machine, as card 087 did for milestone 1.

Shared files: `scripts/capture/issues-rest.sh`, `issues-graphql.sh` and any new script, `scripts/capture/lib.sh` and `dry-run.sh`, `internal/fidelity/coverage.go` and `cmd/fidelity`, `docs/test-org.md` (the runbook). Card 100 runs beside this one and touches the twin's GraphQL timeline, not the scripts.

## Goal

Everything card 050 still has to record for milestone 2 has a script step, every script has been dry-run against the twin so the real run won't stop half-way, and the runbook says how to run them.

## Context

- Card 050's [progress](../../docs/raw-captures.md#card-050-progress): what is not recorded yet and the next batch. At planning (card 088) the milestone's only operation without a call in both versions is `issues/list-dependencies-blocking` in `2026-03-10` (`mise run fidelity`: recorded 65 in `2022-11-28`, 64 in `2026-03-10`).
- The cards' `Needs test org:` lines name the confirming captures: the permitted cases of `closeIssue` as a duplicate, `unmarkIssueAsDuplicate`, `reopenIssue`, `minimizeComment`, `unminimizeComment` and `createIssueType` (cards 090, 092, 094); a non-member's visible issue and comment; the read-only member, outside collaborator and App viewers (card 046's personas); the timeline events other actors cause and `since` on events (card 099); field-by-field GraphQL reads per type (cards 100, 101); subscriptions (card 101).
- Card 087 built the tools: `go run ./cmd/fidelity coverage` (with `MILESTONE=2`), `scripts/capture/dry-run.sh`, `restore-org.sh`, and the runbook in [test org](../../docs/test-org.md#runbook-milestone-1s-captures). The twin implements every milestone 2 operation by now (card 100's timeline aside, which a dry run doesn't need), so a dry run exercises every step.
- GitHub's secondary rate limit on content creation stopped card 051's captures after about 330 writes in 13 minutes ([card 051 progress](../../docs/raw-captures.md#card-051-progress)). The issue scripts write a lot.

## In scope

- `fidelity coverage` for milestone 2: every in-scope operation missing a recorded call in either version, `planned` by the dry run's captures; 0 missing after this card.
- Fix `issues-graphql.sh` as card 050's notes ask (the duplicate and minimize steps use bravo's issue and comment; `createIssueType` with a token that has the scope), add the missing `2026-03-10` step for `list-dependencies-blocking` as `admin`, a field-by-field GraphQL read per milestone 2 type, the timeline events other actors cause, subscriptions, and the steps the personas would take (left out, with the reason, while they can't be made: [new-personas](../backlog/new-personas.md)).
- Budget the writes against the secondary limit: count each script's content-creating writes and space them (or split the sitting) so none is refused; say so in the runbook.
- Dry-run every milestone 2 script against the twin; fix the script (not the twin) where a step is wrong, and file a card or backlog note where the twin is wrong.
- A runbook section in `docs/test-org.md`: order, tokens and scopes, restoring the org, and what to run after (`mise run gen`, `mise run fidelity`, card 103).

## Out of scope

- Running anything against GitHub.

## Done when

- [x] `MILESTONE=2 go run ./cmd/fidelity coverage` with the dry run's captures lists nothing missing.
- [x] Every milestone 2 capture script dry-runs green against the twin.
- [x] The runbook is in `docs/test-org.md`, and `mise run verify` passes.

## Outcome

Done 2026-12-10. Nothing was run against GitHub: every run was a dry run against a local twin (`dry-run.sh`, which sets `CAPTURE_TWIN` to a loopback address that `lib.sh` insists on).

- **Coverage.** `MILESTONE=2 go run ./cmd/fidelity coverage`: before, 65 REST operations in scope, 1 not recorded in both versions, `issues/list-dependencies-blocking` in `2026-03-10`, MISSING. After, with the dry run's captures: 0 missing, that operation `planned` (the same step is now asked as admin, bravo and charlie in both versions, not only anonymously, whose 60-an-hour budget ran out in card 050's second pass).
- **Scripts changed.** `issues-rest.sh`: the blocking steps above; the events other actors cause (a rename by the owner and bravo, mentions, cross-references from issues, comments and a body edit, a commit that refers to an issue); `since` on the events and timeline lists; an anonymous caller's lists of events; alpha (a member with read, if she is a plain member when it starts) as a creator, editor and refused editor, and a reader; the reader App's reads and refused writes. `issues-graphql.sh`: the duplicate, reopen and minimize steps on bravo's second issue and comment (so their permitted cases are recorded), a check that admin's token has `admin:org` before `createIssueType`, alpha and the reader App. New `issues-fields.sh`: the field-by-field read (a fixture issue with an event of every kind but `UserBlockedEvent`, then 78 types, 257 reads), its queries made by the new `go run ./cmd/scope queries 2` (`internal/scope/queries.go`; a test checks every document validates against GitHub's schema, that no type is left unreached and that no field is skipped). `link` in `issues-rest.sh` followed a Link header with the dry run's redacted host and never worked in a dry run (the twin's `<client ip>`): it now reads the path whatever the host.
- **Write budget** ([runbook](../../docs/test-org.md#budgeting-the-writes)). Counted from the dry run (every non-GET and every mutation): `issues-rest.sh` 173 a pass (two API versions, `PASS=a` and `PASS=b`), `issues-graphql.sh` 140, `issues-fields.sh` 78; 564 in all. Every write waits `WRITE_GAP` (6 s default, so at most 10 a minute, against card 051's 25 a minute that was refused and the documented 80), each script prints its count, and no sitting makes more than about 180 writes: four sittings an hour or more apart (REST `a`, REST `b`, GraphQL, fields), about four hours with the waits. Anonymous requests (60 an hour for the machine) are 36 a pass, so the two passes are separate sittings.
- **Left out, with the reason.** The read-only member, the outside collaborator and the writer App (card 046: no new accounts, and GitHub won't let the writer App be installed); alpha (a plain member, once milestone 1's runbook has run) stands in for the read-only member, and nothing stands in for the others. `UserBlockedEvent` (the org would have to block someone: a change to milestone 1's org). Issue transfer over REST (no operation) and an App as author, assignee or reactor (the writer App). No clean non-member whose issues others can see exists (charlie is flagged), so a non-member's visible issue and comment stay unrecorded.
- **The dry run.** Every script ok (`restore-org.sh`, `issues-rest.sh`, `issues-graphql.sh`, `issues-fields.sh`, in the runbook's order, on one twin). What it showed the twin can't do is [a backlog note](../backlog/m2-dry-run-twin-gaps.md): the gated fields of card 101 and three more the field reads reach (`Issue.bodyText` and `bodyHTML` of a body with a reference and a mention, `Issue.timeline`, `Organization.issueTypes` for a non-member), the git and pull request writes of the `connected`, `disconnected` and `referenced` steps (milestones 3 and 4), and the answers GitHub hasn't been asked for. The twin was not changed. `issues-rest.sh` fixes: `PUT /issues/comments/{id}/pin` answers 200 on GitHub (card 050), the wants now say so.
- **Not covered by a dry run:** the real run's rate limits and GitHub's answers; the `connected`, `disconnected` and `referenced` steps (501 in the twin: they run only on GitHub) and the reader App's steps against 1Password. The first sitting should be watched for warnings.
- **After the sittings** (card 050's remaining run, then card 103): add each capture to `Scenarios()` with a lab chapter, `mise run gen`, `mise run fidelity`, `MILESTONE=2 go run ./cmd/fidelity coverage`. `mise run mutants` was not run (the agreement suite is untouched).
