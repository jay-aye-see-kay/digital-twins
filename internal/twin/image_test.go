package twin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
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

// TestAnImageGoesOnAsALoadDoes: a twin made of a seed that goes on from an image of the base
// world, or from its story's, is the one that a load of all of it makes, as made and after
// the same writes; and none sees another's.
func TestAnImageGoesOnAsALoadDoes(t *testing.T) {
	t.Parallel()
	img, err := world.Base().Image()
	if err != nil {
		t.Fatal(err)
	}
	w, err := world.AppReviewer("http://127.0.0.1:9/hook")
	if err != nil {
		t.Fatal(err)
	}
	seed, err := w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	// Late enough for the seed's events to be out of the feed's window, and so the writes'
	// alone in it.
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	with := func(from *Image, seed []byte) *Twin {
		return stepTwin(t, now, Config{Seed: bytes.NewReader(seed), From: from, Feed: rest.NewFeedItems(), Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test"))})
	}
	after := seed[len(world.BaseJSONL()):]
	fresh, first, second := with(nil, seed), with(img, after), with(img, after)
	made := everythingOf(t, fresh)
	if len(made.Deliveries) == 0 {
		t.Fatal("the story's own events caused no delivery")
	}
	for _, tw := range []*Twin{first, second} {
		if got := everythingOf(t, tw); !reflect.DeepEqual(got, made) {
			t.Error("a twin of the image isn't the fresh load's")
		}
	}
	for _, tw := range []*Twin{fresh, first} {
		appendLines(t, tw, []eventlog.Draft{
			eventlog.By("alice", prdomain.PREdited{Repo: "acme/ledger", Number: 1, Body: new("Edited after the copy")}),
			eventlog.By("bob", orgdomain.RepoStarred{Repo: "acme/ledger"}),
		})
	}
	want := everythingOf(t, fresh)
	if got := everythingOf(t, first); !reflect.DeepEqual(got, want) {
		t.Error("after the writes, a twin of the image isn't the fresh load's")
	}
	if len(want.Deliveries) <= len(made.Deliveries) || len(want.Items) == 0 {
		t.Errorf("the writes owe %d deliveries and make %d items", len(want.Deliveries)-len(made.Deliveries), len(want.Items))
	}
	if got := everythingOf(t, second); !reflect.DeepEqual(got, made) {
		t.Error("a second twin of the image saw the first one's writes")
	}
}

// TestABusyWorldGoesOn: a twin with a webhook owed and one tried, a budget half spent, a rule half
// used and phrases drawn, and one that goes on from its image with nothing given, answer the
// next requests alike, and draw the same tokens.
func TestABusyWorldGoesOn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	renders := Config{Feed: rest.NewFeedItems(), Webhooks: webhooktest.Checked(t, rest.NewPayloads("http://twin.test"))}
	first := stepTwin(t, start(), Config{Seed: strings.NewReader(seed()), Feed: renders.Feed, Webhooks: renders.Webhooks, RateLimits: []ratelimit.Override{{Kind: ratelimit.User, Resource: ratelimit.Core, Limit: 5}}})
	appendLines(t, first, []eventlog.Draft{
		eventlog.By("twin", faultdomain.FaultScripted{Rule: faultdomain.Rule{Method: "GET", Path: "/zen", Window: rules.Window{After: 1, Times: new(2)}, Effect: faultdomain.BadGateway}}),
		eventlog.By("twin", faultdomain.FaultScripted{Rule: faultdomain.Rule{Webhook: &faultdomain.WebhookMatch{Event: "star"}, Window: rules.Window{Times: new(2)}, Effect: faultdomain.Reorder}}),
		eventlog.By("alice", orgdomain.OrgWebhookCreated{Org: "acme", Webhook: orgdomain.Webhook{URL: "http://127.0.0.1:1/", ContentType: orgdomain.HookJSON}, Events: []string{"star", "repository"}}),
	})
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
		appendLines(t, tw, []eventlog.Draft{
			eventlog.By("alice", orgdomain.RepoCreated{Owner: "acme", Name: repo, Visibility: orgdomain.Public}),
			eventlog.By("bob", orgdomain.RepoStarred{Repo: "acme/" + repo}),
		})
	}
	ask(first)
	ask(first)
	write(first, "one")
	if sent, err := first.Deliver(ctx, DeliverOptions{Max: 1}); err != nil || len(sent.Sent) != 1 || sent.Settled {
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
		if done, err := tw.Deliver(ctx, DeliverOptions{}); err != nil || !done.Settled || len(done.Sent) == 0 {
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
