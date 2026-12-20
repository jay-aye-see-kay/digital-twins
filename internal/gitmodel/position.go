package gitmodel

import "strings"

// A file diff's positions are how GitHub numbers the lines of a file's
// patch for review comments (REST's position, GraphQL's position and
// originalPosition): the line just below the first "@@" header is 1, and the
// count goes on through every later line of the patch, each later hunk's
// header and each "\ No newline at end of file" included (the description of
// pulls/create-review-comment; observed for added, context and removed
// lines across hunks, the diffs capture's 062; believed for "\ No newline"
// lines: docs/domain-pull-requests.md, "Placing a comment by position").

// DiffPlace is one line of a file's diff by position: the line of the file
// it shows on the new side (Right) or the old side, and the hunk it is in.
type DiffPlace struct {
	Position int
	Line     int
	Right    bool
	// Hunk is the hunk's index, and Index the line's index in its Lines.
	Hunk, Index int
}

// walk calls fn for each line of the diff in order, with the line's place
// on the side it shows (a context line shows both, and is given as the new
// side's with old the old side's line), until fn returns false.
func (f FileDiff) walk(fn func(p DiffPlace, kind byte, old int) bool) {
	pos := 0
	for hi, h := range f.Hunks {
		if hi > 0 {
			pos++ // a later hunk's header is a line of the diff
		}
		oldN, newN := h.OldStart, h.NewStart
		for li, l := range h.Lines {
			pos++
			p := DiffPlace{Position: pos, Hunk: hi, Index: li}
			switch l[0] {
			case ' ':
				p.Line, p.Right = newN, true
				if !fn(p, ' ', oldN) {
					return
				}
				oldN++
				newN++
			case '-':
				p.Line = oldN
				if !fn(p, '-', oldN) {
					return
				}
				oldN++
			case '+':
				p.Line, p.Right = newN, true
				if !fn(p, '+', oldN) {
					return
				}
				newN++
			}
			if !strings.HasSuffix(l, "\n") {
				pos++ // "\ No newline at end of file" is a line of the diff too
			}
		}
	}
}

// PlaceOf finds a line of the file, on the new side if right, else the old,
// in the diff: a context line is found from either side, at its one
// position.
func (f FileDiff) PlaceOf(line int, right bool) (DiffPlace, bool) {
	var got DiffPlace
	found := false
	f.walk(func(p DiffPlace, kind byte, old int) bool {
		switch kind {
		case ' ':
			found = (right && p.Line == line) || (!right && old == line)
		case '-':
			found = !right && p.Line == line
		case '+':
			found = right && p.Line == line
		}
		if found {
			got = p
			if !right {
				got.Line, got.Right = line, false
			}
		}
		return !found
	})
	return got, found
}

// AtPosition is the line a position names: an added or context line on the
// new side, a removed line on the old. A later hunk's header, a "\ No
// newline at end of file" and a position outside the diff name no line.
func (f FileDiff) AtPosition(position int) (DiffPlace, bool) {
	var got DiffPlace
	found := false
	f.walk(func(p DiffPlace, _ byte, _ int) bool {
		if p.Position == position {
			got, found = p, true
		}
		return p.Position < position
	})
	return got, found
}

// HunkTo is the hunk of p's line, from its header to the line (the header
// keeps the whole hunk's counts), as GitHub's diff_hunk reads.
func (f FileDiff) HunkTo(p DiffPlace) string {
	cut := f.Hunks[p.Hunk]
	cut.Lines = cut.Lines[:p.Index+1]
	return FileDiff{Hunks: []Hunk{cut}}.Patch()
}
