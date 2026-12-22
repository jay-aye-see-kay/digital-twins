# 153: Render bot authors and App attribution

Depends on: 150, 151

## Goal

Make a bot-authored event readable as the same resource through both APIs, including the immediate write response.

## Context

Inspect `internal/github/rest/rep_pr.go` (bot issue comments currently refused), GraphQL actor conversion, [PR model](../../docs/domain-pull-requests.md) and [association investigation](../backlog/installation-review-association.md).

No test org needed. Follow the [App writer evidence boundaries](../backlog/app-writer-live-evidence.md); use synthetic fixtures, not private data. Keep documented or inferred rules distinct from recordings.

## In scope

- Project the originating App from event identity, not the current viewer. Model Bot login, type, node identity, author association and `performed_via_github_app` where applicable. Distinguish nullable, omitted and unsupported fields.
- Use synthetic events and source-linked expectations. Where available, corroborate shapes with read-only public examples, noting date, viewer and limits; no private data or copied payloads. Separate Actions-specific behaviour from other Apps.
- Compare member, outsider and installation views. Keep private membership visibility unchanged without evidence; document the gap rather than rewriting associations.

## Out of scope

Live writes, guessing private membership, enabling commands or inferring unseen grants from public output.

## Done when

- [ ] Both REST versions and GraphQL return consistent identities for comments, reviews and replies, including after replay and token rotation.
- [ ] A human-authored control remains unchanged. No supported write can succeed then fail solely because its bot author cannot be rendered.
