# Fidelity declarations register themselves

Every card with divergences to declare adds a line to `internal/fidelity/declarations.go`'s `Declarations()`, a `slices.Concat` of each `declarations_NNN_*.go`'s function, so cards worked in parallel conflict on it even when their own declarations are in files of their own.

A small generator (run by `mise run gen`, writing only what changed) could collect every `func xDeclarations() []Declared` in `internal/fidelity` into a `declarations_gen.go`. A card then adds its file and nothing else; a conflict can only be in generated code, which the `.gitattributes` rule settles (take either side, `mise run -f gen`).

Order matters: the first matching declaration explains a divergence. So the generator would need a stable order (file name, then declaration order), and a test would say where order still has to be chosen by hand. Measure first how many conflicts are in this list rather than in shared code.

The other lists this idea named are done without a generator: the projection's features (card 160) and the agreement suite's entities and shards (card 161).

Measured by card 240: none of the 150 commits before it touched `declarations.go`. Not a hotspot now; leave it until captures bring declarations back.

Measured again on 2026-12-24: none of the 326 commits before it touched `declarations.go` either. Still not a hotspot.
