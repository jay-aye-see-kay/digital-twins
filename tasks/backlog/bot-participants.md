# A bot among participants

> What GitHub answers for an App's bot in `participants`, whose type is `User`. The twin's answers are v0.0.4's, and doubtful.

An App that comments on or reviews a pull request is in its `participants` (`IssueParticipants`). Nothing recorded shows whether GitHub lists it. If it does, some of what the twin says there is unlikely:

- `url` is `https://github.com/slug[bot]`, unescaped, and `avatarUrl` a user's (`/u/<id>`). A thread's `resolvedBy` has the escaped page and the App's avatar (`resolverModel`).
- `viewerCanFollow` is true, `email` is empty and `name` null, as for a person with an empty profile. `resolvedBy` refuses these (`botAsUser`).
- `followers` is `NOT_FOUND`, and non-null, so it nulls the whole node.

To settle: read `participants { totalCount nodes { __typename id login url avatarUrl name email viewerCanFollow followers { totalCount } } }` of a public pull request an App commented on, which needs no write. Then answer both places alike, or drop the bot. `mentionableUsers` leaves bots out already.
