# 163: Docs that cost less to read

Depends on: 159, 160, 161, 162

## Goal

An agent picking up a card reads what is true now, once, and doesn't pay for history.

## Context

The docs are 1.2 MB, and the median feature commit touches 8 docs or task files. `milestones.md` is 27 KB, was edited in 124 of 296 commits, and repeats numbers `mise run fidelity` prints. AGENTS.md is 27 KB, loaded into every session, and about half of it is a long index of the docs. Git and `tasks/done/` already keep the history.

## In scope

- **`tasks/milestones.md`**: a short table (milestone, status, scope link, what is left, next cards) with no per-card history and no scores. A card no longer edits it when it finishes, only when a milestone's status changes; the workflow in `tasks/README.md` and AGENTS.md says so.
- **AGENTS.md**: one short line per doc in the index. The rules and decisions keep their meaning.
- **`docs/`**: remove card-by-card history, dated score snapshots, and a fact's second and third copies, leaving a link to the one home. State what a doc is the home of where that isn't obvious.
- **What a feature card must update** in the docs, written down in one place, as short as it can be.

## Out of scope

Dropping evidence: what was captured, where, what is believed, and open questions all stay. `docs/initial-brief.md`, `docs/releases/` and `tasks/done/` are records, and aren't edited. Card numbers in Go comments.

## Done when

- [ ] `milestones.md` is under 5 KB and AGENTS.md under 18 KB.
- [ ] Every link and anchor in AGENTS.md, `docs/` and `tasks/ready/` resolves, and so does every doc anchor named in Go comments that resolved before.
- [ ] No captured or believed rule, capture reference or open question is lost: the Outcome says how that was checked.
- [ ] `mise run verify` passes.
