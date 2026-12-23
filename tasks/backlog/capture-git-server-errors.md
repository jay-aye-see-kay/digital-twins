# Capture: git server errors

> What GitHub's git endpoints answer when they fail: the status, headers and body of a 502, 503 or 504.

Card 241 answers a scripted `bad_gateway`, `service_unavailable` or `timeout` on git with the status alone and no body ([faults](../../docs/faults.md#git)). That is believed. None may be provoked, on the test org or anywhere else, so this is only settled if one comes by itself.

- Have the lab's clones and pushes keep a trace (`GIT_CURL_VERBOSE=1`, with `GIT_TRACE_CURL` to a file and the credentials redacted), so that a failure is recorded when it happens.
- From one, take: the status, the `Content-Type`, the body (git prints a `text/plain` one as `remote: ...`), `Retry-After` and `X-GitHub-Request-Id`, on `info/refs` and on `git-upload-pack`.
- Whether a pack that takes too long is a 504, or a connection that closes.
