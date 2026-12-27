# Runner rules

> How a harness has a twin's jobs run through `/_twin/runners`: rules that are events, how jobs are matched and taken, what happens when a rule or a job goes away, and what a twin supplies.

A twin plays the service, which makes jobs and never runs one. So a job waits until somebody outside reports on it, as on the service with no runner. A **runner rule** is that somebody: "jobs matching this start after 5 seconds and end like so after 30". A backend that starts a build and waits for it then just works.

The engine has what is the same for every service (`internal/engine/runners`). [GitHub's twin](actions.md#rules-that-run-jobs) uses it for GitHub Actions' jobs, and [Buildkite's](buildkite.md#rules-that-run-jobs) for its own: [what differs](#what-differs-between-the-twins). The rules are the harness's own: there is nothing of a service's in them to capture or to believe.

```mermaid
flowchart LR
    h[harness] -->|"POST /_twin/runners"| ev["runner_scripted"]
    ev --> r["runners.Domain:<br/>rules, and the jobs they have"]
    j["the twin's own domain"] -->|"Wait, Start, Stop, Over,<br/>as it applies its events"| r
    r -->|"Next: what, when"| w["its Wake, a deadline"]
    w -->|"the twin's own events:<br/>started, ended"| j
```

## Scripting a rule

```sh
curl localhost:8080/_twin/runners -d '{"name": "test", "share": 0.1, "run_for": 60, "outcome": {"conclusion": "failure", "log": "FAIL\n"}}'
curl localhost:8080/_twin/runners -d '{"start_after": 5, "run_for": 90, "outcome": {"conclusion": "success", "log": "ok\n"}}'
```

One job in ten that is called `test` fails after a minute, and every other job, of any name, starts after 5 seconds and passes 90 seconds later. This is GitHub's twin. For Buildkite's the outcomes are `{"exit_status": 1, …}` and `{"exit_status": 0, …}`.

A seed has the same as an event a rule, `{"at": "…", "actor": "twin", "type": "runner_scripted", "payload": {…}}`, and a story `w.Do(eventlog.HarnessActor, runners.Scripted[prdomain.JobOutcome]{…})`.

| Field | Meaning |
| --- | --- |
| `name` | One of the names the twin gives the job: its own, or one it shares, as a matrix's jobs share a key. Exact, but that `*` stands for any text: `test (*, 1.26)`. Left out, any |
| `labels` | Labels the job must have, all of them, ignoring case, `*` being any text. It may have others. Which it has is the twin's to say: what it asks of a runner (`ubuntu-latest`, `queue=default`), and whatever else jobs should be told apart by (`branch=main`) |
| `after`, `times` | Which of the jobs it matches, as [a fault rule's](faults.md#scripting-a-rule): the nth is `{"after": n-1, "times": 1}`, the next N `{"times": N}`, and all with neither |
| `share`, `seed` | Of those in the window, a part of 1: with 0.1 each is drawn by itself, one time in ten, and the next rule has the rest. Which are drawn is the same in every run: it hangs on what this rule says and how many jobs it matched before, and on no other rule nor the twin's `-seed`. `seed`, a number, draws others |
| `runner` | The runner that takes them, by its name, with `*` for any text: [each twin's to say](#what-differs-between-the-twins) |
| `start_after` | Seconds from when the rule and the job met to the job's start (default 0) |
| `run_for`, `outcome` | Seconds from its start to its end, and how it ends, in the twin's words ([GitHub's](actions.md#how-a-job-ends), [Buildkite's](buildkite.md#rules-that-run-jobs)). Given together, or both left out: the job then starts and nobody says another word of it, as when a runner is lost, which is how to test a timeout |
| `at` | Optional: when the rule comes into force. A time after the clock's now schedules it, like any event |

| Endpoint |  |
| --- | --- |
| `POST /_twin/runners` | Script a rule: a `runner_scripted` event, appended and answered as `POST /_twin/events` does; its `seq` is the rule's ID. 400 for an unknown field, in the outcome too, 422 for a rule the log refuses |
| `GET /_twin/runners` | `{"rules": [...], "jobs": [...]}`. The rules in force, oldest first, each with `id`, `at`, its fields, `matched` (the jobs it matched) and `fired` (those it took). One with `matched` 0 is probably misspelt. And the jobs that wait or that a rule runs, each with the `names` and `labels` a rule can call it by, its `state` (`waiting` for any rule, `taken`, `running`), the `rule` that has it, when its `next` is due, and as `held` why the service won't have that |
| `DELETE /_twin/runners` | Clear: a `runners_cleared` event, which removes every rule before it |

**On a manual or a step clock, time is the harness's to move**, here too: a job is due to start or end at `next_due` in `GET /_twin/status`. A consumer that only polls waits for ever until something moves the clock. On a wall clock it needs nothing, and with an [outbox](server.md#the-outbox) not even a poll.

## What happens when

- **Two rules match one job.** Both count it, and the oldest whose window holds it takes it: a [fault rule's](faults.md#matching-and-counting) counting, by the same code (`internal/engine/rules`). So `{"times": 1}` that fails, then a rule for all that passes, is a job that fails once. A rule that is to win over an older one needs a clear first.
- **A rule set while jobs wait** takes them too, as a runner that connects does. Each rule counts a job once, as the two meet: when the job begins to wait, or when the rule comes into force if the job waits still. Its seconds count from then. So which rule has which job doesn't depend on which was there first, but for [priority](#which-job-first).
- **A rule cleared while its job runs** still ends it: that runner has the job. A job the rule had taken and not started waits again, for a rule set later.
- **A job cancelled before its start** never starts. It was one of those the rule took, and its place isn't given to another.
- **A job cancelled as it runs** is over at once where the service ends it itself. Where it asks the runner to stop and waits, the rule's runner stops that second, or once it has done what it does even so, and the twin says so in its own words. One that a rule without an `outcome` started never answers, so the service's own limit ends it.
- **Somebody else starts a job a rule has taken**, or ends one it runs, by `POST /_twin/events`: from then on it is theirs. A start reported at the very second the rule's is due can't be told from it, and is the rule's.
- **The clock jumps past a start and an end.** Each happens at its own second, and so does what it brings on: the job that needed it is queued, met, started and ended in the same move. They are [deadlines](event-log.md#a-deadline).
- **What the service wouldn't do now** (start a job on a paused queue, report in an archived repository) isn't due until it would. It then happens at once, and `run_for` counts from the real start. Of several held up so, the order is [the runner's](#which-job-first), not that of their seconds.
- **What an outcome names by digest** is put [in the blob store](packages.md#the-blob-store) before the rule is scripted, and a load that lacks it says so.
- **A saved log** has the rules and all they made, and loads to the same bytes. Loaded half way through a job, it goes on as it would have.
- **A rule that matches nothing** changes nothing but the sequence numbers after it, and so the IDs. Neither a rule nor what it has happen moves a step clock.
- **A retried job is another job**, and is matched and counted again.

A rule has as many runners as there are jobs for it: nothing waits because all are busy, unless the rule names a `runner` and the twin's can be.

### Which job first

By the priority the twin gives the job, then by an order of the service's own if it has one, then the order they began to wait. It decides when several begin to wait at once, when a rule finds several waiting, and between what is due at one second.

## What differs between the twins

|  | [GitHub](actions.md#rules-that-run-jobs) | [Buildkite](buildkite.md#rules-that-run-jobs) |
| --- | --- | --- |
| `name` | The job's name, or its ID in the file | Its step's key, or its label |
| `labels`, beside what the job asks of a runner | `repo=`, `workflow=`, `event=`, `branch=`, `attempt=` (from 1), `matrix.…=` | `organization=`, `pipeline=`, `branch=`, `retry=` (from 0) |
| `runner` | A name to report. Nothing waits for it | A connected agent that has one job at a time. The job waits until one is free |
| `outcome` | `conclusion`, and maybe `log`, `steps`, `outputs`, `output`, `artifacts` | `exit_status`, and maybe `signal`, `signal_reason`, `log`, `uploads`, `artifacts` |
| A job that isn't a rule's yet | One that is `pending`: for its [group](actions.md#concurrency), or `max-parallel` | One of a step that waits, or on a paused queue |
| Told to stop | `cancelled`: its step ends that second, and those that always run follow, for 5 minutes at most | Ends that second with -1, `SIGTERM` |
| Out of time | Ends at that second, `cancelled` | The same, as a stop |
| An outcome that is refused as the job ends | The job fails, with the reason in its log | The same, for an upload |

## What a twin supplies

| Piece | What |
| --- | --- |
| An outcome type `O` | A struct with JSON tags, decoded strictly, and a function that refuses a rule with one that no job can have. `runners.New` takes it, and the store of blobs. An outcome that names some is a `blob.Namer`. One that passes and that the twin then refuses as the job ends is a job that never ends, so a twin whose outcomes can meet that has to end the job otherwise, and what it can't do about says in `Why`, for `held` |
| Its jobs' state | From its own domain's `Apply`: `Wait` for jobs anyone could now start, with the time and each one's `Job` (an ID, names, labels, a priority, an order); `Take` once a runner has one that it hasn't started, where the service tells the two apart; `Start` once one runs, whoever said so; `Stop` when its runner is asked to stop, with when it will have; `Over` once it is over, cancelled or gone with its repository. Saying any of them again changes nothing, so a twin that derives its jobs' states can say all of them after each event |
| Its events | In its `Wake`: `Next`, beside its other deadlines, with the time of the last event it knows of and whether the service would have a due now, or from when: never one that [`skip`](event-log.md#one-that-is-refused) says is refused, or it holds up those behind it. A due says which job, whether it starts, ends or was stopped, the runner and the outcome. `Of` says the same of one job. If an end is several events, the twin counts what has been told of them as it applies them, so that a saved log goes on from there |
| The wiring | The domain in the log's factory, one instance shared with the twin's own domain; `projection.Tableless("runners", runners.Types()...)` among the modules; `control.Runners[O]` at `control.RunnersPath` |

`internal/engine/control/toy_runners_test.go` is the smallest whole one: the doorbells' repairs, with a chain, a retry, a priority, cancelling and a shop that shuts.

## Decisions

- **Rules are events**, by the harness (`twin`) alone, for [faults' reasons](faults.md#rules-are-events): a seed carries them, and "from a time on" comes free.
- **What they did is a function of the log**, unlike a fault's firings, which depend on requests: the jobs come from events. So the counts replay too.
- **No table.** The rules, and the jobs they have, are in the log's domain, where `Wake` needs them. `GET /_twin/runners` reads that same domain (`eventlog.Log.Domains`), so what it shows can't differ from what happened. No API is served from it.
- **Names and labels are enough**, with no callback for matching. A twin gives a job several names, and labels of its own beside those the service has: a repository, a workflow, a pipeline.
- **A share is drawn from the rule itself**, not from the twin's seeded source, which a saved log doesn't have: it would load as another world.
- **The outcome is a type of the twin's**, not raw JSON, so a misspelt one is refused as the rule is scripted, not as the job ends.
- **A line sorted by when each is due**, not a look at every job: `Wake` is asked with every event, and [a thousand builds of ten jobs](../tasks/done/327-buildkite-runner-rules.md#outcome) can wait at once.
- **The twin's `Wake` makes the events**, not the engine's domain: which report a start is, and whether the service takes it now, are the service's.
