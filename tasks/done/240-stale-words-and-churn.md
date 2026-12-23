# 240: Stale words and churn

Depends on: none

## Goal

Comments and docs say what the code does now, and the files nearly every card touches are known: which are lists meant to grow, and which are two things kept in step by hand.

## Context

A tech-health pass, between cards. Docs are read before every card, so a stale line costs each reader; a list that every card appends to costs a conflict whenever two are in flight. Cards 159 to 163 did this last, and what they left is in the backlog ([generated registries](../backlog/generated-registries.md), [recording version](../backlog/drop-recording-version.md), [story seeds](../backlog/story-seed-deltas.md)).

## In scope

- Stale comments, docs and backlog ideas, fixed where the code settles which is right.
- The files most often changed in the last 150 commits, each called legitimate or accidental, and the small mechanical fixes.

## Out of scope

Behaviour. The pull request domain's packages and the rulesets docs, which other work is changing. Test speed, recordings, and what the agreement suite selects.

## Outcome

**Stale words fixed**

- `AGENTS.md`'s index and [packages](../../docs/packages.md) no longer call the registries a design; [milestones](../milestones.md) has milestone 8 as implemented for containers and npm, believed, with the cards that are left.
- [server](../../docs/server.md)'s gh table: `gh repo view` works since card 111, and what `gh pr list --author` and `gh search prs` lack is gh's advanced search, as `gh_test.go` has it.
- [domain](../../docs/domain.md): an empty repository's reads are served. [event log](../../docs/event-log.md) and [REST pull requests](../../docs/rest-pull-requests.md) named `botWrites` and `PullIssueComments`, which are gone.
- `routes_gen.go`'s comment named `operations.txt`, as card 159 left it: the generator now names the operations table.
- Ten comments that named a function, test or event under an old name (`twinOnlyHeaders`, `gqlType`, `canaryOneIn`, `labelRepoRefusals`, `viewerCanChangeUserPins`, `addPermissions`, `issueTypeBodyOps`, `accountURLs`, `InvitationLimitSet`, and `TestNoAutoMergeCause`, which card 222 removed).
- Backlog: `teams-domain` (done by milestone 4 and card 178), `repository-contents-api` (cards 108, 109 and 111) and `agreement-mutation-check` (folded into card 057) are removed. Counts that had gone stale are taken out of `drop-recording-version`, `story-seed-deltas` and `package-registries`.

Found with three throwaway scripts: links and anchors in the docs and backlog (none broken), file names in docs and comments that aren't in the tree, and identifiers in comments that are nowhere in the code.

**Churn**, by how many of the 150 commits before this card changed a file, generated code left out:

| File | Commits | Kind | Done or proposed |
| --- | --- | --- | --- |
| `cmd/contracts/main.go` | 64 | A list meant to grow, but as Go at the ends of functions, so it conflicts | Backlog: [a union-merged table](../ready/243-contract-registry-table.md) |
| `tasks/milestones.md` | 54 | Accidental, mostly before card 163's rule. Since then nine commits, several only to point a link at a card that moved from `ready/` to `done/` | Left for Jack: name next cards by number without a link, or accept it |
| The domain and API docs (`rest-pull-requests`, `graphql-pull-requests`, `domain-pull-requests`, ...) | 20 to 36 each | Legitimate: a card updates one domain doc | Nothing |
| `internal/fidelity/writes.go` | 18 | Was accidental; card 159 moved the write effects to the operations table. Three commits since | Nothing |
| `internal/github/graphql/fields.txt`, `rest/fields.txt`, `optable/*.txt`, `gqlgen.yml` | 9 to 18 | Legitimate lists, union-merged but for `gqlgen.yml` | Nothing |
| `internal/github/rest/constants.go`, `internal/webhook/silent.go`, the bump rules, `agreement/bump_test.go` | 10 to 17 each | Legitimate decisions, one per event type, but in five files found one failing test at a time | Backlog: [one row per event type](../backlog/event-type-table.md) |
| `internal/github/rest/apps_auth.go` | 16 | Accidental: `jwtOp` listed the operations that take only an App's JWT, which the operations table's `jwt` already says, and a load check kept the two in step | **Fixed**: the table is the one list |
| `internal/github/graphql/mutation.go` (`mutationWrites`) | 15 | Legitimate: a mutation's row, as REST's is in the table | Nothing; it could join the table's `Mutation.` rows one day |
| `internal/github/agreement/coverage_test.go`, `shards.go` | 13, 8 | Was accidental; card 161 split them by domain. One commit since | Nothing |
| `internal/webhook/webhooktest/omitted.txt`, `events.txt` | 11, 8 | Legitimate lists, union-merged | Nothing |
| `internal/scope/*.rules` and `docs/scope/*.txt` | 6 to 8 | Legitimate: a rule and the list generated from it | Nothing |
| `internal/world/stories/*.jsonl` | 15 commits rewrote them, 6 for the base world | Accidental: each story repeats the base world | Backlog, as before: [story seeds as deltas](../backlog/story-seed-deltas.md) |
| `internal/fidelity/declarations.go`, `RecordingVersion` | 0 | The backlog's two suspects aren't hot while no captures come in | Noted in both ideas |

**The one code change.** `rest.jwtOp` and thirteen operation constants are gone: `Handler.authenticate` reads `Permissions.JWT` from the operation's row, and `checkCredentials` keeps only its check that such a row has no scopes. `TestEveryWritePassesTheWriteGate` finds the JWT-only writes the same way, so a new one needs no line there. No behaviour changes: the two lists were the same twelve operations, which the removed check enforced. Covered by the REST package's App tests and the write gate test.

**Left for a human**

- `tasks/milestones.md`'s "Order now (Jack, 2026-12-23)" is mostly done (194 to 197, auto-merge, milestone 8's containers and npm): Jack's to rewrite.
- `backlog/first-fidelity-scenarios` and `scenario-recording-tool` predate the capture scripts and may be superseded by them; `milestone-six-check` says "card it then", and 166 to 179 are done.
- `ReposListForks`' 501 for `sort=stargazers` says "the twin has no stars or watchers to order by", which is untrue since card 069. It is an answer's text, so it is left with [order by stars](../backlog/order-by-stars.md).
- Comments not fixed, as the right name wasn't certain: `causeSearchHidden` (`graphql/resolver_search.go`), `AccountDetails` (`orgproj/read_plan.go`), `TestUserRepos` (`orgproj/read_repos_test.go`), `OrgsListTeams` (`orgproj/read_team.go`), `invitationLive` (`orgproj/schema_invitation.go`), `legacyNode` (`orgproj/read.go`); and five more of the kind in `prdomain` and `prproj`, which were off limits.
- [docs/test-org-setup.md](../../docs/test-org-setup.md) names `tasks/backlog/github-test-org.md`, which doesn't exist: it is a handover prompt from before the lab was made, and may be due for removal.

The agreement suite selects, samples and skips what it did.

`mise run verify` passes; the replay reads `total  95.8%  (5258 steps, 562749 values, 23404 diverged, 0 unexplained)`.
