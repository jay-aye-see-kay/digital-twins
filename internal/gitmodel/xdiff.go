package gitmodel

import "math"

// The line diff `git diff` makes by default (xdiff's Myers algorithm with its
// heuristics, then sliding each changed group to git's preferred place with
// the indent heuristic), which GitHub's patches are (observed: 1751 of 1759
// files of 260 cli/cli pull requests, the rest a display quirk; see
// docs/diffs.md). It is an independent implementation of git's behaviour,
// checked against the git binary on random files in gitoracle_test.go.

// change is one place the files differ: chg1 old lines from i1 replaced by
// chg2 new lines from i2 (0-based), as git's edit script has it.
type change struct{ i1, i2, chg1, chg2 int }

// xfile is one side of a diff.
type xfile struct {
	recs  []string // lines, each with its terminator
	class []int    // each line's equivalence class, shared by both sides
	// rchg marks changed lines, at index line+1, with an unchanged sentinel
	// before the first line and after the last.
	rchg []bool
	// The lines the Myers pass compares: not trimmed as a common prefix or
	// suffix, and not discarded. rindex is each one's line, ha its class.
	rindex, ha   []int
	dstart, dend int
}

func (f *xfile) nrec() int          { return len(f.recs) }
func (f *xfile) changed(i int) bool { return f.rchg[i+1] }
func (f *xfile) mark(i int, v bool) { f.rchg[i+1] = v }
func (f *xfile) same(i, j int) bool { return f.class[i] == f.class[j] }
func newXfile(recs []string) *xfile { return &xfile{recs: recs, rchg: make([]bool, len(recs)+2)} }

// Git's constants (xdiff's xdiffi.c and xprepare.c).
const (
	maxEqLimit    = 1024 // the most a line can repeat before it counts as common
	simScanWindow = 100  // how far the discard scan looks either way
	kpDisRun      = 4    // a run of discards keeps a common line if 1 in 4 or more
	maxCostMin    = 256  // the least edit cost before git settles for a good path
	heurMinCost   = 256  // the edit cost from which a long snake is taken early
	snakeCnt      = 20   // how long a snake is long
	kHeur         = 4    // how far ahead of the cost a sampled path must be
	// The indent heuristic: how many lines a group may slide, and its limits
	// on indentation and blank lines.
	indentMaxSliding = 100
	maxIndent        = 200
	maxBlanks        = 20
)

// xdiff is git's edit script from a to b, in order, as `git diff` makes it
// (with the indent heuristic, on by default). A merge diffs another way
// (mergeDiff).
func xdiff(a, b []string) []change {
	x1, x2 := newXfile(a), newXfile(b)
	classify(x1, x2)
	markMyers(x1, x2)
	changeCompact(x1, x2, defaultCompaction)
	changeCompact(x2, x1, defaultCompaction)
	return buildScript(x1, x2)
}

// markMyers marks the lines the Myers algorithm finds changed between two
// classified files, before any group is slid.
func markMyers(x1, x2 *xfile) {
	trimEnds(x1, x2)
	cleanupRecords(x1, x2)
	n1, n2 := len(x1.ha), len(x2.ha)
	ndiags := n1 + n2 + 3
	m := &myers{x1: x1, x2: x2, kvd: make([]int, 2*ndiags+2), fbase: n2 + 1, bbase: ndiags + n2 + 1}
	mxcost := bogosqrt(ndiags)
	m.mxcost = max(mxcost, maxCostMin)
	m.compare(0, n1, 0, n2, false)
}

// classify gives each distinct line a class, the same on both sides, and
// returns how many there are.
func classify(x1, x2 *xfile) int {
	ids := map[string]int{}
	for _, x := range []*xfile{x1, x2} {
		x.class = make([]int, len(x.recs))
		for i, r := range x.recs {
			id, ok := ids[r]
			if !ok {
				id = len(ids)
				ids[r] = id
			}
			x.class[i] = id
		}
	}
	return len(ids)
}

// trimEnds sets aside the common prefix and suffix.
func trimEnds(x1, x2 *xfile) {
	lim := min(x1.nrec(), x2.nrec())
	i := 0
	for i < lim && x1.class[i] == x2.class[i] {
		i++
	}
	x1.dstart, x2.dstart = i, i
	lim -= i
	j := 0
	for j < lim && x1.class[x1.nrec()-1-j] == x2.class[x2.nrec()-1-j] {
		j++
	}
	x1.dend, x2.dend = x1.nrec()-j-1, x2.nrec()-j-1
}

