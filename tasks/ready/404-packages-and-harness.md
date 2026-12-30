# 404: Packages, faults and settings

Depends on: 396

Branch: `one-state`. [How to work on it](../../docs/one-state.md#working-on-a-card).

## Goal

Packages, and the harness's fault rules, consistency settings and webhook attempts, are checked on the one state.

## Context

The pattern is [396](../done/396-github-thin-path.md)'s, and [395's list](../done/395-red-tests.md) has the area's red tests. `pkgdomain`, `faultdomain`, `consistdomain`, `hookdomain`.

## In scope

- Every check, follow-up and deadline of the area over SQL, with the same refusals in the same order, folded with its change.
- What it kept in the Go maps, deleted, with the callbacks between domains (`On…`, `Know…`) that it no longer needs.
- A handler that works out again what the check decides may ask the check's own function instead, where that is less code.

- `container` `TestManifestsRefused` is yours, whatever [395's list](../done/395-red-tests.md) says: since 407 a refused manifest leaves no blob, and only the check is missing.

## Out of scope

- Another area's writes: where a check needs one's facts, read its rows.

## Done when

- [x] The area's tests are green, over REST and GraphQL.
- [x] None of its state is left in Go maps.

## Outcome

**In short.** All 16 types of write of packages, and those of fault rules, consistency settings and webhook attempts, are checked on the rows. The area's 32 red tests are green, and no expected answer changed.

### The shape

- **[`pkgproj/check.go`](../../internal/projection/pkgproj/check.go)** has what every check asks. `find` is the package that a write names, with its owner, its link and the actor's role; `target.require` refuses who has less than a role, an App's bot and a job by their grants; `publishable` adds the rule for a new package. Each type's check stands beside its change in `apply_*.go`.
- **A person's role is `package_roles`'**, for a check as for a request. `creatorOf`, what an account's rule for new packages reads, is one function for the check, `Authorise` and the settings' checks.
- **Pure rules stay in `pkgdomain`**: `ContainerManifestPushed.Read` and `Fits`, `NPMVersionPublished.Valid` and `Read`. `Declined` is the refusal of an open question.
- **The harness's writes need no rows**: `faultdomain.Check`, `consistdomain.Check` and `hookdomain.Check` are functions that their modules ask.

### What went

- `pkgdomain.Domain` with its maps, and the `Domain` of the other three. `hookdomain` no longer remembers which deliveries had their attempt, as the outbox's rows say it.
- What only packages asked of the old organisation domain: `GrantedTo`, `TeamIDsOf`, `IsOrg`, `OwnsAccount`.
- `domainstest.Old` has no packages, and `pkgproj`'s changes no error handling of their own (`tx.Exec`).

### How we know

- **Beside main.** One random stream of writes sent to main's binary and to this one, by people, an App and jobs, over `/_twin/events` and REST, with members, teams, repositories and the App's permissions changing meanwhile. Compared: answers, numbers, the clock, and what seven people read over REST and both registries. 212 runs of 250 writes and 98 of 600, 26,227 taken and 79,797 refused: **none differed**.
- **Left out of the runs, as they differ**: a small blob without its bytes, which [407](../done/407-all-state-as-rows.md) refuses in other words; and a link to a repository whose name has no slash, refused in other words until 398 is in, which drops that rule of `InRepo`. No API sends either. And a `repo_created` told to `/_twin/events` steps a step clock by one write, where main steps until the repository is set up. Over the API both do. `/_twin/events` goes with [413](413-no-more-events.md).
- **Speed**, main and then now, in ms, on a machine with a load of 17: a version of one npm package 0.5 and 0.6, an image 1.2 and 1.2, a version deleted and restored 0.95 and 1.0, a new package beside up to 200 6.3 and 6.3, a grant beside 202 9.3 and 10.4.

### Tests changed

- "Twice" left `TestWhatAnAttemptMayBe`: nobody can post an attempt, and the outbox refuses a second one by its state (`fault_test.go` in `internal/engine/outbox`).
- `TestNoProjectCause` looks at every module's writes, not at a list of its own.

### Least sure of

- **A second attempt's refusal has other words** than `hookdomain`'s had. Only a seed file could show it.
- **Which deleted package of a name is the last** goes by its time and then its ID, as `Authorise` had it.

### For the later cards

- **398, 399 and 402**: once all are in with this, nothing asks `orgdomain.Domain` but `domainstest.Old` and `SetSetupDelay`'s own field. Whoever merges last can delete all three, with `JobRepo` and `OrgGrant`.
- **408**: every write of an organisation or a package works out each user's role on each package again, on main too: 9 ms with 200 packages. Added to its list.
- **[docs/faults.md](../../docs/faults.md#rules-are-events)** still explains rules as events of a log, for the card that takes `/_twin` away.
