package hookdomain

import (
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// TypeDeliveryAttempted is the event type of DeliveryAttempted.
const TypeDeliveryAttempted eventlog.Type = "webhook_delivery_attempted"

// Ended is how an attempt ended, in the twin's words: no page has Buildkite's.
type Ended string

// The ends. All but Answered are of a request that got no answer.
const (
	Answered   Ended = "answered"   // with whatever status
	Refused    Ended = "refused"    // the other machine refused the connection
	Unresolved Ended = "unresolved" // its name has no address
	Untrusted  Ended = "untrusted"  // its certificate can't be verified
	TimedOut   Ended = "timed_out"
	Broken     Ended = "broken" // the connection failed in another way
)

// Header is one header of an answer.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// DeliveryAttempted is the one attempt at sending a webhook, and what came of it. The
// twin records it as it sends one.
type DeliveryAttempted struct {
	Delivery int64 `json:"delivery"`
	Ended    Ended `json:"ended"`
	// Status, Headers and Body are the answer's. Headers are sorted, without Date, which
	// is the other's real clock.
	Status  int      `json:"status,omitempty"`
	Headers []Header `json:"headers,omitzero"`
	// Body is the start of the body, or BodyBase64 is, for one that isn't a text; Cut is
	// that there was more.
	Body       string `json:"body,omitempty"`
	BodyBase64 []byte `json:"body_base64,omitzero"`
	Cut        bool   `json:"cut,omitempty"`
	// Duration is how far the twin's clock moved meanwhile, in seconds, so that the event's time
	// less this is when it was sent.
	Duration int64 `json:"duration"`
}

// WithBody is the attempt with an answer's body, text or not.
func (p DeliveryAttempted) WithBody(body []byte) DeliveryAttempted {
	if utf8.Valid(body) {
		p.Body = string(body)
	} else {
		p.BodyBase64 = body
	}
	return p
}

// EventType implements eventlog.Payload.
func (DeliveryAttempted) EventType() eventlog.Type { return TypeDeliveryAttempted }

// Unstepped implements eventlog.Unstepped: an answer is nothing done on Buildkite.
func (DeliveryAttempted) Unstepped() {}

// SelfRecorded implements eventlog.SelfRecorded.
func (DeliveryAttempted) SelfRecorded() {}

// AttemptOf implements outbox.Attempt.
func (p DeliveryAttempted) AttemptOf() int64 { return p.Delivery }

func (p DeliveryAttempted) check(db projection.DB, ev eventlog.Event) error {
	bad := func(class error, format string, args ...any) error {
		return fmt.Errorf("%w: the attempt at webhook delivery %d: %s", class, p.Delivery, fmt.Sprintf(format, args...))
	}
	answered := p.Ended == Answered
	switch {
	case ev.Actor != eventlog.HarnessActor:
		return bad(eventlog.ErrNotAllowed, "the harness records it, and not %q", ev.Actor)
	case p.Delivery < 1:
		return bad(eventlog.ErrReference, "there is no such delivery")
	case db.Has(`SELECT 1 FROM webhook_attempts WHERE delivery = ?`, p.Delivery):
		return bad(eventlog.ErrExists, "it has had its one attempt")
	case !slices.Contains([]Ended{Answered, Refused, Unresolved, Untrusted, TimedOut, Broken}, p.Ended):
		return bad(eventlog.ErrInvalid, "ended %q", p.Ended)
	case answered != (p.Status >= 100 && p.Status <= 999), !answered && (p.Status != 0 || p.Headers != nil || p.Body != "" || p.BodyBase64 != nil || p.Cut):
		return bad(eventlog.ErrInvalid, "it ended %q, with status %d: an answer has one, and nothing else has", p.Ended, p.Status)
	case p.Body != "" && p.BodyBase64 != nil:
		return bad(eventlog.ErrInvalid, "give one of body and body_base64")
	case p.Duration < 0:
		return bad(eventlog.ErrInvalid, "its duration is %d", p.Duration)
	}
	return nil
}

func (p DeliveryAttempted) apply(tx projection.Tx, _ eventlog.Event) {
	tx.Exec(`INSERT INTO webhook_attempts VALUES (?)`, p.Delivery)
}
