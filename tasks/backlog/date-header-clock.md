# The Date header is the machine's

net/http writes `Date` from the wall clock on every answer, so it isn't the simulated clock's and a replay's differs. The shared cache of anonymous reads (`internal/server/cache.go`) means to keep a cached answer's `Date`, as GitHub was seen to, but never has one to keep: `TestAnonymousCache` passes only when its two reads are in the same real second, and failed once in card 202's `mise run verify`.

Set it from the twin's clock in `githubHeaders`, and in the registries' `Origin.Front`. A wall clock is then the same as now.
