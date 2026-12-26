// Package hookdomain is the event-log domain of webhook deliveries (cards 183
// and 189): what a consumer answered when the twin called it, and an App asking
// for a delivery again (a repository's admin does with
// orgdomain.RepoWebhookRedeliveryRequested, and an organisation's owner with
// orgdomain.OrgWebhookRedeliveryRequested). That a delivery is owed is derived (internal/webhook), but
// these come from outside, so they are causes, and are recorded here. The answer
// is the harness's event, not GitHub's; the asking is the App's.
//
// The domain knows the log, not the deliveries, which need the projection and
// a renderer: whether the delivery an event names exists, and whose it is, is
// checked by the webhook outbox, as the log is loaded and before a redelivery is
// appended.
package hookdomain

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// TypeDeliveryAttempted is the type of DeliveryAttempted.
const TypeDeliveryAttempted eventlog.Type = "webhook_delivery_attempted"

// Status is how GitHub words the outcome of an attempt, or empty where no
// document says (docs/webhooks.md#time-and-failure).
type Status string

// The statuses. All but StatusOK are the words of GitHub's page
// "Troubleshooting webhooks".
const (
	StatusOK Status = "OK"
	// StatusRefused is a connection the consumer's machine refused.
	StatusRefused Status = "failed to connect to network"
	// StatusUnresolved is a host name with no address.
	StatusUnresolved Status = "failed to connect to host"
	// StatusCertificate is a TLS certificate that can't be verified.
	StatusCertificate Status = "peer certificate cannot be authenticated with given CA certificates"
	// StatusInvalid is a 4xx or a 5xx.
	StatusInvalid Status = "invalid HTTP response"
	// StatusTimedOut is no whole answer within TimeoutSeconds.
	StatusTimedOut Status = "timed out"
)

// TimeoutSeconds is how long GitHub waits for an answer, and so the duration of
// every attempt that timed out: not the clock's difference, which can be a
// second more, or none if the timeout was scripted.
const TimeoutSeconds = 10

// CodeNoConnection is the status code of an attempt that never connected, from
// the example of GitHub's hook-delivery schema (believed, W3).
const CodeNoConnection = http.StatusBadGateway

// Answered is the status of an attempt the consumer answered with the code. It
// is empty for one that is neither a success nor a failure in GitHub's docs: a
// redirect (W4), or a code of no known class.
func Answered(code int) Status {
	switch code / 100 {
	case 2:
		return StatusOK
	case 4, 5:
		return StatusInvalid
	}
	return ""
}

// TimedOut is the attempt at a delivery that got no answer in time. No document
// says what its status code is (W3), so it has none.
func TimedOut(delivery int64) DeliveryAttempted {
	return DeliveryAttempted{Delivery: delivery, Status: StatusTimedOut, Duration: TimeoutSeconds}
}

// Refused is the attempt at a delivery whose connection the consumer's machine
// refused.
func Refused(delivery int64) DeliveryAttempted {
	return DeliveryAttempted{Delivery: delivery, Status: StatusRefused, StatusCode: CodeNoConnection}
}

// Connected reports whether the consumer may have got the delivery: all but one
// that GitHub's words say it never connected for.
func (p DeliveryAttempted) Connected() bool {
	return p.Response != nil || p.StatusCode != CodeNoConnection
}

// Header is one header of a response.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Response is what the consumer answered.
type Response struct {
	// Headers are sorted by name, without Date: the consumer's real clock would
	// make no two runs' logs the same.
	Headers []Header `json:"headers,omitzero"`
	// Body is the body, or BodyBase64 is, for one that isn't UTF-8.
	Body       string `json:"body,omitempty"`
	BodyBase64 []byte `json:"body_base64,omitzero"`
	// Cut is whether the consumer sent more, or was cut off: Body is the start.
	Cut bool `json:"cut,omitempty"`
}

// Bytes is the body as it was sent.
func (r Response) Bytes() []byte {
	if r.BodyBase64 != nil {
		return r.BodyBase64
	}
	return []byte(r.Body)
}

// NewResponse is a response whose body survives being saved, text or not.
func NewResponse(headers []Header, body []byte, cut bool) *Response {
	if utf8.Valid(body) {
		return &Response{Headers: headers, Body: string(body), Cut: cut}
	}
	return &Response{Headers: headers, BodyBase64: body, Cut: cut}
}

// DeliveryAttempted is the one attempt at a delivery, and what came of it.
type DeliveryAttempted struct {
	// Delivery is the delivery's ID.
	Delivery int64 `json:"delivery"`
	// Status is left out when no document says what GitHub calls it.
	Status Status `json:"status,omitempty"`
	// StatusCode is the consumer's, CodeNoConnection when it was never
	// connected to, and left out when no document says.
	StatusCode int `json:"status_code,omitempty"`
	// Duration is how far the twin's clock moved meanwhile, in seconds, and
	// TimeoutSeconds for one that timed out.
	Duration int64 `json:"duration"`
	// Response is nil if the consumer didn't answer.
	Response *Response `json:"response,omitempty"`
}

