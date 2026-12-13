package lab

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const edgesBranch = "capture/edges-20261129T135213Z"

// edgesComments is the 101 comments on sandbox-a #6 in the order of GitHub's
// IDs for them, each as "MMSS/N": posted at 13:MM:SS with the body "Edge
// comment N." Bravo sent them ten at a time, so IDs follow arrival, not N
// (captures/20261129T135213Z-edges, 109 and 110).
const edgesComments = "5221/1 5221/3 5221/4 5221/5 5221/7 5221/8 5221/10 5221/9 5221/6 5221/2 " +
	"5230/11 5230/12 5230/14 5230/15 5230/18 5230/17 5230/13 5230/20 5230/19 5231/16 " +
	"5240/24 5240/21 5240/22 5240/25 5240/29 5240/27 5240/23 5240/30 5240/26 5240/28 " +
	"5249/31 5249/34 5249/32 5249/33 5249/35 5249/39 5249/36 5249/38 5249/37 5249/40 " +
	"5258/43 5258/45 5258/44 5258/42 5258/41 5258/48 5258/46 5258/50 5258/49 5258/47 " +
	"5307/51 5307/52 5307/54 5307/53 5307/58 5307/57 5307/56 5308/55 5308/60 5308/59 " +
	"5317/63 5317/65 5317/66 5317/61 5317/69 5317/62 5317/68 5317/64 5317/67 5317/70 " +
	"5326/71 5326/73 5326/72 5326/75 5326/76 5326/80 5326/79 5326/74 5326/78 5326/77 " +
	"5335/81 5335/82 5335/83 5335/84 5335/88 5335/86 5335/90 5335/85 5335/87 5335/89 " +
	"5344/94 5344/92 5344/93 5344/97 5344/96 5344/91 5344/95 5344/98 5344/99 5344/100 " +
	"5354/101"

// edges is captures/20261129T135213Z-edges: sandbox-a #6 with 101 comments,
// then an edit of "Edge comment 8." (the tenth by updated_at, which the
// capture names "comment 10") between pages, and a delete of "Edge comment
// 7." between pages.
func edges() []act {
	a := func(w *story.World) *story.RepoRef { return w.Repo(SandboxA) }
	pr := func(w *story.World) *story.PR { return a(w).PR(6).By(Bravo) }
	comments := map[int]*story.IssueComment{}
	acts := []act{
		branchMade(SandboxA, Alpha, edgesBranch, at29(13, 52, 15)),
		{at29(13, 52, 15), func(w *story.World) {
			a(w).By(Alpha).Branch(edgesBranch).
				Push(story.Commit("Edges file").File(edgesBranch+".txt", "edges").AuthoredAt(at29(13, 52, 15)))
		}},
		{at29(13, 52, 17), func(w *story.World) { a(w).OpenPR(Alpha, "Capture: page edges").Head(edgesBranch).Number() }},
	}
	for c := range strings.FieldsSeq(edgesComments) {
		at, n := edgesComment(c)
		acts = append(acts, act{at, func(w *story.World) { comments[n] = pr(w).Comment(fmt.Sprintf("Edge comment %d.", n)) }})
	}
	return append(acts,
		act{at29(13, 54, 4), func(w *story.World) { comments[8].By(Bravo).Edit("Edge comment 10, edited.") }},
		act{at29(13, 54, 9), func(w *story.World) { comments[7].By(Bravo).Delete() }},
		act{at29(13, 54, 13), func(w *story.World) { a(w).PR(6).By(Alpha).Close() }},
		act{at29(13, 54, 15), func(w *story.World) { a(w).PR(6).By(Alpha).DeleteHeadBranch() }},
	)
}

// edgesComment parses "MMSS/N".
func edgesComment(s string) (time.Time, int) {
	mmss, n, _ := strings.Cut(s, "/")
	m, _ := strconv.Atoi(mmss[:2])
	sec, _ := strconv.Atoi(mmss[2:])
	num, _ := strconv.Atoi(n)
	return at29(13, m, sec), num
}
