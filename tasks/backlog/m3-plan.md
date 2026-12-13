# Milestone 3 plan (proposed cards)

> A proposed split of milestone 3 (the git database) into cards, drafted on 2026-12-14 while every ready card was blocked on captures or the admin flag. Only Jack adds cards to `ready/`, so these wait here with their proposed numbers.

Written from `docs/milestones-scope.md#milestone-3-the-git-database`, `docs/scope/`, `git-rest` (668 steps, both versions) and `mise run fidelity`'s milestone 3 block on 2026-12-14:

    REST operations   35 in scope: 0 implemented, recorded 33 in 2022-11-28, 32 in 2026-03-10
    GraphQL           192 fields in scope, 33 implemented; 6 mutations, 0 implemented
    values            26302 compared: 10772 matched, 0 not implemented, 15528 fixable, 2 nothing to fix, 0 unexplained

Milestone 1 (cards 063 to 084) and milestone 2 (088's plan, cards 089 to 103) are the model for the split.

| Proposed | Card | Depends on | Needs the test org |
| --- | --- | --- | --- |
| 106 | [Git objects as git stores them](m3-git-objects.md): `gitmodel` holds blobs, moded trees, exact commits and tags; `docs/domain-git.md` | none | no |
| 107 | [Refs](m3-git-refs.md): `refs/*` beyond branches, the five ref operations, GraphQL `Ref` and its mutations | 106 | GraphQL only |
| 108 | [Blobs, trees, commits and tags](m3-git-data-objects.md) over the Git Data API | 106, 107 | GraphQL only |
| 109 | [Commits](m3-commits-api.md): list, get, compare, branches where head; `history`, `Comparison` | 106 | GraphQL only |
| 110 | [Branches](m3-branches.md): list, get, rename, merge, merge upstream; `mergeBranch` | 107, 109 | `merge-upstream`, GraphQL |
| 111 | [Contents](m3-contents-api.md): files, directories, readme, archives; `createCommitOnBranch` | 106, 107 | happy-path delete, GraphQL |
| 112 | [Tags, contributors, hash algorithm, forks, templates, commit search](m3-repository-git-extras.md) | 107, 109, 111 | most of it |
| 113 | [The rest of the GraphQL](m3-git-graphql-rest.md): blame, submodules, signatures | 108, 109 | yes |
| 114 | [Pushes over smart HTTP](m3-git-push.md) (the second half of [git push groundwork](git-push-groundwork.md)) | 106, 107 | yes, for GitHub's answers |
| 115 | [Check milestone 3](m3-milestone-check.md): `causeM3` removed, MET | all | for recaptures |

106 changes `gitmodel`, the domain and the projection under every pull request scenario, so it runs alone. After it, 107, 109 and 111 can run side by side, and so can 108 and 110 once 107 is in. 111 fixes the most values across scenarios (the contents API write is in eleven of them).

Card 051 part 2 (`git-graphql.sh`, `git-push.sh`, merge-upstream, templates, forks in 2026-03-10, the happy-path delete-file) can be captured at any point. Each card above says which of its parts waits for it.
