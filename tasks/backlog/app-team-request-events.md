# An App's reads of a team's request over REST

> An App without Members: read can't list over REST the events of a pull request that a team was asked to review.

REST's `issues/list-events` and `issues/list-events-for-timeline` answer "not implemented" for the whole list when one of its events asks a team the viewer can't see, and the `review_requested` delivery is withheld ([W27](../../docs/webhooks.md#open-questions)). A CODEOWNERS file asks teams by itself, so an App with only Pull requests and Contents meets it on any pull request a team owns files of. GraphQL is served, from answers people have quoted. A capture would settle the rest: with an installation without Members: read, list both, and read a delivery, of a pull request that asks a team. Is the event left out, or shown without its team?
