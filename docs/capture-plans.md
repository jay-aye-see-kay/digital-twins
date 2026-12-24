# Capture plans

> Captures of rulesets, the merge queue and webhooks, ready to run on whatever accounts there are: written by role, with a stated budget, rehearsed on a twin.

The plans are the numbered scripts in `scripts/capture/plans/`. They stand on the [capture library](raw-captures.md) and save the same files. No plan has run against GitHub yet, so none is evidence of anything: a rehearsal shows only that the plan itself works.

```sh
scripts/capture/plans/list.sh             # each plan: who it needs, its budget and how long it takes
scripts/capture/plans/list.sh json        # and what it creates, leaves and wants
scripts/capture/plans/list.sh questions   # each open question, and the steps that settle it
scripts/capture/plans/dry-run.sh [plan]   # rehearse against a twin; all of them take about 5 minutes
CAPTURE_CONFIG=<file> PLAN_GO=<plan> scripts/capture/plans/<plan>.sh   # GitHub, for real
```

A plan's own head states its budget, what it creates and leaves, and what a person checks first. That is the one place those are written.

## The order

Plans run in the order of their numbers: those that only read first, then the smallest and least remarkable.

| Plans | What they need |
| --- | --- |
| 10, 11 | Any account that isn't flagged, and other people's public repositories: one with a ruleset, one with a queue. They only read |
| 12 | The organisation, its owner and the Apps. It only reads |
| 20 to 26 | An owner and a writer: rulesets on throwaway branches |
| 27 | The writer App: rulesets as an App sees them |
| 30 to 36 | Merge queues on throwaway bases; 36 needs somebody at the website |
| 40 to 46 | A repository's own webhook, which needs no App |
| 47 | An organisation's webhook and teams. Nobody is invited |
| 50 to 52 | The writer App and its webhook; 52 needs somebody at the website |
| 60, 61 | Repositories made and forked, then invitations. What GitHub limits and watches most, so these come last |

A plan never writes to `main`, but for one merge by hand that `44` asks for and may be left out. Names it makes start with `cap-` and the time.

## Traffic

- **Pace**: at least 3 s between two requests and 30 s between two writes, one at a time. `PLAN_READ_GAP` and `PLAN_WRITE_GAP` can only slow it down.
- **Budget**: a plan stops before the request that would pass its budget, which includes undoing what it made. An App's token counts. At most 62 writes a plan.
- **One creating plan a day** on an account, and none on an account under a week old. This is caution, not a limit GitHub documents: two accounts were flagged with far more traffic, and why isn't known ([things we learned](test-org.md#things-we-learned)).
- **A person's own account** can run 10 and 11. Give it a creating plan only if losing the account would be acceptable.

### When a plan stops

At a rate limit, `Retry-After`, a word such as "spam" or "flagged", a refused credential, or under a tenth of the hourly limit left, a plan stops and sends nothing more, not even its undoing. What it made is listed in `.capture-undo/`. Leave the account for a day, look at its profile while logged out, and then:

```sh
CAPTURE_CONFIG=<file> PLAN_GO=undo scripts/capture/plans/undo.sh .capture-undo/<run>-<plan>.jsonl
```

A plan that ends any other way undoes what it made, last first.

## Configuration

`CAPTURE_CONFIG` names a file that says which organisation, repositories, accounts and Apps to use. Copy [`example.env`](../scripts/capture/config/example.env), which explains each name; `config/local.env` is ignored by git. It holds no secret. A plan refuses to start without one, or when it lacks something the plan needs, by name. The older scenario scripts default to `config/ghtwin-lab.env`, the [test org](test-org.md).

| Role | Who |
| --- | --- |
| `owner` | Owns the organisation. Scopes: `repo`, `admin:org`, `admin:org_hook` for 47, 60 and 61, `delete_repo` for 60 |
| `author` | A member with write on the repositories |
| `reviewer` | Another member with write |
| `reader` | A member with read, and no more |
| `outsider` | Signed in, and no member |
| `anon` | Nobody |
| `reader-app` | An App that reads, without webhooks or administration |
| `writer-app` | An App for captures alone; each plan's `wants` lists its permissions and events |

`<role>-app-jwt` is the App as itself. One account may fill several roles, unless a plan compares the two.

**Webhooks need no server.** `CAPTURE_HOOK_URL` is an address that refuses, and what was sent is read back from the deliveries API. Only one step of 40 needs an endpoint that answers.

**Names still in scripts.** The older scenarios take their organisation, repositories, App slugs and logins from the configuration, except where a persona's login is inside a body, path or query (the `org-*`, `issues*`, `git-*`, `search`, `scopes`, `validation`, `reads`, `pr-*` and `graphql-shape` scripts) and in `new-repos.sh`, `forks.sh` and `app-smoke.sh`. `git grep -n ghtwin -- scripts` lists them. They replay as recordings of the lab, so they change only if they are ever run elsewhere. `dry-run.sh` next to them serves the lab's world, and names it on purpose.

## What the plans settle

Each step names the [ruleset](rulesets.md#open-questions) (R), [merge queue](merge-queue.md#open-questions) (Q) and [webhook](webhooks.md#open-questions) (W) questions it is for. `unplanned.txt` lists the open ones no plan settles, with why. `list.sh questions` fails when a question is in neither, so run it after adding or answering one; the tests only log it.

Emails in what a plan saves are [taken out](raw-captures.md#redactions).

## The rehearsal

Each plan gets a new twin on a loopback port, serving the [base world](base-world.md) and not the lab's, so a plan that names an account of its own fails. It fails too if it leaves a branch, tag, ruleset, webhook or pull request behind. Where the twin answers "not implemented", often because that is the question the step asks, the rest of the step may be left out; the summary counts both. Steps by hand are left out, and so is most of 41's push of 2,049 commits. So a step the twin refuses is a step not rehearsed.

## Open questions

- What gets an account flagged. The pace and the day's limit are guesses.
- Whether a new organisation may have a merge queue, webhooks and Apps at once.
