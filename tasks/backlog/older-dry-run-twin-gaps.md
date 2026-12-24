# Older dry-run twin gaps

> What the older capture scripts' dry runs against the twin show it doesn't do, found when all 40 were run on 2026-12-25. Nothing was changed in the twin. A dry run is not evidence: each needs GitHub's answer first, or a decision.

Milestone 2's scripts have [their own note](m2-dry-run-twin-gaps.md). Run them again with `scripts/capture/dry-run.sh` ([how](../../docs/raw-captures.md#running)); a script's log has a `DRY RUN:` or `WARN` line for each.

**Stops a strict script** (an `expect` the twin answers 501; the dry run now goes on past it):

- `issues.sh` step 27, `GET /repos/{o}/{r}/issues?mentioned=<login>`: refused by name, because GitHub's two answers disagree ([issues](../../docs/domain-issues.md), "`mentioned`"). The script expects the 200 it recorded. Needs a decision: serve what the repository list was seen to answer (no issues), or keep refusing until a capture explains it.
- `media-types.sh` steps 5, 36 and 38, the patch of `sandbox-a` #7: refused, as its commit changes a binary file. Already in [REST media type extras](rest-media-type-extras.md).

**`git-push.sh`** has never run against GitHub, and could not be dry-run until its git transport followed `CAPTURE_TWIN`. Now it runs to its end: every clone, push and refusal answers as [git](../../docs/git.md#who-may-clone-what) says. Three reads after the pushes warn:

- `GET /repos/{o}/{r}/compare/main~1...main` is a 404: the twin resolves a comparison's ends as a branch, tag or SHA, not as a revision expression (`~1`, `^`). GitHub is believed to take them. Record it with the capture, then serve it or refuse it by name; a 404 for something GitHub may answer is the wrong kind of answer.
- `GET /repos/{o}/{r}/contents/link?ref=feature` (a symlink) is a 501 by name.
- `GET /repos/{o}/{r}/activity` is a 501.

**Not triaged**: the scripts that warn and go on (`git-graphql.sh` 48 warnings, `issues-rest.sh` 49, `issues-fields.sh` 37, `git-rest.sh` 21, `issues-graphql.sh` 7). Most are the script's own guesses at a status, which its recording has since settled, or fields refused by name. A pass that compares each warning with the script's recording would say which are the twin's.

**Keeping the dry runs from rotting**: all 40 take about 6 minutes on four cores, and `search.sh` 5 more (it waits out the search limit), so they don't fit `mise run verify`. One read-only script (`issues.sh`: `expect`, `Link` following, a 501) is about 12 s, most of it building the twin and the lab's seed.
