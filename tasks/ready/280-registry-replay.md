# 280: Replaying a registry's recordings

Depends on: none

`internal/fidelity` replays recordings against the API origin only. Milestone 8 isn't at 100% until requests to the container and npm registries are recorded and the twin answers them the same ([milestone scopes](../../docs/milestones-scope.md)), and none of cards 218 to 220 adds that: 218 keeps raw captures with "no replay yet". Found by card 199.

To build before 219's captures can count: a recording that names its origin, the normaliser's rules for a registry (digests are content and compare by value; tokens, tickets and upload session IDs don't), a seed with the packages a capture reads, and the score's block for the protocol.

## Done when

- [ ] A recording names its origin, and the replay sends it to that origin of the twin.
- [ ] The normaliser's rules for a registry, with tests: digests compare by value; tokens, tickets and upload session IDs don't.
- [ ] The fidelity report has the protocol's block, empty until 219's captures.
- [ ] Exercised offline by a recording made from the twin itself, kept out of `recordings/` and never counted as evidence.
- [ ] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.
