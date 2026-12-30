# Lazy mergeable

push-lag's first read of #9 (009), 18 s after it opened with no read in between and a second after a push, had `mergeable` `null` with the old head, where the other two pushes' reads at the same moment had the old `true` ([consistency](../../docs/consistency.md#the-push-lag-captured), declared). GitHub's docs say it computes mergeability in the background when it is asked for, so a pull request nobody has read may have none yet. The twin's `mergeable` system works it out in the tick of every move, so nothing depends on reads.

A capture that opens a pull request, waits a minute without reading it, then reads `mergeable` (and does the same after a push) would settle whether a read starts the job. If it does, the read side could hide `mergeable` until a read plus `mergeable_delay` for a pull request not read since its last move; that makes reads change state, which the twin avoids, so it would need its own write or a per-read rule.
