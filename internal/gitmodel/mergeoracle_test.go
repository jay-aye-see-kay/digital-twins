package gitmodel_test

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitrepo"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// The merge oracle: random histories made in the model, written as a real
// repository the way the twin writes one (gitrepo.Write), and the twin's
// merge of two of their commits (Store.TestMergeCommit: the merge base,
// renames, the tree rules and the modes) against `git merge-tree --write-tree`, the merge
// git's ort makes with no worktree. They must agree on the paths that
// conflict and, for a clean merge, on the tree's SHA. A difference is shrunk
// to its smallest history and named by its class; the classes the twin
// declares (docs/git.md "Decisions") are counted, never hidden, and any other
// fails.

// histCommit is one commit of a history: its parents (indexes of earlier
// commits), its whole tree, and its committer time in seconds from the
// oracle's epoch.
type histCommit struct {
	Parents []int
	Files   map[string]string
	Modes   map[string]gitmodel.Mode
	At      int
}

// mergeCase is a history and the two commits to merge: Theirs into Ours. With
// BaseOnly it is the merge that shows only their merge base (baseOnly).
type mergeCase struct {
	Commits      []histCommit
	Ours, Theirs int
	BaseOnly     bool
}

// mergeAnswer is a merge's outcome: the paths that conflict, or the tree of a
// clean one.
type mergeAnswer struct {
	Tree      string
	Conflicts []string
}

func (a mergeAnswer) equal(b mergeAnswer) bool {
	return a.Tree == b.Tree && slices.Equal(a.Conflicts, b.Conflicts)
}

func (a mergeAnswer) String() string {
	if len(a.Conflicts) > 0 {
		return fmt.Sprintf("conflicts in %q", a.Conflicts)
	}
	return "clean, tree " + a.Tree
}

// gitAnswer is git's answer, with the kinds of conflict it reported
// ("CONFLICT (modify/delete)"), sorted.
type gitAnswer struct {
	mergeAnswer
	kinds   []string
	written string // the tree git wrote, a conflict's too
	aborted bool   // git failed an assertion of its own, and answered nothing
}

// oracleEpoch is when a history starts.
func oracleEpoch() time.Time { return time.Date(2025, 5, 1, 12, 0, 0, 0, time.UTC) }

// build makes the case's commits in a store, in order.
func (c mergeCase) build() (*gitmodel.Store, []*gitmodel.Commit) {
	s := gitmodel.NewStore()
	out := make([]*gitmodel.Commit, len(c.Commits))
	for i, hc := range c.Commits {
		parents := make([]string, len(hc.Parents))
		for j, p := range hc.Parents {
			parents[j] = out[p].SHA
		}
		who := sig("a", oracleEpoch().Add(time.Duration(hc.At)*time.Second))
		out[i] = gitmodel.NewTestCommit(parents, hc.Files, hc.Modes, who, who, "c"+strconv.Itoa(i))
		s.Add(out[i])
	}
	return s, out
}

// clone is a deep copy, for the shrinker to change.
func (c mergeCase) clone() mergeCase {
	out := mergeCase{Commits: make([]histCommit, len(c.Commits)), Ours: c.Ours, Theirs: c.Theirs, BaseOnly: c.BaseOnly}
	for i, hc := range c.Commits {
		out.Commits[i] = histCommit{Parents: slices.Clone(hc.Parents), Files: maps.Clone(hc.Files), Modes: maps.Clone(hc.Modes), At: hc.At}
	}
	return out
}

// literal is the case as Go source, to keep as a fixed case.
func (c mergeCase) literal() string {
	var b strings.Builder
	b.WriteString("mergeCase{Ours: " + strconv.Itoa(c.Ours) + ", Theirs: " + strconv.Itoa(c.Theirs) + ", BaseOnly: " + strconv.FormatBool(c.BaseOnly) + ", Commits: []histCommit{\n")
	for _, hc := range c.Commits {
		b.WriteString("\t{")
		if len(hc.Parents) > 0 {
			b.WriteString("Parents: " + fmt.Sprintf("%#v", hc.Parents) + ", ")
		}
		b.WriteString("At: " + strconv.Itoa(hc.At) + ", Files: map[string]string{")
		for i, p := range slices.Sorted(maps.Keys(hc.Files)) {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(strconv.Quote(p) + ": " + strconv.Quote(hc.Files[p]))
		}
		b.WriteString("}")
		if len(hc.Modes) > 0 {
			b.WriteString(", Modes: map[string]gitmodel.Mode{")
			for i, p := range slices.Sorted(maps.Keys(hc.Modes)) {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(strconv.Quote(p) + ": " + strconv.Quote(string(hc.Modes[p])))
			}
			b.WriteString("}")
		}
		b.WriteString("},\n")
	}
	b.WriteString("}}")
	return b.String()
}

// twinMerge is the twin's test merge of theirs into ours.
func twinMerge(t *testing.T, s *gitmodel.Store, ours, theirs string) mergeAnswer {
	t.Helper()
	who := sig("m", oracleEpoch())
	c, conflicts, err := s.TestMergeCommit(ours, theirs, who.Identity, who.Identity, who.When)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) > 0 {
		return mergeAnswer{Conflicts: conflicts}
	}
	return mergeAnswer{Tree: c.Tree}
}

