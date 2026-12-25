# A fixed subscription for the `app-reviewer` story

Left by card 278 for the human: it changes a published seed and a promise in [base-world](../../docs/base-world.md#app-reviewer).

The story subscribes the reviewer App to every event its permissions allow (`orgdomain.SubscribableEvents`, in `internal/world/appreviewer.go`). So a family that builds an event those permissions cover changes the `app_registered` line of `internal/world/stories/app-reviewer.jsonl`, and two such families in parallel conflict on that one line. Card 276 made the file the story's own events over the base world, and the line is one of them, so that is still so.

The change, if wanted:

- The story names its events: those the example reviewer acts on (`pull_request`, `pull_request_review_thread`, `check_run`, `check_suite`, `issue_comment`), and perhaps `push` and the two other review events, which `TestReviewerApp`'s `wantTold` and `TestAppAnswersAReview` name.
- [base-world](../../docs/base-world.md#app-reviewer) says which, where it says "every event those let it have".
- A test of a family the story doesn't name subscribes itself with an `app_webhook_changed`, as the issue, organisation, repository, package and rule families' tests do already. The pull request, review, check and push families' tests, and those of deliveries themselves, start from the story as it is and need a look each.

Card 278's Outcome has what it costs and saves, counted.
