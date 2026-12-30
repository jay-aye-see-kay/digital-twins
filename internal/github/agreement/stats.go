package agreement

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"text/tabwriter"
)

// The request counter (docs/mutation.md): with AGREEMENT_STATS=1 each test
// package of the suite prints how many requests the harness sent, by test,
// by test and step, and by entity, each split by API and page size;
// AGREEMENT_STATS=DIR writes the same to DIR/<package>.txt, one file per
// package (go test runs each in its own directory, so DIR should be
// absolute). go test shows a passing package's output only with -v, so:
//
//	AGREEMENT_STATS=$PWD/stats go test -count=1 [-short] ./internal/github/agreement/...
//
// The first line of each file is the package's totals.
//
// A request is one call into the server's handler, control plane included;
// a read the memo answers (memo.go) is counted apart, in the "memo"
// column. REST and GraphQL counts are exact. Control requests depend a
// little on how often the twin pool makes steps, which depends on
// scheduling.
var statsTo = os.Getenv("AGREEMENT_STATS")

// statKey is where a request was made: its test, entity (or other second
// level subtest) and step, its API, and the client's page size (0 for the
// control plane).
type statKey struct {
	test, entity string
	step         int
	api          string
	size         int
}

var reqStats = struct {
	sync.Mutex
	n     map[statKey]int
	steps map[string]map[int]string // the step names, by test and step
	hits  map[string]int            // the reads the memo answered, by test
	cells map[testStep]*cellCount   // the cells read traces decided, by test and step
}{n: map[statKey]int{}, steps: map[string]map[int]string{}, hits: map[string]int{}, cells: map[testStep]*cellCount{}}

// cellCount is what read traces made of a change step's cells (traces.go):
// how many there were, how many had traces that held, how many were skipped
// (check), how many reads of the cells that ran a held trace answered
// (check), and how many distinct statements were run to verify them.
type cellCount struct {
	cells, held, skipped, carried, statements int
}

// countCell counts one cell of a change step, when counting.
func countCell(c *client, x traced) {
	if statsTo == "" || x.ch == nil || x.beyond {
		return
	}
	reqStats.Lock()
	defer reqStats.Unlock()
	n := cellsAt(testStep{topTest(c.t.Name()), c.at})
	n.cells++
	if x.skip {
		n.held++
		if testing.Short() && !x.canary {
			n.skipped++
		}
	}
}

// countCarried counts one read of a cell that ran that its record's held
// trace answered (traces.go), when counting. It isn't a request.
func countCarried(c *client) {
	if statsTo == "" {
		return
	}
	reqStats.Lock()
	defer reqStats.Unlock()
	cellsAt(testStep{topTest(c.t.Name()), c.at}).carried++
}

// countStatements counts the statements a change test ran to verify read
// traces after a step.
func countStatements(test string, step, n int) {
	if statsTo == "" {
		return
	}
	reqStats.Lock()
	defer reqStats.Unlock()
	cellsAt(testStep{test, step}).statements += n
}

func (n cellCount) columns() []string {
	return []string{strconv.Itoa(n.cells), strconv.Itoa(n.held), strconv.Itoa(n.skipped), strconv.Itoa(n.carried), strconv.Itoa(n.statements)}
}

func cellsAt(k testStep) *cellCount {
	if reqStats.cells[k] == nil {
		reqStats.cells[k] = &cellCount{}
	}
	return reqStats.cells[k]
}

const (
	apiREST    = "REST"
	apiGraphQL = "GraphQL"
	apiControl = "control"
)

// countRequest counts one request the client sends, when counting.
func countRequest(c *client, path string) {
	if statsTo == "" {
		return
	}
	k := statKey{step: c.at, api: apiREST, size: c.pageSize}
	switch {
	case strings.HasPrefix(path, "/__control"):
		k.api = apiControl
	case path == "/graphql":
		k.api = apiGraphQL
	}
	names := strings.Split(c.t.Name(), "/")
	k.test = names[0]
	if len(names) > 1 {
		k.entity = names[1]
	}
	reqStats.Lock()
	defer reqStats.Unlock()
	reqStats.n[k]++
	if c.at > 0 && len(names) > 2 {
		if reqStats.steps[k.test] == nil {
			reqStats.steps[k.test] = map[int]string{}
		}
		reqStats.steps[k.test][c.at] = names[2]
	}
}

// countMemoHit counts one read the memo answered (memo.go), when
// counting. It isn't a request: the server never saw it.
func countMemoHit(c *client) {
	if statsTo == "" {
		return
	}
	reqStats.Lock()
	defer reqStats.Unlock()
	reqStats.hits[topTest(c.t.Name())]++
}

// writeStats prints or writes the counts, when counting.
func writeStats() error {
	if statsTo == "" {
		return nil
	}
	if statsTo == "1" {
		fmt.Println()
		printStats(os.Stdout)
		return nil
	}
	if err := os.MkdirAll(statsTo, 0o750); err != nil {
		return fmt.Errorf("AGREEMENT_STATS: %w", err)
	}
	f, err := os.Create(filepath.Join(statsTo, packageName()+".txt")) //nolint:gosec // G304: the directory is the caller's own AGREEMENT_STATS
	if err != nil {
		return fmt.Errorf("AGREEMENT_STATS: %w", err)
	}
	printStats(f)
	if err := f.Close(); err != nil {
		return fmt.Errorf("AGREEMENT_STATS: %w", err)
	}
	return nil
}

// tally is a row of counts: in all, by API and by page size.
type tally struct {
	total int
	api   map[string]int
	size  map[int]int
}

func (t *tally) add(k statKey, n int) {
	if t.api == nil {
		t.api, t.size = map[string]int{}, map[int]int{}
	}
	t.total += n
	t.api[k.api] += n
	if k.api != apiControl {
		t.size[k.size] += n
	}
}

