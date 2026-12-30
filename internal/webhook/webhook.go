// Package webhook derives the deliveries a webhook, a GitHub App's or a
// repository's or an organisation's own, is owed from the event log (docs/webhooks.md).
//
// A delivery is an effect, so it isn't an event. The Outbox works each one out
// in the transaction of the event that causes it, payload included, and has it as a row,
// frozen: a pure function of the writes, the origin the payloads' URLs have, and
// where the load of a seed ended. What the consumer answered comes from outside, so
// that is an event (internal/eventlog/hookdomain).
//
// How a delivery is kept, sent, recorded and waited for is any twin's
// (internal/engine/outbox). What is here is what of it is GitHub's: which events
// owe which webhook events to whom, the request and its signatures, GitHub's words
// for an outcome, and redelivery, which is all that a failure leads to.
//
// The catalogue says what each event type owes (catalogue.go): a family per
// webhook event, in its own file, and the types no webhook announces, which the
// event type table names with why (internal/eventlog/typetable). A type with
// neither fails twin.New, and a test.
//
// Rendering is internal/github/rest's, behind Renderer, so that a payload's
// objects are the ones REST serves.
package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

var (
	// ErrCatalogue means the catalogue doesn't cover the event types exactly
	// once, or doesn't fit the table of webhook events. It is a mistake in the
	// code, not in an event.
	ErrCatalogue = errors.New("webhook catalogue")
	// ErrRule means a rule of the catalogue was given what it can't use, or is the
	// outbox's own. It breaks the twin, as a failed tick does.
	ErrRule = outbox.ErrRule
	// ErrAttempt is the outbox's own.
	ErrAttempt = outbox.ErrAttempt
	// ErrRedelivery means a redelivery was asked for of a delivery that there
	// isn't, that is another webhook's, or that can't be sent.
	ErrRedelivery = errors.New("redelivery of a webhook delivery")
	// ErrUndocumented means GitHub may allow what was asked, and no document
	// says what it does then. It names the open question.
	ErrUndocumented = errors.New("what GitHub does isn't documented")
)

// World is what a rule and a renderer read: the twin's own readers, at the
// moment of the event, before it is applied or after.
type World struct {
	Orgs     *orgproj.Reader
	Pulls    *prproj.Reader
	Packages *pkgproj.Reader
}

// Renderer makes payloads (rest.NewPayloads). It must be a pure function of
// what it is given: no clock, no random source, no request.
type Renderer interface {
	// Render is the whole payload of one delivery. withheld is why the twin
	// can't say what GitHub would send, for a payload it doesn't model all of;
	// the delivery is then listed and never sent. An error is a bug, and breaks
	// the twin.
	Render(ctx context.Context, w World, p Payload) (body json.RawMessage, withheld string, err error)
}

// Recipient is a webhook and whose it is: an App's, or one of a repository's or an
// organisation's own.
type Recipient struct {
	// AppID and AppSlug are the App's, 0 and empty for the others.
	AppID   int64
	AppSlug string
	// RepoID is the repository whose own webhook it is, and OrgID the
	// organisation, 0 for the others.
	RepoID, OrgID int64
	Hook          orgproj.Webhook
}

// Payload is what a payload is rendered from: one notice, to one webhook.
type Payload struct {
	// Event is the webhook event's name; Action is empty for one without.
	Event, Action string
	// Seq and At are the sequence and time of the event that caused it.
	Seq int64
	At  time.Time
	// Sender is the login of who did it: the event's actor, or for what a merge
	// queue makes of the event, its bot.
	Sender string
	// To is the webhook it goes to, and Installation the installation it goes
	// through, nil for a payload about the App's hook itself and for a
	// repository's or an organisation's own webhook.
	To           Recipient
	Installation *orgproj.Installation
	// Credential is who the payload's objects are read as: the installation, the
	// App, or for a repository's or an organisation's own webhook its owner.
	Credential orgproj.Credential
	// Repo is the ID of the repository it is about, 0 for none.
	Repo int64
	// Org is the login of the organisation whose Apps and own webhooks an event that isn't a
	// repository's goes to (Owner), empty for any other.
	Org string
	// About is the Notice's: the family's own type.
	About any
}

// State is where a delivery stands: the outbox's own, and so are the states.
type State = outbox.State

// The states (docs/webhooks.md#driving-it).
const (
	Owed      = outbox.Owed
	Past      = outbox.Past
	Withheld  = outbox.Withheld
	InFlight  = outbox.InFlight
	Attempted = outbox.Attempted
	Blocked   = outbox.Blocked
	Dropped   = outbox.Dropped
)

// HookConfig is the webhook's configuration as it was when a delivery was derived,
// without its secret, which has signed the delivery already.
type HookConfig struct {
	ID          int64  `json:"id"`
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	InsecureSSL bool   `json:"insecure_ssl"`
}

