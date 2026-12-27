package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 101: the remaining Issue fields, what each viewer can do and the
// thread subscription. The permission rules are the causes' (prdomain.
// Standing), and updateSubscription reaches an issue's thread.

// TestIssueViewerCan (card 101): the viewerCan* fields are the write
// handlers' rules, read per viewer. Believed beyond the captured pieces
// (issues-graphql 143 and 144: write true, read-only false on another's
// issue; 166 and 167: only an admin may delete).
func TestIssueViewerCan(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const can = `viewerCanUpdate viewerCanClose viewerCanReopen viewerCanDelete viewerCanLabel
		viewerCanAssign viewerCanSetMilestone viewerCanType viewerCanUpdateMetadata viewerCanSetFields viewerCanSetStatus
		viewerCanReact viewerCanSubscribe viewerCannotUpdateReasons`
	// Dana wrote the open #14 and can only read: an author may edit, close
	// and react, and nothing else; the reasons say why not for the rest.
	f.ask(world.Dana, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issue(number: 14) { %s } } }`, can)).
		want(t, `{"repository":{"issue":{"viewerCanUpdate":true,"viewerCanClose":true,"viewerCanReopen":false,"viewerCanDelete":false,
			"viewerCanLabel":false,"viewerCanAssign":false,"viewerCanSetMilestone":false,"viewerCanType":false,"viewerCanUpdateMetadata":false,
			"viewerCanSetFields":false,"viewerCanSetStatus":false,"viewerCanReact":true,"viewerCanSubscribe":true,
			"viewerCannotUpdateReasons":[]}}}`)
	// Erin, who can only read and wrote nothing: no write at all.
	f.ask(world.Erin, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issue(number: 14) { %s } } }`, can)).
		want(t, `{"repository":{"issue":{"viewerCanUpdate":false,"viewerCanClose":false,"viewerCanReopen":false,"viewerCanDelete":false,
			"viewerCanLabel":false,"viewerCanAssign":false,"viewerCanSetMilestone":false,"viewerCanType":false,"viewerCanUpdateMetadata":false,
			"viewerCanSetFields":false,"viewerCanSetStatus":false,"viewerCanReact":true,"viewerCanSubscribe":true,
			"viewerCannotUpdateReasons":["INSUFFICIENT_ACCESS"]}}}`)
	// Alice has write: everything but delete (an admin's, owen's) and the
	// fields the twin doesn't model.
	f.ask(world.Alice, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issue(number: 14) { %s } } }`, can)).
		want(t, `{"repository":{"issue":{"viewerCanUpdate":true,"viewerCanClose":true,"viewerCanReopen":false,"viewerCanDelete":false,
			"viewerCanLabel":true,"viewerCanAssign":true,"viewerCanSetMilestone":true,"viewerCanType":true,"viewerCanUpdateMetadata":true,
			"viewerCanSetFields":false,"viewerCanSetStatus":false,"viewerCanReact":true,"viewerCanSubscribe":true,
			"viewerCannotUpdateReasons":[]}}}`)
	// Owen owns acme: an admin may delete, and a closed issue reopens.
	f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { issue(number: 13) { viewerCanDelete viewerCanClose viewerCanReopen } } }`).
		want(t, `{"repository":{"issue":{"viewerCanDelete":true,"viewerCanClose":false,"viewerCanReopen":true}}}`)
	// A closed issue reopens and doesn't close; tom's triage is enough on
	// the private repository's issue, where erin sees nothing at all.
	f.ask(world.Tom, `{ repository(owner: "acme", name: "ops") { issue(number: 4) { viewerCanClose viewerCanReopen viewerCanLabel } } }`).
		want(t, `{"repository":{"issue":{"viewerCanClose":false,"viewerCanReopen":true,"viewerCanLabel":true}}}`)
	f.ask(world.Erin, `{ repository(owner: "acme", name: "ops") { issue(number: 4) { viewerCanUpdate } } }`).
		wantError(t, typeNotFound, `["repository"]`, "Could not resolve to a Repository with the name 'acme/ops'.")
	// An anonymous caller is answered with GitHub's rate limit before any
	// field, as the captures of anonymous GraphQL are (issues-graphql 141
	// and 154).
	if r := f.ask("", `{ repository(owner: "acme", name: "api") { issue(number: 14) { viewerCanUpdate } } }`); r.Status != 403 || !strings.Contains(r.Raw, "API rate limit exceeded") {
		t.Errorf("an anonymous ask: %d %s", r.Status, r.Raw)
	}
	// A locked conversation takes reactions from nobody (documented, card 352).
	f.append(`{"actor":"` + world.Owner + `","type":"issue_locked","payload":{"repo":"acme/api","number":14,"reason":"too heated"}}`)
	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { issue(number: 14) { viewerCanReact } } }`).
		want(t, `{"repository":{"issue":{"viewerCanReact":false}}}`)
	f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { issue(number: 14) { viewerCanReact } } }`).
		want(t, `{"repository":{"issue":{"viewerCanReact":false}}}`)
}

