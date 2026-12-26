# 329: npm: who there is, and tokens

Depends on: 321, 326

## Goal and scope

`cmd/npm-twin` and `internal/npm`: users, organisations with their teams and access, granular and session tokens, as events, a projection and a story builder. Two listeners. `/-/ping`, `/`, `/-/whoami`, and the refusals of nobody.

## Context

Card 4 of [npm cards](../backlog/npm-cards.md); the design is [the npm twin](../../docs/npm.md), its decisions accepted, and [what public repositories show](../../docs/public-ci.md) wins over it. Needs no account.

## Done when

- [x] `npm whoami` prints the user of a granular and of a session token, and npm says who isn't logged in.
- [ ] A token past its expiry, revoked, or used from another address than its `cidr` is a 401.
- [x] Each 401 of files 035 to 037, 040 and 043 to 046 is the same, but for `npm-notice` and Cloudflare's headers.
- [x] A seed loads and saves to the same bytes, and `/_twin` is the engine's.
- [x] The design doc says what was built, and each rule's label is right: documented (the page read again), observed on public repositories, or believed. What a saved log or a seed of v0.0.8 no longer loads is in `docs/releases/v0.0.9.md`.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, no recording changed to make the twin pass. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

**`npm-twin` runs, and says whose a token is.** It serves `/-/whoami`, `/-/ping` and `/` on the registry's origin, refuses nobody and a bad token by endpoint, and answers a 501 that names it for every other endpoint of both origins. What there is, the rules and how sure each is: [what is built](../../docs/npm.md#what-is-built).

**The conditions, by test**

- `TestNPMSaysWhoItIs` runs the pinned npm: `whoami` with a granular token, a session, a revoked one, one nobody issued, one for other addresses, and none.
- **The second box isn't ticked, for one endpoint.** A token that has ended, was revoked or is used from another address is a 401 wherever the words of a 401 are known (`TestATokenEnds`, `TestATokenIsForItsAddresses`, `TestRefusalsAndTheirOrder`), but for a publish. A publish with one that ended or was revoked is a 404 `Not found`: people report that of npm's registry, in [npm/cli#8976](https://github.com/npm/cli/issues/8976) and #8730, and nothing has a 401 there. It is the main use here, so the twin does what is reported. They aren't our observations, and the design says so.
- `TestAnswersAsNpmWasSeenTo` asks the twin what each of the 78 files asked npm. It answers ten, the eight of the card with O080 and O081, and those are npm's to the byte, with its headers; the rest are 501s. One header differs: a 401 with no body has a `Content-Length: 0`, which npm's, over HTTP/2, hadn't.
- `TestSeedSavesToTheSameBytes`, `TestASavedLogLoads`, `TestControlPlane`, `TestASpoiltScheduleLoads`.
- The pages that this card's rules come from were read again, at the commits the design names; the rules it doesn't touch weren't. Nothing of v0.0.8 stops loading, as it had no such twin, so `v0.0.9.md` has nothing of this.

**Corrected in the design**

- Its order had the 501 of what isn't built before the 401. A known 401 now comes first, so that a consumer's handling of a bad token can be tried on what is still to come.
- What a request that has a bad token is told, and not only one that has none.
- Two pages of npm's disagree on whether an organisation can manage a package outside its scope, and two on who gives a team access.

**Decisions**

- **A token that doesn't say when it ends, ends when npm's would**, 7 or 30 days on. A fixture that never ends would hide what npm does to CI. So on a wall clock an old seed's granular tokens have ended, which the design says; a session lasts.
- **A 401 whose words nobody has is a 501**, to nobody too: 13 endpoints, listed in a test that holds the table against the descriptions.
- **`team_access_set` is there and always refused**, as there is no package to give. The rule, the tables and their tests are whole.
- **Whether somebody pays and their two-factor mode aren't in `user_created`**: nothing reads them yet, and a field that does nothing would be a promise.
- **No UUID of a token** either: no answer shows one.
- **A request's body is read to its end and dropped**, outside the lock: without that, npm's client lost the connection on a large publish in place of its refusal.
- **Not in `twins.txt`.** A twin with no packages is of no use to whoever downloads it. `TestEveryTwinIsReleased` names it as waiting, and fails once it is in both places.

**In the engine**: `projection.On`, `ExecOne` and `ScanTime`, which Buildkite's projection had. Its own names for them are still there and call these, as card 327 is changing its projections now.

**For later cards**

- npm 5: call `orgdomain.Domain.PackagePublished` at a package's first publish, and give `developers` read-write [D15], in the domain and in `team_access`. The story builder has no `Access` yet. `twin.New` drops `engine.Held`: keep it for the writer. `unread` in `internal/npm/server` drops every body, so a publish has to go around it, and around `control.ReadBody` too. `accounts.go` identifies the caller for what needs one; a restricted package needs who is asking where nobody may ask as well, and there a bad token is nobody. Add `paid` and the two-factor mode to `user_created` as optional members.
- npm 6, 13, 14, 16: each 401 that is a 501 for want of words is in `unknown()` of `accounts_test.go`. A test fails when one gets an entry and stays there.
- npm 7: the downloads origin has none of its CORS headers or `Request-Id` yet, as all it answers is the twin's own.
- npm 8, to ship it: a line in `twins.txt`, `docker/npm-twin/Dockerfile`, its port (8084, and 8085 for downloads) and requests in `smoke-image.sh`, a seed, a part of the README, and its name taken out of `release_test.go`.
- npm 15: IDs by type need the count of tokens issued, and `tokens` keeps those revoked, with when.

**For a capture**: what a publish is told with a token that ended, was revoked, or is for another address (Q27). It is the answer a consumer of CI depends on most, and has the weakest source.

Network: `github.com/npm`'s three repositories, issues of `npm/cli` over GitHub's API, and `gen:specs`. Nothing of `registry.npmjs.org` or `api.npmjs.org`.

`mise run verify` and `gen:check` exit 0, and `contracts` 238 of 238. Fidelity total 96.3% (5258 steps, 562699 values, 20959 diverged, 0 unexplained), unmoved; no recording changed. The race detector passed on npm's server and the command. Nothing changes what the agreement suite selects, samples or skips, and no mutants were run.

### After the review

- **The 404 of a publish with a bad token has its `npm-notice`**, "Access token expired or revoked. Please try logging in again.", which the same report shows and npm's client prints. The 401s have none (believed, Q27).
- The design says that npm tries a 501 again for over a minute, and how to stop it; and that npm's own description, copied, is the exception to the rule on token shapes.
- That the downloads origin takes a request's whole body too is now tested.
- Card npm 5 has two conditions more: past the 32 MB of `control.ReadBody`, and a flag for the public origin.