// bogosqrt is git's rough square root: a power of two.
func bogosqrt(n int) int {
	i := 1
	for ; n > 0; n >>= 2 {
		i <<= 1
	}
	return i
}

// cleanupRecords marks as changed the lines with no match on the other side,
// and the lines that repeat often there and sit among such lines, so the
// Myers pass compares only the rest.
func cleanupRecords(x1, x2 *xfile) {
	count := func(x *xfile) map[int]int {
		m := map[int]int{}
		for _, c := range x.class {
			m[c]++
		}
		return m
	}
	in1, in2 := count(x1), count(x2)
	discards := func(x *xfile, other map[int]int) []byte {
		dis := make([]byte, x.nrec()+1)
		mlim := min(bogosqrt(x.nrec()), maxEqLimit)
		for i := x.dstart; i <= x.dend; i++ {
			switch nm := other[x.class[i]]; {
			case nm == 0:
				dis[i] = 0
			case nm >= mlim:
				dis[i] = 2
			default:
				dis[i] = 1
			}
		}
		return dis
	}
	dis1, dis2 := discards(x1, in2), discards(x2, in1)
	keep := func(x *xfile, dis []byte) {
		for i := x.dstart; i <= x.dend; i++ {
			if dis[i] == 1 || (dis[i] == 2 && !cleanMultimatch(dis, i, x.dstart, x.dend)) {
				x.rindex = append(x.rindex, i)
				x.ha = append(x.ha, x.class[i])
			} else {
				x.mark(i, true)
			}
		}
	}
	keep(x1, dis1)
	keep(x2, dis2)
}

// cleanMultimatch reports whether a line that repeats often on the other side
// (dis 2) is discarded: when it sits in a run of unmatched and repeating
// lines, on both sides, that is mostly unmatched.
func cleanMultimatch(dis []byte, i, s, e int) bool {
	s = max(s, i-simScanWindow)
	e = min(e, i+simScanWindow)
	rdis0, rpdis0 := 0, 1
back:
	for r := 1; i-r >= s; r++ {
		switch dis[i-r] {
		case 0:
			rdis0++
		case 2:
			rpdis0++
		default:
			break back
		}
	}
	if rdis0 == 0 {
		return false
	}
	rdis1, rpdis1 := 0, 1
forward:
	for r := 1; i+r <= e; r++ {
		switch dis[i+r] {
		case 0:
			rdis1++
		case 2:
			rpdis1++
		default:
			break forward
		}
	}
	if rdis1 == 0 {
		return false
	}
	rdis1 += rdis0
	rpdis1 += rpdis0
	return rpdis1*kpDisRun < rpdis1+rdis1
}

// myers is the divide-and-conquer pass over the compared lines.
type myers struct {
	x1, x2       *xfile
	kvd          []int // the forward and backward furthest points, by diagonal
	fbase, bbase int
	mxcost       int
}

func (m *myers) kf(d int) *int { return &m.kvd[m.fbase+d] }
func (m *myers) kb(d int) *int { return &m.kvd[m.bbase+d] }

// compare marks the changed lines between off and lim on each side.
func (m *myers) compare(off1, lim1, off2, lim2 int, needMin bool) {
	ha1, ha2 := m.x1.ha, m.x2.ha
	for off1 < lim1 && off2 < lim2 && ha1[off1] == ha2[off2] {
		off1++
		off2++
	}
	for off1 < lim1 && off2 < lim2 && ha1[lim1-1] == ha2[lim2-1] {
		lim1--
		lim2--
	}
	switch {
	case off1 == lim1:
		for ; off2 < lim2; off2++ {
			m.x2.mark(m.x2.rindex[off2], true)
		}
	case off2 == lim2:
		for ; off1 < lim1; off1++ {
			m.x1.mark(m.x1.rindex[off1], true)
		}
	default:
		s := m.split(off1, lim1, off2, lim2, needMin)
		m.compare(off1, s.i1, off2, s.i2, s.minLo)
		m.compare(s.i1, lim1, s.i2, lim2, s.minHi)
	}
}

type splitPoint struct {
	i1, i2       int
	minLo, minHi bool
}

