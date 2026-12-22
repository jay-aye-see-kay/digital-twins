# Capture what a bot's verdict counts for

Needs test org: yes, with an installed App ([App writer live evidence](app-writer-live-evidence.md) has the setup and safety rules).

Card 156 serves an inferred rule and refuses the rest by name ([the table](../../docs/app-writers.md#who-a-verdict-counts-for)). One installation, one pull request per row, a person with write and one with read as controls. After each step read `reviewDecision`, `mergeStateStatus`, `latestOpinionatedReviews` with `writersOnly` both ways, `authorCanPushToRepository` and REST's `mergeable_state`, then try a person's merge.

1. `contents:write` and `contents:read`, each approving and requesting changes, with a rule of one approval, a rule of none, and no rule. Settles the table's first four rows.
2. The same with `contents:read` and `administration:write`.
3. An installation with `contents:write` and a token narrowed to `contents:read`, then away from contents. Is the review judged by the token or the installation?
4. After an approval and after a request for changes: reduce `contents`, raise it again, deselect the repository, uninstall, install again. Does the decision follow at once, on the next review event, or never?
5. After an uncounted approval: remove the rule, and change the base to a branch without one.
6. An App dismissing its own review and a person's, with a rule that restricts nobody, one that lists the App, and one that lists somebody else.
