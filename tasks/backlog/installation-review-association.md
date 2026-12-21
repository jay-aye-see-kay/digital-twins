# Review author association for installation tokens

> Record what a GitHub App sees for a review by a private member of the repository's owning organisation.

`internal/projection/prproj/read_assoc.go` (`assocSets`) includes public memberships, the member themself and fellow active members. The last two checks look up a **User** actor. An installation isn't a user, so even an installation with organisation Members read permission gets no special visibility here. A private member with a direct grant can therefore read as `COLLABORATOR`, not `MEMBER`. REST returns that projection in `author_association`. The anonymous-viewer observation and the user tests in `internal/github/rest/pr_review_dismiss_test.go` don't establish the installation rule.

Use an existing lab PR with reviews by a private member, a public member and an outside collaborator. Record `GET /repos/{owner}/{repo}/pulls/{number}/reviews` with the owning organisation's reader installation. Note repository visibility, direct grants, installation permissions (particularly Members), API version and membership visibility. Compare with a member's read of the same PR and, if available, an installation without Members read. No live writes needed. A separate membership lookup by another viewer does not establish what the installation sees.

Compare the recorded associations with the twin, add the case to replay and test both REST and GraphQL projections if the visibility rule changes. Until observed, don't promote a private membership to `MEMBER` on the strength of an installation's access to the repository alone.
