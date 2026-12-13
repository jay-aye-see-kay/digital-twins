package gitmodel_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The real git binary is the oracle for what this package claims to be git:
// object IDs, line counts, patches and merge bases. The tests skip if git is
// not installed, so building the twin needs only Go.

type gitRepo struct {
	t   *testing.T
	dir string
}

func newGitRepo(t *testing.T) *gitRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	g := &gitRepo{t: t, dir: t.TempDir()}
	g.run(nil, "init", "--quiet")
	return g
}

// run runs git in the repository with an environment that reads no
// configuration, and returns its output.
func (g *gitRepo) run(extraEnv []string, args ...string) string {
	g.t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", args...) //nolint:gosec // G204: a test running git with arguments it chose
	cmd.Dir = g.dir
	cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + g.dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}, extraEnv...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		g.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, errb.String())
	}
	return out.String()
}

// runStdin is run with stdin.
func (g *gitRepo) runStdin(stdin string, args ...string) string {
	g.t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", args...) //nolint:gosec // G204: a test running git with arguments it chose
	cmd.Dir = g.dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + g.dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		g.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, errb.String())
	}
	return out.String()
}

func gitDate(t time.Time) string {
	_, off := t.Zone()
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	return strconv.FormatInt(t.Unix(), 10) + " " + sign + twoDigits(off/3600) + twoDigits(off%3600/60)
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// commit makes a real commit for c on parents (real SHAs), by checking out
// its tree into the worktree, and returns git's SHA for it.
func (g *gitRepo) commit(c *gitmodel.Commit, parents []string) string {
	g.t.Helper()
	g.run(nil, "read-tree", "--empty")
	if err := os.RemoveAll(g.dir + "/w"); err != nil {
		g.t.Fatal(err)
	}
	for path, content := range c.Files {
		full := filepath.Join(g.dir, "w", path)
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			g.t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			g.t.Fatal(err)
		}
	}
	if len(c.Files) > 0 {
		g.run(nil, "--work-tree=w", "add", "-A", "--force", ".")
	}
	if len(c.Modes) > 0 {
		// add wrote every path as a regular file with its content: give the
		// others their modes, a submodule its commit.
		var info strings.Builder
		for path, mode := range c.Modes {
			sha := gitmodel.BlobSHA(c.Files[path])
			if mode == gitmodel.ModeGitlink {
				sha = c.Files[path]
			}
			info.WriteString(string(mode) + " " + sha + "\t" + path + "\x00")
		}
		g.runStdin(info.String(), "update-index", "-z", "--index-info")
	}
	tree := strings.TrimSpace(g.run(nil, "write-tree"))
	if tree != c.Tree {
		g.t.Errorf("tree of %s: git %s, twin %s", c.Message, tree, c.Tree)
	}
	env := []string{
		"GIT_AUTHOR_NAME=" + c.Author.Name, "GIT_AUTHOR_EMAIL=" + c.Author.Email, "GIT_AUTHOR_DATE=" + gitDate(c.Author.When),
		"GIT_COMMITTER_NAME=" + c.Committer.Name, "GIT_COMMITTER_EMAIL=" + c.Committer.Email, "GIT_COMMITTER_DATE=" + gitDate(c.Committer.When),
	}
	args := make([]string, 0, 4+2*len(parents))
	args = append(args, "commit-tree", tree, "-m", c.Message)
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	return strings.TrimSpace(g.run(env, args...))
}

