# 278: What a new webhook family touches outside its own files

Depends on: 276

Looked at in the commits of cards 250 to 253, 258, 263, 264, 266 and 267. Each family that gave the reviewer App a new event edited, besides its own files:

- `internal/world/stories/app-reviewer.jsonl`, regenerated, since the story subscribes the App to every event its permissions allow (`orgdomain.SubscribableEvents`). Two families in parallel both change its one line, and the seed is generated, so the merge takes a side and regenerates.
- Lists of every event the App may have, written out in `orgdomain`'s and `rest`'s tests. Fixed: they are read from the table now, with a few names that must and must not be there.
- Tables of steps that list every delivery a cause owes (`TestPushWebhooks`, `TestPushWebhooksAtTheEdges`, `TestWebhooksThatCantBeMade`, the example reviewer's `wantTold`). Fixed for these: `ofEvents` keeps the deliveries of the events a table names, so another family's event of the same cause is that family's to check.
- The one event "the twin doesn't send" in `TestDeliveryRulesOverlap`, which was built twice. Fixed: it is `sponsorship` now.
- `TestUnbuiltCausesNameTheirRepository`'s list of events without a repository (`internal/webhook/catalogue_test.go`), which grows by hand. Left: the list is the test's subject.

Left to do:

- **A fixed subscription for the story.** If `app-reviewer` named its events (those the example reviewer acts on), a new family would change neither the seed nor what the example is told, and its own test would subscribe to its events with an `app_webhook_changed`, as `TestAppWebhookEvents` does. Against it: the story's line in [base-world](../../docs/base-world.md#app-reviewer) says "every event", the published seed changes once, and a family's contract test then starts with a line more. It is a decision about the base world, so for the human.
- **The other families' helpers.** `withheldFor` (issues), `sayings` (reviews), `names`, and the helpers of the organisation, repository and package families each take every delivery a step owes, or drop only the withheld ones. Each breaks the same way the day a later family adds an event to one of its causes (card 250's and 264's Outcomes both warn of a `withheld` delivery beside theirs). Moving them to `ofEvents` is mechanical; check each still fails for a delivery of its own events that shouldn't be there.
- **`/orgs/acme/interaction-limits`** is the unbuilt operation a dozen tests ask for a 501; card 263 moved them all from `/orgs/acme/hooks`. It is one constant a package now (`unbuiltPath`) in `internal/server` and `internal/github/rest`; `internal/world` has one more, and the bodies that quote its documentation URL are still written out.

## Done when

- [ ] The items under "Left to do" are each done, or left with a reason in the Outcome (the fixed subscription changes a published seed and the base world's doc: decide by what it costs, and say so).
- [ ] A family's helper keeps only the deliveries of the events its table names, as `ofEvents` does.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
