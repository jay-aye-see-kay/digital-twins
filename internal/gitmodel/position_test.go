package gitmodel_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// positionsDiff is a two-hunk diff of a.txt: l3 becomes L3, l18 goes, and
// the new file loses its final newline:
//
//	@@ -1,6 +1,6 @@        (no position)
//	 l1 ... l2             1, 2
//	-l3  +L3               3 (old 3), 4 (new 3)
//	 l4 ... l6             5, 6, 7
//	@@ -15,6 +15,5 @@ l14  8
//	 l15 l16 l17           9, 10, 11
//	-l18                   12 (old 18)
//	 l19                   13 (new 18)
//	-l20  +l20             14 (old 20), 15 (new 19)
//	\ No newline ...       16
func positionsDiff(t *testing.T) gitmodel.FileDiff {
	t.Helper()
	var old, nw []string
	for i := 1; i <= 20; i++ {
		old = append(old, fmt.Sprintf("l%d", i))
		switch i {
		case 3:
			nw = append(nw, "L3")
		case 18:
		default:
			nw = append(nw, fmt.Sprintf("l%d", i))
		}
	}
	d := gitmodel.DiffTrees(map[string]string{"a.txt": strings.Join(old, "\n") + "\n"}, map[string]string{"a.txt": strings.Join(nw, "\n")})
	if len(d) != 1 || len(d[0].Hunks) != 2 {
		t.Fatalf("the diff: %+v", d)
	}
	return d[0]
}

// TestAtPosition: a position counts from the line below the first header,
// a later header and a "\ No newline" line counting too; an added or
// context line is the new side's, a removed line the old side's.
func TestAtPosition(t *testing.T) {
	t.Parallel()
	d := positionsDiff(t)
	for _, c := range []struct {
		position, line int
		right, ok      bool
	}{
		{1, 1, true, true}, {2, 2, true, true},
		{3, 3, false, true}, {4, 3, true, true},
		{7, 6, true, true},
		{8, 0, false, false}, // the second hunk's header
		{9, 15, true, true},
		{12, 18, false, true}, {13, 18, true, true},
		{14, 20, false, true}, {15, 19, true, true},
		{16, 0, false, false}, // "\ No newline at end of file"
		{17, 0, false, false}, {0, 0, false, false}, {-1, 0, false, false},
	} {
		p, ok := d.AtPosition(c.position)
		if ok != c.ok || (ok && (p.Line != c.line || p.Right != c.right || p.Position != c.position)) {
			t.Errorf("position %d: %+v %v, want line %d right %v (%v)", c.position, p, ok, c.line, c.right, c.ok)
		}
	}
}

// TestPlaceOf: a line is found on its side, a context line from either
// side at its one position, and the place's hunk ends at the line.
func TestPlaceOf(t *testing.T) {
	t.Parallel()
	d := positionsDiff(t)
	for _, c := range []struct {
		line     int
		right    bool
		position int
	}{
		{3, true, 4}, {3, false, 3}, {6, true, 7}, {6, false, 7},
		{18, false, 12}, {18, true, 13}, {17, false, 11}, {17, true, 11},
		{20, false, 14}, {19, true, 15}, {19, false, 13},
		{10, true, 0}, {10, false, 0}, {30, true, 0},
	} {
		p, ok := d.PlaceOf(c.line, c.right)
		if ok != (c.position != 0) || (ok && (p.Position != c.position || p.Line != c.line || p.Right != c.right)) {
			t.Errorf("line %d right %v: %+v %v, want position %d", c.line, c.right, p, ok, c.position)
		}
		if back, _ := d.AtPosition(p.Position); ok && back.Position != p.Position {
			t.Errorf("line %d: AtPosition(%d) is %+v", c.line, p.Position, back)
		}
	}
	p, _ := d.PlaceOf(3, false)
	if got, want := d.HunkTo(p), "@@ -1,6 +1,6 @@\n l1\n l2\n-l3"; got != want {
		t.Errorf("the hunk to old line 3: %q, want %q", got, want)
	}
	p, _ = d.PlaceOf(17, true)
	if got, want := d.HunkTo(p), "@@ -15,6 +15,5 @@ l14\n l15\n l16\n l17"; got != want {
		t.Errorf("the hunk to line 17: %q, want %q", got, want)
	}
}
