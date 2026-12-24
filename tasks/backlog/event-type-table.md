# One row per event type

> A new event type is named in five or six lists besides its domain, each guarded by its own test. Card 159 did this for operations.

Whoever adds an event type decides, each in another file:

- which projection feature applies it (`TestEvery...EventTypeIsHandled`);
- its `updatedAt` bump rule (`TestEveryEventTypeHasABumpRule`, in `orgproj` and `prproj`), and the agreement suite's `bump_test.go`;
- the webhook families it causes, or why it is silent (`internal/webhook/silent.go`, `TestEveryEventTypeHasARow`);
- that it changes none of REST's constants (`internal/github/rest/constants.go`'s safe lists, `TestConstantsNameTheirLimit`), as a string, in `accountSafe` and `repoSafe`, which are the same list today;
- its line in a domain doc ([pull request events](../../docs/pull-request-events.md)).

Each list is a decision someone has to make, so none can be derived from another: the tests that fail on a missing row are the point. What is accidental is that they are five files in four packages, found one failing test at a time, and that 14 of the 87 commits before card 240 changed `silent.go` or `constants.go`, six of them both.

An option, as `optable` is for operations: one table of event types, a file per domain, union-merged, with a column for each decision (`type | bump | webhook | constants`), loaded by a package the projections, `webhook` and `rest` read. A cell says the rule or why there is none. The handlers stay where they are; the table only says that a decision was made. Start with the two columns that are plain lists today (silent with its reason, and safe for the constants), and leave the bump rules, which are code, for a second step.

Risk: medium. The guards are tests, so a wrong move fails loudly, but `prproj` and `prdomain` are where most cards work, so do it between cards.

Measured again on 2026-12-24: of the 326 commits before it, 22 changed `silent.go` and 24 `constants.go`, so it is still where cards meet. Not taken in a health pass: the two lists are read by `webhook` and `rest`, where cards were being worked at the time, and moving them to a table is a change to both packages' guards at once. What blocks it is only a gap between cards.
