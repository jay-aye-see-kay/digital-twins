# The capture tests pass from Go's cache when only a script changed

`scripts/capture/registries_test.go` runs `lib.sh`, `registry.jq`, `redact.jq` and `registries.sh` through bash, so Go doesn't know that the test reads them. After a change to a script alone, `mise run t -- ./scripts/capture` and `mise run verify` can print a cached `ok`. Until then: `mise run t -- ./scripts/capture -count=1`.

`newRig` could read each script it runs with `os.ReadFile`, which puts them in the cache's key. Any other test that runs a script of the repository's has the same gap.
