# 040: The REST API root

Depends on: none

Needs test org: no. Recording `GET /` as each persona is card 044, with the script this card wrote.

## Goal

`GET /` (`meta/root`) answers as GitHub's API root does, so `gh auth status` reports the twin's viewer as logged in, with scopes.

## Context

Found 2026-12-02, pointing the `gh` CLI at the twin (card 041). `gh auth status --hostname github.localhost` says "The token in GH_TOKEN is invalid. Error: HTTP 501: not implemented (http://api.github.localhost/)". gh runs `query UserCurrent{viewer{login}}`, which works, and then `GET /` to read `X-OAuth-Scopes` off the answer. The twin's route table has `meta/root` answering not implemented (`internal/github/rest/routes_gen.go`).

On GitHub the root is a fixed object of URL templates (`current_user_url`, `repository_url`, …) rooted at the API's origin, with the usual auth, rate-limit and scope headers. Other consumers call it too, as a cheap auth and scope check or a health probe.

## In scope

- Record `GET /` anonymously and as alpha, admin and charlie: status, every header (`X-OAuth-Scopes`, `X-Accepted-OAuth-Scopes`, rate-limit resource and cost), body and ETag. Also `HEAD /` if a consumer uses it, and a bad token.
- Serve it through ogen like other implemented operations. The body is a documented constant rooted at `-api-url` or the origin each request reached, like other REST URLs ([REST organisation domain](../../docs/rest-organisation.md#decisions)). Add its line to `accepted_scopes.txt`.
- Docs: a line in [server.md](../../docs/server.md) or [rest-organisation.md](../../docs/rest-organisation.md).

## Done when

- [ ] `gh auth status --hostname github.localhost` against the twin shows alice logged in, with her token's scopes.
- [ ] The capture replays with nothing unexplained.

## Outcome

Offline part done, 2026-12-02, on a machine without the test org's persona tokens. The recording is card 044.

- **Served through ogen.** `meta/root` is in `operations.txt`, `root` in `fields.txt` (all 33 templates; `authorizations_url` and `hub_url` are 2022-11-28 only, as the two descriptions have them), and `MetaRoot` in `internal/github/rest/service_meta.go` builds the body as an ordered object in GitHub's key order. The body is rooted at `-api-url` or the origin each request reached; `current_user_authorizations_html_url` is on GitHub's web origin. It is the same for every caller: anonymous, a user, an App's bot. It goes through the usual path, so it costs 1 `core`, carries the caching headers and an ETag (and a 304), and a user's token gets `X-OAuth-Scopes`. `accepted_scopes.txt` has `meta/root` with an empty `X-Accepted-OAuth-Scopes` and no 404 value. `TestAPIRoot` checks the body byte for byte against GitHub's example for both versions, plus the headers, a bad token's 401 and `-api-url`.
- **Believed, not captured.** No capture in `captures/` has `GET /`. The body and key order come from the description's example, and the headers come from the twin's rules for every other operation. Card 044 should check three things: whether `X-Accepted-OAuth-Scopes` is really empty, whether 2026-03-10 really drops the two fields, and what `HEAD` answers.
- **`scripts/capture/root.sh`** records `GET /` anonymously, as alpha, admin and charlie, and with a bad token. For each persona it also records `/rate_limit` before and after (the cost), the 2026-03-10 body, `If-None-Match` with the ETag, and `HEAD /`. `lib.sh` now sends `HEAD` with `curl -I`. The script was dry-run against the twin with stub tokens.
- **gh.** `gh auth status --hostname github.localhost` now shows alice logged in (card 041's recipe). gh prints `Token scopes` only for a token starting `ghp_` or `gho_`. The base world's `fake-token-alice` shows no scopes line. A `gho_` token issued through `POST /_twin/events` (`token_issued`) shows `Token scopes: 'gist', 'read:org', 'repo'`. This matters for card 041's test.
- **Docs.** [REST organisation domain](../../docs/rest-organisation.md) has a paragraph on `GET /`, and [raw captures](../../docs/raw-captures.md) has the script.
- **Deferred.** The twin answers `HEAD` on no route (404). That is a backlog idea, [rest-head-requests](../ready/242-rest-head-requests.md). Registering the capture as a fidelity scenario is card 044.
