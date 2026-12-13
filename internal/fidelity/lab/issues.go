package lab

import (
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// dec3at is a moment on 2026-12-03 between 15:00 and 16:00, the hour of the issue captures.
func dec3at(minute, second int) time.Time {
	return time.Date(2026, time.December, 3, 15, minute, second, 0, time.UTC)
}

// throwawayRepo is a public repository admin created with a README and no
// wiki, gave bravo write on, and deleted: the lifecycle the issue captures
// (card 050) run in. What the issues in it did is not told: the replay sends
// the capture's writes, and what GitHub did differently is declared by cause
// (the declarations_09x and declarations_103 files).
func throwawayRepo(name, description string, created, collaborator, deleted time.Time) []act {
	full := Org + "/" + name
	return []act{
		{created, func(w *story.World) {
			no := false
			w.Do(Admin, orgdomain.RepoCreated{Owner: Org, Name: name, Visibility: orgdomain.Public, AutoInit: true, Description: description, HasWiki: &no})
		}},
		{collaborator, func(w *story.World) {
			w.Do(Admin, orgdomain.CollaboratorAdded{Repo: full, User: Bravo, Permission: orgdomain.Write})
		}},
		{deleted, func(w *story.World) { w.Repo(full).By(Admin).Delete() }},
	}
}

// issuesGraphQL is captures/20261203T150556Z-issues-graphql: two throwaway
// repositories, the second to transfer an issue to.
//
// The creations are at their 201s' Dates (15:05:59 and 15:06:04), where the
// replay sends them (card 072), not their created_at three seconds before;
// the deletions (the capture's EXIT trap) weren't recorded, and come after
// its last step.
func issuesGraphQL() []act {
	return append(
		throwawayRepo("cap-gqli-20261203t150556z", "Throwaway repository for the issues GraphQL capture", dec3at(5, 59), dec3at(6, 6), dec3at(11, 31)),
		throwawayRepo("cap-gqli2-20261203t150556z", "Throwaway repository to transfer to", dec3at(6, 4), dec3at(6, 8), dec3at(11, 32))...)
}

// issuesREST is captures/20261203T151350Z-issues-rest: one throwaway
// repository, both API versions, created at its 201's Date as issuesGraphQL's
// are.
//
// Card 091 replays the issues' creates, edits, state changes and locks, so
// the lab tells what they rest on that the twin doesn't make yet, at the
// writes' Dates: each version's labels and milestones (steps 007 to 010,
// 347 to 350), and bravo's comment on the locked issue (078, 418), which the
// lock section's reads count. The first milestone's due date is the one
// GitHub stored, 2027-01-30, a day before the 2027-01-31 sent (its time
// zone; the milestone writes' card models it). The issues those comments
// are on are told too, bare, so the lab's own story holds (issues 1 to 7,
// at their 201s' Dates): the replay makes them (WriteEffects claims
// issue_opened), so the lab leaves them out. The later sections' writes
// (comments, labels, assignees, reactions, sub-issues) stay untold, their
// reads card 050's.
func issuesREST() []act {
	const name = "cap-iss-20261203t151350z"
	full := Org + "/" + name
	due := time.Date(2027, time.January, 30, 0, 0, 0, 0, time.UTC)
	setup := func(v string, labelA, labelB, milestoneOne, milestoneTwo time.Time) []act {
		return []act{
			{labelA, func(w *story.World) { w.Repo(full).By(Admin).Label("cap-a-"+v, "fbca04", "A capture label") }},
			{labelB, func(w *story.World) { w.Repo(full).By(Bravo).Label("cap-b-"+v, "0e8a16", "") }},
			{milestoneOne, func(w *story.World) {
				w.Do(Admin, prdomain.MilestoneCreated{Repo: full, Title: "Milestone one " + v, Description: "First milestone", DueOn: &due})
			}},
			{milestoneTwo, func(w *story.World) { w.Do(Admin, prdomain.MilestoneCreated{Repo: full, Title: "Milestone two " + v}) }},
		}
	}
	open := func(at time.Time, author, title string) act {
		return act{at, func(w *story.World) { w.Repo(full).OpenIssue(author, title).Number() }}
	}
	lockedComment := func(at time.Time, number int) act {
		return act{at, func(w *story.World) {
			w.Repo(full).Issue(number).By(Bravo).Comment("a collaborator comments on a locked issue")
		}}
	}
	return slices.Concat(
		throwawayRepo(name, "Throwaway repository for the issues capture", dec3at(13, 53), dec3at(13, 55), dec3at(26, 52)),
		setup("a", dec3at(13, 58), dec3at(13, 59), dec3at(14, 1), dec3at(14, 3)),
		[]act{
			open(dec3at(14, 6), Bravo, "Bravo's issue (a)"), open(dec3at(14, 9), Charlie, "Charlie's issue (a)"),
			open(dec3at(14, 11), Admin, "Admin's bare issue (a)"), open(dec3at(14, 16), Admin, "Two assignees (a)"),
			open(dec3at(14, 18), Admin, "To close as completed (a)"), open(dec3at(14, 21), Admin, "To close by bravo (a)"),
			lockedComment(dec3at(15, 46), 1),
		},
		setup("b", dec3at(20, 24), dec3at(20, 25), dec3at(20, 27), dec3at(20, 29)),
		[]act{open(dec3at(20, 32), Bravo, "Bravo's issue (b)"), lockedComment(dec3at(22, 12), 7)},
	)
}
