# Older dry-run twin gaps

> What is left of the older capture scripts' dry-run warnings after each was compared with its script's raw capture, grouped by cause, most valuable first. A dry run is not evidence: each needs GitHub's answer first, or a decision.

Milestone 2's scripts have [their own note](m2-dry-run-twin-gaps.md). Run them again with `scripts/capture/dry-run.sh` ([how](../../docs/raw-captures.md#running)); a script's log has a `DRY RUN:` or `WARN` line for each. Warnings now: `git-graphql.sh` 36, `issues-fields.sh` 36, `issues-rest.sh` 10, `git-rest.sh` 4, `git-push.sh` 3, `issues-graphql.sh` 1.

**How they were triaged.** `git-rest`, `issues-rest` and `issues-graphql` have raw captures, so each warned step was set beside GitHub's answer to the same request (by step number for `git-rest`, by aligning the requests for the other two, whose scripts grew since). Where both existed the twin answered as GitHub did at every warned step but the declared ones (`mentioned`, `viewerSubscribed`, the renamed branch's redirect): no undeclared defect was found. The warnings were the scripts' stale guesses, now corrected. `git-graphql`, `issues-fields` and `git-push` have never run against GitHub, so theirs can only be sorted, not judged.

**A capture that would fail as written** (decide before the sitting):

- `issues-fields.sh`'s four `updateSubscription` steps answer `INSUFFICIENT_SCOPES`: the mutation needs `notifications`, which GitHub was seen to demand ([raw captures](../../docs/raw-captures.md), "a `repo` token refused"), and [the runbook](../../docs/test-org.md#runbook-milestone-2s-captures) says no more scopes are needed. With the runbook's tokens GitHub would refuse them too, and the fixture issue gets no subscription events. Either the tokens of bravo, admin and charlie gain `notifications`, or the steps go.

**Answers without an error that may be wrong** (believed; nothing in the repo says what GitHub does):

- `Repository.object(oid: "not-an-oid")` is `null` with no error (`git-graphql` 040). The script guesses GitHub refuses a value that isn't a `GitObjectID`. The twin takes any string for a custom scalar (`validate_values.go`, believed).
- `updateRefs` naming a branch that isn't there, with no `beforeOid`, makes it (`git-graphql` 097). The script guesses an error. The twin's rule is in `mutation_ref.go`, believed from the input's shape.
- Other REST reads given a revision expression (`commits/main~1`, `commits?sha=main~1`, `contents?ref=main~1`) were not looked at. A comparison of one is now a 501 by name ([history](../../docs/domain-git.md#history)); those probably answer as a name that names nothing.

**Refused by name, for the capture to settle** (a 501 or `NOT_IMPLEMENTED`, as decided):

- `git-graphql.sh`, 34 reads and writes: `Commit.messageBodyHTML`, `messageHeadlineHTML`, `tarballUrl`, `zipballUrl`, `viewerCanSubscribe` and `viewerSubscription` (in every commit read, which is most of them); `GitActor.avatarUrl` of an email that is no account's; `TreeEntry.language` and `isGenerated`; `commitUrl` and `commitResourcePath` of a blob, tree or tag; `Ref.target` of an annotated tag; `Repository.object(expression:)` with `~` or `^`; `Repository.refs` with `query` or by tag commit date; `Comparison.id`; `BlameRange.age`; `mergeBranch` with an `authorEmail` (so step 107, the same merge again, merges where the script expects "nothing to merge"). The refusals of bad writes (a ref that exists, a stale head, a missing head, no fast-forward) are by name too, and the script expects an error there, so they don't warn.
- `issues-fields.sh`, 32: the gated fields in [milestone 2's note](m2-dry-run-twin-gaps.md).
- `issues-rest.sh`, 8: an anonymous caller's two lists of events, and the reader App's `GET /orgs/{org}/issue-types` and `GET /orgs/{org}/issues`, each pass. None is captured: the script gained them after its run.
- `issues-rest.sh`, 2, and `issues.sh` step 27: `GET /repos/{o}/{r}/issues?mentioned=<login>`, refused because GitHub's two answers disagree ([issues](../../docs/domain-issues.md), "`mentioned`"; `issues-rest` 309 was `[]`). Needs a decision: serve what the repository list was seen to answer (no issues), or keep refusing until a capture explains it.
- `issues-graphql.sh`, 1: `Repository.issues(filterBy: {viewerSubscribed})` (captured at 134 as empty, which contradicts the subscriptions the twin models).
- `git-rest.sh`, 2: deleting a file that is already gone, with a SHA. New, since the script's delete now works: its capture never deleted the file (below).
- `git-push.sh`, 3: `compare/main~1...main` (a revision expression), `contents/link?ref=feature` (a symlink's body) and `GET /repos/{o}/{r}/activity`.
- `media-types.sh` steps 5, 36 and 38, the patch of `sandbox-a` #7: its commit changes a binary file. Already in [REST media type extras](rest-media-type-extras.md).

**The lab's world, not the twin** (expected in a dry run):

- `git-rest.sh`, 2: `GET /search/commits` as admin is a 422 "User flagged as spammy.", as GitHub answered the flagged admin (`git-rest` 326). An account that isn't flagged gets the 200 the script expects.
- Steps that don't warn but differ from the captures (9 in `issues-rest`, 5 in `issues-graphql`): what GitHub hid or refused around the flagged accounts (charlie's issue a 404 to admin, comments and closes that "could not resolve to a node"). The twin models no flag there; the replay declares what GitHub hid ([issues](../../docs/domain-issues.md), [declared divergences](../../docs/fidelity.md)), though these steps were not checked against the declarations one by one.

**Worth a recapture** (the scripts were wrong, so their captures hold less than they say):

- `git-rest`: no contents delete that worked (292 and 619 sent an empty SHA and got a 409; 293 then read the file still there).
- `issues-rest`: the issue "Auto label, bad assignee" was refused whole (015), so its later steps read and wrote issue 0 (a 404 each: closing as not planned, reopening with a reason, its timeline, an auto-created label). The script now makes it without the assignee.
- `git-graphql.sh` could not have run: its commit selection asked `GitSignature` for `keyId` and one query selected `object` twice, both validation errors. Fixed from the schema; still never run.

**Keeping the dry runs from rotting**: all 40 take about 6 minutes on four cores, and `search.sh` 5 more (it waits out the search limit), so they don't fit `mise run verify`. One read-only script (`issues.sh`: `expect`, `Link` following, a 501) is about 12 s, most of it building the twin and the lab's seed.
