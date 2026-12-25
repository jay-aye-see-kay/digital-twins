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

## Outcome

Tests and their helpers only: nothing the twin does changed, no recording moved, and the card changes nothing the agreement suite selects, samples or skips.

**The helpers.** Most of them already kept only their own events: `issueHooks.told`, `linkHooks.told`, `packageHooks.told`, `ruleHooks.told`, `rulesetHooks.toldOf`, `checkHooks.told` and `pullHooks.after` each drop every delivery but those of a fixed list, the events their fixture subscribes the App to, and `withheldFor` only names what they keep. That is stricter than a set made from a table's wants (a step that wants nothing still fails for any of the family's events), so they are left. `queueHooks.told` drops by App, and its App is registered with named events, so it is left too. What did take every delivery was changed, in `internal/server`:

- `eventSet` and `listedEvents` (`webhook_push_workflow_test.go`) make the set `ofEvents` takes, from names or from a subscription's JSON list.
- **Reviews** (`sayings`): `saidEvents` is the four events. `pullHooks.said` keeps them with `ofEvents`, as do `answersAReview` and `TestConversationWebhookAudience`, which took everything owed. `TestLongThreadWebhook` took the first delivery owed, whatever it was; it takes the one `pull_request_review_thread`.
- **Installations** (`names`): `installationEvents` is `ping`, `installation` and `installation_repositories`, kept in `TestInstallationWebhooks`, `TestScheduledEventIsOwed`, `TestSuspendedInstallationIsRefusedByName`, `TestARunCarriesOn`, `TestAHungDelivery` and `TestStoppedInFlight`, which each compared everything owed.
- **Organisation events**: `peopleLife.told` uses `ofEvents` (no change in what it keeps), and `TestOrganizationEventWebhookAudience`, which has an organisation webhook on `*`, keeps `peopleEvents`.
- **Repository events**: `repoLife.told` uses `ofEvents` (no change in what it keeps), and `TestRepositoryEventWebhookAudience` keeps `repoEvents` and `ping` where it dropped `installation_repositories` by name.
- **Webhooks on `*`**: `TestOrganisationWebhookAudience` and `TestRepositoryWebhookAudience` keep the events their tables name (`watch`), as `TestPushWebhooks` does. In the second, the step that wants nothing of a repository elsewhere still takes every event: nothing owed is its subject.
- Found on the way: `TestOrganisationWebhookAudience`'s "told to others" check read a slice `slices.DeleteFunc` had already cleared, so it could not fail. It reads its own copy now, and passes.

**Each still fails.** The twin was broken on purpose in `Tick.Owe` (`internal/webhook/tick.go`), by an environment variable, for one event at a time: every notice of it owed twice ("extra"), or to nobody ("drop"). Restored after; the commit has no change outside tests.

| Event broken | Extra and drop each fail |
| --- | --- |
| `issue_comment` | `TestAppAnswersAReview`, `TestConversationWebhooks`, `TestConversationWebhookAudience`, `TestConversationWebhooksWithheld` |
| `pull_request_review` | the same four, `TestAppAnswersAReview` at its "deliveries" line |
| `pull_request_review_comment` | `TestAppAnswersAReview`, `TestConversationWebhooks` |
| `pull_request_review_thread` | those two and `TestLongThreadWebhook` ("a thread resolved: told") |
| `installation` | `TestInstallationWebhooks` ("owed"), `TestScheduledEventIsOwed` ("once due"), `TestSuspendedInstallationIsRefusedByName` ("meanwhile"), `TestARunCarriesOn`, `TestAHungDelivery` ("after"), `TestStoppedInFlight` ("left"; dropped, it waits for a delivery that never comes and times out) |
| `installation_repositories` | `TestInstallationWebhooks`, `TestScheduledEventIsOwed`, `TestSuspendedInstallationIsRefusedByName` |
| `team`, `member` | `TestOrganizationEventWebhooks`, `TestOrganizationEventWebhookAudience`, `TestOrganizationEventWebhooksWithheld`; `team` also `TestOrganisationWebhookAudience` |
| `repository`, `star` | `TestRepositoryEventWebhooks`, `TestRepositoryEventWebhookAudience`, `TestRepositoryEventWebhooksWithheld`, `TestOrganisationWebhookAudience` |
| `status`, `issues` | `TestRepositoryWebhookAudience` |
| `check_run` | `TestOrganisationWebhookAudience` |

A third break owed every notice once more under another event's name (`sponsorship`), as a later family would. The tables above all pass it. What fails it is what a receiver was really sent: `TestAppAnswersAReview`'s "the App got", the delivery runs of `TestARunCarriesOn`, `TestAHungDelivery` and `TestStoppedInFlight`, and `TestOrganizationEventWebhooks`' and `TestRepositoryEventWebhooks`' "the App got" (the break ignores subscriptions, which those two fixtures set, so only the first four are real). Those are left: a sender's test is about everything sent, and the fixed subscription below is what would settle them.

**The unbuilt operation.** `unbuiltPath`, `unbuiltDocs` and `unbuiltOperation` sit together in `internal/server` and `internal/github/rest`, and the 501 bodies are built from them; `internal/world`'s test has `unbuiltPath`. No test helper package is imported by all three, so it stays one per package. The documentation URL and operation ID are written out, not read from the route table, so the tests still say what the table must.

**Not done: a fixed subscription for the story**, for the human. It is in [backlog](../backlog/reviewer-story-subscriptions.md).

- What would change: `appreviewer.go` names the story's events in place of `orgdomain.SubscribableEvents`: those the example reviewer acts on (`pull_request`, `pull_request_review_thread`, `check_run`, `check_suite`, `issue_comment`), and perhaps `push`, `create` and the other two review events, which `TestReviewerApp`'s `wantTold` and `TestAppAnswersAReview` name. The story's `app_registered` line changes once, and base-world's "It subscribes to every event those let it have" becomes the list.
- What it costs: the published seed changes once. Of the 32 test files that start from the story, 13 subscribe the App themselves already; the rest (pull requests, reviews, checks, pushes, the delivery tests) need a look each, and those about an event the story no longer names gain an `app_webhook_changed`.
- What it saves, measured: of the nine family cards (250 to 253, 258, 263, 264, 266, 267), three changed the seed (250, 253, 267), one line each, the `app_registered` one. The others added no event the App's five permissions allow. Card 276 did not end it: that line is the story's own. It would also end the four real failures of the third break above.
- So the saving is one generated line a family, and only for a family under checks, contents, issues, metadata or pull requests, of which few are left unbuilt (not counted). It matters when two such cards run in parallel, which the regenerate-on-conflict rule already covers. Cheap either way; my lean is to leave it until a family's test next breaks on it.

`docs/webhooks.md` says what a family's card touches and not how its test is written, so no doc changed.