// split finds where an edit path crosses the middle of the box, searching
// forward and backward at once; past a cost it settles for a good path
// rather than the shortest.
//
//nolint:gocognit,gocyclo,cyclop,funlen,nestif // git's search, kept in one piece so it can be read against git's behaviour
func (m *myers) split(off1, lim1, off2, lim2 int, needMin bool) splitPoint {
	ha1, ha2 := m.x1.ha, m.x2.ha
	dmin, dmax := off1-lim2, lim1-off2
	fmid, bmid := off1-off2, lim1-lim2
	odd := (fmid-bmid)&1 != 0
	fmin, fmax := fmid, fmid
	bmin, bmax := bmid, bmid
	*m.kf(fmid) = off1
	*m.kb(bmid) = lim1
	for ec := 1; ; ec++ {
		gotSnake := false
		if fmin > dmin {
			fmin--
			*m.kf(fmin - 1) = -1
		} else {
			fmin++
		}
		if fmax < dmax {
			fmax++
			*m.kf(fmax + 1) = -1
		} else {
			fmax--
		}
		for d := fmax; d >= fmin; d -= 2 {
			var i1 int
			if *m.kf(d - 1) >= *m.kf(d + 1) {
				i1 = *m.kf(d - 1) + 1
			} else {
				i1 = *m.kf(d + 1)
			}
			prev1 := i1
			i2 := i1 - d
			for i1 < lim1 && i2 < lim2 && ha1[i1] == ha2[i2] {
				i1++
				i2++
			}
			if i1-prev1 > snakeCnt {
				gotSnake = true
			}
			*m.kf(d) = i1
			if odd && bmin <= d && d <= bmax && *m.kb(d) <= i1 {
				return splitPoint{i1, i2, true, true}
			}
		}
		if bmin > dmin {
			bmin--
			*m.kb(bmin - 1) = math.MaxInt
		} else {
			bmin++
		}
		if bmax < dmax {
			bmax++
			*m.kb(bmax + 1) = math.MaxInt
		} else {
			bmax--
		}
		for d := bmax; d >= bmin; d -= 2 {
			var i1 int
			if *m.kb(d - 1) < *m.kb(d + 1) {
				i1 = *m.kb(d - 1)
			} else {
				i1 = *m.kb(d + 1) - 1
			}
			prev1 := i1
			i2 := i1 - d
			for i1 > off1 && i2 > off2 && ha1[i1-1] == ha2[i2-1] {
				i1--
				i2--
			}
			if prev1-i1 > snakeCnt {
				gotSnake = true
			}
			*m.kb(d) = i1
			if !odd && fmin <= d && d <= fmax && i1 <= *m.kf(d) {
				return splitPoint{i1, i2, true, true}
			}
		}
		if needMin {
			continue
		}
		if gotSnake && ec > heurMinCost {
			best, spl := 0, splitPoint{}
			for d := fmax; d >= fmin; d -= 2 {
				dd := abs(d - fmid)
				i1 := *m.kf(d)
				i2 := i1 - d
				v := (i1 - off1) + (i2 - off2) - dd
				if v > kHeur*ec && v > best && off1+snakeCnt <= i1 && i1 < lim1 && off2+snakeCnt <= i2 && i2 < lim2 {
					for k := 1; ha1[i1-k] == ha2[i2-k]; k++ {
						if k == snakeCnt {
							best, spl.i1, spl.i2 = v, i1, i2
							break
						}
					}
				}
			}
			if best > 0 {
				spl.minLo, spl.minHi = true, false
				return spl
			}
			for d := bmax; d >= bmin; d -= 2 {
				dd := abs(d - bmid)
				i1 := *m.kb(d)
				i2 := i1 - d
				v := (lim1 - i1) + (lim2 - i2) - dd
				if v > kHeur*ec && v > best && off1 < i1 && i1 <= lim1-snakeCnt && off2 < i2 && i2 <= lim2-snakeCnt {
					for k := 0; ha1[i1+k] == ha2[i2+k]; k++ {
						if k == snakeCnt-1 {
							best, spl.i1, spl.i2 = v, i1, i2
							break
						}
					}
				}
			}
			if best > 0 {
				spl.minLo, spl.minHi = false, true
				return spl
			}
		}
		if ec >= m.mxcost {
			fbest, fbest1 := -1, -1
			for d := fmax; d >= fmin; d -= 2 {
				i1 := min(*m.kf(d), lim1)
				i2 := i1 - d
				if lim2 < i2 {
					i1, i2 = lim2+d, lim2
				}
				if fbest < i1+i2 {
					fbest, fbest1 = i1+i2, i1
				}
			}
			bbest, bbest1 := math.MaxInt, math.MaxInt
			for d := bmax; d >= bmin; d -= 2 {
				i1 := max(off1, *m.kb(d))
				i2 := i1 - d
				if i2 < off2 {
					i1, i2 = off2+d, off2
				}
				if i1+i2 < bbest {
					bbest, bbest1 = i1+i2, i1
				}
			}
			if (lim1+lim2)-bbest < fbest-(off1+off2) {
				return splitPoint{fbest1, fbest - fbest1, true, false}
			}
			return splitPoint{bbest1, bbest - bbest1, false, true}
		}
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// group is a run of changed lines in one file, from start to before end; an
// empty group sits just before the unchanged line at start.
type group struct{ start, end int }

func groupInit(x *xfile) group {
	g := group{}
	for x.changed(g.end) {
		g.end++
	}
	return g
}

func (g *group) next(x *xfile) bool {
	if g.end == x.nrec() {
		return false
	}
	g.start = g.end + 1
	for g.end = g.start; x.changed(g.end); g.end++ {
	}
	return true
}

// previous moves g to the group before it, as git's sync of the other file
// does: there always is one, as each group of x has its partner in the other.
func (g *group) previous(x *xfile) {
	if g.start == 0 {
		return
	}
	g.end = g.start - 1
	for g.start = g.end; x.changed(g.start - 1); g.start-- {
	}
}

// slideDown moves the group a line toward the end if the line after it
// equals its first, joining any group it meets.
func (g *group) slideDown(x *xfile) bool {
	if g.end < x.nrec() && x.same(g.start, g.end) {
		x.mark(g.start, false)
		x.mark(g.end, true)
		g.start++
		g.end++
		for x.changed(g.end) {
			g.end++
		}
		return true
	}
	return false
}

// slideUp moves the group a line toward the start if the line before it
// equals its last, joining any group it meets.
func (g *group) slideUp(x *xfile) bool {
	if g.start > 0 && x.same(g.start-1, g.end-1) {
		g.start--
		g.end--
		x.mark(g.start, true)
		x.mark(g.end, false)
		for x.changed(g.start - 1) {
			g.start--
		}
		return true
	}
	return false
}

// compaction is how changeCompact places the groups of a diff.
type compaction int

const (
	// defaultCompaction uses the indent heuristic.
	defaultCompaction compaction = iota
	// mergeCompaction is a merge's: no indent heuristic, and two groups slid
	// into line with each other are diffed again. The histogram diff may
	// leave lines changed on both sides that match once a group has slid;
	// Myers finds those itself.
	mergeCompaction
)

// changeCompact slides each group of changed lines in x (with o the other
// side, kept in step): to line up with a change on the other side if it can,
// else to where the indent heuristic scores best, or without it as far down
// as it goes.
//
//nolint:gocognit,cyclop // git's compaction, kept in one piece
func changeCompact(x, o *xfile, how compaction) {
	g, gO := groupInit(x), groupInit(o)
	for {
		if g.end != g.start {
			var earliestEnd, endMatchingOther, groupsize int
			for {
				groupsize = g.end - g.start
				endMatchingOther = -1
				for g.slideUp(x) {
					gO.previous(o)
				}
				earliestEnd = g.end
				if gO.end > gO.start {
					endMatchingOther = g.end
				}
				for g.slideDown(x) {
					gO.next(o)
					if gO.end > gO.start {
						endMatchingOther = g.end
					}
				}
				if groupsize == g.end-g.start {
					break
				}
			}
			switch {
			case g.end == earliestEnd:
			case endMatchingOther != -1:
				for gO.end == gO.start {
					g.slideUp(x)
					gO.previous(o)
				}
			case how == mergeCompaction:
			default:
				bestShift := indentShift(x, g.end, earliestEnd, groupsize)
				for g.end > bestShift {
					g.slideUp(x)
					gO.previous(o)
				}
			}
			if how == mergeCompaction && gO.end > gO.start {
				rediff(x, o, g.start, g.end, gO.start, gO.end)
			}
		}
		if !g.next(x) {
			return
		}
		gO.next(o)
	}
}

// indentShift is where the indent heuristic puts a group of groupsize lines
// that ends at end and can slide up to earliestEnd: the end with the best
// split score, the lowest on a tie.
func indentShift(x *xfile, end, earliestEnd, groupsize int) int {
	bestShift := -1
	var best splitScore
	for shift := max(earliestEnd, end-groupsize-1, end-indentMaxSliding); shift <= end; shift++ {
		var s splitScore
		s.add(measureSplit(x, shift))
		s.add(measureSplit(x, shift-groupsize))
		if bestShift == -1 || s.cmp(best) <= 0 {
			best, bestShift = s, shift
		}
	}
	return bestShift
}

// indentOf is a line's indent, tabs to the next multiple of 8, or -1 for a
// blank line.
func indentOf(line string) int {
	n := 0
	for i := range len(line) {
		switch line[i] {
		case ' ':
			n++
		case '\t':
			n += 8 - n%8
		case '\n', '\r':
		default:
			return n
		}
		if n >= maxIndent {
			return maxIndent
		}
	}
	return -1
}

// splitMeasure describes the lines around a split before line i.
type splitMeasure struct {
	endOfFile                   bool
	indent, preBlank, preIndent int
	postBlank, postIndent       int
}

func measureSplit(x *xfile, split int) splitMeasure {
	m := splitMeasure{indent: -1, preIndent: -1, postIndent: -1}
	if split >= x.nrec() {
		m.endOfFile = true
	} else {
		m.indent = indentOf(x.recs[split])
	}
	for i := split - 1; i >= 0; i-- {
		if m.preIndent = indentOf(x.recs[i]); m.preIndent != -1 {
			break
		}
		if m.preBlank++; m.preBlank == maxBlanks {
			m.preIndent = 0
			break
		}
	}
	for i := split + 1; i < x.nrec(); i++ {
		if m.postIndent = indentOf(x.recs[i]); m.postIndent != -1 {
			break
		}
		if m.postBlank++; m.postBlank == maxBlanks {
			m.postIndent = 0
			break
		}
	}
	return m
}

// The indent heuristic's weights, git's (found empirically by its author).
const (
	startOfFilePenalty              = 1
	endOfFilePenalty                = 21
	totalBlankWeight                = -30
	postBlankWeight                 = 6
	relativeIndentPenalty           = -4
	relativeIndentWithBlankPenalty  = 10
	relativeOutdentPenalty          = 24
	relativeOutdentWithBlankPenalty = 17
	relativeDedentPenalty           = 23
	relativeDedentWithBlankPenalty  = 17
	indentWeight                    = 60
)

type splitScore struct{ effectiveIndent, penalty int }

func (s *splitScore) add(m splitMeasure) {
	if m.preIndent == -1 && m.preBlank == 0 {
		s.penalty += startOfFilePenalty
	}
	if m.endOfFile {
		s.penalty += endOfFilePenalty
	}
	postBlank := 0
	if m.indent == -1 {
		postBlank = 1 + m.postBlank
	}
	totalBlank := m.preBlank + postBlank
	s.penalty += totalBlankWeight*totalBlank + postBlankWeight*postBlank
	indent := m.indent
	if indent == -1 {
		indent = m.postIndent
	}
	anyBlanks := totalBlank != 0
	s.effectiveIndent += indent
	pick := func(withBlank, without int) int {
		if anyBlanks {
			return withBlank
		}
		return without
	}
	switch {
	case indent == -1, m.preIndent == -1, indent == m.preIndent:
	case indent > m.preIndent:
		s.penalty += pick(relativeIndentWithBlankPenalty, relativeIndentPenalty)
	case m.postIndent != -1 && m.postIndent > indent:
		s.penalty += pick(relativeOutdentWithBlankPenalty, relativeOutdentPenalty)
	default:
		s.penalty += pick(relativeDedentWithBlankPenalty, relativeDedentPenalty)
	}
}

func (s *splitScore) cmp(o splitScore) int {
	c := 0
	switch {
	case s.effectiveIndent > o.effectiveIndent:
		c = 1
	case s.effectiveIndent < o.effectiveIndent:
		c = -1
	}
	return indentWeight*c + (s.penalty - o.penalty)
}

// buildScript collects the changed lines into changes, in order.
func buildScript(x1, x2 *xfile) []change {
	var out []change
	for i1, i2 := x1.nrec(), x2.nrec(); i1 >= 0 || i2 >= 0; i1, i2 = i1-1, i2-1 {
		if x1.changed(i1-1) || x2.changed(i2-1) {
			l1, l2 := i1, i2
			for x1.changed(i1 - 1) {
				i1--
			}
			for x2.changed(i2 - 1) {
				i2--
			}
			out = append(out, change{i1: i1, i2: i2, chg1: l1 - i1, chg2: l2 - i2})
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}