func TestObjectIDsMatchGit(t *testing.T) {
	t.Parallel()
	g := newGitRepo(t)
	zone := time.FixedZone("", 5*3600+1800)
	west := time.FixedZone("", -8*3600)
	s := gitmodel.NewStore()
	first := record(t, s, "main", "", false, gitmodel.CommitSpec{
		Message: "first\n\nwith a body", Author: sig("Alice", time.Date(2019, 3, 4, 5, 6, 7, 0, zone)), Committer: sig("Bob", time.Date(2020, 1, 2, 3, 4, 5, 0, west)),
		Changes: []gitmodel.Change{
			{Path: "a.txt", Content: "one\n"}, {Path: "a/b.txt", Content: "in a dir\n"}, {Path: "a-b", Content: "dash\n"},
			{Path: "a.b/c", Content: "dot dir\n"}, {Path: "z", Content: ""}, {Path: "deep/er/still/f", Content: "x"},
		},
	})
	second := record(t, s, "main", "", false, spec("Carol", day(3), "second", "a.txt", "changed\n"))
	merge := gitmodel.MergeSpec{Method: gitmodel.MergeCommit, Base: second[0].SHA, Head: first[0].SHA, Message: "Merge pull request #1 from x/y\n\nt",
		Author: sig("Dan", day(4)).Identity, Committer: sig("GitHub", day(4)).Identity, Merger: sig("Dan", day(4))}
	mc, err := s.PlanMerge(merge)
	if err != nil {
		t.Fatal(err)
	}

	gitFirst := g.commit(first[0], nil)
	gitSecond := g.commit(second[0], []string{gitFirst})
	for name, pair := range map[string][2]string{"first": {gitFirst, first[0].SHA}, "second": {gitSecond, second[0].SHA}} {
		if pair[0] != pair[1] {
			t.Errorf("%s commit: git %s, twin %s", name, pair[0], pair[1])
		}
	}
	// A commit with two parents.
	if got := g.commit(mc[0], []string{gitSecond, gitFirst}); got != mc[0].SHA {
		t.Errorf("merge commit: git %s, twin %s", got, mc[0].SHA)
	}
	root := gitmodel.RootCommit("api", "The public API", sig("alice", day(1)))
	if got := g.commit(root, nil); got != root.SHA {
		t.Errorf("root commit: git %s, twin %s", got, root.SHA)
	}
}

// maxLines is the longest file the random cases make.
const maxLines = 30

// randomFile is some lines drawn from a small vocabulary, so edits collide.
func randomFile(r *rng.Source) string {
	var b strings.Builder
	for range r.IntN(maxLines + 1) {
		b.WriteString(randomLine(r))
	}
	if r.IntN(5) == 0 {
		b.WriteString("no newline")
	}
	return b.String()
}

// numstat is one file of `git diff --numstat -z`: its counts ("-" for a
// binary file) and, for a rename, its old path.
type numstat struct{ add, del, from string }

// noIndexNumstat is `git diff --no-index --numstat -z` of two trees written
// as directories: git's defaults, renames on, in one process.
func noIndexNumstat(t *testing.T, oldFiles, newFiles map[string]string) map[string]numstat {
	t.Helper()
	dir := t.TempDir()
	for side, files := range map[string]map[string]string{"o": oldFiles, "n": newFiles} {
		if err := os.MkdirAll(filepath.Join(dir, side), 0o750); err != nil {
			t.Fatal(err)
		}
		for path, content := range files {
			full := filepath.Join(dir, side, path)
			if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	cmd := exec.CommandContext(t.Context(), "git", "diff", "--no-index", "--numstat", "-z", "o", "n")
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) { // 1: they differ
		t.Fatalf("git diff --no-index: %v", err)
	}
	got := map[string]numstat{}
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		counts := strings.SplitN(fields[i], "\t", 3)
		from, to := strings.TrimPrefix(fields[i+1], "o/"), strings.TrimPrefix(fields[i+2], "n/")
		n := numstat{add: counts[0], del: counts[1]}
		switch {
		case to == "/dev/null":
			to = from
		case from != "/dev/null" && from != to:
			n.from = from
		}
		got[to] = n
	}
	return got
}

func twinNumstat(diffs []gitmodel.FileDiff) map[string]numstat {
	got := map[string]numstat{}
	for _, d := range diffs {
		n := numstat{add: strconv.Itoa(d.Additions), del: strconv.Itoa(d.Deletions), from: d.PreviousPath}
		if d.Binary {
			n.add, n.del = "-", "-"
		}
		got[d.Path] = n
	}
	return got
}

