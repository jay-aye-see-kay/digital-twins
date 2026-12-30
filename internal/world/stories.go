package world

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/seedfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// ErrUnknownStory means a story was asked for by a name that isn't one of
// Stories.
var ErrUnknownStory = errors.New("unknown story")

// A Story is a small targeted world layered on the base world: a repository
// of its own in acme (app-writers has a few more), dated after the base world
// and after every story before it. It puts a consumer at a boundary where
// syncs break, or, for app-writers and app-reviewer, gives it identities to
// write with, or, for code-owners and packages, shows it one feature.
// docs/base-world.md lists them; each has tests through both APIs,
// but packages, which neither has yet.
type Story struct {
	// Name is how tests, seeds and later cards refer to it: the seed is
	// stories/<Name>.jsonl.
	Name string
	// Repo is the repository the story tells, "acme/<name>".
	Repo string
	// Summary says what boundary it sets up.
	Summary string
	tell    func(w *story.World)
}

// The stories' repositories, and the moments their tests talk about.
const (
	RepoPages    = Org + "/pages"
	RepoNested   = Org + "/nested"
	RepoSync     = Org + "/sync"
	RepoBackfill = Org + "/backfill"
	RepoChurn    = Org + "/churn"
	RepoHistory  = Org + "/history"

	// PagesPulls is how many pull requests acme/pages has, and PagesClosed
	// the one that is closed, so exactly PageSize of them are open.
	PagesPulls  = PageSize + 1
	PagesClosed = 51
	// PageSize is GitHub's largest page, on both APIs.
	PageSize = 100
)

// SyncEdge is the sync-window story's edge: acme/sync#1 is updated a second
// before it, #2 at it, #3 a second after, and #4 to #8 together at SyncTie.
func SyncEdge() time.Time { return time.Date(2025, time.August, 4, 12, 0, 0, 0, time.UTC) }

// SyncTie is the second, a minute after SyncEdge, in which acme/sync#4 to #8
// are all updated.
func SyncTie() time.Time { return SyncEdge().Add(time.Minute) }

// BackfillDay is the backfill story's day: pull requests opened in the hours
// from 09:00 to 15:00, with 10:00, 12:00 and 13:00 empty.
func BackfillDay() time.Time { return time.Date(2025, time.September, 1, 0, 0, 0, 0, time.UTC) }

// Stories are the boundary stories (card 015), app-writers (card 151),
// app-reviewer (card 181), code-owners (card 196) and packages (card 204), in
// date order.
func Stories() []Story {
	return []Story{
		{"page-edge-pulls", RepoPages, "101 pull requests, one closed: exactly 100 open and 101 in all, the edge of a page of 100 on both APIs", tellPageEdgePulls},
		{"page-edge-nested", RepoNested, "Two pull requests with exactly 100 and 101 commits, files, comments, reviews, threads and comments in a thread: the page edge in nested connections", tellPageEdgeNested},
		{"sync-window", RepoSync, "Pull requests updated a second before, at and after a sync's edge, and five more updated in one second (with five comments in that second on one of them)", tellSyncWindow},
		{"backfill", RepoBackfill, "Pull requests opened across hourly windows with empty hours between, two in the same second at the start of an hour, and one updated in an empty hour", tellBackfill},
		{"pagination-under-change", RepoChurn, "Six pull requests with distinct updatedAt, the last with five comments and five files: the start for tests that change an earlier page between pages", tellChurn},
		{"old-commit-dates", RepoHistory, "A pull request whose commits have author and committer dates years before the push, one committed before it was authored, then a second push of a commit older than all of them", tellOldCommitDates},
		{StoryAppWriters, RepoShop, "Four Apps that differ in one grant or only in who they are, a person's pull request for them to work on, and repositories out of their reach", tellAppWriters},
		{StoryAppReviewer, RepoLedger, "An App with a webhook, subscribed to every event it may have, and a private repository with an open pull request for it to review", tellAppReviewer},
		{StoryCodeOwners, RepoCheckout, "A CODEOWNERS file naming a team, users and nobody, main asking for a code owner's review, and a pull request in each state that makes", tellCodeOwners},
		{StoryPackages, RepoDepot, "Container packages: one linked to its repository, with tags that moved, one linked to none, a multi-platform one that is public, an internal one and a user's own; and npm packages, one public with dist-tags and one that depends on it", tellPackages},
	}
}

