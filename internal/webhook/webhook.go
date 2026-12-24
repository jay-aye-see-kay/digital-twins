// Package webhook derives the deliveries a webhook, a GitHub App's or a
// repository's or an organisation's own, is owed from the event log (docs/webhooks.md).
//
// A delivery is an effect, so it isn't an event. The Outbox works each one out
// in the tick of the event that causes it, payload included, and keeps it
// frozen: a pure function of the log, the origin the payloads' URLs have, and
// where the load of the log ended. What the consumer answered comes from outside, so
// that is an event (internal/eventlog/hookdomain), which the Outbox puts with
// its delivery. The Sender posts one, and touches nothing of the twin's.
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
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

var (
	// ErrCatalogue means the catalogue doesn't cover the event types exactly
	// once, or doesn't fit the table of webhook events. It is a mistake in the
	// code, not in an event.
	ErrCatalogue = errors.New("webhook catalogue")
	// ErrRule means a rule of the catalogue was given what it can't use, or
	// owes more deliveries than one event can have. It breaks the twin, as a
	// failed tick does.
	ErrRule = errors.New("webhook rule")
	// ErrAttempt means an attempt is recorded at a delivery that there isn't, or
	// that wasn't to be sent. It fails the load of a log that has one.
	ErrAttempt = errors.New("attempt at a webhook delivery")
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

// State is where a delivery stands.
type State string

// The states (docs/webhooks.md#driving-it).
const (
	// Owed is to be sent, now or at its due time.
	Owed State = "owed"
	// Past was caused by an event of the load, so it isn't owed.
	Past State = "past"
	// Withheld is one GitHub sends or may send and the twin can't make.
	Withheld State = "withheld"
	// InFlight is being posted. At most one delivery is.
	InFlight State = "in_flight"
	// Attempted has had its one attempt: Delivery.Attempt.
	Attempted State = "attempted"
	// Blocked wasn't sent, as its target isn't allowed.
	Blocked State = "blocked"
	// Dropped was lost by a fault rule: it is never sent, and GitHub's API has no
	// sign of it.
	Dropped State = "dropped"
)

// HookConfig is the webhook's configuration as it was when a delivery was derived,
// without its secret, which has signed the delivery already.
type HookConfig struct {
	ID               int64
	URL, ContentType string
	InsecureSSL      bool
}

// Header is one header of a delivery's request.
type Header struct{ Name, Value string }

// Delivery is one webhook event for one webhook, frozen when it was caused.
type Delivery struct {
	// ID is the delivery's own; GUID is X-GitHub-Delivery, the same for every
	// webhook the event goes to.
	ID   int64
	GUID string
	// Seq is the sequence of the event that caused it.
	Seq int64
	// App and AppSlug are the App it goes to, and HookRepo or HookOrg the
	// repository or organisation whose own webhook it goes to: one of the three, 0
	// and empty for those it isn't.
	App               int64
	AppSlug           string
	HookRepo, HookOrg int64
	// Installation is the installation it goes through (0 for ping and for a
	// repository's or an organisation's own webhook) and Repo the repository it is about (0 for none).
	Installation int64
	Repo         int64
	// Event and Action name it; Action is empty for an event without one.
	Event, Action string
	Hook          HookConfig
	// Headers and Body are the request, to be sent as they are: Body is what
	// the signatures sign. A withheld delivery has neither.
	Headers []Header
	Body    []byte
	// RedeliveryOf is the ID of the delivery this one sends again, 0 for one that
	// isn't a redelivery. Seq is then the sequence of the asking.
	RedeliveryOf int64
	// DuplicateOf is the ID of the delivery a fault rule had this one repeat, 0
	// for one that isn't a duplicate.
	DuplicateOf int64
	// Fault is the fault rule that fired for it, nil for none (fault.go).
	Fault *faultproj.Rule
	// Due is when it is to be sent. One that is reordered may wait longer (turn).
	Due   time.Time
	State State
	// Reason is why it is withheld or blocked. A Past one that would have been
	// withheld has it too. For an Attempted one it is what no document says
	// about the outcome, and empty for most.
	Reason string
	// Attempt is what came of sending it, nil until then. It is never changed.
	Attempt *Attempt
}

// Attempt is what a consumer answered to a delivery, and when.
type Attempt struct {
	// Seq and At are the event's: At is when the attempt ended.
	Seq int64
	At  time.Time
	hookdomain.DeliveryAttempted
}

// Settled reports whether there is nothing left to send: no delivery is owed,
// in flight or blocked. due is when the first that is owed falls due, nil if
// none is. They are all there are, in the order of their IDs.
func Settled(deliveries []Delivery) (settled bool, due *time.Time) {
	settled = true
	for i, d := range deliveries {
		switch d.State {
		case Owed:
			settled = false
			if turnOf(deliveries, i) == held {
				continue // the one it waits for is owed too, and due no later
			}
			if due == nil || d.Due.Before(*due) {
				due = &d.Due
			}
		case InFlight, Blocked:
			settled = false
		case Past, Withheld, Attempted, Dropped:
		}
	}
	return settled, due
}