// bestAncestors counts the best common ancestors of two commits, worked out
// here from ancestry alone: more than one is a criss-cross.
func bestAncestors(s *gitmodel.Store, commits []*gitmodel.Commit, a, b string) int {
	var common []string
	for _, c := range commits {
		if s.IsAncestor(c.SHA, a) && s.IsAncestor(c.SHA, b) {
			common = append(common, c.SHA)
		}
	}
	n := 0
	for _, c := range common {
		best := true
		for _, d := range common {
			if d != c && s.IsAncestor(c, d) {
				best = false
			}
		}
		if best {
			n++
		}
	}
	return n
}

// verdict is one case judged: class is empty where the twin and git agree,
// and otherwise names how they differ.
type verdict struct {
	class      string
	crissCross bool
	twin       mergeAnswer
	git        gitAnswer // git's default merge
	renamed    bool      // git's merge with rename detection off is another
}

// classMarkers is the class of a merge where git calls a file clean with its own
// conflict markers in it, and the twin says it conflicts; they agree on every
// other conflict. Any other difference is named from the conflicts git reports.
const classMarkers = "markers in a clean file"

// classAborts is the class of a merge that git aborts on, where the twin
// conflicts, or that is of a criss-cross (git may have aborted on its base).
const classAborts = "git aborts"

// classUnlisted is the class of a merge where a file a directory rename moves
// belongs in a directory of the name of another file: git's tree loses one of
// the two, and it lists only the moved one. The twin names both.
const classUnlisted = "a file in the way that git doesn't list"

// crissCrosses counts the merges of two commits with several best common
// ancestors.
const crissCrosses = "criss-cross"

// renamesMatter counts the merges git answers another way with rename
// detection off: those that check the twin follows renames.
const renamesMatter = "renames matter"

// judge runs every case through the twin and through git, in a repository
// of their own.
func (g gitMerger) judge(t *testing.T, cases []mergeCase) []verdict {
	t.Helper()
	return g.judgeIn(t, t.TempDir(), cases)
}

// judgeIn is judge in the bare repository at dir, made if need be and
// otherwise added to (an object is its content, so one already there is
// right): two git processes for all the cases.
func (g gitMerger) judgeIn(t *testing.T, dir string, cases []mergeCase) []verdict {
	t.Helper()
	out := make([]verdict, len(cases))
	var all []*gitmodel.Commit
	written := map[string]bool{}
	pairs := make([][2]string, len(cases))
	for i, c := range cases {
		if c.BaseOnly {
			c = c.baseOnly()
		}
		s, commits := c.build()
		for _, commit := range commits {
			if !written[commit.SHA] { // many cases share a history
				written[commit.SHA] = true
				all = append(all, commit)
			}
		}
		ours, theirs := commits[c.Ours].SHA, commits[c.Theirs].SHA
		pairs[i] = [2]string{ours, theirs}
		out[i].twin = twinMerge(t, s, ours, theirs)
		out[i].crissCross = bestAncestors(s, commits, ours, theirs) > 1
	}
	if err := gitrepo.Write(dir, gitrepo.Snapshot{Head: "main", Commits: all}); err != nil {
		t.Fatal(err)
	}
	withRenames, without := g.mergeTrees(t, dir, pairs), g.mergeTrees(t, dir, pairs, "-c", "merge.renames=false")
	for i := range out {
		v := &out[i]
		v.git, v.renamed = withRenames[i], !withRenames[i].equal(without[i].mergeAnswer)
		switch {
		case v.git.aborted && (v.crissCross || len(v.twin.Conflicts) > 0):
			v.class = classAborts
		case v.twin.equal(v.git.mergeAnswer):
		case onlyMarkers(t, dir, v.twin, v.git):
			v.class = classMarkers
		case unlisted(t, dir, v.twin, v.git):
			v.class = classUnlisted
		default:
			v.class = ruleClass(v.twin, v.git)
		}
	}
	return out
}

// onlyMarkers says whether the twin and git differ only in files the twin says
// conflict and git calls clean, each with the conflict markers git writes for
// a renamed file in it: one longer than usual.
func onlyMarkers(t *testing.T, dir string, twin mergeAnswer, git gitAnswer) bool {
	t.Helper()
	isGits := func(p string) bool { return slices.Contains(git.Conflicts, p) }
	more := slices.DeleteFunc(slices.Clone(twin.Conflicts), isGits)
	if len(more) == 0 || len(twin.Conflicts) != len(more)+len(git.Conflicts) {
		return false
	}
	cmd := exec.CommandContext(t.Context(), "git", "--git-dir="+dir, "grep", "-l", "-z", "^<<<<<<<< ", git.written) //nolint:gosec // G204: a test running git with arguments it chose
	cmd.Env = gitEnv(dir)
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		t.Fatalf("git grep: %v", err)
	}
	marked := strings.Split(string(out), "\x00")
	return !slices.ContainsFunc(more, func(p string) bool { return !slices.Contains(marked, git.written+":"+p) })
}

// unlisted says whether the twin and git differ only in files the twin says
// conflict, as each is in the way of one a directory rename moved, and git
// doesn't: its tree has only one of the two.
func unlisted(t *testing.T, dir string, twin mergeAnswer, git gitAnswer) bool {
	t.Helper()
	more := slices.DeleteFunc(slices.Clone(twin.Conflicts), func(p string) bool { return slices.Contains(git.Conflicts, p) })
	if len(more) == 0 || len(twin.Conflicts) != len(more)+len(git.Conflicts) || !slices.Contains(git.kinds, "CONFLICT (directory rename suggested)") {
		return false
	}
	cmd := exec.CommandContext(t.Context(), "git", "--git-dir="+dir, "ls-tree", "-r", "-z", "--name-only", git.written) //nolint:gosec // G204: a test running git with arguments it chose
	cmd.Env = gitEnv(dir)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-tree: %v", err)
	}
	has := strings.Split(string(out), "\x00")
	return !slices.ContainsFunc(more, func(p string) bool {
		oneLost := func(moved string) bool {
			return strings.HasPrefix(moved, p+"/") && slices.Contains(has, p) != slices.Contains(has, moved)
		}
		return !slices.ContainsFunc(git.Conflicts, oneLost)
	})
}

