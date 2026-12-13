# GitHub's shared cache on anonymous reads

GitHub answers an anonymous REST read from a shared cache for a while after a change. In `org-writes-repo-1`, admin made `cap-writes` private (015), and an anonymous `GET /repos/ghtwin-lab/cap-writes` 7 s later (016) got the public 200 that the read before the change had got (013). The Date and weak ETag were the old ones, and the response said `cache-control: public, max-age=60`. The twin answers from the projection, so it says 404. The fidelity replay declares the step under `causeSharedCache` (`internal/fidelity/declarations_049_org_writes.go`).

Modelling it would be a consistency toggle in `/_twin/consistency` ([consistency settings](../../docs/consistency.md)), off by default like the others. While it is on, an anonymous GET answered within `max-age` of an identical anonymous GET gets that earlier answer back unchanged.

Open questions, for a capture to settle:

- Is the cache keyed on the path alone, or on the `Accept` and `X-GitHub-Api-Version` headers too?
- Does it apply to every anonymous GET or only to some routes? So far it was seen on `repos/get` only.
- Does a token-authenticated read ever see it? Those answers say `cache-control: private`, so believed not.
- Does a write by anyone flush it early? In 016 the answer was still stale 7 s after the change, so not at once.

A capture with an anonymous read every few seconds for 70 s after a visibility change would answer most of these.
