# Drop the per-recording RecordingVersion stamp

Every recording in `recordings/` carries `RecordingVersion` (`internal/fidelity/recording.go`) in its header, and a card that changes the normaliser bumps the constant and regenerates every recording, so two cards that both touch the normaliser conflict on the constant and on every recording, even when their changes are independent.

The stamp guards against replaying recordings written by an older normaliser. `mise run gen` already rewrites every recording from `captures/` and writes only what changed, and `mise run verify` runs gen first, so a stale recording can't survive verify: the version adds a second, manual guard that conflicts. Drop it (or make it a hash of the normaliser's output for a fixed capture, computed, never hand-bumped), and let a test check that regenerating the recordings changes nothing, as `gen:check` does for the other generators.

Measured by card 240: none of the 150 commits before it touched the constant or a recording. It will matter again in a capture sitting, when several cards change the normaliser at once.
