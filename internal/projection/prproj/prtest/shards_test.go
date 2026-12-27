package prtest_test

import (
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// aTest is a test's declaration, for go test to run.
var aTest = regexp.MustCompile(`(?m)^func (Test[^a-z]\w*)\(`)

// TestEveryTestIsInAShard reads the packages of prproj's tests: nothing that is written as a
// test stands where go test runs none, each package runs as Main has it, and the rebuild, whose
// steps have a package each, has them both.
func TestEveryTestIsInAShard(t *testing.T) {
	t.Parallel()

	rebuilds := []string{}
	tests, mains := map[string]int{}, map[string]bool{}
	tree := os.DirFS("..")
	err := fs.WalkDir(tree, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(name) != ".go" {
			return err
		}
		src, err := fs.ReadFile(tree, name)
		if err != nil {
			return err //nolint:wrapcheck // a test
		}
		dir := path.Dir(name)
		ignored := slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool {
			return part == "testdata" || part[0] == '_' || part[0] == '.' && part != "."
		})
		for _, m := range aTest.FindAllStringSubmatch(string(src), -1) {
			if m[1] == "TestMain" {
				continue
			}
			if ignored || !strings.HasSuffix(name, "_test.go") {
				t.Errorf("%s: go test doesn't run %s: put it in a _test.go file of prproj or of a package under shards", name, m[1])
			}
			tests[dir]++
		}
		mains[dir] = mains[dir] || strings.Contains(string(src), "func TestMain(m *testing.M) { prtest.Main(m) }")
		for _, call := range regexp.MustCompile(`prtest\.IncrementalAndRebuildAgree\(t, (.+?)\)`).FindAllStringSubmatch(string(src), -1) {
			if dir != "prtest" {
				rebuilds = append(rebuilds, call[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for dir, n := range tests {
		if dir != "prtest" && !mains[dir] { // this package's own test has nothing to do with a projection
			t.Errorf("%s has %d tests and no TestMain that is prtest.Main", dir, n)
		}
	}
	slices.Sort(rebuilds)
	if want := []string{"0", "time.Second"}; !slices.Equal(rebuilds, want) {
		t.Errorf("the story is rebuilt with the steps %q, want each of %q in one package", rebuilds, want)
	}
	if len(tests) < 4 {
		t.Errorf("only %d packages have tests: are they read?", len(tests))
	}
}
