# 105: Card the git database milestone

Depends on: 047, 053, and card 051's part 1 recordings (`git-rest`)

## Goal

Milestone 3 (the git database at 100%) is split into numbered cards from 106 on.

## Outcome

Drafted on 2026-12-14 while every ready card was blocked on captures or the admin flag, and promoted by Jack the same day: cards 106 to 115 are in `ready/` (106 went straight to `done/`, built before promotion).

Written from `docs/milestones-scope.md#milestone-3-the-git-database`, `docs/scope/`, `git-rest` (668 steps, both versions) and `mise run fidelity`'s milestone 3 block on 2026-12-14:

    REST operations   35 in scope: 0 implemented, recorded 33 in 2022-11-28, 32 in 2026-03-10
    GraphQL           192 fields in scope, 33 implemented; 6 mutations, 0 implemented
    values            26302 compared: 10772 matched, 0 not implemented, 15528 fixable, 2 nothing to fix, 0 unexplained

Milestone 1 (cards 063 to 084) and milestone 2 (088's plan, cards 089 to 103) are the model for the split.

| Proposed | Card | Depends on | Needs the test org |
| --- | --- | --- | --- |
| 106 | [Git objects as git stores them](106-git-objects-model.md): `gitmodel` holds blobs, moded trees, exact commits and tags; `docs/domain-git.md` | none | no |
| 107 | [Refs](../ready/107-git-refs-api.md): `refs/*` beyond branches, the five ref operations, GraphQL `Ref` and its mutations | 106 | GraphQL only |
| 108 | [Blobs, trees, commits and tags](../ready/108-git-data-objects.md) over the Git Data API | 106, 107 | GraphQL only |
| 109 | [Commits](../ready/109-repository-commits-api.md): list, get, compare, branches where head; `history`, `Comparison` | 106 | GraphQL only |
| 110 | [Branches](../ready/110-branch-operations-api.md): list, get, rename, merge, merge upstream; `mergeBranch` | 107, 109 | `merge-upstream`, GraphQL |
| 111 | [Contents](../ready/111-contents-api-files.md): files, directories, readme, archives; `createCommitOnBranch` | 106, 107 | happy-path delete, GraphQL |
| 112 | [Tags, contributors, hash algorithm, forks, templates, commit search](../ready/112-repository-git-extras.md) | 107, 109, 111 | most of it |
| 113 | [The rest of the GraphQL](../ready/113-git-graphql-rest.md): blame, submodules, signatures | 108, 109 | yes |
| 114 | [Pushes over smart HTTP](../ready/114-git-push-http.md) (the second half of [git push groundwork](../backlog/git-push-groundwork.md)) | 106, 107 | yes, for GitHub's answers |
| 115 | [Check milestone 3](../ready/115-milestone-three-check.md): `causeM3` removed, MET | all | for recaptures |

106 changes `gitmodel`, the domain and the projection under every pull request scenario, so it runs alone. After it, 107, 109 and 111 can run side by side, and so can 108 and 110 once 107 is in. 111 fixes the most values across scenarios (the contents API write is in eleven of them).

Card 051 part 2 (`git-graphql.sh`, `git-push.sh`, merge-upstream, templates, forks in 2026-03-10, the happy-path delete-file) can be captured at any point. Each card above says which of its parts waits for it.