// The counts, renames and binary files of random trees, against `git diff`
// with its defaults (renames on), the diff GitHub shows.
func TestLineCountsMatchGit(t *testing.T) { //nolint:tparallel // inChunks runs the cases in parallel subtests under one group, which must finish before what they covered is counted
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	r := rng.New(20260101)
	type treePair struct{ oldFiles, newFiles map[string]string }
	cases := make([]treePair, 400)
	for i := range cases {
		cases[i].oldFiles, cases[i].newFiles = randomTrees(r)
	}
	seen := make([]map[string]int, len(cases))
	inChunks(t, len(cases), func(t *testing.T, i int) {
		t.Helper()
		oldFiles, newFiles := cases[i].oldFiles, cases[i].newFiles
		want := noIndexNumstat(t, oldFiles, newFiles)
		got := twinNumstat(gitmodel.DiffTrees(oldFiles, newFiles))
		seen[i] = map[string]int{}
		for _, n := range got {
			switch {
			case n.from != "":
				seen[i]["renamed"]++
			case n.add == "-":
				seen[i]["binary"]++
			default:
				seen[i]["other"]++
			}
		}
		if len(got) != len(want) {
			t.Fatalf("case %d: files differ: twin %v, git %v\nold %q\nnew %q", i, got, want, oldFiles, newFiles)
		}
		for p, w := range want {
			if got[p] != w {
				t.Fatalf("case %d: %s: twin %+v, git %+v\nold:\n%q\nnew:\n%q", i, p, got[p], w, oldFiles, newFiles)
			}
		}
	})
	// The random cases must cover what they claim to.
	total := map[string]int{}
	for _, m := range seen {
		for k, n := range m {
			total[k] += n
		}
	}
	if total["renamed"] < 100 || total["binary"] < 100 {
		t.Errorf("too few renames or binary files: %v", total)
	}
}

// inChunks checks cases 0 to n-1 in parallel subtests of a few cases each,
// stopping a subtest at its first failure: the oracle tests run git hundreds
// of times, one after another, which took most of this package's time (card
// 055). The caller makes the cases first, in order, so each is what it was
// when they were made and checked one at a time.
func inChunks(t *testing.T, n int, check func(t *testing.T, i int)) {
	t.Helper()
	const chunks = 16
	size := max(1, (n+chunks-1)/chunks)
	t.Run("cases", func(t *testing.T) {
		for lo := 0; lo < n; lo += size {
			hi := min(n, lo+size)
			t.Run(fmt.Sprintf("%d-%d", lo, hi-1), func(t *testing.T) {
				t.Parallel()
				for i := lo; i < hi; i++ {
					check(t, i)
				}
			})
		}
	})
}

// randomTrees are two versions of a few files: some only in one, some edited,
// some moved (with up to eight rounds of edits, so their similarity spreads
// either side of git's 50%), some binary, and some copies of one content
// under different names, so git must choose a source.
func randomTrees(r *rng.Source) (oldFiles, newFiles map[string]string) {
	oldFiles, newFiles = map[string]string{}, map[string]string{}
	for _, p := range []string{"a", "b/c", "d.go", "e", "x/e", "f/g.txt"} {
		switch r.IntN(8) {
		case 0: // only in old
			oldFiles[p] = randomFile(r)
		case 1: // only in new
			newFiles[p] = randomFile(r)
		case 2: // moved, maybe edited
			content := randomFile(r)
			oldFiles[p] = content
			for range r.IntN(9) {
				content = editFile(r, content)
			}
			newFiles[[]string{"moved/", "y/"}[r.IntN(2)]+p] = content
		case 3: // binary
			oldFiles[p] = "\x00bin" + randomFile(r)
			newFiles[p] = "\x00bin" + randomFile(r)
		case 4: // the same content removed under two names, added under one
			content := randomFile(r)
			oldFiles[p], oldFiles["dup/q"+basenameOf(p)] = content, content
			newFiles["z/"+[]string{"other", "q" + basenameOf(p)}[r.IntN(2)]] = content
		case 5: // as 4, but edited: equal scores, one source with the basename
			content := randomFile(r)
			oldFiles["v/other"+basenameOf(p)], oldFiles["w/"+basenameOf(p)] = content, content
			for range 2 + r.IntN(5) {
				content = editFile(r, content)
			}
			newFiles["z/"+basenameOf(p)] = content
		default:
			oldFiles[p] = randomFile(r)
			newFiles[p] = editFile(r, oldFiles[p])
		}
	}
	return oldFiles, newFiles
}

func basenameOf(p string) string { return p[strings.LastIndexByte(p, '/')+1:] }

