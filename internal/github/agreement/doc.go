// Package agreement holds the metamorphic tests that the twin's GraphQL and
// REST APIs agree about the same world (card 012, docs/api-agreement.md).
//
// Both APIs render one projection, so for any viewer they must show the same
// entities with the same IDs, node IDs, URLs, timestamps, counts, order and
// permissions. The tests ask the real HTTP server (internal/server) over both
// APIs, as every kind of viewer, map each representation onto a common
// model (a fact per row), and compare. A difference nobody declared fails.
// The suite runs as several test packages, which go test runs as processes
// side by side (card 059): this package holds the harness, as non-test code
// so that they can share it, and the checks of the whole suite; each of
// shards/<name> compares the entities that name it (shards.go). Only test
// binaries import it. The format of the files the tests record for the
// mutation harness is the cellfile package (docs/mutation.md).
package agreement
