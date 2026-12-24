# 280: Replaying a registry's recordings

Depends on: none

`internal/fidelity` replays recordings against the API origin only. Milestone 8 isn't at 100% until requests to the container and npm registries are recorded and the twin answers them the same ([milestone scopes](../../docs/milestones-scope.md)), and none of cards 218 to 220 adds that: 218 keeps raw captures with "no replay yet". Found by card 199.

To build before 219's captures can count: a recording that names its origin, the normaliser's rules for a registry (digests are content and compare by value; tokens, tickets and upload session IDs don't), a seed with the packages a capture reads, and the score's block for the protocol.

## Done when

- [x] A recording names its origin, and the replay sends it to that origin of the twin.
- [x] The normaliser's rules for a registry, with tests: digests compare by value; tokens, tickets and upload session IDs don't.
- [x] The fidelity report has the protocol's block, empty until 219's captures.
- [x] Exercised offline by a recording made from the twin itself, kept out of `recordings/` and never counted as evidence.
- [x] `mise run verify` passes; `mise run fidelity` 0 unexplained, and any recording that moves is explained. Never run `mise run mutants`: the Outcome says whether the card changes what the agreement suite selects, samples or skips.

## Outcome

Built, in `internal/fidelity`; how it works and what a capture has to write down are in [fidelity: a registry's exchanges](../../docs/fidelity.md#a-registrys-exchanges).

- **Origins** (`origins.go`, `replay_registry.go`): each step names its origin, not the recording, as 219's run mixes REST with both registries. Nothing means the API, so no existing recording changed and `RecordingVersion` stays 14. The replay serves the registries at GitHub's addresses, with a blob store, only for a recording that uses them. A registry's 501 counts as "not implemented", and so does a later step that needed the token or `Location` it didn't give.
- **Normaliser** (`normalise_registry.go`): by value but for tokens, tickets, upload sessions and GitHub's own times. Digests are now left alone over the API too; no capture so far holds one.
- **Seed** (`lab/packages.go`): the lab with seven packages and tokens with the packages scopes on top, chosen by a scenario's `Packages`. It is kept out of the lab itself, as the test org has none of them.
- **Score** (`protocol.go`): 17 container and 9 npm requests in scope, each to be recorded as a viewer who may and one who may not. Milestone 8's block says 0 of each, and MET now needs them all.
- **Exercised offline** by `testdata/synthetic/registries.jsonl`, made from the twin and replayed against another with other random values: no divergence, and a changed digest, a refused token and a declined one each show. Its header says `synthetic`, and `loadRecording`, which everything that scores or counts reads through, refuses it.

**For the cards after:**

- **218 and 219** need the capture library to send to the two registries: `scripts/capture/lib.sh` knows the API's origin only, sends JSON, and saves a request's body parsed, which a manifest's digest doesn't survive. The formats to write are in the doc. Its dry run has no registry origins either.
- **218** can be normalised, but not replayed: the seed lacks the public packages, and a blob over 64 KiB can't be told inline.
- **219** sets `Packages: true` and `Milestone: 8`, and replaces the chapter's made-up packages with what the organisation held. No App's persona has `packages` in the seed. A 403 on most container requests takes a token for another repository; the 401 challenge counts as a refusal too.
- **277** drops the version this card didn't need to bump.

**Not checked by MET**: the `registry_package` deliveries, as the scope doc says.

The card doesn't change what the agreement suite selects, samples or skips.

`mise run verify` passes. `mise run fidelity`: 96.3% of 562,699 values, 0 unexplained; no recording moved.
