# An App's settings writes where it isn't installed

A selected installation's token with `administration:write`, on a public repository outside the selection, gets a reader's answer to a settings write: `PATCH /repos/{owner}/{repo}`, its topics and its collaborators are 404, and `DELETE` is 403 "Must have admin rights to Repository.". Nothing is appended: the domain gives the bot no role there. But GitHub probably answers 403 "Resource not accessible by integration" (believed), as the twin does for a token narrowed away from the repository, for checks and for statuses.

Card 152 closed this for comments, reviews and threads only, as existing repository writes were not to change. To close it, ask `orgproj.Reader.GrantCovers` for every write in REST's `installationGate` (dropping `conversationWrite`, [apps_auth.go](../../internal/github/rest/apps_auth.go)), and in the GraphQL settings mutations, which have no reach check. See [App writers](../../docs/app-writers.md#refusals).
