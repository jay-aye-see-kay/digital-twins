package agreement

import (
	"flag"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strconv"
	"testing"
)

// maxProcs caps the Ps each test package of the suite runs on. Every SQLite
// allocation in modernc's pure Go build takes one process-wide lock, and
// gqlgen resolves a selection's fields in goroutines that the field gate
// then runs one at a time, so past a few Ps a process only wakes threads to
// wait: on 18 cores one package took 40 s with all of them and 31 s with 6
// (card 055). The suite is several processes instead (shards.go), which go
// test runs side by side alongside the other packages. With eight shards on
// 18 cores, 2 Ps each was fastest, both for the suite alone and for go test
// ./... after an edit: 1 left cores idle at the end, and 3, 4 or 6 spent
// more CPU waiting on the locks for no gain (card 059).
const maxProcs = 2

// running is the shard this test binary runs (Main), or "" for the
// whole-suite tests of this package.
var running shard

// Main is the TestMain of each test package of the agreement suite: a shard
// (shards.go) names itself, and this package's own tests, the whole-suite
// checks, name no shard (""). It caps the Ps, and opens and closes the
// meters: the cell recorder for the mutation harness, and the request
// counter (docs/mutation.md), which each package writes for itself. Each
// of after runs once the tests have passed, as a check of the whole run
// (this package's: every write was sent, main_test.go).
func Main(m *testing.M, name string, after ...func() error) {
	if runtime.GOMAXPROCS(0) > maxProcs {
		runtime.GOMAXPROCS(maxProcs)
	}
	flag.Parse()
	limitParallel()
	if name != "" && !slices.Contains(shards, shard(name)) {
		fmt.Fprintf(os.Stderr, "agreement: no shard %q in shards.go\n", name)
		os.Exit(1)
	}
	running = shard(name)
	if err := openCells(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	code := m.Run()
	if code == 0 {
		for _, check := range after {
			if err := check(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				code = 1
			}
		}
	}
	for _, err := range []error{closeCells(), writeStats()} {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}

// limitParallel runs at most two parallel subtests per P, unless -parallel
// says otherwise. go test's default is one per core, and each comparison
// running at once borrows a twin of its own, so a pool with more running
// than its Ps can serve built more twins and made more steps for nothing:
// a shard of 22 entities on 2 Ps took 6.2 s in full with 18 at once and 5.2
// s with 4 (card 059).
func limitParallel() {
	set := false
	flag.Visit(func(f *flag.Flag) { set = set || f.Name == "test.parallel" })
	if f := flag.Lookup("test.parallel"); f != nil && !set {
		if err := f.Value.Set(strconv.Itoa(2 * runtime.GOMAXPROCS(0))); err != nil {
			panic(err)
		}
	}
}

// packageName names the running test package in the meters' files: its
// shard, or "agreement" for this package's own tests.
func packageName() string {
	if running == "" {
		return "agreement"
	}
	return string(running)
}
