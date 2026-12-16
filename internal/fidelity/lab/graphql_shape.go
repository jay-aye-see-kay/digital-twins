package lab

import (
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// dec3 is a moment on 2026-12-03, the day of the graphql-shape captures.
func dec3(minute, second int) time.Time {
	return time.Date(2026, time.December, 3, 12, minute, second, 0, time.UTC)
}

// graphqlShape is captures/20261203T121125Z-graphql-shape (card 043): sandbox-a
// #15, opened by alpha with bravo requested, and the queries read it. Three
// earlier runs of the script (sandbox-a #12 to #14, 12:07 to 12:10, each
// opened and closed by alpha with its branch deleted) used the numbers #15
// follows, so they are told as well (in Setup: graphqlShapeEarlier),
// without their review requests, which nothing reads. The team the script
// made (admin, with read on sandbox-a) has no act: its create, permission
// and delete are the replay's own writes (card 077). Its request as a
// reviewer next to bravo is the replay's too (pulls/request-reviewers, step
// 9), so it has no act; bravo's act here is left out of this capture's
// replay, which makes it, and stays for the others'.
func graphqlShape() []act {
	return graphqlShapeRun("20261203T121125Z", 15, dec3(11, 29), dec3(11, 30), dec3(11, 31), dec3(11, 54), dec3(11, 34))
}

// graphqlShapeEarlier are the three earlier runs, #12 to #14, which no
// capture recorded: they are told in the Setup chapter, so the replay of
// graphql-shape, which sends the recorded run's pulls/update close and
// git/delete-ref, doesn't leave their closes and branch deletions out with
// nothing to make them (they would stay open, and sandbox-a's open_issues
// would count them).
func graphqlShapeEarlier() []act {
	return slices.Concat(
		graphqlShapeRun("20261203T120759Z", 12, time.Time{}, dec3(8, 4), dec3(8, 6), dec3(8, 23), time.Time{}),
		graphqlShapeRun("20261203T120844Z", 13, time.Time{}, dec3(8, 49), dec3(8, 51), dec3(9, 11), time.Time{}),
		graphqlShapeRun("20261203T120950Z", 14, time.Time{}, dec3(9, 55), dec3(9, 57), dec3(10, 17), time.Time{}),
	)
}

// graphqlShapeRun is one run of the script: its branch (made by the
// replayed create-ref when made is set), its push, its pull request opened,
// bravo requested if requested is set, closed, and its branch deleted.
func graphqlShapeRun(stamp string, number int, made, push, opened, closed, requested time.Time) []act {
	var acts []act
	branch := "capture/graphql-shape-" + stamp
	file := branch + ".txt"
	from := "main"
	if !made.IsZero() {
		// The last run is the one recorded: its create-ref is
		// replayed (card 107).
		acts, from = append(acts, branchMade(SandboxA, Alpha, branch, made)), ""
	}
	at := push.Add(time.Second)
	if from == "" {
		at = push // the contents write the replay sends, at its request's time
	}
	acts = append(acts, act{at, func(w *story.World) {
		contentsPush(w, SandboxA, Alpha, branch, from, "Add the file", file, "shape\n", push)
	}})
	acts = append(acts, openPR(SandboxA, Alpha, "Capture: graphql shape", branch, number, opened)...)
	if !requested.IsZero() {
		acts = append(acts, act{requested, func(w *story.World) { w.Repo(SandboxA).PR(number).By(Alpha).RequestReview(Bravo) }})
	}
	return append(acts,
		act{closed, func(w *story.World) { w.Repo(SandboxA).PR(number).By(Alpha).Close() }},
		act{closed.Add(time.Second), func(w *story.World) { w.Repo(SandboxA).PR(number).By(Alpha).DeleteHeadBranch() }},
	)
}
