# What the registries' probe says the twin should change

> Found by [card 218](../done/218-probe-public-registries.md), which changed no behaviour. Steps are the files of `captures/20261225T053648Z-registries`; GitHub's words are in [packages](../../docs/packages.md#captured).

|  | GitHub | The twin today | Where |
| --- | --- | --- | --- |
| K10 | 404 `MANIFEST_UNKNOWN`, `OCI index found, but Accept header does not support OCI indexes`, with no `Accept`, `*/*` or only Docker's manifest type (007 to 009); `OCI manifest found, …OCI manifests` for a platform's (012 to 014) | No `Accept` and `*/*` get the manifest; another type is a 501 | `manifest` and `accepts` in `internal/github/registry/container/pulls.go` |
| K11 | `/v2/_catalog`: 401 `UNAUTHORIZED` with `/v2/`'s challenge. No token: `authentication required`, without the two headers a repository's 401 lacks (024). One to pull a public image: `unauthenticated: User cannot be authenticated with the token provided.`, with them (025) | 501 | `route` in `internal/github/registry/container/container.go`; `challenge` in `signin.go` |
| K16, no token | A public package's packument, `GET` and `HEAD`: 401 `authentication token not provided` (031 to 033). One that isn't there stays a 404 (039) | 501 | `Authorise` in `internal/projection/pkgproj/access.go`; `refusal` in `internal/github/registry/npm/installs.go` has the words already |
| K16, a token nobody issued | The same: 401 `unauthenticated: User cannot be authenticated with the token provided.` (035 to 037) | 501 | `bearer` in `internal/github/registry/npm/installs.go` |
| ghcr's `Strict-Transport-Security` | `max-age=63072000; includeSubDomains; preload` (002) | The API's: `max-age=31536000; includeSubdomains; preload` | `New` in `internal/github/registry/container/container.go` |
| A blob's 307 | `Content-Type: application/octet-stream` (019) | None | `blob` in `internal/github/registry/container/pulls.go` |
| The end of an error, the tags and `/token`'s answer | A byte more than the JSON, by `Content-Length` (002, 005, 007, 031, 039), so probably a newline | No newline | `write` in `container/container.go`; `writeError` in `npm/npm.go` |
| The type of npm's errors, and of the bad bearer's 403 | `text/plain; charset=utf-8` (031 to 033, 035 to 037, 039; 027) | `text/plain` | `writeError` in `internal/github/registry/npm/npm.go`; `mediaText` in `internal/github/registry/container/container.go`, which `404 page not found` has too, whose charset wasn't noted |
| `Accept-Ranges` on a manifest's 200 and a blob's `HEAD` | None (010, 015, 018). Only where a blob's redirect leads has it: `bytes` (021) | `bytes` on all of them, from `http.ServeContent` | `Blob` in `internal/github/registry/registry.go`, which serves the redirect's bytes too |

`bearer` is asked for every request, writes and missing packages too, so its change goes further than what was seen: say so, or keep the rest refused.

K10 changes what a client sees most: `curl` with no `Accept` stops getting a manifest. The tests that say otherwise are in `container/pulls_test.go`, `npm/installs_test.go`, `npm/client_test.go`, `npm/publishes_test.go`, `registry/origins_test.go` and `pkgproj/npm_test.go`. Those that expect `text/plain` alone are in `container/signin_test.go`, `npm/installs_test.go`, `npm/publishes_test.go`, `registry/origins_test.go` and `registry/faults_test.go`. The [synthetic recording](../../docs/fidelity.md#a-registrys-exchanges) asks for manifests with no `Accept` and for the catalog, so it is made again.

**Not evidenced**, so still refused by name or believed:

- K10: a manifest of Docker's types, `application/*`, `q`, a list with the right type among others, and a `HEAD`.
- K11: a token with the scope `registry:catalog:*`, and one nobody issued.
- K16: a revoked or expired token; a bad token for a package that is private or isn't there; no token for a private one; a tarball or dist-tags; a write with a bad token.
- Differences to leave: GitHub's registry token has its repository and time in it, and another is given each time (003, 029), where the twin's is opaque and the same. Its blob URLs end (020), but how long they last and what an ended one gets weren't seen (K7).
