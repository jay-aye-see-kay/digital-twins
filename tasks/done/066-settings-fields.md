# 066: Organisation and repository settings fields

Depends on: 063

Needs test org: only for settings the recordings show at one value (every lab setting is still its default); a change to each is in `org-writes.sh` (card 073 confirms them).

## Goal

The organisation and repository fields the twin leaves out today, and lists in `X-Twin-Omitted-Fields`, are served from events or derived, so milestone 1's organisation and repository reads have no omitted field left that a lab recording shows.

## Context

- `internal/github/rest/omitted_gen.go` lists, per operation, the description's fields the twin doesn't serve. For `repos/get`: `allow_auto_merge`, `allow_forking`, `allow_update_branch`, `anonymous_access_enabled`, `code_of_conduct`, `custom_properties`, `delete_branch_on_merge`, `license`, `master_branch`, the merge commit title and message settings, `network_count`, `pull_request_creation_policy`, `security_and_analysis`, `size`, `subscribers_count`, `temp_clone_token`, `template_repository`, `use_squash_pr_title_as_default`, `web_commit_signoff_required`. The repository lists omit most of the same, plus `role_name`. `orgs/get` omits the organisation settings below.
- `internal/fidelity/declarations.go` declares `causeNested` for the nested repository's `size`, `license`, `allow_forking`, `web_commit_signoff_required` and `pull_request_creation_policy`.
- Recorded values: `reads`, `scopes`, `new-repos`, `forks`, `org-reads` and `org-users`. [REST organisation](../../docs/rest-organisation.md) says how each body is made: modelled, derived or a documented constant, never filler.
- Backlog folded in here (deleted): `rest-organisation-extras` (its organisation settings, owner-only values and repository settings; its bot user goes to card 081, its 2FA filter and `since` to card 065, its timestamps and headers to card 063) and `rest-merge-settings` (the merge settings group on `fullRepoObj`, under the declared difference `mergeSettingsBelowPush`).

## In scope

