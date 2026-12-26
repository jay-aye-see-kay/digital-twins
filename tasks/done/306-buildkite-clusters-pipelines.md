# 306: Buildkite: clusters, queues and pipelines

Depends on: 302

## Goal and scope

Their events and reads, and the writes of pipelines (create, update, archive, unarchive, delete) and queues (create, pause and resume dispatch). A pipeline keeps its `configuration` as text and its provider settings as given.

## Context

Card K3 of [Buildkite cards](../backlog/buildkite-cards.md); the design is [the Buildkite twin](../../docs/buildkite.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] Each body validates against the description.
- [x] A pipeline's slug follows the documented rule, a taken one included.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**A backend can make a pipeline.** The twin serves clusters (the list and one), queues (the list, one, create, pause, resume) and pipelines (the list, one, create, update, archive, unarchive, delete): 14 operations more, on ten event types. The rules, and how sure each is: [clusters, queues and pipelines](../../docs/buildkite.md#clusters-queues-and-pipelines).

**The conditions, by test**

- Every answer of the server's tests is held against the description, and so is every body sent that is taken. The page's own example of a new pipeline is made with its body and answered field for field (`TestPipelineOfThePage`).
- `TestSlugs` has each example of the page's slug rules, and `TestSlugThatIsTaken` the rest: `-1`, `-2`, 100 characters, the reserved four.
- `TestFrameOfEveryOperation` tries the 401, the scope's 403, the organisation's 404, `HEAD`, a trailing slash, the counts and each 404 on all 14. They did come for free.
- `docs/releases/v0.0.9.md` has no line of this card: v0.0.8 had no Buildkite, and no event of GitHub's changed.

**Decisions**

- **A bad body has one place**, `x.body` in `internal/buildkite/rest/body.go`, for every later write. Not a JSON object is a 400; a wrong type, a value outside a list and a missing field are a 422 in the shape of the operation's own page; a field nobody documents, and a null no page allows, are the twin's 501 by name. The pages say the 400 and the 422 of newer endpoints only, so for these they are believed. ogen no longer sees a body: a generated table (`bodies_gen.go`) is what one is held against.
- **A write reads its configuration** and refuses what can't be read: Buildkite's reasons as a 422, the twin's as a 501. What a pipeline shows (`env`, `steps`) is read from it, so one that can't be read couldn't be shown. The cost is that a pipeline with, say, an `if` in its own steps can't be made until slice 2; one that uploads its steps can.
- **K22 is answered by reading both sentences**: an equal name is refused, and another name with the same slug gets `-1`. The page's example is of the second case. The slug rules were read on the live page, as the copy in `specs/` only includes them by name.
- **The harness makes none of these**: the API always shows which user did.
- **An event names a cluster by its name and a pipeline by its slug**, so cluster names are unique in an organisation (twin).
- **Only repositories on github.com**, as no page gives another provider's `id`.
- **`sortmaps` is in `internal/genfile/sortmaps`** and both generators run it. The bytes it makes for GitHub are the same.

**For later cards**

- K5: [serving an operation](../../docs/buildkite.md#serving-an-operation) is the recipe for a write: `x.body`, the event's own refusals, `x.refuse`, append. The five counts of a pipeline are a literal 0 in `service_pipelines.go`, and have to be counted once there are builds. A pipeline can be archived (no new builds), be in no cluster, have `skip_queued_branch_builds` or `cancel_running_branch_builds` on (slice 2 refuses what they do), and have a default and a maximum timeout, which are in its table and not in the reader's type. `pipeline_deleted` deletes the row: its builds have to go with it. A step with no queue goes to the cluster's default one, which only `cluster_updated` sets (K32).
- K5: a queue's `key` and a pipeline's slug are what events name them by; a renamed pipeline's builds have to follow its row and not its slug.
- K6: `agent_token_issued` isn't here. `queues.paused_at` is what says that a queue gives out nothing.
- K9 and the link: `provider.webhook_url` is `/deliver/` and a secret on the twin's own address, and answers a 501.
- A write of clusters over REST, when one is wanted, has to settle two clusters of one name.

**Least sure**: what Buildkite does with a field it doesn't know (K31), whether it refuses at a save what it refuses in an upload (K29), and the words of every 422 that no page quotes.

`mise run verify` exit 0, `mise run gen:check` exit 0. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. Nothing the agreement suite selects, samples or skips changed, and no mutants were run. Network: pages of `buildkite.com/docs` only.

### After the review

An independent review found nothing that breaks the twin, and three things that later writes would have copied, each now with a test:

- **`steps` beside a `configuration`** are ignored, as the page says. They were held against the description first, so a pipeline sent back as it was read was a 501. `reading.replaced` in `body.go` is for a field that another takes the place of, and one that is alone is the page's 422 whatever is in it.
- **Read-only provider settings** are ignored before their types are looked at: `reading.ignored` takes nested names.
- **A pipeline's timeouts** have the step reader's limit, `steps.MaxInteger`.
- For K5 and K8: that limit is in minutes, and more than a `time.Duration` holds (some 153 million). Whoever makes a deadline of a timeout, a step's or a pipeline's, has to refuse or cap it first.