// ruleClass names a difference in the tree rules: what git reports, and
// whether the twin merged.
func ruleClass(twin mergeAnswer, git gitAnswer) string {
	gitSays, twinSays := "clean", "clean"
	if git.aborted {
		gitSays = "aborted"
	}
	if len(git.Conflicts) > 0 {
		gitSays = strings.Join(git.kinds, " + ")
	}
	if len(twin.Conflicts) > 0 {
		twinSays = "conflict"
	}
	return "git: " + gitSays + "; twin: " + twinSays
}

// gitMerger is the git found. stdin is false where its merge-tree has no
// --stdin (before 2.40): each merge then runs in a process of its own.
type gitMerger struct{ stdin bool }

// gitEnv is an environment in which git reads no configuration.
func gitEnv(home string) []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null", "GIT_CONFIG_NOSYSTEM=1"}
}

// gitAborted is runMergeTree's code for a git that failed an assertion.
const gitAborted = -1

// runMergeTree runs `git merge-tree` in the bare repository at dir: its
// output, and its exit status, 1 for a conflict, or gitAborted.
func runMergeTree(t *testing.T, dir, stdin string, options []string, extra ...string) ([]byte, int) {
	t.Helper()
	args := append([]string{"--git-dir=" + dir}, options...)
	// Histories that share nothing merge against an empty tree, as the
	// twin's do (TestMerge).
	args = append(args, "merge-tree", "--write-tree", "--name-only", "--allow-unrelated-histories")
	cmd := exec.CommandContext(t.Context(), "git", append(args, extra...)...) //nolint:gosec // G204: a test running git with arguments it chose
	cmd.Env = gitEnv(dir)
	cmd.Stdin = strings.NewReader(stdin)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return out, 0
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return out, 1
	case strings.Contains(errb.String(), "handle_content_merge: Assertion"):
		return nil, gitAborted
	}
	t.Fatalf("git merge-tree: %v\n%s", err, errb.String())
	return nil, 0
}

// mergeTrees is `git merge-tree --write-tree` of each pair, theirs into
// ours, in the bare repository at dir. options are git's own. A merge git
// aborts on takes its process with it, so the pairs are then halved until it
// is alone.
func (g gitMerger) mergeTrees(t *testing.T, dir string, pairs [][2]string, options ...string) []gitAnswer {
	t.Helper()
	var in strings.Builder
	extra, status := []string{"--stdin"}, ""
	switch {
	case g.stdin:
		for _, p := range pairs {
			in.WriteString(p[0] + " " + p[1] + "\n")
		}
	case len(pairs) == 1:
		extra = []string{"-z", pairs[0][0], pairs[0][1]}
	default: // one merge a process
		answers := make([]gitAnswer, 0, len(pairs))
		for i := range pairs {
			answers = append(answers, g.mergeTrees(t, dir, pairs[i:i+1], options...)...)
		}
		return answers
	}
	out, code := runMergeTree(t, dir, in.String(), options, extra...)
	if code == gitAborted {
		if len(pairs) == 1 {
			return []gitAnswer{{aborted: true}}
		}
		half := len(pairs) / 2
		return append(g.mergeTrees(t, dir, pairs[:half], options...), g.mergeTrees(t, dir, pairs[half:], options...)...)
	}
	if !g.stdin {
		// The same output but for the status, which is the exit code, and the
		// empty field that ends a merge.
		status = strconv.Itoa(1-code) + "\x00"
		out = append(out, 0)
	}
	tokens := strings.Split(status+string(out), "\x00")
	answers := make([]gitAnswer, 0, len(pairs))
	next := func() string {
		if len(tokens) == 0 {
			t.Fatalf("git merge-tree: output ends after %d of %d merges", len(answers), len(pairs))
		}
		tok := tokens[0]
		tokens = tokens[1:]
		return tok
	}
	for range pairs {
		answers = append(answers, parseMergeTree(next))
	}
	return answers
}

// sideSuffix is what git adds to a path it moves out of the way of a
// directory, or of another kind of file: "~" and the side's name, here a
// commit's SHA. One in the way of both gets it twice.
var sideSuffix = regexp.MustCompile(`(~[0-9a-f]{40})+$`)

// unplacedKinds are the conflicts of a directory rename that can't put a
// file where it should go, or can't tell where that is.
func unplacedKinds() []string {
	return []string{"CONFLICT (file in way of directory rename)", "CONFLICT(directory rename collision)", "CONFLICT(directory rename unclear split)"}
}