// editFile changes a few of content's lines, so it stays similar.
func editFile(r *rng.Source, content string) string {
	lines := gitmodel.Lines(content)
	for range r.IntN(4) {
		switch i := r.IntN(len(lines) + 1); {
		case i == len(lines) || r.IntN(3) == 0:
			lines = slices.Insert(lines, i, randomLine(r))
		case r.IntN(2) == 0:
			lines = slices.Delete(lines, i, i+1)
		default:
			lines[i] = randomLine(r)
		}
	}
	return strings.Join(lines, "")
}

// blocky is 30 to 99 lines, a quarter of them blank, the rest lines of its
// own (from..from+999) that the other side mostly lacks: where git discards a
// line repeated often on the other side that sits among unmatched ones.
func blocky(r *rng.Source, from int) string {
	var b strings.Builder
	for range 30 + r.IntN(70) {
		if r.IntN(4) == 0 {
			b.WriteString("\n")
		} else {
			b.WriteString("only " + strconv.Itoa(from+r.IntN(1000)) + "\n")
		}
	}
	return b.String()
}

// randomLine is mostly a few repeated lines, code-like so the indent
// heuristic has work to do, and sometimes a line of its own, so git's discard
// of lines among unmatched ones does too.
func randomLine(r *rng.Source) string {
	switch r.IntN(12) {
	case 0, 1, 2:
		return "unique " + strconv.Itoa(r.IntN(1000)) + "\n"
	case 3: // longer than git's 64-byte spans
		return strings.Repeat("long ", 14+r.IntN(20)) + strconv.Itoa(r.IntN(9)) + "\n"
	case 4: // a CR that git's similarity skips
		return "crlf " + strconv.Itoa(r.IntN(9)) + "\r\n"
	}
	return []string{"alpha\n", "beta\n", "gamma\n", "\tdelta\n", "\n", "}\n", "func eps() {\n"}[r.IntN(7)]
}

