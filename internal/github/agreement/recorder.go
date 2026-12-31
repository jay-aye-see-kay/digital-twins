package agreement

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/agreement/cellfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The cell recorder, for the mutation harness (scripts/mutants,
// docs/mutation.md). With -agreement.cells=DIR every comparison of one
// viewer and one subject (a cell) runs in a subtest of its own, so that its
// outcome is its own, and is written to DIR/<package>.jsonl, one file per
// test package of the suite (the format is cellfile.Record; go test runs each
// package in its own directory, so DIR should be absolute). With
// -agreement.exhaustive the change tests compare every variant in every page
// size after every step, not only verify's first variant in pages of 100, so one
// run records the whole matrix.
var (
	cellsDir   = flag.String("agreement.cells", "", "write every comparison cell of the agreement tests to DIR/<package>.jsonl, as JSON lines (scripts/mutants)")
	exhaustive = flag.Bool("agreement.exhaustive", false, "compare every variant and page size after every change step, not only the first variant in pages of 100")
)

var errCells = errors.New("agreement cell file")

// cells is the open cell file, or nil when not recording.
var cells *cellFile

type cellFile struct {
	mu  sync.Mutex
	f   *os.File
	w   *bufio.Writer
	err error
}

// openCells opens the package's file in -agreement.cells, if set.
func openCells() error {
	if *cellsDir == "" {
		return nil
	}
	if err := os.MkdirAll(*cellsDir, 0o750); err != nil {
		return fmt.Errorf("%w: %w", errCells, err)
	}
	f, err := os.Create(filepath.Join(*cellsDir, packageName()+".jsonl"))
	if err != nil {
		return fmt.Errorf("%w: %w", errCells, err)
	}
	cells = &cellFile{f: f, w: bufio.NewWriterSize(f, 1<<20)}
	return nil
}

// closeCells flushes and closes the cell file, reporting the first error
// any write had.
func closeCells() error {
	if cells == nil {
		return nil
	}
	cells.mu.Lock()
	defer cells.mu.Unlock()
	err := errors.Join(cells.err, cells.w.Flush(), cells.f.Close())
	if err != nil {
		return fmt.Errorf("%w: %w", errCells, err)
	}
	return nil
}

func recording() bool { return cells != nil }

// write writes a record and, with flush, writes it out at once (a panic
// ends the process before closeCells).
func (c *cellFile) write(r cellfile.Record, flush bool) {
	b, err := json.Marshal(r)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		_, err = c.w.Write(append(b, '\n'))
	}
	if err == nil && flush {
		err = c.w.Flush()
	}
	if err != nil && c.err == nil {
		c.err = err
	}
}

// topTest is the top-level test of a test's name.
func topTest(name string) string {
	test, _, _ := strings.Cut(name, "/")
	return test
}

// compareCell is compareOne and, when recording, its cell: run in a subtest
// of its own on a client of its own, so its outcome (a read's t.Errorf or
// t.Fatal included) and its requests are its own.
func (e entity) compareCell(t *testing.T, cl *client, c cast, v world.Viewer, s string, p part, rep *outcomeReport) {
	t.Helper()
	if !recording() {
		e.compareOne(t, cl, c, v, s, p.variant, rep)
		return
	}
	rec := cellfile.Record{
		Test: topTest(t.Name()), Step: cl.at, Entity: e.name, Viewer: v.Kind, Subject: s, Variant: p.variant.name, Size: p.size,
		Verify: p.verify, Check: p.verify && !cl.more, Failed: true,
	}
	finished := false
	passed := t.Run(cellfile.CellSubtest, func(t *testing.T) {
		t.Helper()
		cc := cl.client(t, cl.version, cl.pageSize)
		cc.facts = cl.facts // the conditions read for this twin state (conditions.go)
		defer func() {
			rec.Requests = cc.requests
			if !finished {
				// A t.Fatal, or a panic, which ends the process before closeCells:
				// write the failure out now.
				cells.write(rec, true)
			}
		}()
		e.compareOne(t, cc, c, v, s, p.variant, rep)
		finished = true
	})
	if finished {
		rec.Failed = !passed
		cells.write(rec, false)
	}
}

// verdictCell is verdict, in a subtest of its own when recording, so that a
// verdict's failure (which every tier runs) shows in go test's output apart
// from the cells' failures.
func (e entity) verdictCell(t *testing.T, reps []outcomeReport, requireUsed bool) {
	t.Helper()
	if !recording() {
		e.verdict(t, reps, requireUsed)
		return
	}
	t.Run("verdict", func(t *testing.T) {
		t.Helper()
		e.verdict(t, reps, requireUsed)
	})
}