// TestIssueViewerSubscription (card 101): the thread subscription the
// causes make (the author, a commenter, an assignee and a user a body
// mentions), updateSubscription changing the viewer's own, and the two
// forms of it the web reads.
func TestIssueViewerSubscription(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	// Dana wrote #14, so dana is subscribed; mia only labelled it, so is
	// not; an anonymous viewer has none at all.
	f.ask(world.Dana, `{ repository(owner: "acme", name: "api") { issue(number: 14) {
		viewerSubscription viewerThreadSubscriptionStatus viewerThreadSubscriptionFormAction } } }`).
		want(t, `{"repository":{"issue":{"viewerSubscription":"SUBSCRIBED","viewerThreadSubscriptionStatus":"SUBSCRIBED_TO_THREAD",
			"viewerThreadSubscriptionFormAction":"UNSUBSCRIBE"}}}`)
	f.ask(world.Mia, `{ repository(owner: "acme", name: "api") { issue(number: 14) { viewerSubscription viewerThreadSubscriptionStatus viewerThreadSubscriptionFormAction } } }`).
		want(t, `{"repository":{"issue":{"viewerSubscription":"UNSUBSCRIBED","viewerThreadSubscriptionStatus":"NONE",
			"viewerThreadSubscriptionFormAction":"SUBSCRIBE"}}}`)
	if r := f.ask("", `{ repository(owner: "acme", name: "api") { issue(number: 14) { viewerSubscription } } }`); r.Status != 403 {
		t.Errorf("an anonymous ask: %d %s", r.Status, r.Raw)
	}
	// Erin subscribes, is subscribed already (nothing appended), ignores,
	// and unsubscribes: each move is one event, and the thread's timeline
	// ends with the unsubscribed event alone (believed: only an
	// unsubscribe has one).
	id := issueID(t, f, "api", 14)
	erin := f.notifier(world.Erin)
	sub := func(state string) reply {
		return f.ask(erin, fmt.Sprintf(`mutation { updateSubscription(input: {subscribableId: %q, state: %s}) {
			subscribable { ... on Issue { number viewerSubscription } } } }`, id, state))
	}
	twintest.WantAppended(t, f.tw, func() {
		sub("SUBSCRIBED")
	}, twintest.Want{Actor: world.Erin, Payload: prdomain.IssueSubscriptionSet{Repo: "acme/api", Number: 14, State: orgdomain.Subscribed}})
	twintest.WantNothingAppended(t, f.tw, func() {
		sub("SUBSCRIBED").want(t, `{"updateSubscription":{"subscribable":{"number":14,"viewerSubscription":"SUBSCRIBED"}}}`)
	})
	twintest.WantAppended(t, f.tw, func() {
		sub("IGNORED").want(t, `{"updateSubscription":{"subscribable":{"number":14,"viewerSubscription":"IGNORED"}}}`)
	}, twintest.Want{Actor: world.Erin, Payload: prdomain.IssueSubscriptionSet{Repo: "acme/api", Number: 14, State: orgdomain.Ignored}})
	twintest.WantAppended(t, f.tw, func() {
		sub("UNSUBSCRIBED").want(t, `{"updateSubscription":{"subscribable":{"number":14,"viewerSubscription":"UNSUBSCRIBED"}}}`)
	}, twintest.Want{Actor: world.Erin, Payload: prdomain.IssueSubscriptionSet{Repo: "acme/api", Number: 14, State: orgdomain.Unsubscribed}})
	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { issue(number: 14) { timelineItems(first: 10, itemTypes: UNSUBSCRIBED_EVENT) { totalCount nodes { ... on UnsubscribedEvent { actor { login } } } } } } }`).
		want(t, `{"repository":{"issue":{"timelineItems":{"totalCount":1,"nodes":[{"actor":{"login":"erin"}}]}}}}`)
	// A repository is still subscribable, and a label is not.
	if got := f.ask(erin, `mutation { updateSubscription(input: {subscribableId: "L_nope", state: SUBSCRIBED}) { clientMutationId } }`).Raw; !strings.Contains(got, "Could not resolve to a node with the global id of 'L_nope'") {
		t.Errorf("a label's subscription: %s", got)
	}
}

// TestIssueViewerFields (card 101): the body rendered, the participants, and
// the fields with no model behind them.
func TestIssueViewerFields(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// A body of one line of plain words renders to itself and one
	// paragraph; one with Markdown in it says so.
	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { issue(number: 14) { body bodyText bodyHTML } } }`).
		want(t, `{"repository":{"issue":{"body":"What should a client expect before it is throttled?",
			"bodyText":"What should a client expect before it is throttled?",
			"bodyHTML":"<p dir=\"auto\">What should a client expect before it is throttled?</p>"}}}`)
	md := f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { issue(number: 13) { bodyText } } }`)
	if len(md.Errors) != 1 || !strings.Contains(fmt.Sprint(md.Errors[0]["message"]), "not implemented: Issue.bodyText") {
		t.Errorf("a Markdown body's bodyText: %s", md.Raw)
	}
	// The participants are who took part: #14's author alone; #13's
	// author, its commenter and its assignee (bob both, once), and a
	// labeler is not one.
	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { issue(number: 14) { participants(first: 10) { totalCount nodes { login } } } } }`).
		want(t, `{"repository":{"issue":{"participants":{"totalCount":1,"nodes":[{"login":"dana"}]}}}}`)
	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { issue(number: 13) { participants(first: 10) { totalCount nodes { login } } } } }`).
		want(t, `{"repository":{"issue":{"participants":{"totalCount":2,"nodes":[{"login":"erin"},{"login":"bob"}]}}}}`)
	// Nothing is read, nothing tracks anything, and no issue relates to
	// another (relates-to is a preview REST lists as later, and task lists
	// are retired).
	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { issue(number: 14) {
		isReadByViewer trackedIssuesCount trackedIssues { totalCount } trackedInIssues { totalCount } relatesTo { totalCount } } } }`).
		want(t, `{"repository":{"issue":{"isReadByViewer":null,"trackedIssuesCount":0,
			"trackedIssues":{"totalCount":0},"trackedInIssues":{"totalCount":0},"relatesTo":{"totalCount":0}}}}`)
}

