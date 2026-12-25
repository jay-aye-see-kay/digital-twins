package gitmodel

import (
	"slices"
	"strings"
)

// The line merge git's merges make of a file both sides changed (xdiff's
// merge, at the level ort asks for), checked against the git binary:
// TestLineMergeMatchesGit, and TestConflictMarkersMatchGit for a conflict.

// span is n lines of a file, from the line at.
type span struct{ at, n int }

func (s span) end() int                   { return s.at + s.n }
func (s span) of(lines []string) []string { return lines[s.at:s.end()] }

// hunkSource is whose lines a merged file has in a hunk.
type hunkSource int

const (
	fromOurs hunkSource = iota + 1 // or from both, that made it alike
	fromTheirs
	fromNeither // a conflict
)

// mergeHunk is a place the sides changed the base, as lines of each side.
type mergeHunk struct {
	source       hunkSource
	ours, theirs span
}

// conflictMarks is how a conflict is written: the length of its markers and
// the name each side has on them.
type conflictMarks struct {
	size         int
	ours, theirs string
}

// mergeText is git's line merge of two versions of a file against their
// common one: ok is false, with no result, if it conflicts.
func mergeText(base, ours, theirs string) (string, bool) {
	return mergeLines(base, ours, theirs, nil)
}

// mergeLines is mergeText which, given marks, writes a conflict as git does:
// only the lines the two sides differ in, between markers.
func mergeLines(base, ours, theirs string, marks *conflictMarks) (string, bool) {
	b, o, t := Lines(base), Lines(ours), Lines(theirs)
	hunks := mergeHunks(b, o, t)
	clean := !slices.ContainsFunc(hunks, func(h mergeHunk) bool { return h.source == fromNeither })
	if !clean {
		if marks == nil {
			return "", false
		}
		hunks = joinConflicts(splitConflicts(hunks, o, t))
	}
	var out strings.Builder
	write := func(lines []string) {
		for _, l := range lines {
			out.WriteString(l)
		}
	}
	pos := 0 // the next line of ours to copy
	for _, h := range hunks {
		write(o[pos:h.ours.at])
		switch h.source {
		case fromOurs:
			write(h.ours.of(o))
		case fromTheirs:
			write(h.theirs.of(t))
		case fromNeither:
			marks.write(&out, h, b, o, t)
		}
		pos = h.ours.end()
	}
	write(o[pos:])
	return out.String(), clean
}

// mergeHunks is where the sides changed the base, in order. Each side's
// changes are found with the histogram diff, as ort finds them (mergeDiff);
// changes that overlap or touch (one ends on the line the other starts on, or
// both insert at one place) are one hunk, which conflicts unless both sides
// made it the same. A change both sides made alike, touching no other, is no
// hunk: ours has it already.
func mergeHunks(b, o, t []string) []mergeHunk {
	oursDiff, theirsDiff := mergeDiff(b, o), mergeDiff(b, t)
	var out []mergeHunk
	oursMore, theirsMore := 0, 0 // lines each side has more than the base, so far
	for len(oursDiff)+len(theirsDiff) > 0 {
		lo := len(b)
		for _, diff := range [][]change{oursDiff, theirsDiff} {
			if len(diff) > 0 {
				lo = min(lo, diff[0].i1)
			}
		}
		hi, oursN, theirsN := lo, 0, 0
		oursGrew, theirsGrew := 0, 0
		take := func(diff []change, n, grew *int) bool {
			if *n == len(diff) || diff[*n].i1 > hi {
				return false
			}
			c := diff[*n]
			hi = max(hi, c.i1+c.chg1)
			*n++
			*grew += c.chg2 - c.chg1
			return true
		}
		for take(oursDiff, &oursN, &oursGrew) || take(theirsDiff, &theirsN, &theirsGrew) {
		}
		h := mergeHunk{
			source: fromNeither,
			ours:   span{lo + oursMore, hi - lo + oursGrew},
			theirs: span{lo + theirsMore, hi - lo + theirsGrew},
		}
		alike := slices.Equal(h.ours.of(o), h.theirs.of(t))
		switch {
		case oursN == 0:
			h.source = fromTheirs
		case theirsN == 0, alike:
			h.source = fromOurs
		}
		oneChange := oursN == 1 && theirsN == 1 && oursDiff[0].i1 == theirsDiff[0].i1 && oursDiff[0].chg1 == theirsDiff[0].chg1
		if !alike || !oneChange {
			out = append(out, h)
		}
		oursDiff, theirsDiff = oursDiff[oursN:], theirsDiff[theirsN:]
		oursMore, theirsMore = oursMore+oursGrew, theirsMore+theirsGrew
	}
	return out
}

// splitConflicts leaves out of each conflict the lines the two sides have in
// common, which splits it where they are in the middle.
func splitConflicts(hunks []mergeHunk, o, t []string) []mergeHunk {
	var out []mergeHunk
	for _, h := range hunks {
		if h.source != fromNeither || h.ours.n == 0 || h.theirs.n == 0 {
			out = append(out, h)
			continue
		}
		for _, c := range mergeDiff(h.ours.of(o), h.theirs.of(t)) {
			out = append(out, mergeHunk{fromNeither, span{h.ours.at + c.i1, c.chg1}, span{h.theirs.at + c.i2, c.chg2}})
		}
	}
	return out
}

// conflictGap is how many lines two conflicts next to each other can have
// between them and still be written as one.
const conflictGap = 3

// joinConflicts makes one conflict of two with few lines between them.
func joinConflicts(hunks []mergeHunk) []mergeHunk {
	var out []mergeHunk
	for _, h := range hunks {
		if len(out) > 0 {
			last := &out[len(out)-1]
			if last.source == fromNeither && h.source == fromNeither && h.ours.at-last.ours.end() <= conflictGap {
				last.ours.n = h.ours.end() - last.ours.at
				last.theirs.n = h.theirs.end() - last.theirs.at
				continue
			}
		}
		out = append(out, h)
	}
	return out
}

// write writes a conflict: each side's lines between markers, whose lines end
// as the files' do.
func (m *conflictMarks) write(out *strings.Builder, h mergeHunk, b, o, t []string) {
	end := "\n"
	if crlfAt(o, h.ours.at-1) != endsLF && crlfAt(t, h.theirs.at-1) != endsLF && crlfAt(b, 0) == endsCRLF {
		end = "\r\n"
	}
	mark := func(char, label string) { out.WriteString(strings.Repeat(char, m.size) + label + end) }
	lines := func(of []string) {
		for _, l := range of {
			out.WriteString(l)
		}
		if len(of) > 0 && !strings.HasSuffix(of[len(of)-1], "\n") {
			out.WriteString(end)
		}
	}
	mark("<", " "+m.ours)
	lines(h.ours.of(o))
	mark("=", "")
	lines(h.theirs.of(t))
	mark(">", " "+m.theirs)
}

// lineEnd is how a file's lines end.
type lineEnd int

const (
	endsUnknown lineEnd = iota
	endsLF
	endsCRLF
)

// crlfAt is how a line ends, the first for a line before it. A last line with
// no newline ends as the one before it does, which an only line doesn't have.
func crlfAt(lines []string, i int) lineEnd {
	i = max(i, 0)
	if i == len(lines)-1 && !strings.HasSuffix(lines[i], "\n") {
		i--
	}
	switch {
	case i < 0 || len(lines) == 0:
		return endsUnknown
	case strings.HasSuffix(lines[i], "\r\n"):
		return endsCRLF
	}
	return endsLF
}
