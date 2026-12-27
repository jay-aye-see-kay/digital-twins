# Capture Actions' configuration

Nothing in [Actions configuration](../../docs/actions-config.md) is captured. A repository and the organisation in the test org, with alpha's `repo` and the admin's `admin:org`, settle its open questions. Each step is small and cleans up after itself.

## Variables (card 379)

1. As alpha on a public and a private repository: create `region`, read it as `REGION` and `Region`, list; create it again (the 409's body); `PATCH` it with the same value, then another, reading `updated_at` each time (V3); delete it twice (the second's status).
2. Names: `1ST`, `WITH SPACE`, an empty one, `GITHUB_X`, `github_x` (V5). Values: an empty one (V2), one of 48 KB and one byte more (V1).
3. As a reader, as a member without `admin:org` on the organisation's, as nobody, and as the reader App: each list and one write (V8). An installation's `permissions` with "Variables" granted, as `GET /app/installations` has them (V6).
4. The organisation's: one of each visibility; `selected_repository_ids` with `all`; with a repository of another owner; `PATCH` from `selected` to `all` and back, listing the selected ones (V7); `PUT` and `DELETE` of one repository twice each; the list's order with three names and three repositories (V4); `GET …/repositories` of one that is `all` (the 409's body).
5. `GET /repos/{owner}/{repo}/actions/organization-variables` of a public and a private repository, on the Free plan.