// EventType implements eventlog.Payload.
func (DeliveryAttempted) EventType() eventlog.Type { return TypeDeliveryAttempted }

// Unstepped implements eventlog.Unstepped: an answer isn't a write on GitHub.
func (DeliveryAttempted) Unstepped() {}

// Unscheduled implements eventlog.Unscheduled: nobody can say in advance what a
// consumer will answer.
func (DeliveryAttempted) Unscheduled() {}

// SelfRecorded implements eventlog.SelfRecorded: the twin records it as it sends
// the delivery.
func (DeliveryAttempted) SelfRecorded() {}

// TypeRedeliveryRequested is the type of RedeliveryRequested.
const TypeRedeliveryRequested eventlog.Type = "webhook_redelivery_requested"

// RedeliveryRequested is an App asking, with its JWT and so as its bot, for one
// of its deliveries to be sent again (POST /app/hook/deliveries/{id}/attempts).
// It makes a new delivery.
type RedeliveryRequested struct {
	// Delivery is the ID of the one to send again, itself a redelivery or not.
	Delivery int64 `json:"delivery"`
}

// EventType implements eventlog.Payload.
func (RedeliveryRequested) EventType() eventlog.Type { return TypeRedeliveryRequested }

// Unscheduled implements eventlog.Unscheduled: whether a delivery can be sent
// again depends on what has become of it by then, which the log can't say.
func (RedeliveryRequested) Unscheduled() {}

// Domain implements eventlog.Domain.
type Domain struct {
	// attempted holds the deliveries that have had their one attempt.
	attempted map[int64]bool
}

var _ eventlog.Domain = (*Domain)(nil)

// New returns the domain.
func New() *Domain { return &Domain{attempted: map[int64]bool{}} }

// Payloads implements eventlog.Domain.
func (*Domain) Payloads() []eventlog.Payload {
	return []eventlog.Payload{DeliveryAttempted{}, RedeliveryRequested{}}
}

// Check implements eventlog.Domain.
func (d *Domain) Check(ev eventlog.Event) error {
	switch p := ev.Payload.(type) {
	case DeliveryAttempted:
		if ev.Actor != eventlog.HarnessActor {
			return fmt.Errorf("%w: only the harness (%q) records a webhook delivery's attempt, not %q", eventlog.ErrNotAllowed, eventlog.HarnessActor, ev.Actor)
		}
		if err := orgdomain.CausedBefore(p.Delivery, ev); err != nil {
			return err //nolint:wrapcheck // the log names the event
		}
		if d.attempted[p.Delivery] {
			return fmt.Errorf("%w: webhook delivery %d has had its one attempt", eventlog.ErrExists, p.Delivery)
		}
		return p.validate()
	case RedeliveryRequested:
		if !strings.HasSuffix(ev.Actor, orgdomain.BotSuffix) {
			return fmt.Errorf("%w: an App asks for its webhook deliveries again, as its bot, not %q", eventlog.ErrNotAllowed, ev.Actor)
		}
		if ev.Installation != 0 {
			return fmt.Errorf("%w: an App asks for a webhook delivery again as itself, not through an installation", eventlog.ErrNotAllowed)
		}
		return orgdomain.CausedBefore(p.Delivery, ev) //nolint:wrapcheck // the log names the event
	}
	return nil
}

// Apply implements eventlog.Domain.
func (d *Domain) Apply(ev eventlog.Event) {
	if p, ok := ev.Payload.(DeliveryAttempted); ok {
		d.attempted[p.Delivery] = true
	}
}

// validate checks that the status, the code and the response agree.
func (p DeliveryAttempted) validate() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: attempt at webhook delivery %d: %s", eventlog.ErrInvalid, p.Delivery, fmt.Sprintf(format, args...))
	}
	if p.Duration < 0 {
		return bad("its duration is %d", p.Duration)
	}
	if r := p.Response; r != nil {
		switch {
		case p.StatusCode < 100 || p.StatusCode > 999:
			return bad("status_code %d with a response", p.StatusCode)
		case p.Status != Answered(p.StatusCode):
			return bad("status %q for a response with status_code %d, want %q", p.Status, p.StatusCode, Answered(p.StatusCode))
		case r.Body != "" && r.BodyBase64 != nil:
			return bad("give one of body and body_base64")
		}
		return nil
	}
	switch p.Status {
	case StatusRefused, StatusUnresolved, StatusCertificate:
		if p.StatusCode != CodeNoConnection {
			return bad("status_code %d for %q, want %d", p.StatusCode, p.Status, CodeNoConnection)
		}
	case StatusTimedOut:
		if p.StatusCode != 0 || p.Duration != TimeoutSeconds {
			return bad("status_code %d and duration %d for %q, want none and %d", p.StatusCode, p.Duration, p.Status, TimeoutSeconds)
		}
	case "":
		if p.StatusCode != 0 {
			return bad("status_code %d with neither a status nor a response", p.StatusCode)
		}
	case StatusOK, StatusInvalid:
		return bad("status %q needs a response", p.Status)
	default:
		return bad("status %q isn't one GitHub documents", p.Status)
	}
	return nil
}
