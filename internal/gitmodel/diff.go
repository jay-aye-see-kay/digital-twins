package gitmodel

import (
	"slices"
	"strconv"
	"strings"
)

// Status is how a file differs between two trees.
type Status string

// Statuses. A rename is found as git finds it (rename.go). Copies are not:
// `git diff` doesn't look for them by default.
const (
	Added    Status = "added"
	Removed  Status = "removed"
	Modified Status = "modified"
	Renamed  Status = "renamed"
)

// contextLines is the unchanged lines a hunk keeps around a change, as git's
// default.
const contextLines = 3

// interHunkContext is how many more unchanged lines may separate two changes
// and still join them in one hunk: GitHub's per-file patches join changes 7
// lines apart, git's default only 6 (observed: GitHub's patches are
// `git diff --inter-hunk-context=1`). A pull request's whole diff and patch
// use git's default, 0 (observed: text.go).
const interHunkContext = 1

// Hunk is one `@@` block of a unified diff.
type Hunk struct {
	// OldStart and NewStart are the first line of the hunk on each side
	// (1-based; for an empty side, the line before, as git prints it).
	OldStart, OldLines int
	NewStart, NewLines int
	// Heading is the text git prints after the header's closing "@@": the
	// enclosing function, by git's default rule (heading).
	Heading string
	// Lines are the hunk's lines, each prefixed " ", "-" or "+", with the
	// line's own terminator kept ("\n", or none for a last line without one).
	Lines []string
}

// FileDiff is one file's difference between two trees.
type FileDiff struct {
	Path string
	// PreviousPath is a renamed file's path before.
	PreviousPath string
	// Similarity is a renamed file's similarity index, the percentage git
	// prints: 100 for an exact rename.
	Similarity int
	Status     Status
	// OldMode and NewMode are the file's mode on each side, empty for the
	// side that doesn't have it. A change of mode alone is Modified with no
	// hunks; a change of type (a file to a symlink or a submodule, say) is
	// Modified with its contents' counts and hunks, which git prints as the
	// old file deleted and the new one added.
	OldMode, NewMode Mode
	// Binary is a file git treats as binary on either side: it has no hunks
	// and counts no lines, as `git diff --numstat` prints "-".
	Binary    bool
	Additions int
	Deletions int
	Hunks     []Hunk
}

// Patch is the unified diff GitHub shows for the file: the hunks, from the
// first "@@" line, each header followed by its heading as git prints it,
// without git's file headers and without a trailing newline (observed: the
// headings of 1700 files of cli/cli's pull requests are git's default rule's).
func (f FileDiff) Patch() string {
	var b strings.Builder
	for i, h := range f.Hunks {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString("@@ -" + rangeText(h.OldStart, h.OldLines) + " +" + rangeText(h.NewStart, h.NewLines) + " @@")
		if h.Heading != "" {
			b.WriteString(" " + h.Heading)
		}
		for _, l := range h.Lines {
			b.WriteString("\n")
			if text, ok := strings.CutSuffix(l, "\n"); ok {
				b.WriteString(text)
			} else {
				b.WriteString(l + "\n\\ No newline at end of file")
			}
		}
	}
	return b.String()
}

func rangeText(start, n int) string {
	if n == 1 {
		return strconv.Itoa(start)
	}
	return strconv.Itoa(start) + "," + strconv.Itoa(n)
}

// Covers reports whether a line of the file is inside one of the hunks, on
// the new side (right) or the old side (left): the lines GitHub lets a review
// comment name.
func (f FileDiff) Covers(line int, right bool) bool {
	for _, h := range f.Hunks {
		start, n := h.OldStart, h.OldLines
		if right {
			start, n = h.NewStart, h.NewLines
		}
		if n > 0 && line >= start && line < start+n {
			return true
		}
	}
	return false
}

// Lines splits content into lines, each keeping its terminator.
func Lines(content string) []string {
	var lines []string
	for content != "" {
		i := strings.IndexByte(content, '\n')
		if i < 0 {
			lines = append(lines, content)
			break
		}
		lines = append(lines, content[:i+1])
		content = content[i+1:]
	}
	return lines
}