// hunksOnly removes git's file headers, which GitHub's patch doesn't have.
func hunksOnly(diff string) string {
	var out []string
	started := false
	for line := range strings.SplitSeq(strings.TrimRight(diff, "\n"), "\n") {
		if strings.HasPrefix(line, "@@") {
			started = true
		}
		if started {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

func TestPatchesMatchGit(t *testing.T) {
	t.Parallel()
	g := newGitRepo(t)
	for name, c := range patchCases() {
		at := day(1)
		mk := func(content string) string {
			files := map[string]string{}
			if content != "" || name == "added file with no final newline" {
				files["f"] = content
			}
			return g.commit(&gitmodel.Commit{Files: files, Tree: gitmodel.TreeSHA(files), Author: sig("a", at), Committer: sig("a", at), Message: "m"}, nil)
		}
		oldSHA, newSHA := mk(c[0]), mk(c[1])
		want := hunksOnly(g.run(nil, "diff", "--no-renames", "-U3", "--inter-hunk-context=1", oldSHA, newSHA, "--", "f"))
		var got string
		oldFiles, newFiles := map[string]string{"f": c[0]}, map[string]string{"f": c[1]}
		if c[0] == "" {
			oldFiles = nil
		}
		for _, d := range gitmodel.DiffTrees(oldFiles, newFiles) {
			got = d.Patch()
		}
		if got != want {
			t.Errorf("%s:\ntwin:\n%s\ngit:\n%s", name, got, want)
		}
	}
}

// patchCases are named old and new contents of one file: hunk joins, edges
// and git's headings.
func patchCases() map[string][2]string {
	numbered := func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			b.WriteString("line " + strconv.Itoa(i) + "\n")
		}
		return b.String()
	}
	replace := func(content string, edits map[string]string) string {
		for from, to := range edits {
			content = strings.Replace(content, from+"\n", to, 1)
		}
		return content
	}
	base := numbered(40)
	// Code-like lines: headings are the nearest line before a hunk that
	// starts with a letter, "_" or "$", cut to 80 bytes.
	code := "package p\n\n" +
		"func first() {\n\tone()\n\ttwo()\n\tthree()\n\tfour()\n\tfive()\n}\n\n" +
		"_under := 1\n\t\tindented\n\t\t\n" +
		"$dollar\n\t1\n\t2\n\t3\n\t4\n\t5\n\t6\n\t7\n\t8\n\t9\n\t10\n\t11\n" +
		"func aVeryLongFunctionNameThatGoesOnAndOn(withArguments string, andMore int, andEvenMore bool) error {   \n" +
		"\ta\n\tb\n\tc\n\td\n\te\n\tf\n\tg\n\th\n\ti\n\tj\n}\n" +
		"9 starts with a digit\n\tx\n\ty\n\tz\n\tw\n\tv\n\tu\n\tt\n"
	cases := map[string][2]string{
		"heading: the function above":                               {code, strings.Replace(code, "\tfour()\n", "\tFOUR()\n", 1)},
		"heading: _ and $ lines":                                    {code, strings.Replace(strings.Replace(code, "\t\tindented\n$", "\t\tchanged\n$", 1), "\t9\n", "\tnine\n", 1)},
		"heading: cut to 80 bytes, then trimmed":                    {code, strings.Replace(code, "\th\n", "\tH\n", 1)},
		"heading: not a digit, kept from before":                    {code, strings.Replace(strings.Replace(code, "\tb\n", "\tB\n", 1), "\tu\n", "\tU\n", 1)},
		"heading: none at the top of the file":                      {code, strings.Replace(code, "package p\n", "package q\n", 1)},
		"heading: a second hunk searches no further than the first": {code, strings.Replace(strings.Replace(code, "\tone()\n", "\tONE()\n", 1), "\t7\n", "\tseven\n", 1)},
		"one change":                       {base, replace(base, map[string]string{"line 20": "changed\n"})},
		"two close changes (one hunk)":     {base, replace(base, map[string]string{"line 20": "changed\n", "line 26": "again\n"})},
		"two far changes (two hunks)":      {base, replace(base, map[string]string{"line 5": "changed\n", "line 35": "again\n"})},
		"a change at the start":            {base, replace(base, map[string]string{"line 1": "first\n"})},
		"a change at the end":              {base, replace(base, map[string]string{"line 40": "last\n"})},
		"a deletion":                       {base, replace(base, map[string]string{"line 10": ""})},
		"an insertion":                     {base, replace(base, map[string]string{"line 10": "line 10\nnew\n"})},
		"gap of seven lines (one hunk)":    {base, replace(base, map[string]string{"line 10": "x\n", "line 18": "y\n"})},
		"gap of eight lines (two hunks)":   {base, replace(base, map[string]string{"line 10": "x\n", "line 19": "y\n"})},
		"no newline at the end":            {"a\nb\nc\n", "a\nb\nc"},
		"added file with no final newline": {"", "only"},
		"short file":                       {"a\n", "b\n"},
	}
	return cases
}

// Random edits of code-like files, where git's choice of which equal lines
// changed (its sliding and indent heuristic) shows, against GitHub's
// settings. Every case is a file of one commit pair, diffed by git at once.
func TestRandomPatchesMatchGit(t *testing.T) {
	t.Parallel()
	g := newGitRepo(t)
	r := rng.New(20261201)
	oldFiles, newFiles := map[string]string{}, map[string]string{}
	for i := range 300 {
		oldContent := randomFile(r) + randomFile(r)
		newContent := editFile(r, editFile(r, oldContent))
		if i%3 == 0 {
			oldContent, newContent = blocky(r, 0), blocky(r, 500)
		}
		name := fmt.Sprintf("f%03d", i)
		oldFiles[name], newFiles[name] = oldContent, newContent
	}
	want := patchesByFile(g.run(nil, "diff", "--no-renames", "-U3", "--inter-hunk-context=1", commitFiles(g, oldFiles), commitFiles(g, newFiles)))
	got := 0
	for _, d := range gitmodel.DiffTrees(oldFiles, newFiles) {
		got++
		if d.Patch() != want[d.Path] {
			t.Fatalf("%s:\nold %q\nnew %q\ntwin:\n%s\ngit:\n%s", d.Path, oldFiles[d.Path], newFiles[d.Path], d.Patch(), want[d.Path])
		}
	}
	if got != len(want) {
		t.Errorf("twin diffed %d files, git %d", got, len(want))
	}
}

// commitFiles commits a tree of files and returns git's SHA.
func commitFiles(g *gitRepo, files map[string]string) string {
	at := day(1)
	return g.commit(&gitmodel.Commit{Files: files, Tree: gitmodel.TreeSHA(files), Author: sig("a", at), Committer: sig("a", at), Message: "m"}, nil)
}

// patchesByFile splits a `git diff` into each file's hunks.
func patchesByFile(diff string) map[string]string {
	out := map[string]string{}
	for part := range strings.SplitSeq(diff, "diff --git a/") {
		if part == "" {
			continue
		}
		name, _, _ := strings.Cut(part, " ")
		out[name] = hunksOnly(part)
	}
	return out
}

// Large files with many edits, where git's search gives up on the shortest
// path past an edit cost of 256 and takes a good one instead.
func TestLargePatchesMatchGit(t *testing.T) {
	t.Parallel()
	g := newGitRepo(t)
	r := rng.New(7)
	at := day(1)
	mk := func(content string) string {
		files := map[string]string{"f": content}
		return g.commit(&gitmodel.Commit{Files: files, Tree: gitmodel.TreeSHA(files), Author: sig("a", at), Committer: sig("a", at), Message: "m"}, nil)
	}
	// Not covered: git's long-snake shortcut, which can only fire before
	// the cost cap once the sides have over 32768 lines between them.
	for i := range 12 {
		moves, runLen := 2+i, 300
		var lines []string
		for n := range 3000 {
			line := strconv.Itoa(n) + "\n"
			if n%7 == 0 {
				line = []string{"\n", "}\n", "\treturn nil\n"}[n%3]
			}
			lines = append(lines, line)
		}
		oldContent := strings.Join(lines, "")
		// Reverse and move long runs: lines on both sides, out of order.
		for range moves {
			from := r.IntN(len(lines) - runLen - 100)
			n := 100 + r.IntN(runLen)
			slices.Reverse(lines[from : from+n])
			run := slices.Clone(lines[from : from+n])
			lines = slices.Delete(lines, from, from+n)
			to := r.IntN(len(lines))
			lines = slices.Insert(lines, to, run...)
		}
		newContent := strings.Join(lines, "")
		want := hunksOnly(g.run(nil, "diff", "--no-renames", "-U3", "--inter-hunk-context=1", mk(oldContent), mk(newContent), "--", "f"))
		var got string
		for _, d := range gitmodel.DiffTrees(map[string]string{"f": oldContent}, map[string]string{"f": newContent}) {
			got = d.Patch()
		}
		if got != want {
			t.Fatalf("case %d: the patches differ (twin %d bytes, git %d)", i, len(got), len(want))
		}
	}
}

func TestMergeBaseMatchesGit(t *testing.T) {
	t.Parallel()
	g := newGitRepo(t)
	s := gitmodel.NewStore()
	gitOf := map[string]string{}
	push := func(branch, from string, sp gitmodel.CommitSpec) *gitmodel.Commit {
		c := record(t, s, branch, from, false, sp)[0]
		parents := make([]string, 0, len(c.Parents))
		for _, p := range c.Parents {
			parents = append(parents, gitOf[p])
		}
		gitOf[c.SHA] = g.commit(c, parents)
		return c
	}
	a := push("main", "", spec("a", day(1), "root", "f", "1\n"))
	b := push("topic", "main", spec("a", day(2), "t1", "g", "1\n"))
	c := push("main", "", spec("a", day(3), "m1", "h", "1\n"))
	d := push("topic", "", spec("a", day(4), "t2", "i", "1\n"))
	e := push("other", "topic", spec("a", day(5), "o1", "j", "1\n"))
	for _, pair := range [][2]*gitmodel.Commit{{c, d}, {a, d}, {d, e}, {b, e}, {c, e}, {c, c}} {
		want := strings.TrimSpace(g.run(nil, "merge-base", gitOf[pair[0].SHA], gitOf[pair[1].SHA]))
		got, ok := s.MergeBase(pair[0].SHA, pair[1].SHA)
		if !ok || gitOf[got] != want {
			t.Errorf("merge base of %s and %s: twin %s, git %s", pair[0].Message, pair[1].Message, gitOf[got], want)
		}
	}
	// And the commits between, against git's own list, oldest first.
	want := strings.Fields(g.run(nil, "rev-list", "--reverse", "--topo-order", gitOf[c.SHA]+".."+gitOf[e.SHA]))
	between := s.Between(c.SHA, e.SHA)
	got := make([]string, 0, len(between))
	for _, sha := range between {
		got = append(got, gitOf[sha])
	}
	if !slices.Equal(got, want) {
		t.Errorf("between: twin %v, git %v", got, want)
	}
}