// TestIssuePayloadActors (card 101): the actor of a lock, an unlock or an
// issue update is the viewer who just ran the mutation (believed: no capture
// selected one).
func TestIssuePayloadActors(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	id := issueID(t, f, "api", 14)
	twintest.WantAppended(t, f.tw, func() {
		f.ask(world.Owner, fmt.Sprintf(`mutation { lockLockable(input: {lockableId: %q}) { actor { login } } }`, id)).
			want(t, `{"lockLockable":{"actor":{"login":"owen"}}}`)
	}, twintest.Want{Actor: world.Owner, Payload: prdomain.IssueLocked{Repo: "acme/api", Number: 14}})
	twintest.WantAppended(t, f.tw, func() {
		f.ask(world.Owner, fmt.Sprintf(`mutation { unlockLockable(input: {lockableId: %q}) { actor { login } } }`, id)).
			want(t, `{"unlockLockable":{"actor":{"login":"owen"}}}`)
	}, twintest.Want{Actor: world.Owner, Payload: prdomain.IssueUnlocked{Repo: "acme/api", Number: 14}})
	twintest.WantAppended(t, f.tw, func() {
		f.ask(world.Dana, fmt.Sprintf(`mutation { updateIssue(input: {id: %q, body: "What should a client expect, exactly?"}) { actor { login } } }`, id)).
			want(t, `{"updateIssue":{"actor":{"login":"dana"}}}`)
	}, twintest.Want{Actor: world.Dana, Payload: prdomain.IssueEdited{Repo: "acme/api", Number: 14, Body: new("What should a client expect, exactly?")}})
}