// DiffTrees compares two trees (path to content) and returns one FileDiff for
// each file that differs, ordered by path (observed on both of GitHub's APIs),
// a renamed file at its new path.
func DiffTrees(oldFiles, newFiles map[string]string) []FileDiff {
	return diffTrees(treeSide{files: oldFiles}, treeSide{files: newFiles}, interHunkContext)
}

// treeSide is one tree as a diff reads it: its files and the modes of those that
// aren't regular files.
type treeSide struct {
	files map[string]string
	modes map[string]Mode
}

// sideOf is a commit's tree, or the empty tree for nil.
func sideOf(c *Commit) treeSide {
	if c == nil {
		return treeSide{}
	}
	return treeSide{files: c.Files, modes: c.Modes}
}

// mode is a path's mode, or "" if the tree doesn't have it.
func (s treeSide) mode(p string) Mode {
	if _, ok := s.files[p]; !ok {
		return ""
	}
	if m, ok := s.modes[p]; ok {
		return m
	}
	return ModeFile
}

// text is what git diffs for a path: a blob's content, or for a submodule
// "Subproject commit <sha>" and a newline.
func (s treeSide) text(p string) string {
	if s.modes[p] == ModeGitlink {
		return "Subproject commit " + s.files[p] + "\n"
	}
	return s.files[p]
}

// fileType is the part of a mode git calls its type (S_IFMT): a regular
// file, executable or not, a symlink or a submodule.
func fileType(m Mode) Mode {
	if m == ModeExec {
		return ModeFile
	}
	return m
}

// diffTrees is DiffTrees with interHunk lines of inter-hunk context.
func diffTrees(oldSide, newSide treeSide, interHunk int) []FileDiff {
	oldFiles, newFiles := oldSide.files, newSide.files
	paths := map[string]bool{}
	for p := range oldFiles {
		paths[p] = true
	}
	for p := range newFiles {
		paths[p] = true
	}
	sorted := slices.Sorted(mapKeys(paths))
	var removed, added []string
	for _, p := range sorted {
		_, inOld := oldFiles[p]
		_, inNew := newFiles[p]
		switch {
		case !inOld:
			added = append(added, p)
		case !inNew:
			removed = append(removed, p)
		}
	}
	renamedFrom, scores := detectRenames(removed, added, oldSide, newSide)
	sources := map[string]bool{}
	for _, src := range renamedFrom {
		sources[src] = true
	}
	out := make([]FileDiff, 0, len(sorted))
	for _, p := range sorted {
		if src, renamed := renamedFrom[p]; renamed {
			f := diffFile(p, Renamed, oldSide.text(src), newSide.text(p), interHunk)
			f.PreviousPath = src
			// git's similarity_index: the score as a whole percentage.
			f.Similarity = scores[p] * 100 / maxScore
			f.OldMode, f.NewMode = oldSide.mode(src), newSide.mode(p)
			out = append(out, f)
		} else if f, changed := diffPath(oldSide, newSide, p, interHunk); changed && !sources[p] {
			out = append(out, f)
		}
	}
	return out
}

// diffPath is one path's diff when it isn't part of a rename, and whether
// its content or mode changed.
func diffPath(oldSide, newSide treeSide, p string, interHunk int) (FileDiff, bool) {
	oldContent, inOld := oldSide.files[p]
	newContent, inNew := newSide.files[p]
	var f FileDiff
	switch {
	case inOld && inNew && oldContent == newContent && oldSide.mode(p) == newSide.mode(p):
		return f, false
	case !inOld:
		f = diffFile(p, Added, "", newSide.text(p), interHunk)
	case !inNew:
		f = diffFile(p, Removed, oldSide.text(p), "", interHunk)
	default:
		f = diffFile(p, Modified, oldSide.text(p), newSide.text(p), interHunk)
	}
	f.OldMode, f.NewMode = oldSide.mode(p), newSide.mode(p)
	return f, true
}

