package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseRegistry(t *testing.T) {
	got, err := parseRegistry("x.txt", "# A group\n\nOne | TestOne | https://example.com/a | Limited.\n"+
		"  Two|cmd/github-twin:TestTwo/sub-test|https://example.com/b|Also, limited: a: b.  \n")
	if err != nil {
		t.Fatal(err)
	}
	want := []contract{
		{name: "One", test: "TestOne", source: "https://example.com/a", limitations: "Limited.", at: "x.txt:3"},
		{name: "Two", test: "cmd/github-twin:TestTwo/sub-test", source: "https://example.com/b", limitations: "Also, limited: a: b.", at: "x.txt:4"},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("got %+v", got)
	}
}

func TestParseRegistryRefuses(t *testing.T) {
	const row = "One | TestOne | https://example.com/a | Limited.\n"
	for _, tc := range []struct {
		name, table, want string
	}{
		{"a row listed twice", row + "# a comment\n" + row, `x.txt:3: "One": listed twice (first at x.txt:1): remove one`},
		{"a name listed twice", row + "One | TestOther | https://example.com/a | Limited.\n", `x.txt:2: "One": listed twice (first at x.txt:1), and they differ in test: a merge kept both versions of the row; remove the older`},
		{"a row edited beside another's change", row + "One | TestOne | https://example.com/a | Limited, less.\n", `x.txt:2: "One": listed twice (first at x.txt:1), and they differ in limitations: a merge kept both versions`},
		{"a test listed twice", row + "Other | TestOne | https://example.com/a | Limited.\n", `x.txt:2: "Other": the test TestOne is listed twice (first at x.txt:1)`},
		{"too few columns", "One | TestOne | https://example.com/a\n", `x.txt:1: "One": 3 columns, not 4`},
		{"too many columns", "One | TestOne | https://example.com/a | Limited | more.\n", `x.txt:1: "One": 5 columns, not 4`},
		{"an empty cell", "One | TestOne |  | Limited.\n", `x.txt:1: "One": an empty cell`},
		{"a name that isn't a test's", "One | ConsumerOpens | https://example.com/a | Limited.\n", `x.txt:1: "One": "ConsumerOpens" isn't a test's name`},
		{"a lower-case test", "One | Testing | https://example.com/a | Limited.\n", `isn't a test's name`},
		{"a package without a test", "One | cmd/github-twin: | https://example.com/a | Limited.\n", `isn't a test's name`},
		{"a source that isn't a link", "One | TestOne | pagination | Limited.\n", `x.txt:1: "One": the source "pagination" isn't a link`},
		{"every bad row", "One | TestOne\n" + "Two | Three | https://example.com/a | Limited.\n", `x.txt:2: "Two"`},
		{"no rows", "# nothing\n", "no rows"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseRegistry("x.txt", tc.table)
			if !errors.Is(err, ErrRegistry) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want ErrRegistry with %q", err, tc.want)
			}
			if got != nil {
				t.Fatalf("rows with an error: %+v", got)
			}
		})
	}
}

// errNoTest is a row whose test isn't a function of its package.
var errNoTest = errors.New("not a test function of its package")

// checkTestsExist refuses a row whose test function no _test.go file of its
// package, under root, declares. A subtest's name is made as the test runs, so
// only the report can miss that.
func checkTestsExist(root fs.FS, cases []contract) error {
	declared := map[string]string{}
	var errs []error
	for _, c := range cases {
		dir, test := c.location()
		if _, ok := declared[dir]; !ok {
			files, err := fs.Glob(root, dir+"/*_test.go")
			if err != nil {
				return fmt.Errorf("%w: %w", errNoTest, err)
			}
			var all strings.Builder
			for _, f := range files {
				data, err := fs.ReadFile(root, f)
				if err != nil {
					return fmt.Errorf("%w: %w", errNoTest, err)
				}
				all.Write(data)
			}
			declared[dir] = all.String()
		}
		parent, _, _ := strings.Cut(test, "/")
		if !regexp.MustCompile(`(?m)^func ` + regexp.QuoteMeta(parent) + `\(`).MatchString(declared[dir]) {
			errs = append(errs, fmt.Errorf("%w: %s: %q: %s in %s", errNoTest, c.at, c.name, parent, dir))
		}
	}
	return errors.Join(errs...)
}

func TestCheckTestsExist(t *testing.T) {
	root := fstest.MapFS{
		"internal/server/a_test.go":   {Data: []byte("package server\n\nfunc TestOne(t *testing.T) {}\n")},
		"cmd/github-twin/b_test.go":   {Data: []byte("package main\n\nfunc TestTwo(t *testing.T) {}\n")},
		"internal/server/not_test.md": {Data: []byte("func TestThree(")},
	}
	ok := []contract{{name: "one", test: "TestOne/sub"}, {name: "two", test: "cmd/github-twin:TestTwo"}}
	if err := checkTestsExist(root, ok); err != nil {
		t.Fatal(err)
	}
	for _, test := range []string{"TestTwo", "TestOn", "TestThree", "cmd/github-twin:TestOne", "internal/nowhere:TestOne"} {
		err := checkTestsExist(root, []contract{{name: "bad", test: test, at: "x.txt:1"}})
		if !errors.Is(err, errNoTest) || !strings.Contains(err.Error(), `x.txt:1: "bad"`) {
			t.Fatalf("%s: got %v", test, err)
		}
	}
}

// The table as it is: it loads, and every row names a test function that
// exists. `mise run contracts` then requires each to pass.
func TestRegistry(t *testing.T) {
	cases, err := registry()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkTestsExist(os.DirFS("../.."), cases); err != nil {
		t.Fatal(err)
	}
}

// A row is a line of contracts.txt, which merges as a union. A row written as
// a Go literal, as they all were before card 243, is refused here.
func TestNoRowsInGo(t *testing.T) {
	files, err := fs.Glob(os.DirFS("."), "*.go")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		data, err := os.ReadFile(f) //nolint:gosec // this package's own files
		if err != nil {
			t.Fatal(err)
		}
		checked++
		if regexp.MustCompile(`\[\]contract\{`).Match(data) {
			t.Errorf("%s has contracts written in Go: add it as a row of contracts.txt (docs/contracts.md#adding-an-example)", f)
		}
	}
	if checked == 0 {
		t.Fatal("no Go files checked")
	}
}