// parseMergeTree reads one merge of `git merge-tree --write-tree --stdin
// --name-only` (NUL-separated): whether it is clean, the tree, and for a
// conflict the paths with conflicts, an empty field, and the messages (a
// count of paths, the paths, a kind and a text each), then an empty field.
func parseMergeTree(next func() string) gitAnswer {
	var a gitAnswer
	clean, tree := next() == "1", next()
	a.written = tree
	if clean {
		next()
		a.Tree = tree
		return a
	}
	seen := map[string]bool{}
	for p := next(); p != ""; p = next() {
		if p = sideSuffix.ReplaceAllString(p, ""); !seen[p] {
			seen[p] = true
			a.Conflicts = append(a.Conflicts, p)
		}
	}
	slices.Sort(a.Conflicts)
	for n := next(); n != ""; n = next() {
		count, err := strconv.Atoi(n)
		if err != nil {
			panic("git merge-tree: a message's path count is " + strconv.Quote(n))
		}
		about := make([]string, count)
		for i := range about {
			about[i] = next()
		}
		kind := next()
		if strings.HasPrefix(kind, "CONFLICT") && !slices.Contains(a.kinds, kind) {
			a.kinds = append(a.kinds, kind)
		}
		// A directory rename git gave up on conflicts at the path it
		// couldn't use, which only the message names.
		if slices.Contains(unplacedKinds(), kind) && !slices.Contains(a.Conflicts, about[0]) {
			a.Conflicts = append(a.Conflicts, about[0])
		}
		next() // the text
	}
	slices.Sort(a.Conflicts)
	slices.Sort(a.kinds)
	return a
}

