# More twins: what is still open

> An exploration from 2026-12-23 and 24 of what a second and third twin would take. [Buildkite's](../../docs/buildkite.md) and [npm's](../../docs/npm.md) are built since, on one engine, in this repository, and [Slack's](../../docs/slack.md) is designed. What is here is what none of them settled. Nothing here is decided. Facts about other projects were read on the web on those two days and not tried.

## Where an agent runs

The twin's claim is the API and the Agent API. An agent as a plain process on the host exercises both fully, so the twin's fidelity doesn't depend on where the agent runs. What isolation buys is the job's surroundings: a Linux machine on any host, and a sandbox.

Setting an agent up is small: one binary, the twin's Agent API address as its endpoint, and a token. The twin could print the command at startup, or start the agent itself when the binary is on the machine, as it finds `git`.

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

## Slack

Designed since ([the Slack twin](../../docs/slack.md)). What was believed before:

Believed simpler at its core and longer in its tail: hundreds of Web API methods, the Events API with its acknowledgement and retry rules, Socket Mode, interactivity (block actions, modals, slash commands), rate tiers per method. One API, so no agreement suite; other relations may stand in (the Web API against event payloads). No maintained machine-readable spec is known, which weakens generating the shape.

A human is an actor like any other: "Alice clicked Approve" is a write, so the story builder or `/__control` can play the human and tests stay headless.

## A UI

Put off for all three. Two different things go by the name:

- An inspector: the rows, and perhaps [a list of past writes](../../docs/one-state.md#what-we-keep-and-what-went), the same for every twin, for debugging.
- A likeness of the service's own UI, with forms that post through the same command handlers. More work, and its fidelity is another axis.

Which, if either, and when, is open.

## Sources

Read 2026-12-24.

- Buildkite: [Agent API](https://buildkite.com/docs/apis/agent-api), [network requirements](https://buildkite.com/docs/agent/self-hosted/security/network-requirements)
- Emulators: [go-linux](https://github.com/goccy/go-linux), [markkurossi/riscv](https://github.com/markkurossi/riscv), [riscv-emu-golang](https://github.com/glycerine/riscv-emu-golang), [the TinyEMU port](https://www.jtolio.com/2026/01/tinyemu-go/), [container2wasm](https://github.com/container2wasm/container2wasm), [Linux's WASM port](https://lkml.iu.edu/2511.0/00248.html)
