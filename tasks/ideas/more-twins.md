# More twins: Buildkite, Slack, and running jobs

> An exploration from 2026-12-23 and 24 of what a second and third twin would take. Nothing here is decided, and no option is the winner.

Why now: the GitHub twin's engine has held up (blobs, a second protocol family, events the twin makes itself), and the next services wanted are Buildkite and Slack. This note keeps the context so a later design card doesn't start cold. Facts about other projects were read on the web on those two days and not tried; each says so.

## Same repo or another

For the same repo and module, one binary per twin:

- The engine is still moving, and a change to it and to two twins is one commit.
- AGENTS.md, the card workflow, the determinism lint, `errors_test.go` and the "not implemented" rule apply to any twin unchanged.
- Cross-twin scenarios (a push, a webhook, a build, a commit status back, a Slack message) are deterministic only on one simulated clock, which means one process.

Against, or costs:

- The engine is a thin slice of the code. What a second twin inherits is mostly method, not lines.
- The human's time on captures is already the bottleneck, and a second twin opens a second capture backlog.

Open: one event log with namespaced types (a single writer gives a total order for nothing) or a log per twin on a shared clock. Whether twins talk to each other only over real HTTP and webhooks, so each also works alone against the real other service.

## What is shared today

Read from the import graph on 2026-12-24:

| Piece | State |
| --- | --- |
| `eventlog` root (append, sequence, schedule, batches, JSONL, `Follower`, `Completer`) | Generic: imports nothing else in the repo |
| `projection` root (keyset, pagination, bumps, tracing) | Generic: imports `eventlog`, `msgpack`, `readtrace` |
| `blob`, `clock`, `rng`, `ratelimit`, `readtrace`, `msgpack` | Generic |
| `faultdomain`, `consistdomain` and their projections | Generic in idea, and sit beside `orgdomain`, `prdomain` and `pkgdomain` as peers |
| `twin`, `server`, `webhook`, `story`, `fidelity` | Generic skeletons wired by hand to GitHub's domains; each new domain adds an import to each |
| `internal/github`, the domains, `ids`, `gitmodel`, `world` | GitHub only |

The fidelity pipeline's core (record, normalise, replay, declare, score) is generic and its lab scenarios are per service. The agreement suite carries to Buildkite, which has REST and GraphQL, and not to Slack, which has one API.

A possible layout: the engine in one tree, each twin in its own, with a lint rule that the engine imports no twin and no twin imports another. Moving GitHub's domains under `internal/github` is mechanical and conflicts with everything in flight, so it wants a quiet moment. Whether to extract before the second twin or let the second twin force it is open; the lean so far is the latter.

Precedents that help: the GitHub twin already serves several origins from one process (the API, the container registry, npm), each with a listener of its own, the simulated `Date`, and large bodies streamed outside the lock.

## Buildkite

Buildkite is a control plane. Agents are the customer's by default: they run on the customer's machines and poll Buildkite outbound. Hosted agents are a newer option.

### Surfaces

| Surface | Used by | Notes |
| --- | --- | --- |
| REST v2 and GraphQL | Backends, `bk`, the Terraform provider | No official OpenAPI file was found; those around are third-party reconstructions. The REST shape would come from docs and captures, a weaker footing than GitHub's |
| Agent API | `buildkite-agent`, autoscalers | Documented officially, with a Stacks API for custom schedulers. The endpoint is configurable. Since agent 3.122 the default host streams job dispatch; the older host polls and is otherwise the same |
| Outbound webhooks | Backends | Build, job and agent events |
| Inbound from GitHub, commit statuses back | The cross-twin link |  |

Out of mind for now: Test Engine, Buildkite's own package registries, the UI.

### Model, as a sketch

- Causes: build created, steps uploaded, agent registered or lost, job accepted, started, finished with an exit status, block step unblocked, job retried, build cancelled, meta-data set, artifact uploaded, annotation made.
- Derived: a build's state from its jobs'; a job's waiting, blocked, limited and scheduled states.
- Buildkite's own doing, a `Follower`: giving a scheduled job to a matching agent, releasing jobs after a `wait`, timing out and expiring on the simulated clock.
- Bytes in the blob store: job logs and artifacts.