// TestIssueImplicitSubscriptions (card 101): the causes that subscribe a
// user without a request. Captured: a user who closed another's issue reads
// SUBSCRIBED and is counted a participant (issues-graphql 31). Believed, from
// GitHub's notification reasons: a mention, an assignment and a comment, and
// that none of them overrides an ignore.
func TestIssueImplicitSubscriptions(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	read := func(who string, number int) string {
		t.Helper()
		r := f.ask(who, fmt.Sprintf(`{ repository(owner: "acme", name: "api") { issue(number: %d) { viewerSubscription } } }`, number))
		return strings.TrimSpace(r.Raw)
	}
	// Alice, with write, closes dana's #14: subscribed, and a participant.
	f.append(`{"actor":"` + world.Alice + `","type":"issue_closed","payload":{"repo":"acme/api","number":14}}`)
	if got := read(world.Alice, 14); !strings.Contains(got, `"SUBSCRIBED"`) {
		t.Errorf("a user who closed it: %s", got)
	}
	f.ask(world.Erin, `{ repository(owner: "acme", name: "api") { issue(number: 14) { participants(first: 10) { totalCount nodes { login } } } } }`).
		want(t, `{"repository":{"issue":{"participants":{"totalCount":2,"nodes":[{"login":"dana"},{"login":"alice"}]}}}}`)
	// A new issue's body names mia: subscribed, with a subscribed event, but
	// not a participant; its assignee is both.
	f.append(`{"actor":"` + world.Alice + `","type":"issue_opened","payload":{"repo":"acme/api","title":"Mentions","body":"Over to @` + world.Mia + `.","assignees":["` + world.Bob + `"]}}`)
	if got := read(world.Mia, 15); !strings.Contains(got, `"SUBSCRIBED"`) {
		t.Errorf("a mentioned user: %s", got)
	}
	if got := read(world.Bob, 15); !strings.Contains(got, `"SUBSCRIBED"`) {
		t.Errorf("an assignee: %s", got)
	}
	f.ask(world.Bob, `{ repository(owner: "acme", name: "api") { issue(number: 15) { participants(first: 10) { nodes { login } } } } }`).
		want(t, `{"repository":{"issue":{"participants":{"nodes":[{"login":"alice"},{"login":"bob"}]}}}}`)
	// An ignore is kept through a comment, and removed by an unsubscribe.
	f.append(`{"actor":"` + world.Erin + `","type":"issue_subscription_set","payload":{"repo":"acme/api","number":15,"state":"ignored"}}`)
	f.append(`{"actor":"` + world.Erin + `","type":"issue_comment_posted","payload":{"repo":"acme/api","number":15,"body":"Noted."}}`)
	if got := read(world.Erin, 15); !strings.Contains(got, `"IGNORED"`) {
		t.Errorf("an ignore after a comment: %s", got)
	}
	f.append(`{"actor":"` + world.Erin + `","type":"issue_subscription_set","payload":{"repo":"acme/api","number":15,"state":"removed"}}`)
	if got := read(world.Erin, 15); !strings.Contains(got, `"UNSUBSCRIBED"`) {
		t.Errorf("after an unsubscribe: %s", got)
	}
}
