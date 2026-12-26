# GitHub's web-flow account

Card 274 models `web-flow` as the committer of what GitHub commits itself, over both APIs ([history](../../docs/domain-git.md#history)). Left:

- **Its profile**: its name, dates, counts and what it owns or follows are refused by name, as no capture has them. `GET /users/web-flow` and GraphQL's `user(login: "web-flow")` settle them.
- **GraphQL's `GitActor.user`** for `noreply@github.com` is believed from the schema: a `git-graphql` recording.

The signature GitHub makes with its web-flow key is a separate cause (`causeWebFlow`, card 111).
