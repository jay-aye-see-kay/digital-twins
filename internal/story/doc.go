// Package story is a fluent builder for event stories: the small, readable
// worlds that tests and the seed file are made of.
//
//	w := story.New(t0)
//	w.User("alice")
//	acme := w.Org("acme", "alice")
//	acme.Member("bob").Public()
//	acme.Repo("api").Private().Collaborator("bob", orgdomain.Write)
//	jsonl, err := w.JSONL()
//
// # One validation
//
// The builder has no rules of its own. Every step appends an event to a real
// eventlog.Log with the organisation domain's validation, exactly as the seed
// loader and the control plane do. A story that GitHub would refuse (a
// collaborator who doesn't exist, a member who isn't invited, a timestamp that
// goes backwards) fails, and the error wraps the log's own sentinel, so
// errors.Is(err, eventlog.ErrReference) works.
//
// # Failing loudly
//
// A fluent chain has no place to return an error, so the first failure is
// remembered and every later step does nothing (one mistake isn't buried
// under the errors it causes). Err reports it, and so does everything that
// reads the story out: Events, Log, Save and JSONL. Tests can call Check to
// fail at once.
//
// # Handles, and creation that waits
//
// User, Org, Repo and App return handles. A handle that creates something
// (User, Org, Repo, App) holds its creation event back so the chain can
// configure it first: Repo("api").Private().AutoInit(). The event is emitted
// when the next step of the world happens, or when the story is read out, so
// events are in the order the code is written. Once created, a thing can only
// be changed by events (SetVisibility, Archive), and a creation modifier called
// after that fails the story.
//
// # Time
//
// The builder keeps a cursor, the time of the next event. It starts at the
// time given to New and moves forward by the step (one second, as the
// default fixed-step clock does) after each event. At sets it; Wait moves it;
// Step changes the step (0 for same-second ties). The log refuses a cursor
// that moves behind an event already recorded. There is no clock, so a story
// dated in the future is simply recorded: scheduling is for loading a seed
// under a clock.
//
// # Actors
//
// Each handle acts as the right actor by default: a user as themselves, an
// organisation as the owner who created it (change it with By), a bot's
// token as the harness. By on a handle changes who acts for its later events.
// Do appends any event of any domain as any actor, which is how causes
// without a method here, and a later domain's, are written.
//
// # Pull requests
//
// World.Repo("acme/api") refers to an existing repository and works on its
// pull requests, with the same validation (the pull request domain is in
// domains.All, New's default factory):
//
//	api := w.Repo("acme/api").By("alice")
//	api.Branch("feature").From("main").Push(story.Commit("Add a").File("a.txt", "one\n"))
//	pr := api.OpenPR("alice", "Add a").Head("feature")
//	review := pr.By("bob").RequestChanges("One thing.", story.Inline("a.txt", 1, "this line"))
//	pr.By("alice").Reply(review.Comment(0), "Done.")
//	pr.By("bob").Approve("")
//	pr.By("bob").Merge(gitmodel.Squash)
//
// Commits carry the content of the files they change, because changed files,
// patches and the place of review comments are derived from it. An opened pull
// request, like a creation above, is described first (Head, Base, Body, AsDraft)
// and opened at the next step; Number() opens it. The handles that come back
// from a step (Review, IssueComment) know their database IDs, which later events
// refer to. PR.By returns a handle acting as someone else, so a review handle
// taken earlier keeps acting as its author. RepoRef and PR(n) have no default
// actor: say By. A line is part of the diff or the story fails.
//
// # Packages
//
// World.Package("acme/web") and RepoRef.Package push container images, made of
// small files:
//
//	web := w.Repo("acme/api").Package("web").By("alice") // acme/api/web, linked to acme/api
//	amd := web.Image("", story.File("web", "amd64\n"))
//	arm := web.Image("", story.File("web", "arm64\n"), story.Platform("linux/arm64"))
//	all := web.Index("1.0", amd, arm)
//	web.Tag("latest", all)
//
// An image depends on its parts alone, not on the story's clock, so its digest
// never changes.
package story
