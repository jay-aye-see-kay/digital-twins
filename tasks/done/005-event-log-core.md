# 005: Event log core

Depends on: 001, 002

## Goal

The event log: event types for the organisation domain, the one append function, and loading and saving the log as JSONL. Later domains add their own event types (pull requests in card 017).

## Context

See "Architecture rules" in [AGENTS.md](../../AGENTS.md): events record causes, never effects; one append function for every source; every event has a sequence number and an actor; references are validated on load. The events come from the causes in [domain.md](../../docs/domain.md).

## In scope

- An event envelope: sequence, timestamp, actor, type, payload.
- Event types for the causes in domain.md's organisation domain (user created, org created, member invited, invitation accepted, member role changed, membership made public, repo created, visibility changed, collaborator added, App installed, and so on), and a pattern that later domains follow.
- The append function: assigns the sequence, stamps the timestamp from a clock passed in, validates, records. For now the clock can be a minimal interface; card 006 builds the real one.
- Validation against the log so far: references exist, the actor exists, the cause is allowed (e.g. no collaborator with a permission the repo's owner can't grant, if GitHub forbids it), timestamps never decrease as the sequence rises.
- JSONL round trip, with load failing loudly on invalid events.
- Deterministic IDs derived from the sequence (database IDs, and node IDs in GitHub's format per domain.md).

## Out of scope

- The projection and SQLite (card 007), the clock modes (card 006), HTTP.

## Done when

- [ ] Event types cover the causes in domain.md, or the Outcome lists what's deferred.
- [ ] Tests cover append, validation failures, JSONL round trip, and ID determinism.
- [ ] `mise run check` passes.

## Outcome

Built:

- `internal/eventlog`: the envelope (`Seq`, `At`, `Actor`, `Payload`), `Log` with one admission path shared by `Append` and `Load`, deterministic JSONL `Save` and strict `Load` (unknown fields, gaps, decreasing or sub-second timestamps and bad references fail with the line number), and the `Domain` and `Clock` interfaces later cards build on.
- `internal/eventlog/orgdomain`: 25 event types for every organisation-domain cause that is in v1 (users, org profile, settings and plan, membership, repositories, forks, collaborators, Apps and installations), with validation (actor and references exist, owner or admin required, last owner stays, user-repo collaborators are write only, archived repos are read-only) and an index that answers `Permission`, `CanRead` and `ActorExists` for later domains.
- `internal/ids`: database IDs from the sequence and node IDs in GitHub's MessagePack format, checked against real test-org IDs.

Decisions are in [docs/event-log.md](../../docs/writes.md), linked from AGENTS.md. Main ones: `Clock` is a single `Stamp()` method for card 006 to satisfy; domains own their validation state and a new domain is a new package implementing `eventlog.Domain` (card 017 takes the `*orgdomain.Domain`); references are logins and `owner/name`, case-insensitive; the harness actor `twin` makes plan changes; bots get a coarse permission from their installation.

Deferred: commits pushed (needs commit content; `RepoCreated.AutoInit` stands in), repository delete, rename and transfer (not in v1), billing managers, `internal` visibility, teams. New backlog ideas: `collaborator-invitations`, `app-bot-permissions`.

For later cards: 006 should implement `eventlog.Clock.Stamp` and may add its own read-only `Now`; 007 can consume `Log.After(seq)` and should mirror the same default settings (base permission `read`, members can create repositories) and `RepoCreated.Branch()`; 009's builder should call `Log.Append` with `Draft.At` set. No card needs correcting.

### Review follow-up

- `Clock` is now `Now()` plus `Advance()` (called only after a successful append), so rejected events don't move a stepping clock. `Log.Subscribe` adds observers for card 007, called before recording; an error rejects the event. `Load` is a constructor and returns no log on error. The single-writer rule is documented on `Log` (no mutex).
- Believed rules are labelled `believed:` in code; org defaults are in `defaultOrgSettings`. A removed member keeps their direct grants (believed, tested). Forks record their parent (`Domain.Parent`) and can't go into the source's owner.
- **Deferred to card 006:** future-dated events are to be held in a schedule and sequenced when the clock reaches them, not admitted early (reasoning in [docs/event-log.md](../../docs/writes.md)). 005 does not implement the schedule; until 006, seeds must not contain events later than the clock. Card 006 should also load future-dated seed events into that schedule.