// Tell tells the base world and then the named stories, in the order of
// Stories whatever the order of names, so any of them can be combined. With
// no names it is the base world.
func Tell(names ...string) (*story.World, error) {
	w := story.New(Began())
	return w, TellIn(w, names...)
}

// TellIn is Tell, in a story that has nothing yet, such as that of a twin there is (story.On).
func TellIn(w *story.World, names ...string) error {
	all := Stories()
	for _, n := range names {
		if !slices.ContainsFunc(all, func(s Story) bool { return s.Name == n }) {
			return fmt.Errorf("%w: %q", ErrUnknownStory, n)
		}
	}
	tellBase(w)
	for _, s := range all {
		if slices.Contains(names, s.Name) {
			s.tell(w)
		}
	}
	if err := w.Err(); err != nil {
		return fmt.Errorf("tell %v: %w", names, err)
	}
	return nil
}

// TellAll tells the base world and then every story.
func TellAll() (*story.World, error) {
	all := Stories()
	names := make([]string, len(all))
	for i, s := range all {
		names[i] = s.Name
	}
	return Tell(names...)
}

// storyRepo creates a public repository in acme for a story: the owner
// creates it with a README on main, and gives alice and bob write.
func storyRepo(w *story.World, name, description string) *story.RepoRef {
	return acmeRepo(w, name, description, orgdomain.Public)
}

// acmeRepo is storyRepo with the visibility given.
func acmeRepo(w *story.World, name, description string, visibility orgdomain.Visibility) *story.RepoRef {
	full := Org + "/" + name
	w.Do(Owner, orgdomain.RepoCreated{Owner: Org, Name: name, Visibility: visibility, AutoInit: true, Description: description})
	w.Do(Owner, orgdomain.CollaboratorAdded{Repo: full, User: Alice, Permission: orgdomain.Write})
	w.Do(Owner, orgdomain.CollaboratorAdded{Repo: full, User: Bob, Permission: orgdomain.Write})
	return w.Repo(full)
}

// openFrom pushes a one-file commit to a new branch from main and opens a
// pull request from it, as alice: two events.
func openFrom(r *story.RepoRef, branch, path, title string) {
	r.By(Alice).Branch(branch).From("main").Push(story.Commit(title).File(path, title+"\n"))
	r.OpenPR(Alice, title).Head(branch).Number()
}

// page-edge-pulls: acme/pages has 101 pull requests, opened a second apart
// by alice, and #51 is closed. So the open ones (REST's default state, GraphQL
// states: OPEN) are exactly a page of 100, and all of them a page and one.
func tellPageEdgePulls(w *story.World) {
	w.At(time.Date(2025, time.July, 1, 9, 0, 0, 0, time.UTC))
	pages := storyRepo(w, "pages", "Page edges: 100 open pull requests, 101 in all")
	w.At(time.Date(2025, time.July, 1, 10, 0, 0, 0, time.UTC))
	for i := 1; i <= PagesPulls; i++ {
		openFrom(pages, fmt.Sprintf("pr-%03d", i), fmt.Sprintf("prs/%03d.md", i), fmt.Sprintf("Page edge %d", i))
	}
	w.Wait(time.Minute)
	pages.PR(PagesClosed).By(Alice).Close()
}

// NestedPulls are how many of everything the page-edge-nested story's pull
// requests have: acme/nested#1 100 and #2 101.
func NestedPulls() []int { return []int{PageSize, PageSize + 1} }