The behaviour by hand is the step state machine: `wait`, `block`, `trigger`, `depends_on`, `if`, matrix, groups, concurrency groups and gates, retries, soft fail, priorities, agent targeting. Believed and unchecked: the agent parses and interpolates pipeline YAML before uploading, so the twin mostly receives steps as JSON, and needs a YAML parser only for the steps in a pipeline's settings.

### Who runs a job

| Way | Needs | Gives | Costs |
| --- | --- | --- | --- |
| Scripted: the story says when a job starts and how it ends, the agent as actor | Nothing | Deterministic, replayable | The author writes the outcomes, and dynamic uploads, by hand |
| Policy: a `/_twin` rule, such as "jobs matching X pass after 30 s" | Nothing | A backend that triggers a build and waits just works | A default by another name; it has to be asked for, like a fault |
| A real `buildkite-agent` pointed at the twin | The agent binary | Real commands, plugins, hooks, in-job subcommands; the highest fidelity for the Agent API | Wall clock, not deterministic as it runs |

A real agent's calls are API writes, so they are events: a real run could be recorded once and replayed as a scripted story. Untested.

Hosted agents: at the API they are a queue with a hosted flag. Whether to model that queue, and not the machines, is open.

### Milestones, as a first guess

1. Engine extraction, a lab org, a capture rig with a recording proxy between a real agent and real Buildkite.
2. Organisation, tokens and scopes, pipelines, clusters and queues, over both APIs.
3. Builds and jobs, scripted and by policy, with build webhooks.
4. The Agent API: a real agent registers, runs jobs, uploads steps, logs, artifacts, meta-data and annotations.
5. Flow control: concurrency, targeting, retries, timeouts, lost agents, conditionals, matrix.
6. The GitHub link both ways, then faults, OIDC tokens, schedules, autoscaler metrics.

Which of 3 and 4 comes first depends on what the consumers at hand use.

### Consumers to test with

- `buildkite-agent`: the runner, and the CLI inside a job (`pipeline upload`, `artifact`, `meta-data`, `annotate`).
- `bk`: the laptop CLI, over REST and GraphQL. Older versions had `bk local run`, which ran a pipeline with no buildkite.com and became `bkl`: prior art for a small Agent API server. Whether today's `bk` has it wasn't confirmed.
- The Terraform provider, `go-buildkite`, the Kubernetes agent stack, the AWS elastic stack's scaler.

### Open questions

- Which surfaces the consumers at hand use.
- How much of the Agent API to take from docs, and how much from the proxy's captures.
- Streaming dispatch: left out at first, or needed for a current agent to behave as usual.
- Whether a lab org on the free tier can make every capture, clusters and hosted queues included.
- The shared log question above, which the GitHub link forces.

## Where an agent runs

The twin's claim is the API and the Agent API. An agent as a plain process on the host exercises both fully, so the twin's fidelity doesn't depend on where the agent runs. What isolation buys is the job's surroundings: a Linux machine on any host, and a sandbox.

Setting an agent up is small: one binary, the twin's Agent API address as its endpoint, and a token from the seed world. The twin could print the command at startup, or start the agent itself when the binary is on the machine, as it finds `git`.

| Where | Needs | For | Against |
| --- | --- | --- | --- |
| On the host | The agent binary | Nearly no setup; the Docker Compose plugin works with the host's Docker, with no Docker in Docker; testable in CI with the binary pinned in the flake | Jobs run on the user's machine, in its operating system |
| A Lima template | Lima | A real Linux VM with the agent and Docker inside, close to an EC2 agent; one YAML file and a provisioning script | Strongest on macOS, weaker on Windows; probably untestable in CI (nested virtualisation), so checked by hand and can rot |
| A Compose template | Docker | Familiar; the agent in a container with the host's socket | Needs Docker; the socket mount is its own mess |
| An emulated machine in the binary | An image file | No Docker and no VM anywhere; could make real job execution deterministic | Below |

The lean so far: templates live in `examples/`, the twin never manages a VM, and the host tier gets the real test. Not decided.

