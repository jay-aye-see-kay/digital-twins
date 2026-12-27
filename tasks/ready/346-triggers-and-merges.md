# 346: The other triggers, and a pull request merged another way

Depends on: 338, 343

## Goal

A workflow on any event that the twin has starts its runs, a schedule too; a pull request whose commits reach its base is merged; an App reads what is public.

## Context

[The review](../ideas/actions-review-2026-12-27.md), findings 3, 5, 6, 7, 8 and 11; card 13 of [the Actions cards](../backlog/actions-cards.md); [Apps' public reads](../backlog/apps-public-reads.md).

## Done when

- [ ] 6: `watch`, `fork`, `public` start runs, and `schedule` does by the simulated clock, with a cap on what one clock move may make that says what it left out; `workflow_run` chains and `pull_request_target` as far as the pages say, and the rest named as missing, never a silent empty list.
- [ ] 5: a pull request whose head becomes reachable from its base by a push or another merge is merged, with who, when and which commit, the `closed` delivery, the timeline and the runs, as the page and any capture say; not for a head that never had commits of its own.
- [ ] 7: an App without a permission reads the public repositories' resources whose pages say so, over REST and as far as is known over GraphQL; the backlog note goes.
- [ ] 3: a repository just made can be written to on the default clock, or the refusal names the setting and the way on.
- [ ] 8: a consistency setting holds back runs and their checks after a push.
- [ ] 11: the `push` delivery of a branch made from another branch's commits is sent, if a page or a capture says what it holds.
- [ ] The docs and `docs/releases/v0.0.9.md` say what changed. `mise run verify`, `gen:check` and `contracts` pass; `mise run fidelity` 0 unexplained, no recording changed. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
