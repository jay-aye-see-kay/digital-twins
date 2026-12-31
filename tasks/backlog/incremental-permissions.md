# Incremental permissions

The state's `permissions` system computes every row of `repo_permissions` (users x repositories), and writes only the ones that changed. Since card 428 it runs only after the types of write that can change one, so a star, a comment or a token costs nothing of it. One that can, such as a repository made or a member added, still costs O(rows): 20 ms with 50 users and 150 repositories.

Idea: compute only the affected rows. A collaborator or repository write touches one repository's rows; a membership or role change touches one user's rows across an organisation's repositories; a base permission or installation change touches an organisation's. `TestNobodyKeepsWhatWasTaken` compares with the whole computation, so it would find what is missed. Do this only when a world with thousands of users and repositories is told write by write.
