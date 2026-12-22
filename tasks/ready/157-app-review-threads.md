# 157: Write and resolve review threads as Apps

Depends on: 155

## Goal

A bot can participate in a diff discussion and consumers can see the same blocking or resolved thread.

## Context

Reuse [GraphQL review mutations](../done/122-graphql-review-mutations.md), existing REST diff positions, thread events and `docs/app-writers.md`.

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Cover standalone inline comments, pending review threads, replies, supported edits and deletions, and GraphQL resolve/unresolve. Preserve real diff validation and outdated anchors on push.
- Exercise bot-created and human-created threads with separate authors and resolvers. Distinguish permission to reply from permission to resolve; do not invent REST equivalents or guess unsupported cross-actor rules.

## Out of scope

New diff formats, team request semantics and automatic merge policy.

## Done when

- [ ] REST comments and GraphQL threads agree on authors, replies, review linkage and positions. GraphQL reports resolution state and resolver where supported.
- [ ] Own, other actor, read-only and invalid-anchor cases have explicit expectations; denied writes leave replay unchanged. Human thread behaviour still passes.
