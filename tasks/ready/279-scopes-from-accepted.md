# 279: Derive REST's default scope check from the operations table

Depends on: 275

Each REST write checks its classic token's scopes by hand (`x.requireScope(answer, "repo", "public_repo")` in `createRepo`, `"delete_repo"` in `ReposDelete`, `admin:org` in the block writes), and the operations table (`internal/github/optable`) separately lists what GitHub's `X-Accepted-OAuth-Scopes` says each operation accepts. The two can drift: a card adds a write's row and forgets the check, or checks a scope the header doesn't name.

Where the header is the whole rule (most writes: any one of the accepted scopes, implications included, `orgdomain.Grants`), the handler shouldn't need to say it. `writeGate` (or the router, before the handler) could check the operation's accepted scopes from the table, answering with a per-operation default (404 for most, 403 where GitHub gives one), and a handler would call `requireScope` only for what the header doesn't capture (`public_repo` only for a public repository; `delete_repo` beside admin). A test would then pin, per write, that the check and the header agree. Needs care for the operations whose header differs on a 404 (the third column), and for reads, which today check no scope beyond what GitHub's 404s show.

## Done when

- [ ] Measured first: how many writes' hand-written checks say only what the table's accepted scopes say, and any where the two disagree today (each a finding for the Outcome, not silently changed).
- [ ] Those writes are checked from the table; a handler names a scope only for what the header doesn't capture.
- [ ] A test pins, per write, that the check and the header agree.
- [ ] No answer changes: every existing scope test passes untouched.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