func mapKeys(m map[string]bool) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// diffFile builds a file's counts and hunks from its two versions, as git's
// unified diff with interHunk lines of inter-hunk context.
func diffFile(path string, status Status, oldContent, newContent string, interHunk int) FileDiff {
	f := FileDiff{Path: path, Status: status}
	if IsBinary(oldContent) || IsBinary(newContent) {
		f.Binary = true
		return f
	}
	a, b := Lines(oldContent), Lines(newContent)
	changes := xdiff(a, b)
	for _, c := range changes {
		f.Deletions += c.chg1
		f.Additions += c.chg2
	}
	var heading string
	searched := -1 // the old line (0-based) the last hunk's heading search started at
	for start := 0; start < len(changes); {
		end := start
		for end+1 < len(changes) && changes[end+1].i1-(changes[end].i1+changes[end].chg1) <= 2*contextLines+interHunk {
			end++
		}
		s1, s2 := max(changes[start].i1-contextLines, 0), max(changes[start].i2-contextLines, 0)
		last := changes[end]
		e1, e2 := min(last.i1+last.chg1+contextLines, len(a)), min(last.i2+last.chg2+contextLines, len(b))
		if l, ok := findHeading(a, s1-1, searched); ok {
			heading = l
		}
		searched = s1 - 1
		f.Hunks = append(f.Hunks, hunk(a, b, changes[start:end+1], s1, e1, s2, e2, heading))
		start = end + 1
	}
	return f
}

// hunk is the hunk of changes, from line s1 to before e1 of the old side
// (s2 to e2 of the new).
func hunk(a, b []string, changes []change, s1, e1, s2, e2 int, heading string) Hunk {
	h := Hunk{OldStart: s1 + 1, OldLines: e1 - s1, NewStart: s2 + 1, NewLines: e2 - s2, Heading: heading}
	i1 := s1
	for _, c := range changes {
		for ; i1 < c.i1; i1++ {
			h.Lines = append(h.Lines, " "+a[i1])
		}
		for _, l := range a[c.i1 : c.i1+c.chg1] {
			h.Lines = append(h.Lines, "-"+l)
		}
		for _, l := range b[c.i2 : c.i2+c.chg2] {
			h.Lines = append(h.Lines, "+"+l)
		}
		i1 = c.i1 + c.chg1
	}
	for ; i1 < e1; i1++ {
		h.Lines = append(h.Lines, " "+a[i1])
	}
	// git prints the line before an empty range.
	if h.OldLines == 0 {
		h.OldStart--
	}
	if h.NewLines == 0 {
		h.NewStart--
	}
	return h
}

// headingBytes is the most of a line a heading keeps: git's buffer.
const headingBytes = 80

// findHeading is git's search for a hunk's heading (xdiff's get_func_line
// with the default funcname rule, def_ff): the nearest old line before the
// hunk, from start back to but not including limit, that starts with an ASCII
// letter, "_" or "$", cut to 80 bytes and trimmed of trailing whitespace.
// When nothing is found the hunk keeps the previous hunk's heading, which is
// why the search stops where the previous one began.
func findHeading(lines []string, start, limit int) (string, bool) {
	for l := start; l > limit && l >= 0; l-- {
		line := lines[l]
		if line == "" {
			continue
		}
		c := line[0]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && c != '_' && c != '$' {
			continue
		}
		if len(line) > headingBytes {
			line = line[:headingBytes]
		}
		// git's isspace: tab, newline, carriage return and space.
		return strings.TrimRight(line, " \t\n\r"), true
	}
	return "", false
}

// MapLine follows a line of the old content to the new content: the line it
// has there, or false if the line was removed or changed. It is how a review
// thread's line moves when the code under it does.
func MapLine(oldContent, newContent string, line int) (int, bool) {
	a := Lines(oldContent)
	i := line - 1 // 0-based
	if i < 0 || i >= len(a) {
		return 0, false
	}
	shift := 0
	for _, c := range xdiff(a, Lines(newContent)) {
		if i < c.i1 {
			break
		}
		if i < c.i1+c.chg1 {
			return 0, false
		}
		shift = c.i2 + c.chg2 - (c.i1 + c.chg1)
	}
	return i + shift + 1, true
}
