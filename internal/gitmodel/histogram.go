package gitmodel

// The line diff git's merges make (ort sets diff-algorithm=histogram): xdiff's
// histogram algorithm, an independent implementation of git's behaviour
// checked against the git binary on random files (histogram_test.go). Diffs
// that are shown use git's default, Myers (xdiff.go).

// histogramMaxCount is how often a line may occur in a region of the old file
// and still anchor a match: git's max_chain_length.
const histogramMaxCount = 64

// mergeDiff is git's edit script from a to b, in order, as a merge makes it:
// the histogram diff, with no indent heuristic (a merge doesn't ask for it),
// which leaves each ambiguous group of changed lines slid as far down as it
// goes.
func mergeDiff(a, b []string) []change {
	x1, x2 := newXfile(a), newXfile(b)
	classes := classify(x1, x2)
	h := &histogram{
		x1: x1, x2: x2,
		count: make([]int, classes), first: make([]int, classes), next: make([]int, len(a)),
	}
	h.compare(0, len(a), 0, len(b))
	changeCompact(x1, x2, mergeCompaction)
	changeCompact(x2, x1, mergeCompaction)
	return buildScript(x1, x2)
}

// histogram is the divide-and-conquer pass: it matches the best common run of
// a region (find), then does the same on each side of it.
type histogram struct {
	x1, x2 *xfile
	// The old file's lines in the region being searched: by class, how many
	// there are and the first of them; and by line, the next one like it, or
	// -1. Only a class of the region has a count; the rest are 0.
	count, first, next []int
}

// commonRun is n lines that match, from i1 in the old file and i2 in the new.
type commonRun struct{ i1, i2, n int }

// compare marks the changed lines of old lines [lo1, hi1) against new lines
// [lo2, hi2).
func (h *histogram) compare(lo1, hi1, lo2, hi2 int) {
	for lo1 < hi1 && lo2 < hi2 {
		run, tooCommon := h.find(lo1, hi1, lo2, hi2)
		if tooCommon {
			h.fallBack(lo1, hi1, lo2, hi2)
			return
		}
		if run.n == 0 {
			break // nothing in common
		}
		h.compare(lo1, run.i1, lo2, run.i2)
		lo1, lo2 = run.i1+run.n, run.i2+run.n
	}
	for ; lo1 < hi1; lo1++ {
		h.x1.mark(lo1, true)
	}
	for ; lo2 < hi2; lo2++ {
		h.x2.mark(lo2, true)
	}
}

// find is the run a region is split at. Each run is as long as it goes, and
// is as rare as its rarest line is in the old file's region; a longer run
// replaces the best so far, and so does a rarer one, however short. A line
// commoner than the best run so far starts none. tooCommon says the region
// has lines in common, but none rare enough to split it at.
func (h *histogram) find(lo1, hi1, lo2, hi2 int) (best commonRun, tooCommon bool) {
	c1, c2 := h.x1.class, h.x2.class
	for i := hi1 - 1; i >= lo1; i-- {
		c := c1[i]
		h.next[i] = -1
		if h.count[c] > 0 {
			h.next[i] = h.first[c]
		}
		h.first[c] = i
		h.count[c]++
	}
	rarest, common := histogramMaxCount+1, false
	for i2 := lo2; i2 < hi2; {
		after := i2 + 1 // the next new line to try: past every run found here
		count := h.count[c2[i2]]
		common = common || count > 0
		if count == 0 || count > rarest {
			i2 = after
			continue
		}
		for i1 := h.first[c2[i2]]; i1 >= 0; {
			s1, s2, e1, e2, rare := i1, i2, i1+1, i2+1, count
			for s1 > lo1 && s2 > lo2 && c1[s1-1] == c2[s2-1] {
				s1--
				s2--
				rare = min(rare, h.count[c1[s1]])
			}
			for e1 < hi1 && e2 < hi2 && c1[e1] == c2[e2] {
				rare = min(rare, h.count[c1[e1]])
				e1++
				e2++
			}
			after = max(after, e2)
			// best.n is 0 until a run is found, when git compares with a
			// run of one line: a first run of one must be rare enough.
			if e1-s1 > max(best.n, 1) || rare < rarest {
				best, rarest = commonRun{s1, s2, e1 - s1}, rare
			}
			for i1 = h.next[i1]; i1 >= 0 && i1 < e1; i1 = h.next[i1] {
			}
		}
		i2 = after
	}
	for _, c := range c1[lo1:hi1] {
		h.count[c] = 0
	}
	return best, common && rarest > histogramMaxCount
}

// fallBack diffs a region with Myers.
func (h *histogram) fallBack(lo1, hi1, lo2, hi2 int) {
	rediff(h.x1, h.x2, lo1, hi1, lo2, hi2)
}

// rediff marks old lines [lo1, hi1) against new lines [lo2, hi2) again with
// Myers, as files of their own.
func rediff(x1, x2 *xfile, lo1, hi1, lo2, hi2 int) {
	part := func(x *xfile, lo, hi int) *xfile {
		p := newXfile(x.recs[lo:hi])
		p.class = x.class[lo:hi]
		return p
	}
	p1, p2 := part(x1, lo1, hi1), part(x2, lo2, hi2)
	markMyers(p1, p2)
	copy(x1.rchg[lo1+1:hi1+1], p1.rchg[1:])
	copy(x2.rchg[lo2+1:hi2+1], p2.rchg[1:])
}
