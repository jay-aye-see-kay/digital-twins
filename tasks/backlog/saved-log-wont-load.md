# A saved log that doesn't load

`GET /_twin/events` should always give a seed. Two ways it doesn't, in the engine (`internal/eventlog`, `internal/clock`), so in every twin. Found reviewing card 302, on Buildkite's.

**A scheduled event that a live one made invalid.** It is dropped only when its time comes, and until then it is saved, and rehearsed with whatever is scheduled next:

1. Schedule a revocation: `POST /_twin/events` with `{"at":"2026-01-01T02:00:00Z","actor":"twin","type":"api_token_revoked","payload":{"token":"alice-token"}}` at 01:00. 200.
2. Revoke the token now: `DELETE /v2/access-token` with it. 204.
3. Schedule anything else: 422, `line 1: scheduled event refused: scheduled event 1 (api_token_revoked at 2026-01-01T02:00:00Z) would be refused when due: event 12 (api_token_revoked): invalid event: token "alice-token" is already revoked`. The event refused isn't the one sent.
4. Load what `GET /_twin/events` gives: `seed: line 12: scheduled event refused: it would be refused when due: …`, and on a clock past 02:00, `seed: line 12: event 12 (api_token_revoked): invalid event: …`.

Once the clock reaches 02:00 the event is in `/_twin/dropped`, and all is well. `token_revoked` on GitHub's twin is the same. To decide: drop an event as soon as a live one makes it invalid (another live one could make it valid again), save it marked or not at all, or only judge the event being scheduled and not those before it.

**A year past 9999.** `POST /_twin/clock` takes `{"set":"9999-12-31T23:59:59-12:00"}`, and the clock is then `10000-01-01T11:59:59Z`. An event is recorded at that time, which no JSON time can hold when it is read back. `clock`'s `wholeSeconds` and `AdvanceBy` could refuse it.
