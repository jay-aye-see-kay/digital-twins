package twin

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/feed"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/ratelimit"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook/webhooktest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// everything is all that a twin with webhooks and the events feed answers from.
type everything struct {
	Rows       string
	Status     Status
	Deliveries []webhook.Delivery
	Items      []feed.Item
}

func everythingOf(t *testing.T, tw *Twin) (all everything) {
	t.Helper()
	all.Status = statusOf(t, tw)
	var err error
	if all.Deliveries, err = tw.Webhooks(); err != nil {
		t.Fatal(err)
	}
	if err = tw.Exclusive(func() error {
		var err2 error
		all.Items, err = tw.Feed().Seen(context.Background(), feed.Of{}, 0)
		all.Rows, err2 = tw.state.Dump(context.Background())
		return errors.Join(err, err2)
	}); err != nil {
		t.Fatal(err)
	}
	return all
}

// TestAStoryAndItsImage: a story that is told to a twin makes the world that its image has, and
// twins of one image are alike, and none sees another's writes.
func TestAStoryAndItsImage(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	told := stepTwin(t, world.Began(), Config{})
	if err := world.TellIn(story.On(told.Shell), world.StoryAppReviewer); err != nil {
		t.Fatal(err)
	}
	if _, err := told.SetClock(now); err != nil {
		t.Fatal(err)
	}
	w, err := world.Tell(world.StoryAppReviewer)
	if err != nil {
		t.Fatal(err)
	}
	img, err := w.Image()
	if err != nil {
		t.Fatal(err)
	}
	rows := func(tw *Twin) string {
		t.Helper()
		if err := tw.Exclusive(func() error { return nil }); err != nil { // the clock's row is written by who asks
			t.Fatal(err)
		}
		all, err := tw.state.Dump(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	if got, want := rows(stepTwin(t, now, Config{From: img})), rows(told); got != want {
		t.Error("a twin of the image isn't the one that the story was told to")
	}
	with := func() *Twin {
		return stepTwin(t, now, Config{From: img, Feed: rest.NewFeedItems(), Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test"))})
	}
	first, second := with(), with()
	made := everythingOf(t, first)
	tell(t, first, eventlog.By("alice", prdomain.PREdited{Repo: "acme/ledger", Number: 1, Body: new("Edited after the copy")}),
		eventlog.By("bob", orgdomain.RepoStarred{Repo: "acme/ledger"}))
	if now := everythingOf(t, first); len(now.Deliveries) == 0 || len(now.Items) == 0 {
		t.Errorf("the writes owe %d deliveries and make %d items", len(now.Deliveries), len(now.Items))
	}
	if got := everythingOf(t, second); !reflect.DeepEqual(got, made) {
		t.Error("a second twin of the image isn't the first, or saw its writes")
	}
}

// TestABusyWorldGoesOn: a twin with a webhook owed and one tried, a budget half spent, a rule half
// used and phrases drawn, and one that goes on from its image with nothing given, answer the
// next requests alike, and draw the same tokens.
func TestABusyWorldGoesOn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	renders := Config{Feed: rest.NewFeedItems(), Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test"))}
	first := stepTwin(t, start(), Config{From: people, Feed: renders.Feed, Webhooks: renders.Webhooks, RateLimits: []ratelimit.Override{{Kind: ratelimit.User, Resource: ratelimit.Core, Limit: 5}}})
	tell(t, first, eventlog.By("twin", faultdomain.FaultScripted{Rule: faultdomain.Rule{Method: "GET", Path: "/zen", Window: rules.Window{After: 1, Times: new(2)}, Effect: faultdomain.BadGateway}}),
		eventlog.By("twin", faultdomain.FaultScripted{Rule: faultdomain.Rule{Webhook: &faultdomain.WebhookMatch{Event: "star"}, Window: rules.Window{Times: new(2)}, Effect: faultdomain.Reorder}}),
		eventlog.By("alice", orgdomain.OrgWebhookCreated{Org: "acme", Webhook: orgdomain.Webhook{URL: "http://127.0.0.1:1/", ContentType: orgdomain.HookJSON}, Events: []string{"star", "repository"}}))
	alice := ratelimit.Subject{Kind: ratelimit.User, Key: "alice"}
	// ask is a request: what it was answered, or refused.
	ask := func(tw *Twin) string {
		t.Helper()
		var said []any
		if err := tw.Exclusive(func() error {
			rule, err := tw.MatchFault(ctx, faultdomain.Request{Method: "GET", Path: "/zen"})
			b, spent := tw.Limits().Spend(alice, ratelimit.Core, 1)
			phrase, err2 := tw.Draws().IntN(1000)
			token, err3 := tw.Draws().Token(ctx)
			said = append(said, rule != nil, b, spent, phrase, token)
			return errors.Join(err, err2, err3)
		}); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%+v", said)
	}
	write := func(tw *Twin, repo string) {
		t.Helper()
		tell(t, tw, eventlog.By("alice", orgdomain.RepoCreated{Owner: "acme", Name: repo, Visibility: orgdomain.Public}),
			eventlog.By("bob", orgdomain.RepoStarred{Repo: "acme/" + repo}))
	}
	ask(first)
	ask(first)
	write(first, "one")
	if sent, err := first.Deliver(ctx, 1); err != nil || len(sent.Sent) != 1 || sent.Settled {
		t.Fatalf("%+v, %v", sent, err)
	}

	img, err := first.Image()
	if err != nil {
		t.Fatal(err)
	}
	second, err := New(Config{From: projection.ImageOf(img.Bytes()), Feed: renders.Feed, Webhooks: renders.Webhooks, RateLimits: []ratelimit.Override{{Kind: ratelimit.User, Resource: ratelimit.Core, Limit: 5}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	for range 5 { // past the rule's end, and the budget's
		if a, b := ask(first), ask(second); a != b {
			t.Errorf("the first is answered\n%s\nand the second\n%s", a, b)
		}
	}
	for _, tw := range []*Twin{first, second} {
		write(tw, "two")
		if done, err := tw.Deliver(ctx, 0); err != nil || !done.Settled || len(done.Sent) == 0 {
			t.Errorf("%+v, %v", done, err)
		}
		if _, err := tw.AdvanceClock(2 * time.Hour); err != nil {
			t.Fatal(err)
		}
		ask(tw)
	}
	if a, b := everythingOf(t, first), everythingOf(t, second); !reflect.DeepEqual(a, b) {
		t.Errorf("the first has\n%+v\nand the second\n%+v", a, b)
	}
}
