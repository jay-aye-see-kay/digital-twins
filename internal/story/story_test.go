package story_test

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

//nolint:funlen // a table of one story per refusal
func TestStoriesAreValidatedByTheLogsOwnRules(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		tell func(w *story.World)
		want error
	}{
		"a member who has no account": {
			func(w *story.World) { w.User("alice"); w.Org("acme", "alice").Member("ghost") },
			eventlog.ErrReference,
		},
		"an org created by someone who has no account": {
			func(w *story.World) { w.Org("acme", "ghost") },
			eventlog.ErrReference,
		},
		"a repository twice": {
			func(w *story.World) { w.User("a"); o := w.Org("acme", "a"); o.Repo("api"); o.Repo("api") },
			eventlog.ErrExists,
		},
		"a collaborator granted by someone who isn't an admin": {
			func(w *story.World) {
				w.User("a")
				w.User("b")
				w.User("c")
				o := w.Org("acme", "a")
				r := o.Repo("api") // a creates it: b is no admin of it
				o.Member("b")
				r.By("b").Collaborator("c", orgdomain.Write)
			},
			eventlog.ErrNotAllowed,
		},
		"user repository collaborators are write only": {
			func(w *story.World) {
				a := w.User("a")
				w.User("b")
				a.Repo("r").Collaborator("b", orgdomain.Admin)
			},
			eventlog.ErrNotAllowed,
		},
		"time going backwards": {
			func(w *story.World) { w.User("a"); w.At(t0().Add(-time.Hour)).User("b") },
			eventlog.ErrTimestamp,
		},
		"a bot token issued by anyone but the harness": {
			func(w *story.World) {
				w.User("a")
				w.Do("a", orgdomain.TokenIssued{Token: "x", Login: "nobody[bot]"})
			},
			eventlog.ErrReference,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w := story.New(t0())
			tc.tell(w)
			err := w.Err()
			if !errors.Is(err, story.ErrStory) || !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want ErrStory wrapping %v", err, tc.want)
			}
			// Everything that reads the story out refuses it.
			if _, err := w.JSONL(); !errors.Is(err, tc.want) {
				t.Errorf("JSONL error = %v, want %v", err, tc.want)
			}
			if _, err := w.Events(); err == nil {
				t.Error("Events accepted a failed story")
			}
			if l, err := w.Log(); err == nil || l != nil {
				t.Error("Log gave out a failed story")
			}
		})
	}
}

func TestFirstFailureIsKeptAndLaterStepsDoNothing(t *testing.T) {
	t.Parallel()

	w := story.New(t0())
	w.User("alice")
	acme := w.Org("acme", "alice")
	acme.Member("ghost")
	first := w.Err()
	acme.Repo("api").Private()
	w.User("bob")
	if err := w.Err(); err == nil || err.Error() != first.Error() {
		t.Errorf("error changed from %v to %v", first, err)
	}
	if got := w.Now(); !got.Equal(t0().Add(2 * time.Second)) {
		t.Errorf("cursor = %s: steps after the failure moved it", got)
	}
}