// page-edge-nested: in acme/nested, #1 has exactly 100, and #2 exactly 101,
// commits (one push), changed files (one per commit), issue comments, reviews,
// review threads, comments in one review, and comments in one thread. bob's
// review leaves one comment on line 1 of each file; alice then replies in
// the first thread n-1 times, and as each reply is a one-comment review, the
// pull request has n reviews and the first thread n comments. So REST's
// review comments of the pull request are 2n-1.
func tellPageEdgeNested(w *story.World) {
	w.At(time.Date(2025, time.July, 8, 9, 0, 0, 0, time.UTC))
	nested := storyRepo(w, "nested", "Page edges in nested connections")
	// The commenters take turns: members, a reader and a stranger, all of
	// whom may comment on a public repository.
	commenters := []string{Bob, Dana, Erin, Owner}
	for _, n := range NestedPulls() {
		w.At(time.Date(2025, time.July, 8, 10, 0, 0, 0, time.UTC).Add(time.Duration(n-PageSize) * 24 * time.Hour))
		branch := fmt.Sprintf("edge-%d", n)
		commits := make([]*story.CommitSpec, n)
		inline := make([]prdomain.InlineComment, n)
		for i := range n {
			path := fmt.Sprintf("items/%03d.txt", i+1)
			commits[i] = story.Commit(fmt.Sprintf("Add item %d", i+1)).File(path, fmt.Sprintf("item %d\n", i+1))
			inline[i] = story.Inline(path, 1, fmt.Sprintf("Note %d of %d.", i+1, n))
		}
		nested.By(Alice).Branch(branch).From("main").Push(commits...)
		pr := nested.OpenPR(Alice, fmt.Sprintf("%d of everything", n)).Head(branch)
		pr.Number()
		for i := range n {
			pr.By(commenters[i%len(commenters)]).Comment(fmt.Sprintf("Comment %d of %d.", i+1, n))
		}
		review := pr.By(Bob).ReviewComment("A note on every file.", inline...)
		for i := 1; i < n; i++ {
			pr.By(Alice).Reply(review.Comment(0), fmt.Sprintf("Reply %d of %d.", i, n-1))
		}
	}
}

// sync-window: acme/sync has eight pull requests opened in the morning. Then
// bob comments on #1 a second before SyncEdge, on #2 at it and on #3 a second
// after; and in the one second of SyncTie on #7, #5, #8 and #4, and five people
// on #6, in that order. So #4 to #8 tie on updatedAt and were bumped in an
// order that is not their IDs', and #6 has five comments in one second.
func tellSyncWindow(w *story.World) {
	w.At(SyncEdge().Add(-3 * time.Hour))
	sync := storyRepo(w, "sync", "Sync window edges and same-second updates")
	w.At(SyncEdge().Add(-2 * time.Hour))
	for i := 1; i <= 8; i++ {
		openFrom(sync, fmt.Sprintf("change-%d", i), fmt.Sprintf("changes/%d.md", i), fmt.Sprintf("Change %d", i))
	}
	for i, at := range []time.Time{SyncEdge().Add(-time.Second), SyncEdge(), SyncEdge().Add(time.Second)} {
		w.At(at)
		sync.PR(i + 1).By(Bob).Comment(fmt.Sprintf("Edge comment %d.", i+1))
	}
	w.At(SyncTie()).Step(0)
	for _, n := range []int{7, 5, 8, 4} {
		sync.PR(n).By(Bob).Comment("Same second.")
	}
	for _, who := range []string{Bob, Dana, Erin, Owner, Alice} {
		sync.PR(6).By(who).Comment("Same second, same pull request, from " + who + ".")
	}
	w.Step(story.DefaultStep)
}

// BackfillOpenings are when the backfill story's pull requests #1 to #7 are
// opened, on BackfillDay. #3 and #4 open in the same second, the first of
// 11:00.
func BackfillOpenings() []time.Duration {
	return []time.Duration{
		9 * time.Hour, 10*time.Hour - time.Second,
		11 * time.Hour, 11 * time.Hour, 11*time.Hour + 30*time.Minute,
		15*time.Hour - time.Second, 15 * time.Hour,
	}
}

// BackfillBump is when, on BackfillDay, acme/backfill#1 is commented on: in
// the empty 13:00 hour.
const BackfillBump = 13*time.Hour + 30*time.Minute

