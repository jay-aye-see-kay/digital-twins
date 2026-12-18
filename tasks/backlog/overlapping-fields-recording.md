# Overlapping-fields recording against real GitHub

Needs test org: yes (to store a normalised recording; behaviour already observed 2026-11-30).

Issue [#2](https://github.com/jay-aye-see-kay/digital-twins/issues/2): GitHub accepts `User.name` (`String`) vs `Team.name` (`String!`) (and even aliased different named types) across inline fragments on distinct object types; the twin now matches that via a replaced `OverlappingFieldsCanBeMerged` rule. Same-parent conflicts such as `{ viewer { x: login x: name } }` still fail.

Record both the accepting `reviewRequests` / `requestedReviewer` query (gh `PullRequestByNumber` shape) and the same-parent rejection, then add them to fidelity replay so the deviation stays pinned.