// Header is one header of a delivery's request.
type Header = outbox.Header

// Details are what GitHub knows a delivery by.
type Details struct {
	// GUID is X-GitHub-Delivery, the same for every webhook the event goes to.
	GUID string `json:"guid"`
	// App and AppSlug are the App it goes to, and HookRepo or HookOrg the
	// repository or organisation whose own webhook it goes to: one of the three, 0
	// and empty for those it isn't.
	App      int64  `json:"app"`
	AppSlug  string `json:"app_slug"`
	HookRepo int64  `json:"hook_repo"`
	HookOrg  int64  `json:"hook_org"`
	// Installation is the installation it goes through (0 for ping and for a
	// repository's or an organisation's own webhook) and Repo the repository it is about (0 for none).
	Installation int64 `json:"installation"`
	Repo         int64 `json:"repo"`
	// Event and Action name it; Action is empty for an event without one.
	Event  string     `json:"event"`
	Action string     `json:"action"`
	Hook   HookConfig `json:"hook"`
	// RedeliveryOf is the ID of the delivery this one sends again, 0 for one that
	// isn't a redelivery. Its Seq is then the sequence of the asking.
	RedeliveryOf int64 `json:"redelivery_of"`
}

// Delivery is one webhook event for one webhook, frozen when it was caused: a call
// of the outbox's, whose Body is what the signatures sign, and what GitHub knows
// it by. An attempted one's Reason is what no document says about the outcome, and
// empty for most.
type Delivery struct {
	outbox.Call
	Details

	// Attempt is what came of sending it, nil until then. It is never changed.
	Attempt *Attempt
}

// The classes of a withheld delivery that aren't an open question's number.
const (
	// ClassStartNotTold is of the start of a job, or a run, that one report started and ended.
	ClassStartNotTold = "start-not-told"
	// ClassTooLarge is of a payload that GitHub doesn't deliver either.
	ClassTooLarge = "too-large"
	// ClassPastLimit is of the one that stands for those an event owes past what the twin
	// has numbers for.
	ClassPastLimit = "past-limit"
	// ClassNotServed is of what the twin has no payload for, or can't represent.
	ClassNotServed = "not-served"
)

// question finds the open question that a reason names, as `(open question W5)`,
// `(docs/actions.md, open question A35)` or `(K5 in docs/packages.md)`.
var question = regexp.MustCompile(`\((?:[^()]*[ ,])?([A-Z][0-9]+)(?: in [^()]+)?\)`)

// Class is why a delivery is withheld, for a test to tell those it expects from others: the
// number of the open question in docs/, or one of the classes. A load doesn't change it, though
// the delivery is `past` then. "" is for one that isn't withheld.
func (d Delivery) Class() string {
	if d.Reason == "" || d.Attempt != nil || d.State == outbox.Blocked {
		return ""
	}
	if m := question.FindStringSubmatch(d.Reason); m != nil {
		return m[1]
	}
	switch {
	case d.Reason == startNotTold:
		return ClassStartNotTold
	case strings.HasPrefix(d.Reason, tooLarge):
		return ClassTooLarge
	case strings.HasPrefix(d.Reason, outbox.PastLimit):
		return ClassPastLimit
	}
	return ClassNotServed
}

// DeliveryOf is the delivery that a call of the twin's outbox is.
func DeliveryOf(c outbox.Call) Delivery {
	d := Delivery{Call: c, Details: detailsOf(c)}
	if c.Recorded != nil {
		if p, ok := c.Recorded.Payload.(hookdomain.DeliveryAttempted); ok {
			d.Attempt, d.Reason = &Attempt{Seq: c.Recorded.Seq, At: c.Recorded.At, DeliveryAttempted: p}, unsettled(p)
		}
	}
	return d
}

func detailsOf(c outbox.Call) (d Details) {
	if err := json.Unmarshal(c.About, &d); err != nil {
		panic(fmt.Errorf("%w: what delivery %d is about: %w", ErrRule, c.ID, err)) // every one the rules owe has them (call)
	}
	return d
}

// Attempt is what a consumer answered to a delivery, and when.
type Attempt struct {
	// Seq and At are the event's: At is when the attempt ended.
	Seq int64
	At  time.Time
	hookdomain.DeliveryAttempted
}

// unsettled is what no document says about an attempt's outcome.
func unsettled(p hookdomain.DeliveryAttempted) string {
	switch {
	case p.Status == hookdomain.StatusTimedOut:
		return "GitHub doesn't document the status_code of a delivery that timed out (W3)"
	case p.Status != "":
		return ""
	case p.Response != nil:
		return fmt.Sprintf("GitHub doesn't document whether a %d is a success (W4)", p.StatusCode)
	}
	return "GitHub doesn't document the status of a delivery whose connection failed in another way than being refused, or ended with no HTTP response (W20)"
}
