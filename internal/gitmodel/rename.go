package gitmodel

import (
	"slices"
	"strings"
)

// Rename detection as `git diff` does it by default (diff.renames, git's
// diffcore-rename.c and diffcore-delta.c), checked against the git binary in
// gitoracle_test.go. Only removed files can be the source of a rename, and
// only added files the destination: a modified file is never a source (that
// would be copy or break detection, which `git diff` doesn't do by default).

// Scores are git's: MAX_SCORE is 100%, a rename needs 50% (-M's default),
// and a basename match 75%, halfway from the minimum to 100%.
const (
	maxScore         = 60000
	minScore         = maxScore / 2
	basenameMinScore = minScore + (maxScore-minScore)/2
)

// renameLimit is git's diff.renameLimit default: with more source and
// destination pairs than its square, only exact renames are found.
const renameLimit = 1000

// candidatesPerDst is how many best sources git keeps for each destination
// (NUM_CANDIDATE_PER_DST).
const candidatesPerDst = 4

// exactAlternatives is how many identical sources git weighs for one
// destination before it takes the best so far.
const exactAlternatives = 100

// binaryProbe is how much of a file git reads to decide it is binary
// (FIRST_FEW_BYTES): a NUL in the first 8000 bytes.
const binaryProbe = 8000

// IsBinary reports whether git treats content as binary: a NUL byte in its
// first 8000 bytes (buffer_is_binary, with no .gitattributes).
func IsBinary(content string) bool {
	return strings.IndexByte(content[:min(len(content), binaryProbe)], 0) >= 0
}

// detectRenames pairs removed files (sources) with added files
// (destinations), both in path order, as git does. It returns each
// destination's source, and the score of each pair.
//
// Types matter as in git: an exact rename keeps the object and whether it is
// a regular file, and only regular files are renamed by similarity (a
// symlink or submodule renames only exactly).
func detectRenames(removed, added []string, oldSide, newSide treeSide) (from map[string]string, scores map[string]int) {
	r := newRenames(oldSide, newSide, renameLimit)
	if len(removed) == 0 || len(added) == 0 {
		return r.out, r.scores
	}
	r.exact(removed, added)
	if len(r.out) == len(added) {
		return r.out, r.scores
	}
	sources := unused(removed, r.used)
	r.byBasename(sources, unrenamed(added, r.out))
	r.bySimilarity(unused(sources, r.used), unrenamed(added, r.out))
	return r.out, r.scores
}

// renames is detectRenames' work: the pairs found and the sources used.
type renames struct {
	out map[string]string
	// scores is each pair's score, out of maxScore: what git prints as the
	// similarity index.
	scores  map[string]int
	used    map[string]bool
	similar *similarity
	limit   int      // renameLimit, or a merge's own
	order   []string // the destinations, in the order they were paired
}

func newRenames(oldSide, newSide treeSide, limit int) *renames {
	return &renames{out: map[string]string{}, scores: map[string]int{}, used: map[string]bool{}, similar: newSimilarity(oldSide, newSide), limit: limit}
}

func (r *renames) record(dst, src string, score int) {
	r.out[dst] = src
	r.scores[dst] = score
	r.used[src] = true
	r.order = append(r.order, dst)
}

// exact pairs each destination with the first unused source with the same
// content, preferring one with the same basename.
func (r *renames) exact(removed, added []string) {
	for _, dst := range added {
		best, bestScore, considered := "", -1, 0
		for _, src := range removed {
			if r.used[src] || r.similar.oldFiles[src] != r.similar.newFiles[dst] || fileType(r.similar.old.mode(src)) != fileType(r.similar.new.mode(dst)) {
				continue
			}
			score := 1
			if basename(src) == basename(dst) {
				score++
			}
			if score > bestScore {
				best, bestScore = src, score
				if score == 2 {
					break
				}
			}
			if considered++; considered == exactAlternatives {
				break
			}
		}
		if best != "" {
			r.record(dst, best, maxScore)
		}
	}
}

// byBasename pairs a basename unique among the sources and among the
// destinations if the two are 75% similar.
func (r *renames) byBasename(sources, dsts []string) {
	srcByBase := uniqueByBasename(sources)
	dstByBase := uniqueByBasename(dsts)
	for _, src := range sources {
		base := basename(src)
		dst, ok := dstByBase[base]
		if !ok || srcByBase[base] == "" || dst == "" {
			continue
		}
		if score := r.similar.score(src, dst); score >= basenameMinScore {
			r.record(dst, src, score)
		}
	}
}