// backfill: acme/backfill's branches are pushed at 08:00, then its pull
// requests are opened at BackfillOpenings: 09:00:00 and 09:59:59, nothing at
// 10, 11:00:00 twice and 11:30, nothing at 12 or 13, 14:59:59 and 15:00:00.
// In between, #1 is commented on at 13:30, so windows by updatedAt differ
// from windows by createdAt.
func tellBackfill(w *story.World) {
	w.At(BackfillDay().Add(7 * time.Hour))
	backfill := storyRepo(w, "backfill", "Backfill windows, some empty")
	w.At(BackfillDay().Add(8 * time.Hour))
	for i := range BackfillOpenings() {
		backfill.By(Alice).Branch(fmt.Sprintf("work-%d", i+1)).From("main").
			Push(story.Commit(fmt.Sprintf("Work %d", i+1)).File(fmt.Sprintf("work/%d.md", i+1), "work\n"))
	}
	bumped := false
	for i, at := range BackfillOpenings() {
		if at > BackfillBump && !bumped { // a story is in time order
			w.At(BackfillDay().Add(BackfillBump))
			backfill.PR(1).By(Bob).Comment("Picking this up again.")
			bumped = true
		}
		w.At(BackfillDay().Add(at)) // #4 at the same second as #3
		backfill.OpenPR(Alice, fmt.Sprintf("Work %d", i+1)).Head(fmt.Sprintf("work-%d", i+1)).Number()
	}
}

// ChurnFiles are acme/churn#6's files, in GitHub's path order. A test that
// pushes a.txt between pages shifts them.
func ChurnFiles() []string { return []string{"b.txt", "c.txt", "d.txt", "e.txt", "f.txt"} }

// pagination-under-change: acme/churn has six pull requests opened a second
// apart, so ordered by updatedAt they are #1 to #6; #6, opened last, also has
// ChurnFiles and five comments from bob, a second apart. Nothing in the
// story changes anything: the tests change an earlier page between pages,
// through the control plane.
func tellChurn(w *story.World) {
	w.At(time.Date(2025, time.October, 6, 9, 0, 0, 0, time.UTC))
	churn := storyRepo(w, "churn", "Pagination while things change")
	w.At(time.Date(2025, time.October, 6, 10, 0, 0, 0, time.UTC))
	for i := 1; i <= 5; i++ {
		openFrom(churn, fmt.Sprintf("churn-%d", i), fmt.Sprintf("churn/%d.md", i), fmt.Sprintf("Churn %d", i))
	}
	c := story.Commit("Five files")
	for _, f := range ChurnFiles() {
		c.File(f, f+"\n")
	}
	churn.By(Alice).Branch("five-files").From("main").Push(c)
	pr := churn.OpenPR(Alice, "Five files and five comments").Head("five-files")
	pr.Number()
	for i := 1; i <= 5; i++ {
		pr.By(Bob).Comment(fmt.Sprintf("Comment %d.", i))
	}
}

// HistoryDates are the moments of the old-commit-dates story.
type HistoryDates struct {
	Imported  time.Time // the first commit's author and committer date
	Picked    time.Time // the second's author date; it is committed at FirstPush
	Skewed    time.Time // the third's committer date; it is authored at FirstPush
	Oldest    time.Time // the fourth's author and committer date, pushed at Repush
	FirstPush time.Time // the first three commits are pushed
	Opened    time.Time // acme/history#1 is opened
	Repush    time.Time // the fourth commit is pushed: #1's updatedAt
}

// History is the old-commit-dates story's dates.
func History() HistoryDates {
	first := time.Date(2025, time.November, 3, 10, 0, 0, 0, time.UTC)
	return HistoryDates{
		Imported:  time.Date(2019, time.March, 1, 8, 0, 0, 0, time.UTC),
		Picked:    time.Date(2020, time.June, 15, 17, 45, 30, 0, time.UTC),
		Skewed:    time.Date(2021, time.January, 1, 0, 0, 0, 0, time.UTC),
		Oldest:    time.Date(2018, time.December, 31, 23, 59, 59, 0, time.UTC),
		FirstPush: first,
		Opened:    first.Add(time.Second),
		Repush:    time.Date(2025, time.November, 10, 9, 0, 0, 0, time.UTC),
	}
}

