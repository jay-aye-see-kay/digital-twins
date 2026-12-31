// Package cellfile is the format of the cell files the agreement tests
// write with -agreement.cells, for the mutation harness (scripts/mutants,
// docs/mutation.md) to score: one JSON line per Record, one file per test
// package of the suite (card 059). It is a package of its own so that the
// harness reads it without linking the agreement suite.
package cellfile

// CellSubtest is the name of the subtest each cell runs in when recording
// (go test numbers repeats: cell#01, cell#02, ...), so the harness can tell a
// cell's failure from one outside the matrix in go test's output.
const CellSubtest = "cell"

// Record is a cell, one comparison of the matrix: one test, step, entity, viewer
// kind, subject, variant and page size. A run with -agreement.exhaustive
// compares every variant in every page size after every change step, so it
// records the whole matrix, and any tier's selection of it can be scored
// offline by asking whether the selection holds a failed cell. A cell's
// outcome doesn't depend on which other cells run: a comparison only reads.
type Record struct {
	// Test is the top-level test.
	Test string `json:"test,omitempty"`
	// Step is the number of change steps made: 0 is the base world.
	Step int `json:"step"`
	// Entity is the entity's name.
	Entity  string `json:"entity,omitempty"`
	Viewer  string `json:"viewer,omitempty"`
	Subject string `json:"subject,omitempty"`
	Variant string `json:"variant,omitempty"`
	Size    int    `json:"size,omitempty"`
	// Verify is whether mise run verify compares the cell: the whole base
	// world, and after a change the first variant in pages of 100. Check is
	// whether mise run check does: of those, the base world's and the last
	// change's.
	Verify   bool `json:"verify,omitempty"`
	Check    bool `json:"check,omitempty"`
	Requests int  `json:"requests,omitempty"`
	Failed   bool `json:"failed,omitempty"`
}