// requireMergeTree skips, by name, where git is missing or its merge-tree
// can't write a tree (before 2.38), and notes whether it takes --stdin.
func requireMergeTree(t *testing.T) gitMerger {
	t.Helper()
	gittest.Require(t)
	out, err := exec.CommandContext(t.Context(), "git", "version").Output()
	if err != nil {
		t.Fatalf("git version: %v", err)
	}
	m := regexp.MustCompile(`(\d+)\.(\d+)`).FindStringSubmatch(string(out))
	if m == nil {
		t.Fatalf("git version: %q", out)
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major < 2 || (major == 2 && minor < 38) {
		t.Skipf("the merge oracle needs git 2.38 or later for `git merge-tree --write-tree`: this is %s", strings.TrimSpace(string(out)))
	}
	return gitMerger{stdin: os.Getenv("TWIN_MERGE_ORACLE_NO_STDIN") == "" && (major > 2 || minor >= 40)}
}

// oraclePaths are the paths the random trees use: few, so the sides collide,
// with a name that is a file or a directory (d), two directories a rename
// can move between (d, n), and a basename in two places (e.txt).
func oraclePaths() []string {
	return []string{"a", "b", "d", "d/x", "d/y", "n/x", "n/y", "e.txt", "sub/e.txt"}
}

func randomPath(r *rng.Source) string {
	paths := oraclePaths()
	return paths[r.IntN(len(paths))]
}

// put writes a file, removing whatever its path can't live beside: a file
// where it needs a directory, or the files under it.
func put(hc *histCommit, path, content string, mode gitmodel.Mode) {
	for p := range hc.Files {
		if strings.HasPrefix(p, path+"/") || strings.HasPrefix(path, p+"/") {
			remove(hc, p)
		}
	}
	if hc.Files == nil {
		hc.Files = map[string]string{}
	}
	if hc.Modes == nil {
		hc.Modes = map[string]gitmodel.Mode{}
	}
	hc.Files[path] = content
	delete(hc.Modes, path)
	if mode != "" && mode != gitmodel.ModeFile {
		hc.Modes[path] = mode
	}
}

func remove(hc *histCommit, path string) {
	delete(hc.Files, path)
	delete(hc.Modes, path)
}

// editTree makes one random change to a commit's tree: the whole-file cases
// a merge has rules for.
func editTree(r *rng.Source, hc *histCommit) {
	path := randomPath(r)
	content, has := hc.Files[path]
	existing := slices.Sorted(maps.Keys(hc.Files))
	switch k := r.IntN(20); {
	case k < 3 && has: // delete
		remove(hc, path)
	case k < 5: // a binary file, new or changed
		put(hc, path, "\x00bin"+randomLine(r), "")
	case k < 9 && !has && len(existing) > 0: // rename, maybe edited
		from := existing[r.IntN(len(existing))]
		moved, mode := hc.Files[from], hc.Modes[from]
		for range r.IntN(3) {
			moved = edited(r, moved, mode)
		}
		remove(hc, from)
		put(hc, path, moved, mode)
	case k < 11 && len(existing) > 0:
		moveDirectory(r, hc, existing)
	case k == 11 && has: // the executable bit
		if hc.Modes[path] == "" {
			hc.Modes[path] = gitmodel.ModeExec
		} else {
			delete(hc.Modes, path)
		}
	case k == 12: // a symbolic link
		put(hc, path, randomPath(r), gitmodel.ModeSymlink)
	case has && !gitmodel.IsBinary(content) && hc.Modes[path] != gitmodel.ModeSymlink && hc.Modes[path] != gitmodel.ModeGitlink:
		hc.Files[path] = editFile(r, content)
	default:
		put(hc, path, randomFile(r), "")
	}
}

// moveDirectory makes the file d a directory or the directory a file, or
// renames a directory (d to n, or back).
func moveDirectory(r *rng.Source, hc *histCommit, existing []string) {
	from, to := "d/", "n/"
	if r.IntN(2) == 0 {
		from, to = to, from
	}
	if c, ok := hc.Files["d"]; ok && r.IntN(2) == 0 {
		put(hc, "d/x", c, hc.Modes["d"])
		return
	}
	if c, ok := hc.Files["d/x"]; ok && r.IntN(3) == 0 {
		put(hc, "d", c, "")
		return
	}
	for _, p := range existing {
		if rest, ok := strings.CutPrefix(p, from); ok {
			c, mode := hc.Files[p], hc.Modes[p]
			remove(hc, p)
			put(hc, to+rest, c, mode)
		}
	}
}

// historyMaker grows a random history, with submodules in it if pins is set.
type historyMaker struct {
	r    *rng.Source
	pins bool
	h    []histCommit
	at   int
}

// edit makes one change to a commit's tree with change, or, in a history with
// submodules, sometimes one to a submodule, at one of path's paths.
func (m *historyMaker) edit(hc *histCommit, change func(*rng.Source, *histCommit), path func(*rng.Source) string) {
	if m.pins && m.r.IntN(5) < 2 {
		editSubmodule(m.r, hc, path)
		return
	}
	change(m.r, hc)
}

// root is a first tree of n files at path's paths, and in a history with
// submodules one or two of those.
func (m *historyMaker) root(n int, path func(*rng.Source) string) histCommit {
	var root histCommit
	for range n {
		put(&root, path(m.r), randomFile(m.r), "")
	}
	if m.pins {
		for range 1 + m.r.IntN(2) {
			put(&root, path(m.r), randomPin(m.r), gitmodel.ModeGitlink)
		}
	}
	return root
}

// add appends a commit on parents with a tree and some random edits to it.
// Its time is mostly later than the last commit's, sometimes the same second
// and sometimes earlier.
func (m *historyMaker) add(parents []int, files map[string]string, modes map[string]gitmodel.Mode, edits int) {
	switch m.r.IntN(6) {
	case 0:
	case 1:
		m.at = max(0, m.at-m.r.IntN(50))
	default:
		m.at += 1 + m.r.IntN(100)
	}
	hc := histCommit{Parents: parents, Files: maps.Clone(files), Modes: maps.Clone(modes), At: m.at}
	if hc.Files == nil {
		hc.Files = map[string]string{}
	}
	if hc.Modes == nil {
		hc.Modes = map[string]gitmodel.Mode{}
	}
	for range edits {
		m.edit(&hc, editTree, randomPath)
	}
	m.h = append(m.h, hc)
}

// merge appends a merge of q into p, unless one holds the other: the twin's
// merge of the contents, a conflict settled for p, and sometimes an edit.
func (m *historyMaker) merge(p, q int) bool {
	s, commits := mergeCase{Commits: m.h}.build()
	a, b := commits[p], commits[q]
	if s.IsAncestor(a.SHA, b.SHA) || s.IsAncestor(b.SHA, a.SHA) {
		return false
	}
	var base map[string]string
	if mb, ok := s.MergeBase(a.SHA, b.SHA); ok {
		c, _ := s.Commit(mb)
		base = c.Files
	}
	files, _ := gitmodel.MergeTrees(base, a.Files, b.Files)
	var merged histCommit
	for _, path := range slices.Sorted(maps.Keys(files)) { // a directory's files come after a file in its way, and win
		mode := m.h[q].Modes[path]
		if _, ok := m.h[p].Files[path]; ok {
			mode = m.h[p].Modes[path]
		}
		if mode == gitmodel.ModeGitlink && !gitmodel.ValidSHA(files[path]) {
			mode = "" // the merge took the other side's file
		}
		put(&merged, path, files[path], mode)
	}
	m.add([]int{p, q}, merged.Files, merged.Modes, m.r.IntN(2))
	return true
}

// randomMergeHistory is a few commits: each edits one earlier commit's
// tree, or merges two, or starts again from nothing, and some pairs are
// merged both ways round, which makes a criss-cross of whatever is built on
// the two merges.
func randomMergeHistory(r *rng.Source, pins bool) []histCommit {
	m := &historyMaker{r: r, pins: pins}
	m.h = []histCommit{m.root(2+r.IntN(4), randomPath)}
	for len(m.h) < 4+r.IntN(6) {
		recent := func() int { return len(m.h) - 1 - min(r.IntN(len(m.h)), r.IntN(len(m.h))) }
		p, q := recent(), recent()
		switch k := r.IntN(10); {
		case k < 2 && p != q && m.merge(p, q):
		case k < 5 && p != q && m.merge(p, q):
			m.merge(q, p)
		case k == 9 && r.IntN(3) == 0: // a second root: histories that share nothing
			m.add(nil, nil, nil, 2+r.IntN(3))
		default:
			m.add([]int{p}, m.h[p].Files, m.h[p].Modes, 1+r.IntN(3))
		}
	}
	for i := range m.h {
		if len(m.h[i].Modes) == 0 {
			m.h[i].Modes = nil
		}
	}
	return m.h
}

// randomMergeCases are random histories, and from each the merges of its
// last four commits with each other, where a criss-cross is, and of two
// pairs from anywhere: a merge costs little beside its history's objects.
func randomMergeCases(r *rng.Source, histories int, pins bool) []mergeCase {
	var cases []mergeCase
	for range histories {
		h := randomMergeHistory(r, pins)
		var pairs [][2]int
		for i := max(0, len(h)-4); i < len(h); i++ {
			for j := i + 1; j < len(h); j++ {
				pairs = append(pairs, [2]int{i, j})
			}
		}
		for range 2 {
			pairs = append(pairs, [2]int{r.IntN(len(h)), r.IntN(len(h))})
		}
		seen := map[[2]int]bool{}
		for _, pair := range pairs {
			if r.IntN(2) == 0 {
				pair[0], pair[1] = pair[1], pair[0]
			}
			if pair[0] == pair[1] || seen[pair] {
				continue
			}
			seen[pair] = true
			cases = append(cases, mergeCase{Commits: h, Ours: pair[0], Theirs: pair[1]})
		}
	}
	return cases
}

// shrink reduces a case to a smaller one of the same class, until no single
// step keeps it: commits, parents, paths, lines and modes are dropped, and
// times made plain.
func (g gitMerger) shrink(t *testing.T, c mergeCase, class string) mergeCase {
	t.Helper()
	dir := t.TempDir()
	for {
		candidates := smaller(c)
		verdicts := g.judgeIn(t, dir, candidates)
		i := slices.IndexFunc(verdicts, func(v verdict) bool { return v.class == class })
		if i < 0 {
			return c
		}
		c = candidates[i]
	}
}

// shrinker collects the cases one step smaller than c.
type shrinker struct {
	c   mergeCase
	out []mergeCase
}

// try keeps a copy of the case with a change made, if the change says it
// made one.
func (s *shrinker) try(change func(n *mergeCase) bool) {
	n := s.c.clone()
	if change(&n) {
		s.out = append(s.out, n)
	}
}

// smaller is every case one step smaller than c, the biggest steps first.
func smaller(c mergeCase) []mergeCase {
	s := &shrinker{c: c}
	s.unreached()
	for i := range c.Commits {
		s.commit(i)
	}
	paths, lines := map[string]bool{}, map[string]bool{}
	for _, hc := range c.Commits {
		for p, content := range hc.Files {
			paths[p] = true
			if hc.Modes[p] == gitmodel.ModeGitlink {
				continue // a commit's ID has no lines to drop
			}
			for _, l := range gitmodel.Lines(content) {
				lines[p+"\x00"+l] = true
			}
		}
	}
	sorted := slices.Sorted(maps.Keys(paths))
	for _, p := range sorted { // a path gone from every commit
		s.try(func(n *mergeCase) bool {
			for i := range n.Commits {
				remove(&n.Commits[i], p)
			}
			return true
		})
	}
	for i := range c.Commits {
		s.asParent(i, sorted)
	}
	for _, key := range slices.Sorted(maps.Keys(lines)) {
		s.withoutLine(key)
	}
	for _, p := range sorted { // a path's modes gone
		s.try(func(n *mergeCase) bool {
			changed := false
			for i := range n.Commits {
				if _, ok := n.Commits[i].Modes[p]; ok {
					delete(n.Commits[i].Modes, p)
					changed = true
				}
			}
			return changed
		})
	}
	s.try(func(n *mergeCase) bool { // plain times
		changed := false
		for i := range n.Commits {
			changed = changed || n.Commits[i].At != i
			n.Commits[i].At = i
		}
		return changed
	})
	return s.out
}

// withoutLine is a line gone from every version of a file; key is the path,
// a NUL and the line.
func (s *shrinker) withoutLine(key string) {
	p, line, _ := strings.Cut(key, "\x00")
	s.try(func(n *mergeCase) bool {
		for i := range n.Commits {
			if content, ok := n.Commits[i].Files[p]; ok && n.Commits[i].Modes[p] != gitmodel.ModeGitlink {
				n.Commits[i].Files[p] = strings.Join(slices.DeleteFunc(gitmodel.Lines(content), func(l string) bool { return l == line }), "")
			}
		}
		return true
	})
}

// unreached drops the commits neither tip reaches.
func (s *shrinker) unreached() {
	s.try(func(n *mergeCase) bool {
		keep := make([]bool, len(n.Commits))
		var mark func(i int)
		mark = func(i int) {
			if keep[i] {
				return
			}
			keep[i] = true
			for _, p := range n.Commits[i].Parents {
				mark(p)
			}
		}
		mark(n.Ours)
		mark(n.Theirs)
		return dropCommits(n, keep)
	})
}

// commit is the steps at commit i: a tip moved to its parent, the commit
// taken out of the middle (its children take its parents), a parent dropped.
func (s *shrinker) commit(i int) {
	c, hc := s.c, s.c.Commits[i]
	for _, p := range hc.Parents {
		if i == c.Ours && p != c.Theirs {
			s.try(func(n *mergeCase) bool { n.Ours = p; return true })
		}
		if i == c.Theirs && p != c.Ours {
			s.try(func(n *mergeCase) bool { n.Theirs = p; return true })
		}
	}
	if i != c.Ours && i != c.Theirs {
		s.try(func(n *mergeCase) bool {
			for j := range n.Commits {
				parents := spliced(n.Commits[j].Parents, i, hc.Parents)
				if len(parents) > 2 {
					return false
				}
				n.Commits[j].Parents = parents
			}
			keep := slices.Repeat([]bool{true}, len(n.Commits))
			keep[i] = false
			return dropCommits(n, keep)
		})
	}
	for k := range hc.Parents {
		s.try(func(n *mergeCase) bool {
			n.Commits[i].Parents = slices.Delete(n.Commits[i].Parents, k, k+1)
			return true
		})
	}
}

// spliced is parents with gone replaced by its own parents, each once.
func spliced(parents []int, gone int, its []int) []int {
	var out []int
	for _, p := range parents {
		add := []int{p}
		if p == gone {
			add = its
		}
		for _, a := range add {
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

// asParent is, for each path commit i changed, the commit with the path as
// its first parent has it.
func (s *shrinker) asParent(i int, paths []string) {
	hc := s.c.Commits[i]
	if len(hc.Parents) == 0 {
		return
	}
	parent := s.c.Commits[hc.Parents[0]]
	for _, p := range paths {
		was, had := parent.Files[p]
		is, has := hc.Files[p]
		if was == is && had == has && parent.Modes[p] == hc.Modes[p] {
			continue
		}
		s.try(func(n *mergeCase) bool {
			remove(&n.Commits[i], p)
			if had {
				put(&n.Commits[i], p, was, parent.Modes[p])
			}
			return true
		})
	}
}

// dropCommits removes the commits not kept and renumbers the rest. It
// reports whether any went.
func dropCommits(n *mergeCase, keep []bool) bool {
	index := make([]int, len(n.Commits))
	var kept []histCommit
	for i, hc := range n.Commits {
		if !keep[i] {
			continue
		}
		index[i] = len(kept)
		for j, p := range hc.Parents {
			hc.Parents[j] = index[p]
		}
		kept = append(kept, hc)
	}
	if len(kept) == len(n.Commits) {
		return false
	}
	n.Ours, n.Theirs, n.Commits = index[n.Ours], index[n.Theirs], kept
	return true
}

// declaredClasses are the classes of difference the twin declares (docs/git.md
// "Decisions"): the oracle counts them and lets them pass.
func declaredClasses() map[string]string {
	return map[string]string{
		classAborts:   "one side renamed a submodule or a symbolic link, the other made one of the other kind at its old name and has something at the new one: an assertion fails in git, which answers nothing; the twin a conflict",
		classUnlisted: "git lists the file a directory rename moved, not the file in its way; both conflict",
		classMarkers:  "one side renamed a file, the two files then at its new name merge cleanly, and the rename's own merge conflicts: git leaves the markers and calls it clean, the twin a conflict",
	}
}

// fixedMergeCase is a history the oracle found, kept: class is how the twin
// differs from git on it, empty for not at all.
type fixedMergeCase struct {
	name, class string
	c           mergeCase
}

// fixedMergeCases are the differences the oracle found, each shrunk to its
// smallest history: the ones fixed agree with git, and the ones declared
// still differ as their class says, so a fix to one shows here.
func fixedMergeCases() []fixedMergeCase {
	exec := map[string]gitmodel.Mode{"f": gitmodel.ModeExec}
	lines := func(s string) string { return strings.ReplaceAll(s, "/", "\n") }
	return []fixedMergeCase{
		{name: "a file where the other side has a directory conflicts", c: mergeCase{Ours: 1, Theirs: 0, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d": ""}},
			{At: 1, Files: map[string]string{"d/y": ""}},
		}}},
		{name: "a file in the way of a directory kept by a change against a deletion", c: mergeCase{Ours: 2, Theirs: 1, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d/y": "}\n}\n}\n"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"d/y": "}\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"d": ""}},
		}}},
		{name: "the executable bit alone against a deletion conflicts", c: mergeCase{Ours: 2, Theirs: 1, Commits: []histCommit{
			{At: 0, Files: map[string]string{"f": ""}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"f": ""}, Modes: exec},
			{Parents: []int{0}, At: 2, Files: map[string]string{}},
		}}},
		{name: "the executable bit and a deletion, with a file in the directory's way", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d/y": ""}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"d": ""}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"d/y": ""}, Modes: map[string]gitmodel.Mode{"d/y": gitmodel.ModeExec}},
		}}},
		{name: "the executable bit on one side and a binary change on the other merge", c: mergeCase{Ours: 2, Theirs: 1, Commits: []histCommit{
			{At: 0, Files: map[string]string{"f": ""}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"f": "\x00bingamma\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"f": ""}, Modes: exec},
		}}},
		{name: "two files where the base had a symbolic link merge against nothing", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"f": "x"}, Modes: map[string]gitmodel.Mode{"f": gitmodel.ModeSymlink}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"f": "}\n"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"f": ""}},
		}}},
		{name: "a symbolic link made a file of the same bytes on one side, and another file on the other", c: mergeCase{Ours: 2, Theirs: 1, Commits: []histCommit{
			{At: 0, Files: map[string]string{"f": "a"}, Modes: map[string]gitmodel.Mode{"f": gitmodel.ModeSymlink}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"f": "a"}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"f": "}\n"}},
		}}},
		{name: "a file made a symbolic link with the same bytes on one side, and another link on the other", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"f": "a"}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"f": "a"}, Modes: map[string]gitmodel.Mode{"f": gitmodel.ModeSymlink}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"f": "b"}, Modes: map[string]gitmodel.Mode{"f": gitmodel.ModeSymlink}},
		}}},
		// The default diff of theirs splits it another way from histogram's,
		// and doesn't touch the line ours removed.
		{name: "a line removed from a file the other side rewrote", c: mergeCase{Ours: 1, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"f": lines("a//one/a/b/{/b/end")}},
			{Parents: []int{0}, At: 1, Files: map[string]string{"f": lines("a//a/b/{/b/end")}},
			{Parents: []int{0}, At: 2, Files: map[string]string{"f": lines("b//{////a/a/{//{/")}},
		}}},
		{name: "a criss-cross whose two bases conflict", c: mergeCase{Ours: 3, Theirs: 2, Commits: []histCommit{
			{At: 0, Files: map[string]string{"d/y": "unique 558\n"}},
			{At: 1, Files: map[string]string{"d/y": "unique 558\nunique 850\n"}},
			{Parents: []int{1, 0}, At: 2, Files: map[string]string{"d/y": "unique 558\nunique 850\n"}},
			{Parents: []int{0, 1}, At: 3, Files: map[string]string{"d/y": "unique 558\n"}},
		}}},
	}
}