// old-commit-dates: alice pushes three commits to acme/history's import
// branch at FirstPush: one authored and committed in 2019 (imported
// history), one authored in 2020 and committed at the push (a cherry-pick),
// and one authored at the push but committed in 2021 (a committer's clock
// that was wrong). She opens #1, and at Repush pushes a commit
// authored and committed at the end of 2018, older than all of them.
func tellOldCommitDates(w *story.World) {
	d := History()
	w.At(d.FirstPush.Add(-time.Hour))
	history := storyRepo(w, "history", "Commits with old dates")
	w.At(d.FirstPush)
	history.By(Alice).Branch("import").From("main").Push(
		story.Commit("Import the 2019 history").File("history/2019.md", "imported\n").
			AuthoredAt(d.Imported).CommittedAt(d.Imported),
		story.Commit("Cherry-pick the 2020 fix").File("history/2020.md", "fixed\n").
			AuthoredAt(d.Picked).CommittedAt(d.FirstPush), // a committer left out would be the author, date and all
		story.Commit("Commit with a skewed clock").File("history/2021.md", "skewed\n").
			CommittedAt(d.Skewed),
	)
	history.OpenPR(Alice, "Import the old history").Head("import").Number()
	w.At(d.Repush)
	history.By(Alice).Branch("import").Push(
		story.Commit("Restore a file from 2018").File("history/2018.md", "restored\n").
			AuthoredAt(d.Oldest).CommittedAt(d.Oldest))
}

//go:embed stories/*.jsonl
var storySeeds embed.FS

// BaseFile is the base world's seed as a story's file names it: beside the
// directory the story's file is in.
const BaseFile = "../base.jsonl"

// StoryJSONL is the seed of a story: the base world and that story, as
// Tell(name) tells it (a test checks it is current). The committed file,
// stories/<name>.jsonl, holds the story's own events under a header that
// extends the base world's (StoryFile, internal/seedfile); this joins the two.
// The binary does the same for --seed-file internal/world/stories/<name>.jsonl.
func StoryJSONL(name string) ([]byte, error) {
	file := "stories/" + name + ".jsonl"
	b, err := storySeeds.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("%w: %q has no seed", ErrUnknownStory, name)
	}
	seed, err := seedfile.Join(file, b, func(extends string) ([]byte, error) {
		if extends != BaseFile {
			return nil, fmt.Errorf("%w: a story extends %s", ErrUnknownStory, BaseFile)
		}
		return baseJSONL, nil
	})
	if err != nil {
		return nil, fmt.Errorf("story %s: %w", name, err)
	}
	return seed, nil
}

// StoryFile is what stories/<name>.jsonl holds, told afresh: a header that
// extends the base world's seed, then the story's own events with no "seq",
// so a change to the base world leaves the file as it is.
//
// The header has "after", the number of the base world's events, only for a
// story whose events hold an ID made from a sequence number, as a reply's
// reply_to is: that story is right only after exactly that many events, and
// its file does change when the base world gains or loses one. Which stories
// those are isn't listed anywhere: the story is told a second time, after one
// event more, and is one of them if that changes what it tells.
func StoryFile(name string) ([]byte, error) {
	base, whole, err := toldOn(name, false)
	if err != nil {
		return nil, err
	}
	free, err := seedfile.Delta(BaseFile, 0, base, whole)
	if err != nil {
		return nil, fmt.Errorf("story %s: %w", name, err)
	}
	paddedBase, paddedWhole, err := toldOn(name, true)
	if err != nil {
		return nil, err
	}
	padded, err := seedfile.Delta(BaseFile, 0, paddedBase, paddedWhole)
	if err != nil {
		return nil, fmt.Errorf("story %s, told one event later: %w", name, err)
	}
	if bytes.Equal(free, padded) {
		return free, nil
	}
	bound, err := seedfile.Delta(BaseFile, seedfile.Last(base), base, whole)
	if err != nil {
		return nil, fmt.Errorf("story %s: %w", name, err)
	}
	return bound, nil
}

// toldOn tells the base world, with one more event at its end if padded, and
// then the story: both as seeds.
func toldOn(name string, padded bool) (base, whole []byte, err error) {
	i := slices.IndexFunc(Stories(), func(s Story) bool { return s.Name == name })
	if i < 0 {
		return nil, nil, fmt.Errorf("%w: %q", ErrUnknownStory, name)
	}
	w := Base()
	if padded {
		w.Do(Owner, orgdomain.TokenIssued{Token: "fake-token-padding", Login: Owner, Scopes: []string{}}) //nolint:gosec // G101: a fake token, in a world that is told and thrown away
	}
	if base, err = w.JSONL(); err != nil {
		return nil, nil, fmt.Errorf("tell the base world: %w", err)
	}
	Stories()[i].tell(w)
	if whole, err = w.JSONL(); err != nil {
		return nil, nil, fmt.Errorf("tell %s: %w", name, err)
	}
	return base, whole, nil
}