func TestCreationWaitsForItsModifiers(t *testing.T) {
	t.Parallel()

	w := story.New(t0())
	w.User("alice").Name("Alice").Email("alice@example.com")
	acme := w.Org("acme", "alice").Name("Acme Inc").Describe("An org")
	acme.Repo("api").Private().AutoInit().Branch("trunk").Describe("API")
	w.Check(t)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	want := []eventlog.Payload{
		orgdomain.UserCreated{Login: "alice", Name: "Alice", Email: "alice@example.com"},
		orgdomain.OrgCreated{Login: "acme", Name: "Acme Inc", Description: new("An org")},
		orgdomain.RepoCreated{Owner: "acme", Name: "api", Visibility: orgdomain.Private, AutoInit: true, DefaultBranch: "trunk", Description: "API"},
	}
	if len(events) != len(want) {
		t.Fatalf("%d events, want %d", len(events), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(events[i].Payload, want[i]) {
			t.Errorf("event %d = %+v, want %+v", i+1, events[i].Payload, want[i])
		}
	}
}

func TestCreationModifiersAfterCreationFail(t *testing.T) {
	t.Parallel()

	for name, tell := range map[string]func(w *story.World, acme *story.Org){
		"private after the next step": func(w *story.World, acme *story.Org) {
			r := acme.Repo("api")
			acme.Repo("web")
			r.Private()
		},
		"auto init after a collaborator": func(w *story.World, acme *story.Org) {
			r := acme.Repo("api")
			r.Collaborator("alice", orgdomain.Write)
			r.AutoInit()
		},
		"a user's name after the org": func(w *story.World, acme *story.Org) {
			u := w.User("bob")
			w.Org("other", "bob")
			u.Name("Bob")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w := story.New(t0())
			w.User("alice")
			tell(w, w.Org("acme", "alice"))
			if err := w.Err(); !errors.Is(err, story.ErrStory) || !strings.Contains(err.Error(), "already created") {
				t.Errorf("error = %v, want ErrStory saying it is already created", err)
			}
		})
	}
}

func TestExistingRepositoriesChangeByEvents(t *testing.T) {
	t.Parallel()

	w := story.New(t0())
	w.User("alice")
	w.User("bob")
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Repo("api").
		Collaborator("bob", orgdomain.Read).
		SetCollaborator("bob", orgdomain.Write).
		RemoveCollaborator("bob").
		SetVisibility(orgdomain.Private).
		Archive().
		Unarchive()
	w.Check(t)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	types := make([]string, 0, 7)
	for _, ev := range events[len(events)-7:] {
		types = append(types, string(ev.Type()))
	}
	want := "repo_created collaborator_added collaborator_permission_changed collaborator_removed repo_visibility_changed repo_archived repo_unarchived"
	if got := strings.Join(types, " "); got != want {
		t.Errorf("events = %s, want %s", got, want)
	}
}

func TestMembershipSteps(t *testing.T) {
	t.Parallel()

	w := story.New(t0())
	for _, u := range []string{"alice", "bob", "carol", "dave"} {
		w.User(u)
	}
	acme := w.Org("acme", "alice")
	acme.Member("bob").Public().Conceal().Owner()
	acme.Invite("carol").Accept()
	acme.Invite("dave")
	acme.Remove("dave")
	acme.By("bob").Remove("carol")
	acme.Configure(orgdomain.OrgSettingChanged{DefaultRepositoryPermission: new(orgdomain.None)})
	acme.Plan("free", 1, 2, 3)
	w.Check(t)
}

func TestAppSteps(t *testing.T) {
	t.Parallel()

	w := story.New(t0())
	w.User("alice")
	acme := w.Org("acme", "alice")
	acme.Repo("api")
	reader := acme.App("reader", "Reader").Describe("Reads")
	reader.InstallOn(map[string]string{"metadata": "read"}, "api").Token("reader-token")
	reader.Suspend().Unsuspend().Uninstall()
	reader.Install(map[string]string{"metadata": "read"})
	w.Check(t)
	if reader.Slug() != "reader" || reader.Bot() != "reader[bot]" {
		t.Errorf("slug %q bot %q", reader.Slug(), reader.Bot())
	}
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Type() == orgdomain.TypeTokenIssued && ev.Actor != orgdomain.HarnessActor {
			t.Errorf("a bot's token was issued by %q, want the harness", ev.Actor)
		}
	}
}

func TestUserTokenAndRepo(t *testing.T) {
	t.Parallel()

	w := story.New(t0())
	frank := w.User("frank").Token("frank-token")
	repo := frank.Repo("notes").Private()
	w.Check(t)
	if frank.Login() != "frank" || repo.FullName() != "frank/notes" {
		t.Errorf("handles: %q %q", frank.Login(), repo.FullName())
	}
}

