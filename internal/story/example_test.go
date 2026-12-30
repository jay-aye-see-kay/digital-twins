package story_test

import (
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

func t0() time.Time { return time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC) }

// show prints a story as one line per event: sequence, time, actor and type.
func show(w *story.World) {
	events, err := w.Events()
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	for _, ev := range events {
		fmt.Printf("%d %s %s %s\n", ev.Seq, ev.At.Format(time.TimeOnly), ev.Actor, ev.Type())
	}
}

// A story is told with handles. Each step is an event, appended through the
// same validation as the seed loader, so only a world GitHub could have is
// built. The actor of each event defaults to the right person: a user acts as
// themselves, an organisation as its owner, and a member accepts their own
// invitation.
func Example() {
	w := story.New(t0())
	w.User("alice")
	w.User("bob")
	acme := w.Org("acme", "alice")
	acme.Member("bob").Public()
	acme.Repo("api").Private().Collaborator("bob", orgdomain.Write)
	show(w)
	// Output:
	// 1 09:00:00 alice user_created
	// 2 09:00:01 bob user_created
	// 3 09:00:02 alice org_created
	// 4 09:00:03 alice member_invited
	// 5 09:00:04 bob invitation_accepted
	// 6 09:00:05 bob membership_publicised
	// 7 09:00:06 alice repo_created
	// 8 09:00:07 alice collaborator_added
}

// A handle that creates something holds the event back, so the chain can say
// how it is made first. The creation happens at the next step.
func ExampleRepo() {
	w := story.New(t0())
	w.User("alice")
	w.Org("acme", "alice").
		Repo("api").Private().AutoInit().Describe("The API")

	events, err := w.Events()
	if err != nil {
		fmt.Println(err)
		return
	}
	created, ok := events[len(events)-1].Payload.(orgdomain.RepoCreated)
	if !ok {
		fmt.Println("the last event is not a repo_created")
		return
	}
	fmt.Println(created.Owner+"/"+created.Name, created.Visibility, created.AutoInit, created.Description)
	// Output: acme/api private true The API
}

// At sets the time of the next event and Wait moves on from there; each event
// then takes a step (one second by default, 0 to put events in the same
// second).
func ExampleWorld_At() {
	w := story.New(t0()).Step(0)
	w.User("alice")
	w.User("bob")
	w.Wait(time.Hour)
	w.At(time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC)).User("carol")
	show(w)
	// Output:
	// 1 09:00:00 alice user_created
	// 2 09:00:00 bob user_created
	// 3 12:00:00 carol user_created
}

// Do appends any event as any actor, which is how to write a cause that has no
// method of its own.
func ExampleWorld_Do() {
	w := story.New(t0())
	w.User("alice")
	w.Org("acme", "alice")
	yes := true
	w.Do("alice", orgdomain.OrgSettingChanged{Org: "acme", TwoFactorRequired: &yes})
	show(w)
	// Output:
	// 1 09:00:00 alice user_created
	// 2 09:00:01 alice org_created
	// 3 09:00:02 alice org_setting_changed
}

// The builder has no rules of its own, so a story GitHub would refuse fails
// with the check's own error: here bob has no account to invite. The first failure is kept and the
// story stops, so the error isn't buried.
func ExampleWorld_Err() {
	w := story.New(t0())
	w.User("alice")
	acme := w.Org("acme", "alice")
	acme.Member("bob") // bob has no account
	acme.Repo("api")   // not attempted: the story has already failed

	err := w.Err()
	fmt.Println(err)
	fmt.Println(errors.Is(err, story.ErrStory), errors.Is(err, eventlog.ErrReference))
	// Output:
	// invalid story: member_invited by "alice" at 2026-01-05T09:00:02Z: event 3 (member_invited): unknown reference: user "bob"
	// true true
}
