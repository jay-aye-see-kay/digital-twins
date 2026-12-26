# GraphQL legacy node IDs

What is left of the node IDs of before 2021 (base64 of `04:User1`). The twin takes an account's, an App's, a repository's and a commit's, and warns of a repository's ([the rule](../../docs/domain.md#identifiers)).

- **Accounts' warning.** GitHub may warn of an account's or App's legacy ID as it does of a repository's. Nothing shows it, so the twin doesn't. One read of `node(id: "MDQ6VXNlcjE=")` would settle it.
- **A capture of the warning.** It was observed by hand. A capture needs two IDs in one request, one of them twice, given out of the order of their numbers, to settle the order and the count; a mutation; a private repository's as an outsider; and a request that fails after the ID resolves. Before it can replay, the normaliser must number the IDs under `legacy_global_id` and `next_global_id` and in the warning's message ([IDs in messages](normalise-ids-in-messages.md)).
- **Other types on input.** Issues, pull requests, comments, teams and the rest: their legacy prefixes, and the ID each maps to where its new one holds more than a number.
- **GraphQL's `X-Github-Next-Global-ID`.** GitHub's migration guide says GraphQL takes the header, as REST does. The twin's GraphQL ignores it.
- **A commit's cutoff.** The scopes capture (2026-12-01) and the git commits API gave commits dated 2020 and 2021-03-04 legacy IDs, and those of 2026-11-29 on new ones, in one repository. The twin draws the line at 2022 (`ids.LegacyCommitsBefore`, believed). Finding the real one, and whether the author or committer date decides, needs commits with dates between (writes in `sandbox-a`).
- **Other ID spaces.** An ID with the wrong type prefix, and one in the other space (`R_` and an organisation's ID), resolve in GitHub's own ID spaces, which the twin doesn't share (observed).
- **Loose spellings.** The twin reads an account's or App's legacy ID with a line break in its base64 or an odd length (`004:User1`), which nothing shows GitHub doing. A repository's it refuses.