func TestTimeCursor(t *testing.T) {
	t.Parallel()

	w := story.New(t0(), story.WithStep(2*time.Second))
	w.User("a")
	w.User("b").At(t0().Add(time.Hour)) // the creation of b waits, so At sets its time
	w.User("c")
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	got := []time.Time{events[0].At, events[1].At, events[2].At}
	want := []time.Time{t0(), t0().Add(time.Hour), t0().Add(time.Hour + 2*time.Second)}
	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Errorf("event %d at %s, want %s", i+1, got[i], want[i])
		}
	}
	if !w.Now().Equal(t0().Add(time.Hour + 4*time.Second)) {
		t.Errorf("Now = %s", w.Now())
	}
}

func TestHandleAtSetsTheTimeOfTheCreationItHoldsBack(t *testing.T) {
	t.Parallel()

	later := t0().Add(24 * time.Hour)
	w := story.New(t0())
	w.User("alice")
	acme := w.Org("acme", "alice")
	acme.Repo("api").At(later)
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	if got := events[len(events)-1].At; !got.Equal(later) {
		t.Errorf("repo created at %s, want %s", got, later)
	}
}

func TestBadStartsAndTimes(t *testing.T) {
	t.Parallel()

	withUser := func(w *story.World) *story.World {
		w.User("a")
		return w
	}
	for name, tc := range map[string]struct {
		w    *story.World
		want error
	}{
		"no start":         {story.New(time.Time{}), story.ErrStory},
		"sub-second start": {withUser(story.New(t0().Add(time.Millisecond))), eventlog.ErrTimestamp},
		"non-UTC start":    {withUser(story.New(t0().In(time.FixedZone("x", 3600)))), eventlog.ErrTimestamp},
		"negative wait":    {story.New(t0()).Wait(-time.Second), story.ErrStory},
		"negative step":    {story.New(t0()).Step(-time.Second), story.ErrStory},
		"negative option":  {story.New(t0(), story.WithStep(-1)), story.ErrStory},
		"zero time":        {story.New(t0()).At(time.Time{}), story.ErrStory},
		"duplicate domain": {story.New(t0(), story.WithFactory(func() []eventlog.Domain { return []eventlog.Domain{orgdomain.New(), orgdomain.New()} })), eventlog.ErrDuplicateType},
	} {
		if err := tc.w.Err(); !errors.Is(err, story.ErrStory) || !errors.Is(err, tc.want) {
			t.Errorf("%s: error = %v, want ErrStory wrapping %v", name, err, tc.want)
		}
	}
}

func TestJSONLIsDeterministicAndLoads(t *testing.T) {
	t.Parallel()

	tell := func() []byte {
		w := story.New(t0())
		w.User("alice")
		w.User("bob")
		w.Org("acme", "alice").Member("bob").Public()
		out, err := w.JSONL()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	a, b := tell(), tell()
	if !bytes.Equal(a, b) {
		t.Error("the same story gave different bytes")
	}
	l, err := eventlog.Load(bytes.NewReader(a), nil, domains.All)
	if err != nil {
		t.Fatalf("the seed does not load: %v", err)
	}
	if l.Len() != 6 {
		t.Errorf("loaded %d events, want 6", l.Len())
	}
}

type recorder struct {
	helped bool
	failed string
}

func (r *recorder) Helper()                      { r.helped = true }
func (r *recorder) Fatalf(f string, args ...any) { r.failed = fmt.Sprintf(f, args...) }

func TestCheck(t *testing.T) {
	t.Parallel()

	r := &recorder{}
	w := story.New(t0())
	w.User("alice")
	w.Check(r)
	if r.failed != "" {
		t.Errorf("Check failed a good story: %s", r.failed)
	}
	w.Org("acme", "ghost")
	w.Check(r)
	if !strings.Contains(r.failed, "org_created") {
		t.Errorf("Check message = %q", r.failed)
	}
}

//go:fix inline
