package story_test

import (
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

func t0() time.Time { return time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC) }

// show prints a story as one line per write: sequence, time, actor and type.
func show(w *story.World) {
	writes, err := w.Writes()
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	for _, wr := range writes {
		fmt.Printf("%d %s %s %s\n", wr.Seq, wr.At.Format(time.TimeOnly), wr.Actor, wr.Type())
	}
}

// A story is told with handles. Each step is a write, written through the
// same validation as an API, so only a world GitHub could have is
// built. The actor of each write defaults to the right person: a user acts as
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

// A handle that creates something holds the write back, so the chain can say
// how it is made first. The creation happens at the next step.
func ExampleRepo() {
	w := story.New(t0())
	w.User("alice")
	w.Org("acme", "alice").
		Repo("api").Private().AutoInit().Describe("The API")

	writes, err := w.Writes()
	if err != nil {
		fmt.Println(err)
		return
	}
	created, ok := writes[len(writes)-1].Payload.(orgdomain.RepoCreated)
	if !ok {
		fmt.Println("the last event is not a repo_created")
		return
	}
	fmt.Println(created.Owner+"/"+created.Name, created.Visibility, created.AutoInit, created.Description)
	// Output: acme/api private true The API
}

// At sets the time of the next write and Wait moves on from there; each write
// then takes a step (one second by default, 0 to put writes in the same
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

// Do makes any write as any actor, which is how to write a cause that has no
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
	fmt.Println(errors.Is(err, story.ErrStory), errors.Is(err, write.ErrReference))
	// Output:
	// invalid story: member_invited by "alice" at 2026-01-05T09:00:02Z: event 3 (member_invited): unknown reference: user "bob"
	// true true
}