- **Repository settings** as fields of `repo_settings_changed` (`RepoSettingsChanged`): `allow_forking` (derived for a private repository from the organisation's `members_can_fork_private_repositories`), `web_commit_signoff_required` (and the organisation's), `pull_request_creation_policy`, `allow_auto_merge`, `delete_branch_on_merge`, `allow_update_branch`, `use_squash_pr_title_as_default` (null on `2026-03-10`, as recorded), and the four merge commit title and message settings, each with GitHub's default when no event sets it. Who sees them follows the recordings (push for the merge group).
- **Derived**: `network_count` (the fork network's size), `role_name` (the viewer's role on the repository in lists), `master_branch` where the version has it, `template_repository` (null: no event makes a template yet, guarded by the reviewed-events list), `anonymous_access_enabled`, `code_of_conduct`, `custom_properties` (`{}` with no properties: custom properties are later, [scopes](../../docs/milestones-scope.md#milestone-1-organisations-and-users)), `security_and_analysis` (the Free plan's values, owner and admin only, as recorded).
- **`size` and `license`**: from the bare repository's content where the twin has it ([git](../../docs/git.md)); a lab repository with no files is 0 and null. If GitHub's `size` can't be derived (it is storage, in KB), declare a nothing-to-fix cause for its value with the reason and keep its type compared.
- **`temp_clone_token`**: GitHub's per-viewer token for a private repository, `null` or `""` as recorded; deterministic from the seed where it's a value.
- **Organisation settings** on `org_setting_changed`: `has_organization_projects`, `has_repository_projects`, `members_allowed_repository_creation_type`, `members_can_create_public_repositories` and its siblings, `members_can_delete_repositories`, `readers_can_create_discussions`, `default_repository_branch`, the `*_enabled_for_new_repositories` family, and the owner-only `billing_email`, `disk_usage`, `collaborators` and `private_gists`.
- GraphQL's equivalents where milestone 1 lists them: `Repository.forkingAllowed`, `webCommitSignoffRequired`, `pullRequestCreationPolicy`, `autoMergeAllowed`, `deleteBranchOnMerge`, `allowUpdateBranch`, the merge commit title and message fields, `diskUsage`, `tempCloneToken`, `templateRepository`, `RepositoryConnection.totalDiskUsage`, `Organization.organizationBillingEmail`. Add them to the agreement suite, and narrow `mergeSettingsBelowPush`'s list to the fields it may hide.
- Remove `causeNested` and every omitted field this card serves; [REST organisation](../../docs/rest-organisation.md) and [GraphQL organisation](../../docs/graphql-organisation.md) list each field's source.

## Out of scope

- `subscribers_count` (card 069, with watching). Writes that change these settings (card 073). Rulesets and custom properties (later milestones).

## Done when

- [ ] `repos/get`, the repository lists and `orgs/get` omit no field that a milestone 1 recording shows, and `causeNested` is gone.
- [ ] The GraphQL fields above are in `fields.txt` and compared by the agreement suite.
- [ ] This card's share of milestone 1's divergences is fixed or declared, no new unexplained divergence appears, and `mise run verify` passes.

## Outcome

Done 2026-12-08, offline from `captures/` and the specs. It finishes the WIP commit's event layer (the settings on `org_setting_changed` and `repo_settings_changed`, `orgdomain.Settings`, `RepoSettings`, `Effective`) with the projection, both APIs, the agreement suite and replay.

- **Review of the WIP.** The event layer held up, with two fixes. The collaborators count was "outside collaborators" in the WIP. The recordings (2, then 3, in `org-users`) fit a different rule: the distinct users with a direct grant on one of the organisation's private repositories, members included. That is what `org_counts` counts now. Also, `Branch()` no longer exists on the payload: a new repository's default branch is now the event's own, or else the organisation's `default_repository_branch`, or else `main`. It is resolved in SQL in `applyRepoCreated`, and `prproj` reads it back for the initial commit.
- **Projection.**
  - `orgs.settings` and `repos.settings` are JSON columns written whole and changed by `changeJSON`. `base_permission` is a generated column.
  - New `repos.network_id` (for `network_count`) and `repos.size`. Size is derived by the pull request module's new `repo_size` system (`prproj/size.go`): the distinct file contents in KB, rounded up, recomputed over the fork network after an event that can add commits.
  - `projection.Spec.Sum` and `Paged.Sum` give a listing's sum beside its total (`totalDiskUsage`).
  - The reasoning is in [projection](../../docs/state.md) "Decisions".
- **REST.**
  - `orgs/get` serves every field of the description in its three tiers: everyone, member (with nulls for the owner-only values) and owner (`orgFull`, `memberSettings`, `ownerSettings`).
  - `repos/get` and the repository lists serve the settings, `size`, `license` (a null constant), `network_count`, `temp_clone_token`, `custom_properties` (`{}` for an organisation's repository) and `security_and_analysis`. The merge group goes to push viewers only, and `use_squash_pr_title_as_default` is on 2022-11-28 only.
  - `security_and_analysis` is shown to admins: on `repos/get` for a public repository only, in the lists for any (captured). It has a new overlay field, `secret_scanning_validity_checks`.
  - `temp_clone_token` is `""` for a public repository and `null` for anonymous. Otherwise it is 29 base32 characters hashed from the viewer and the repository ID. It is not time-based, so read traces stay pure. Nothing accepts it.
  - Each field's source is in the table in [REST organisation](../../docs/rest-organisation.md), "Settings".
  - What `X-Twin-Omitted-Fields` still lists in milestone 1's reads is only `subscribers_count` (card 069), plus fields no recording shows: `anonymous_access_enabled`, `code_of_conduct`, `master_branch`, `template_repository` on `repos/get`, and `role_name`, `delete_branch_on_merge`, `network_count` and `temp_clone_token` on the organisation's list. The card's `role_name`, `master_branch`, `anonymous_access_enabled` and `code_of_conduct` were left out on that rule.
- **GraphQL.**
  - The card's 13 `Repository` fields, `RepositoryConnection.totalDiskUsage` and `Organization.organizationBillingEmail` (owner only, else null) are in `fields.txt`.
  - `Organization.webCommitSignoffRequired` now reads the setting.
  - `repoModel` and `pullModel` take the viewer, for the clone token.
  - No `gqlgen.yml` change was needed.
- **Agreement.**
  - Every new field has a column, or a `restOnly` entry with a reason.
  - `mergeSettingsBelowPush` lists exactly the ten merge-group fields.
  - New `anonymousCloneToken`: REST's null for anonymous against the non-member stand-in.
  - The organisation's private repositories entity now compares `web_commit_signoff_required` and `disk_usage` with `totalDiskUsage`, with drops for non-members and non-owner members.
  - Selection, sampling and skips are unchanged (only columns and declared differences moved), so no mutants were run.
- **World and lab.** `acme` has `billing_email: billing@acme.test`, so the base world's seeds were regenerated. The lab's `createOrg` sets the recorded billing email.
- **Replay.**
  - `causeNested` is gone, since the nested repository fields are served.
  - New nothing-to-fix `causeStorageSize`: GitHub's `size` and `disk_usage` are storage on disk, so the value is declared and the type compared (`repoDeclarations`).
  - `temp_clone_token`'s value is `causeGitHubRandom`.
- **Tests.**
  - `orgdomain`: rejections, the organisation's settings for repositories, and `Effective`.
  - `orgproj`: defaults and `Change`.
  - REST `settings_test.go`: `TestOrgSettingsTiers`, `TestRepoSettingsFields`, `TestForkNetworkFields`.
  - GraphQL `settings_test.go`.
  - Updated shape tests.
- **Docs.** [REST organisation](../../docs/rest-organisation.md), [GraphQL organisation](../../docs/graphql-organisation.md), [projection](../../docs/state.md), [API agreement](../../docs/api-agreement.md) and [fidelity](../../docs/fidelity.md).
- **Believed, not captured.** Each would be confirmed by:
  - every GraphQL field here, including who sees it (no recording asks for any of them): the 13 `Repository` fields, `totalDiskUsage` and `organizationBillingEmail`, as an owner, a member, a reader and a non-member;
  - a changed value for each setting (every lab setting is still its default): card 073's `org-writes.sh`, then a read of `orgs/get` and `repos/get`;
  - `members_allowed_repository_creation_type` as `private` versus `all`: the creation flags set one at a time;
  - the collaborators rule (direct grants on private repositories, members included): a grant on a public repository, and an outside collaborator on a public one only;
  - `default_repository_branch` naming a new repository's branch: create one after changing it;
  - `security_and_analysis` following the organisation's current `*_for_new_repositories` settings rather than those at creation, and a user's repository having secret scanning on: change the settings and then read an old repository, and read a persona's own repository as its owner;
  - `network_count` in a deeper network (a fork of a fork) and after the source is deleted;
  - a fork's own settings starting at GitHub's defaults rather than its source's;
  - the squash and merge title and message pairs GitHub refuses (taken from GitHub's UI, enforced by the domain).
- **Fidelity, milestone 1:**
  - before (065): GraphQL 145 of 501 fields; values 156,838 compared, 141,943 matched, 13,026 not implemented, 1,383 fixable, 486 nothing to fix, 0 unexplained;
  - after: REST 35 of 139 implemented, recorded 93 (`2022-11-28`) and 84 (`2026-03-10`); GraphQL 160 of 501 fields, 0 of 19 mutations; values 156,766 compared, 142,716 matched, 12,071 not implemented, 1,383 fixable, 596 nothing to fix (`causeStorageSize`), 0 unexplained;
  - not MET;
  - recomputed after rebasing onto cards 067 and 072 (the numbers above are from before them): REST 43 of 139 implemented, recorded 93 and 84; GraphQL 182 of 501 fields, 1 of 19 mutations; values 156,632 compared, 145,316 matched, 10,217 not implemented, 396 fixable, 703 nothing to fix, 0 unexplained; not MET. Total over every scenario 76.3%, `new-repos` 83.8%.
- **Merged with card 072's writes.** A create writes `repos.settings` as `DefaultRepoSettings` and takes the default-branch rule, beside 072's features and the Free plan's `has_wiki`, in one `applyRepoCreated`. Its permission is `checkCanCreateIn`'s visibility-aware rule and a delete honours `members_can_delete_repositories`, both through the domain (`TestCreateFollowsOrgSettings`). The 201 is the read less `temp_clone_token` and `security_and_analysis`, which GitHub adds only on a later GET (captured: `new-repos` 002 and 015 against 003 and 016). `createRepository` passes the viewer to `repoModel`.
- **Checks.** `mise run verify` passes. `mise run fidelity` exits 0.
- **Review fixes.** A member who creates a private repository now has a direct admin grant (card 072's review fix), so it counts toward `collaborators`, by the rule above. `body[*].size` is declared for the repository lists only (`Declared.Request`), not every list. A user's private repository has secret scanning and push protection off (believed), as the `security_and_analysis` comment said; REST shows it nowhere.

For later cards:

- Card 069: `subscribers_count` is the last omitted field milestone 1 shows.
- Card 073: the settings' writes. The domain's validation (policy values, title and message pairs, an empty change) is there to reuse. Card 072's creates still answer 501 for the merge and branch settings sent off their defaults (`allow_*_merge`, `allow_auto_merge`, `delete_branch_on_merge`, `use_squash_pr_title_as_default`, the commit titles and messages): now that they are modelled, 073 can record them at creation (a `RepoCreated` settings field or a following `RepoSettingsChanged`) and drop them from `unmodelled`.
- `repoModel(r, viewer)` and `pullModel(p, viewer)` changed signature. A card adding GraphQL repository or pull request fields will meet it.
- The base world's seeds shifted (the billing email event), as did the size of every repository with content.
- `orgproj/schema.go` was split (`orgTables`, `reposTable`) to stay under `funlen`.
