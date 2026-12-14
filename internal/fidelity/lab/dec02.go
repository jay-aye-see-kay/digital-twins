package lab

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// The chapters of the 2026-12-02 captures (card 029) are one file each, so
// the cards that model what they show (030 to 037) can change one without
// touching the others. Each leaves out, with a comment, the writes the twin
// has no event for; their effects are declared in internal/fidelity, in the
// file of the card that will model them.

// dec2 is a moment on 2026-12-02, the day of the nine captures.
func dec2(hour, minute, second int) time.Time {
	return time.Date(2026, time.December, 2, hour, minute, second, 0, time.UTC)
}

// contentsPush is a commit the contents API made: one file written, dated
// when GitHub made it (the response's commit date), at the repository's
// pushed_at after it: the commit's second or the next, the response's Date
// (card 032; before it the lab used the Date throughout). On a branch that
// is there it is the contents write itself (file_committed, card 111), which
// the replay sends where the recording has it, so the plan leaves it out
// there. A branch made from another in the same act (from) is a push: no
// recording sends that write.
func contentsPush(w *story.World, repo, who, branch, from, message, path, content string, at time.Time) {
	b := w.Repo(repo).By(who).Branch(branch)
	if from != "" {
		b.From(from).Push(story.Commit(message).File(path, content).AuthoredAt(at))
		return
	}
	b.CommitFile(path, content, message)
}

// branchMade is a branch made at main's tip with create-ref (POST git/refs),
// at the response's Date. The replay sends that write, so the twin makes the
// branch itself and the lab leaves the act out (card 107); the push that
// follows builds on it.
func branchMade(repo, who, branch string, at time.Time) act {
	return act{at, func(w *story.World) { w.Repo(repo).By(who).CreateRef(gitmodel.HeadsPrefix+branch, "main") }}
}

// openPR is a pull request opened at its created_at. Its mergeability is the
// twin's own test merge, known mergeable_delay later (card 031).
func openPR(repo, author, title, head string, number int, opened time.Time) []act { //nolint:unparam // every capture so far opens as alpha; the call names its author
	_ = number // the number GitHub gave it, which the twin gives too
	return []act{
		{opened, func(w *story.World) { w.Repo(repo).OpenPR(author, title).Head(head).Number() }},
	}
}