func TestFixedMergesMatchGit(t *testing.T) {
	t.Parallel()
	g := requireMergeTree(t)
	fixed := slices.Concat(fixedMergeCases(), fixedRenameCases(), fixedDirRenameCases(), fixedCrissCrosses(), fixedSubmoduleCases())
	cases := make([]mergeCase, len(fixed))
	for i, f := range fixed {
		cases[i] = f.c
	}
	for i, v := range g.judge(t, cases) {
		if f := fixed[i]; v.class != f.class {
			t.Errorf("%s: the difference from git is %q, want %q\n%s", f.name, v.class, f.class, v)
		}
	}
}

func (v verdict) String() string {
	if v.git.aborted {
		return "twin: " + v.twin.String() + "\ngit: aborted"
	}
	return fmt.Sprintf("twin: %s\ngit: %s %q", v.twin, v.git.mergeAnswer, v.git.kinds)
}

// oracleHistories is how many random histories, and as many cases of files
// moved about, and half as many criss-crosses and of each with submodules, the
// normal checks run: about two seconds of CPU, most of it writing loose
// objects. TWIN_MERGE_ORACLE sets another number for a longer
// hunt (8000 take over ten minutes, and gigabytes in TMPDIR), and TWIN_MERGE_ORACLE_SEED another seed.
const oracleHistories = 22