Two things need the network or the other twin: plugins are fetched by `git clone` from GitHub (the GitHub twin's git, or a pre-filled plugin cache), and images are pulled from registries (the twin's container registry could serve them).

### An emulated machine, in WASM or in Go

The idea: Linux inside the single binary, slow and with no operational cost. What was found, none of it run:

| Option | What it says it is | Note |
| --- | --- | --- |
| `goccy/go-linux` | A Linux machine in a Go process: emulated arm64, runs OCI images, no cgo, root or hypervisor | Closest to the idea; new; a known author |
| `markkurossi/riscv`, `glycerine/riscv-emu-golang`, a Go port of TinyEMU | RISC-V emulators in Go that boot Linux; the second aims at deterministic execution for simulation testing | New, and RISC-V's userland is thin |
| `container2wasm` with `wazero` | A container image made into WASM (Bochs for x86-64, TinyEMU for RISC-V), run by a pure Go WASM runtime | Mature emulators and the only x86-64 guest; two layers of slowdown; calls itself experimental; networking under `wazero` unconfirmed |
| Linux compiled to WASM | 2025 ports for browsers and Node | Not ready outside a browser |

For: it fits how the twin ships (the emulator compiled in, the image an optional file found at runtime), and an emulated machine on the simulated clock with a seeded source could replay a real job exactly, which neither Docker nor a VM can.

Against: no benchmarks were found, and tens of times slower than native is likelier than ten; a compile or an install inside would hurt. Docker inside an emulated guest is very slow if it works at all, and the Docker Compose plugin is in most pipelines. It adds nothing to the twin's own fidelity.

A spike would settle speed and whether determinism holds: boot one, point an agent at the twin, time a trivial job and a real one.

## GitHub Actions, and what it shares

Not started. Self-hosted: the same move may work, since the official runner is open source and an unofficial project (`runner.server`) implements the service side for it; the protocol is undocumented. GitHub-hosted runners are the one place the twin would have to supply machines; their images are tens of gigabytes, mostly x86-64. A cheap way round: let a self-hosted runner registered with the twin claim the `ubuntu-latest` label.

What the two might share is thin: the ways a job gets run (scripted, policy, real), logs in the blob store, leases and timeouts on the clock. Dispatch rules and protocols are each service's own. Whether that is worth a shared package is open.

## Slack

Believed simpler at its core and longer in its tail: hundreds of Web API methods, the Events API with its acknowledgement and retry rules, Socket Mode, interactivity (block actions, modals, slash commands), rate tiers per method. One API, so no agreement suite; other relations may stand in (the Web API against event payloads). No maintained machine-readable spec is known, which weakens generating the shape.

A human is an actor like any other: "Alice clicked Approve" is an event, so the story builder or `/_twin` can play the human and tests stay headless.

## A UI

Put off for all three. Two different things go by the name:

- An inspector: the event timeline and the projection's state, the same for every twin, for debugging.
- A likeness of the service's own UI, with forms that post through the same command handlers. More work, and its fidelity is another axis.

Which, if either, and when, is open.

## Sources

Read 2026-12-24.

- Buildkite: [Agent API](https://buildkite.com/docs/apis/agent-api), [Stacks API](https://buildkite.com/docs/apis/agent-api/stacks), [job dispatch](https://buildkite.com/docs/agent/self-hosted/configure/job-dispatch), [network requirements](https://buildkite.com/docs/agent/self-hosted/security/network-requirements), [REST API](https://buildkite.com/docs/rest-api), [CLI](https://buildkite.com/docs/platform/cli), [bkl](https://pkg.go.dev/github.com/lox/bkl)
- Actions: [runner.server](https://github.com/ChristopherHX/runner.server), [github-act-runner](https://github.com/ChristopherHX/github-act-runner)
- Emulators: [go-linux](https://github.com/goccy/go-linux), [markkurossi/riscv](https://github.com/markkurossi/riscv), [riscv-emu-golang](https://github.com/glycerine/riscv-emu-golang), [the TinyEMU port](https://www.jtolio.com/2026/01/tinyemu-go/), [container2wasm](https://github.com/container2wasm/container2wasm), [Linux's WASM port](https://lkml.iu.edu/2511.0/00248.html)
