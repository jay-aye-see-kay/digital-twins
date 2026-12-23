# An App's reads of a team's request

> An App without Members: read can't list the events of a pull request that a team was asked to review.

REST's `issues/list-events` and `issues/list-events-for-timeline`, and GraphQL's `timelineItems`, answer "not implemented" for the whole list when one of its events asks a team the viewer can't see ([W27](../../docs/webhooks.md#open-questions) is the same question for a delivery). A CODEOWNERS file asks teams by itself, so an App with only Pull requests and Contents meets it on any pull request a team owns files of. A capture would settle it: does GitHub leave the event out, or show it without its team?