// bySimilarity is the rest: each destination keeps its best four sources,
// all the pairs are sorted best first, and each is taken while both ends are
// free and it is at least 50% similar.
func (r *renames) bySimilarity(sources, dsts []string) {
	if len(sources) == 0 || len(dsts) == 0 || len(sources)*len(dsts) > r.limit*r.limit {
		return
	}
	all := make([]candidate, 0, len(dsts)*candidatesPerDst)
	for d, dst := range dsts {
		var best [candidatesPerDst]candidate
		for i := range best {
			best[i].dst = -1
		}
		for j, src := range sources {
			c := candidate{score: r.similar.score(src, dst), sameBase: basename(src) == basename(dst), dst: d, src: j}
			worst := 0
			for i := 1; i < candidatesPerDst; i++ {
				if compareCandidates(best[i], best[worst]) > 0 {
					worst = i
				}
			}
			if compareCandidates(best[worst], c) > 0 {
				best[worst] = c
			}
		}
		all = append(all, best[:]...)
	}
	slices.SortStableFunc(all, compareCandidates)
	for _, c := range all {
		if c.dst < 0 || c.score < minScore {
			break
		}
		dst, src := dsts[c.dst], sources[c.src]
		if _, done := r.out[dst]; done || r.used[src] {
			continue
		}
		r.record(dst, src, c.score)
	}
}

// candidate is a source weighed for a destination (git's diff_score); dst -1
// is an empty slot.
type candidate struct {
	score    int
	sameBase bool
	dst, src int
}

// compareCandidates is git's score_compare: empty slots last, then the higher
// score, then a same basename first.
func compareCandidates(a, b candidate) int {
	switch {
	case a.dst < 0 && b.dst < 0:
		return 0
	case a.dst < 0:
		return 1
	case b.dst < 0:
		return -1
	case a.score != b.score:
		return b.score - a.score
	case a.sameBase == b.sameBase:
		return 0
	case b.sameBase:
		return 1
	}
	return -1
}

func basename(path string) string { return path[strings.LastIndexByte(path, '/')+1:] }

// uniqueByBasename maps each basename to its path, or to "" if two paths
// share it.
func uniqueByBasename(paths []string) map[string]string {
	m := map[string]string{}
	for _, p := range paths {
		if _, dup := m[basename(p)]; dup {
			m[basename(p)] = ""
		} else {
			m[basename(p)] = p
		}
	}
	return m
}

func unused(paths []string, used map[string]bool) []string {
	return slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return used[p] })
}

func unrenamed(paths []string, renamed map[string]string) []string {
	return slices.DeleteFunc(slices.Clone(paths), func(p string) bool { _, ok := renamed[p]; return ok })
}

// similarity scores pairs, keeping each file's span counts.
type similarity struct {
	old, new           treeSide
	oldFiles, newFiles map[string]string
	oldSpans, newSpans map[string]map[uint32]int
}

func newSimilarity(oldSide, newSide treeSide) *similarity {
	return &similarity{old: oldSide, new: newSide, oldFiles: oldSide.files, newFiles: newSide.files, oldSpans: map[string]map[uint32]int{}, newSpans: map[string]map[uint32]int{}}
}

// score is git's estimate_similarity: 0 if the sizes differ too much for a
// 50% match, else the bytes of the destination copied from the source, as a
// share of the larger file, out of maxScore.
func (s *similarity) score(src, dst string) int {
	if fileType(s.old.mode(src)) != ModeFile || fileType(s.new.mode(dst)) != ModeFile {
		return 0 // git estimates the similarity of regular files only
	}
	a, b := s.oldFiles[src], s.newFiles[dst]
	maxSize, baseSize := max(len(a), len(b)), min(len(a), len(b))
	if maxSize*(maxScore-minScore) < (maxSize-baseSize)*maxScore || len(b) == 0 {
		return 0
	}
	as := cachedSpans(s.oldSpans, src, a)
	bs := cachedSpans(s.newSpans, dst, b)
	copied := 0
	for h, n := range as {
		copied += min(n, bs[h])
	}
	return copied * maxScore / maxSize
}

func cachedSpans(cache map[string]map[uint32]int, path, content string) map[uint32]int {
	if m, ok := cache[path]; ok {
		return m
	}
	m := spans(content)
	cache[path] = m
	return m
}

// spanHashBase is git's HASHBASE, a prime between 2^16 and 2^17.
const spanHashBase = 107927

// spanBytes is the longest span: git cuts content at each newline or every 64
// bytes, whichever comes first.
const spanBytes = 64

// spans is git's hash_chars: the bytes of content in each span hash. In text
// (not binary) a CR before an LF is skipped.
func spans(content string) map[uint32]int {
	text := !IsBinary(content)
	m := map[uint32]int{}
	var accum1, accum2 uint32
	n := 0
	for i := range len(content) {
		c := content[i]
		if text && c == '\r' && i+1 < len(content) && content[i+1] == '\n' {
			continue
		}
		old1 := accum1
		accum1 = (accum1 << 7) ^ (accum2 >> 25)
		accum2 = (accum2 << 7) ^ (old1 >> 25)
		accum1 += uint32(c)
		n++
		if n < spanBytes && c != '\n' {
			continue
		}
		m[(accum1+accum2*0x61)%spanHashBase] += n
		n, accum1, accum2 = 0, 0, 0
	}
	if n > 0 {
		m[(accum1+accum2*0x61)%spanHashBase] += n
	}
	return m
}