// envNumber is the number, at least 1, in an environment variable that makes a
// test's run longer or another one, or fallback where it isn't set.
func envNumber(t *testing.T, name string, fallback int) int {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		t.Fatalf("%s=%q: want a number, 1 or more", name, v)
	}
	return n
}

func TestMergesMatchGit(t *testing.T) {
	t.Parallel()
	g := requireMergeTree(t)
	histories := envNumber(t, "TWIN_MERGE_ORACLE", oracleHistories)
	seed := uint64(envNumber(t, "TWIN_MERGE_ORACLE_SEED", 20261224)) //nolint:gosec // G115: envNumber is never negative
	cases := randomMergeCases(rng.New(seed), histories, false)
	// A stream of its own, so that one kind of case doesn't change the other.
	moves := rng.New(seed)
	for range histories {
		cases = append(cases, randomMoveCase(moves, false))
	}
	crossed := rng.New(seed)
	for range (histories + 1) / 2 {
		cases = append(cases, randomCrissCross(crossed, false)...)
	}
	// These say nothing of the cases before them, which are of files alone.
	files, pinned := len(cases), rng.New(seed)
	for range (histories + 1) / 2 {
		cases = append(cases, randomMergeCases(pinned, 1, true)...)
		cases = append(cases, randomMoveCase(pinned, true))
		cases = append(cases, randomCrissCross(pinned, true)...)
	}
	verdicts := g.judge(t, cases)

	declared := declaredClasses()
	ofFiles, ofSubmodules, classes := map[string]int{}, map[string]int{}, map[string]int{}
	for i, v := range verdicts {
		seen := ofFiles
		if i >= files {
			seen = ofSubmodules
		}
		seen[v.outcome()]++
		if v.renamed {
			seen[renamesMatter]++
		}
		for _, kind := range v.git.kinds {
			seen[kind]++
		}
		if v.class == "" {
			continue
		}
		classes[v.class]++
		if _, ok := declared[v.class]; ok || classes[v.class] > 1 {
			continue
		}
		small := g.shrink(t, cases[i], v.class)
		t.Errorf("case %d, an undeclared difference %q, at its smallest:\n%s\n%s", i, v.class, small.literal(), g.judge(t, []mergeCase{small})[0])
	}
	t.Logf("%d histories, %d merges: %v; with submodules: %v; differences by class: %v", histories, len(cases), ofFiles, ofSubmodules, classes)
	if histories >= oracleHistories {
		checkOracleCoverage(t, ofFiles)
		checkSubmoduleCoverage(t, ofSubmodules)
	}
}

// outcome is what git made of the merge, for the oracle's count.
func (v verdict) outcome() string {
	switch {
	case v.crissCross:
		return crissCrosses
	case len(v.git.Conflicts) > 0:
		return "conflict"
	}
	return "clean"
}

// checkOracleCoverage fails if the random cases of files don't cover what they
// claim to: each kind of merge.
func checkOracleCoverage(t *testing.T, seen map[string]int) {
	t.Helper()
	checkFloors(t, seen, map[string]int{
		"clean": 100, "conflict": 30, crissCrosses: 40,
		"CONFLICT (contents)": 20, "CONFLICT (binary)": 10, "CONFLICT (modify/delete)": 8, "CONFLICT (file/directory)": 10,
		"CONFLICT (distinct modes)": 3, "CONFLICT (rename/delete)": 5,
		"CONFLICT (rename/rename)": 8, "CONFLICT (directory rename suggested)": 4, renamesMatter: 25,
	})
}

// checkFloors fails where fewer merges than a floor were seen.
func checkFloors(t *testing.T, seen, floors map[string]int) {
	t.Helper()
	for what, atLeast := range floors {
		if seen[what] < atLeast {
			t.Errorf("too few merges with %q: %d, want %d", what, seen[what], atLeast)
		}
	}
}
