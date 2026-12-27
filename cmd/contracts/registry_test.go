package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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

// madeNames are the subtests whose names are made as their test runs, which is why no
// string of its package is one. Only the report, which neither check nor verify runs, would
// miss one of these.
func madeNames() []string {
	return []string{"TestReviewThreadIngestionWorkflow/pull-1-100-items", "TestReviewThreadIngestionWorkflow/pull-2-101-items"}
}

// checkTestsExist refuses a row whose test function no _test.go file of its
// package, under root, declares, or whose subtest is no string there nor in madeNames.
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
		parent, sub, nested := strings.Cut(test, "/")
		if !regexp.MustCompile(`(?m)^func ` + regexp.QuoteMeta(parent) + `\(`).MatchString(declared[dir]) {
			errs = append(errs, fmt.Errorf("%w: %s: %q: %s in %s", errNoTest, c.at, c.name, parent, dir))
		}
		if nested && !slices.Contains(madeNames(), test) {
			for name := range strings.SplitSeq(sub, "/") {
				if !strings.Contains(declared[dir], strconv.Quote(name)) {
					errs = append(errs, fmt.Errorf("%w: %s: %q: no string %q in %s, for the subtest %s", errNoTest, c.at, c.name, name, dir, test))
				}
			}
		}
	}
	return errors.Join(errs...)
}

func TestCheckTestsExist(t *testing.T) {
	root := fstest.MapFS{
		"internal/server/a_test.go":   {Data: []byte("package server\n\nfunc TestOne(t *testing.T) { t.Run(\"sub\", nil) }\n")},
		"cmd/github-twin/b_test.go":   {Data: []byte("package main\n\nfunc TestTwo(t *testing.T) {}\n")},
		"internal/server/not_test.md": {Data: []byte("func TestThree(")},
	}
	ok := []contract{{name: "one", test: "TestOne/sub"}, {name: "two", test: "cmd/github-twin:TestTwo"}}
	if err := checkTestsExist(root, ok); err != nil {
		t.Fatal(err)
	}
	for _, test := range []string{"TestTwo", "TestOn", "TestThree", "cmd/github-twin:TestOne", "internal/nowhere:TestOne", "TestOne/gone", "TestOne/sub/gone"} {
		err := checkTestsExist(root, []contract{{name: "bad", test: test, at: "x.txt:1"}})
		if !errors.Is(err, errNoTest) || !strings.Contains(err.Error(), `x.txt:1: "bad"`) {
			t.Fatalf("%s: got %v", test, err)
		}
	}
}