// statTables are the counts summed three ways.
type statTables struct {
	all      tally
	byTest   map[string]*tally
	byStep   map[testStep]*tally
	byEntity map[string]*tally
	sizes    []int // the page sizes seen, largest first
}

type testStep struct {
	test string
	step int
}

func sumStats() statTables {
	st := statTables{byTest: map[string]*tally{}, byStep: map[testStep]*tally{}, byEntity: map[string]*tally{}}
	sizes := map[int]bool{}
	for k, n := range reqStats.n {
		st.all.add(k, n)
		rowOf(st.byTest, k.test).add(k, n)
		rowOf(st.byStep, testStep{k.test, k.step}).add(k, n)
		if k.entity != "" && k.entity != "what_each_change_shows" {
			rowOf(st.byEntity, k.entity).add(k, n)
		}
		if k.api != apiControl {
			sizes[k.size] = true
		}
	}
	st.sizes = slices.Sorted(maps.Keys(sizes))
	slices.Reverse(st.sizes)
	return st
}

func rowOf[K comparable](m map[K]*tally, k K) *tally {
	if m[k] == nil {
		m[k] = &tally{}
	}
	return m[k]
}

func printStats(out io.Writer) {
	reqStats.Lock()
	defer reqStats.Unlock()
	st := sumStats()
	var sb strings.Builder
	hits := 0
	for _, n := range reqStats.hits {
		hits += n
	}
	fmt.Fprintf(&sb, "AGREEMENT_STATS %s: %d requests (REST %d, GraphQL %d, control %d), and %d reads answered from the memo\n\nBy test:\n",
		packageName(), st.all.total, st.all.api[apiREST], st.all.api[apiGraphQL], st.all.api[apiControl], hits)
	rows := append(make([][]string, 0, len(st.byTest)+1), append(st.header("test"), "memo"))
	for _, k := range sortedByTotal(st.byTest) {
		rows = append(rows, append(st.line(st.byTest[k], k), strconv.Itoa(reqStats.hits[k])))
	}
	writeTable(&sb, rows)
	sb.WriteString("\nBy test and step (the step's number and name):\n")
	rows = append(make([][]string, 0, len(st.byStep)+1), st.header("test", "step", ""))
	steps := slices.SortedFunc(maps.Keys(st.byStep), func(a, b testStep) int {
		return cmp.Or(cmp.Compare(a.test, b.test), cmp.Compare(a.step, b.step))
	})
	for _, k := range steps {
		if _, ok := reqStats.steps[k.test]; ok {
			rows = append(rows, st.line(st.byStep[k], k.test, strconv.Itoa(k.step), reqStats.steps[k.test][k.step]))
		}
	}
	writeTable(&sb, rows)
	if len(reqStats.cells) > 0 {
		sb.WriteString("\nCells after each change step, by read traces (held: the traces held; skipped: not compared, under -short; carried: reads of the cells compared that a held trace answered, under -short; statements: run to verify):\n")
		rows = make([][]string, 0, len(reqStats.cells)+2)
		rows = append(rows, []string{"test", "step", "", "cells", "held", "skipped", "carried", "statements"})
		var sum cellCount
		for _, k := range slices.SortedFunc(maps.Keys(reqStats.cells), func(a, b testStep) int {
			return cmp.Or(cmp.Compare(a.test, b.test), cmp.Compare(a.step, b.step))
		}) {
			n := reqStats.cells[k]
			sum.cells, sum.held, sum.skipped, sum.carried, sum.statements = sum.cells+n.cells, sum.held+n.held, sum.skipped+n.skipped, sum.carried+n.carried, sum.statements+n.statements
			rows = append(rows, append([]string{k.test, strconv.Itoa(k.step), reqStats.steps[k.test][k.step]}, n.columns()...))
		}
		rows = append(rows, append([]string{"all", "", ""}, sum.columns()...))
		writeTable(&sb, rows)
	}
	sb.WriteString("\nBy entity (or other subtest), over every test:\n")
	rows = append(make([][]string, 0, len(st.byEntity)+1), st.header("entity"))
	for _, k := range sortedByTotal(st.byEntity) {
		rows = append(rows, st.line(st.byEntity[k], k))
	}
	writeTable(&sb, rows)
	_, _ = io.WriteString(out, sb.String())
}

func (st statTables) header(first ...string) []string {
	cols := slices.Concat(first, []string{"requests", apiREST, apiGraphQL, apiControl})
	for _, s := range st.sizes {
		cols = append(cols, "page "+strconv.Itoa(s))
	}
	return cols
}

func (st statTables) line(t *tally, first ...string) []string {
	cols := slices.Concat(first, []string{strconv.Itoa(t.total), strconv.Itoa(t.api[apiREST]), strconv.Itoa(t.api[apiGraphQL]), strconv.Itoa(t.api[apiControl])})
	for _, s := range st.sizes {
		cols = append(cols, strconv.Itoa(t.size[s]))
	}
	return cols
}

// writeTable writes rows as right-aligned columns.
func writeTable(sb *strings.Builder, rows [][]string) {
	w := tabwriter.NewWriter(sb, 0, 0, 2, ' ', tabwriter.AlignRight)
	for _, r := range rows {
		_, _ = io.WriteString(w, strings.Join(r, "\t")+"\t\n")
	}
	_ = w.Flush()
}

// sortedByTotal is the keys, most requests first.
func sortedByTotal(m map[string]*tally) []string {
	return slices.SortedFunc(maps.Keys(m), func(a, b string) int {
		return cmp.Or(cmp.Compare(m[b].total, m[a].total), cmp.Compare(a, b))
	})
}
