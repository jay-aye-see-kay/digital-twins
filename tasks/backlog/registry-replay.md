# Replaying a registry's recordings

`internal/fidelity` replays recordings against the API origin only. Milestone 8 isn't at 100% until requests to the container and npm registries are recorded and the twin answers them the same ([milestone scopes](../../docs/milestones-scope.md)), and none of cards 218 to 220 adds that: 218 keeps raw captures with "no replay yet". Found by card 199.

To build before 219's captures can count: a recording that names its origin, the normaliser's rules for a registry (digests are content and compare by value; tokens, tickets and upload session IDs don't), a seed with the packages a capture reads, and the score's block for the protocol.
