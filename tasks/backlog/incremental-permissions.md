# Incremental permissions

The projection's `permissions` system computes every row of `repo_permissions` each tick (users x repositories), and writes only the ones that changed. That is fine for the curated world (a few hundred rows) but not for a seeded random generator producing thousands of users and repositories, where each event would cost O(rows).

Idea: compute only the affected rows. A collaborator or repository event touches one repository's rows; a membership or role change touches one user's rows across an organisation's repositories; a base permission or installation change touches an organisation's. Keep the brute-force version as the oracle, and test that both give identical dumps after every event of a story (the same test shape as `TestIncrementalAndRebuildAgree`). Do this only when the volume generator needs it.
