# `can_admins_bypass` of an environment

GitHub's `GET …/environments` has `can_admins_bypass` on every environment, between `updated_at` and `protection_rules` ([observed](../../docs/public-ci.md#deployments-and-environments)), which the pinned REST description hasn't. The twin doesn't send it.

- Add it to the description by `internal/github/rest/overlay.txt` once a capture of our own shows it, or move the pin to a description that has it.
- It is `true` for an environment nobody configured (observed). The create-or-update body takes it too (GitHub's current page), and an administrator's bypass of a waiting job goes with it: [a job's environment](job-environment-cards.md).
