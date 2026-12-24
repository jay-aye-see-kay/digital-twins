# GitHub's web-flow account

Card 274 models `web-flow` as the committer of what GitHub commits itself, over both APIs ([history](../../docs/domain-git.md#history)). Left:

- **Its profile**: its name, dates, counts and what it owns or follows are refused by name, as no capture has them. `GET /users/web-flow` and GraphQL's `user(login: "web-flow")` settle them.
- **GraphQL's `GitActor.user`** for `noreply@github.com` is believed from the schema: a `git-graphql` recording.
- **The declaration** `causeWebFlowAccount` in `internal/fidelity/declarations_109_commits.go` no longer describes what it covers. With the account modelled it matches only two values, `git-rest` 630's `body[2].committer` and 636's `body[0].committer`, where GitHub names `helli33` for committer@example.com: `causeOutsideAccount`'s case, which the web-flow declaration had been hiding. Remove it and give steps 630 and 636 to `causeOutsideAccount`. Card 274 left it, as a card doesn't change declarations.

The signature GitHub makes with its web-flow key is a separate cause (`causeWebFlow`, card 111).