// The table as it is: it loads, and every row names a test function, and a subtest, that
// there is. `mise run contracts` then requires each to pass.
func TestRegistry(t *testing.T) {
	cases, err := registry()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkTestsExist(os.DirFS("../.."), cases); err != nil {
		t.Fatal(err)
	}
	for _, made := range madeNames() {
		if !slices.ContainsFunc(cases, func(c contract) bool { _, test := c.location(); return test == made }) {
			t.Errorf("%s has no row any more: take it out of madeNames", made)
		}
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

func TestSettleMerge(t *testing.T) {
	const (
		head   = "# A group.\n"
		one    = "One | TestOne | https://example.com/a | Limited.\n"
		edited = "One | TestOne | https://example.com/a | Limited, less.\n"
		again  = "One | TestOne | https://example.com/a | Not limited.\n"
		other  = "One | TestOther | https://example.com/a | Limited.\n"
		two    = "Two | TestTwo | https://example.com/b | Limited.\n"
	)
	for _, tc := range []struct {
		name, table   string
		bases         []string
		want          string
		dropped, left []string
	}{
		{name: "an edit beside an addition", table: head + edited + one + two, bases: []string{head + one}, want: head + edited + two, dropped: []string{"One"}},
		{name: "the older row second, and indented", table: head + one + two + "  " + edited, bases: []string{head + one}, want: head + two + "  " + edited, dropped: []string{"One"}},
		{name: "the older row in one of two bases", table: edited + one, bases: []string{head, one}, want: edited, dropped: []string{"One"}},
		{name: "two edits of one row", table: head + edited + again, bases: []string{head + one}, want: head + edited + again, left: []string{"One"}},
		{name: "two edits and the older", table: one + edited + again, bases: []string{one}, want: one + edited + again, left: []string{"One"}},
		{name: "a row both sides added", table: one + one, bases: []string{head}, want: one + one, left: []string{"One"}},
		{name: "both versions in the base", table: one + edited, bases: []string{one + edited}, want: one + edited, left: []string{"One"}},
		{name: "a name given to another test", table: one + other, bases: []string{one}, want: one + other, left: []string{"One"}},
		{name: "nothing listed twice", table: head + one + two, bases: []string{head + one}, want: head + one + two},
		{name: "no base", table: edited + one, want: edited + one, left: []string{"One"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, dropped, left := settleMerge(tc.table, tc.bases)
			if got != tc.want || !slices.Equal(dropped, tc.dropped) || !slices.Equal(left, tc.left) {
				t.Fatalf("got %q, dropped %v, left %v", got, dropped, left)
			}
			// What is settled loads, and what is left is still refused.
			if _, err := parseRegistry("x.txt", got); (err != nil) != (len(tc.left) > 0) {
				t.Fatalf("the loader on the result: %v", err)
			}
		})
	}
}

// mergeRepo is a repository whose table merges as a union, for TestSettleAMerge.
type mergeRepo struct {
	t   *testing.T
	dir string
}

func (r mergeRepo) git(args ...string) (string, bool) {
	cmd := exec.CommandContext(r.t.Context(), "git", append([]string{"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...) //nolint:gosec // the test's own arguments
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_DATE=2026-01-01T00:00:00Z", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z")
	out, err := cmd.Output()
	return string(out), err == nil
}

func (r mergeRepo) must(args ...string) {
	r.t.Helper()
	if out, ok := r.git(args...); !ok {
		r.t.Fatalf("git %v: %s", args, out)
	}
}

func (r mergeRepo) write(name, data string) {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// commit writes the table, and a file of the message so that there is always
// something to commit.
func (r mergeRepo) commit(table, message string) {
	r.t.Helper()
	r.write(tablePath, table)
	r.write("message.txt", message)
	r.must("add", ".")
	r.must("commit", "-q", "-m", message)
}

func (r mergeRepo) table() string {
	r.t.Helper()
	data, err := os.ReadFile(filepath.Join(r.dir, tablePath))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(data)
}

// settled runs `contracts merged`, and is what it printed.
func (r mergeRepo) settled() string {
	r.t.Helper()
	var out bytes.Buffer
	if err := settle(&out, filepath.Join(r.dir, tablePath), r.git); err != nil {
		r.t.Fatal(err)
	}
	return out.String()
}

// A merge as git makes it: one branch edits a row, the other adds one beside
// it, and the union keeps both versions. `contracts merged` drops the older,
// during the merge and after its commit, and without a merge changes nothing.
func TestSettleAMerge(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	const (
		head   = "# A group.\n"
		one    = "One | TestOne | https://example.com/a | Limited.\n"
		edited = "One | TestOne | https://example.com/a | Limited, less.\n"
		two    = "Two | TestTwo | https://example.com/b | Limited.\n"
		want   = head + edited + two
	)
	r := mergeRepo{t: t, dir: t.TempDir()}
	r.must("init", "-q", "-b", "main")
	r.write(".gitattributes", tablePath+" merge=union\n")
	r.commit(head+one, "base")
	if out := r.settled(); out != "" || r.table() != head+one {
		t.Fatalf("without a merge: %q, %q", out, r.table())
	}
	r.must("checkout", "-q", "-b", "adds")
	r.write(tablePath, head+one+two)
	r.must("commit", "-q", "-am", "adds a row")
	r.must("checkout", "-q", "main")
	r.write(tablePath, head+edited)
	r.must("commit", "-q", "-am", "edits a row")

	r.must("merge", "-q", "--no-commit", "--no-ff", "adds")
	merged := r.table()
	if _, err := parseRegistry("x.txt", merged); err == nil || !strings.Contains(merged, one) || !strings.Contains(merged, edited) {
		t.Fatalf("the union merge kept one version, so this tests nothing: %q", merged)
	}
	if out := r.settled(); !strings.Contains(out, `dropped the merge base's row of "One"`) || r.table() != want {
		t.Fatalf("during the merge: %q, %q", out, r.table())
	}

	// Committed as the merge left it, the merge commit's parents say the same.
	r.commit(merged, "merge")
	if out := r.settled(); !strings.Contains(out, `"One"`) || r.table() != want {
		t.Fatalf("after the merge: %q, %q", out, r.table())
	}
	if out := r.settled(); out != "" || r.table() != want {
		t.Fatalf("a second run: %q, %q", out, r.table())
	}

	// A commit later it is no longer a merge's to settle: the loader refuses it.
	r.commit(merged, "later")
	if out := r.settled(); out != "" || r.table() != merged {
		t.Fatalf("after a later commit: %q, %q", out, r.table())
	}
}
