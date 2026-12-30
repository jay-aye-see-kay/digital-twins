// Package hookdomain is what is written of webhook deliveries (cards 183 and 189): what a
// consumer answered when the twin called it, and an App asking for a delivery again (a
// repository's admin does with orgdomain.RepoWebhookRedeliveryRequested, and an organisation's
// owner with orgdomain.OrgWebhookRedeliveryRequested). That a delivery is owed is derived
// (internal/webhook), but these come from outside, so they are causes. The answer
// is the harness's to say, not GitHub's; the asking is the App's.
//
// Whether the delivery that one names exists, whose it is, and whether it was to be sent, the
// webhook outbox says, which has them.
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

// SelfRecorded implements eventlog.SelfRecorded: the twin records it as it sends
// the delivery.
func (DeliveryAttempted) SelfRecorded() {}

// AttemptOf implements outbox.Attempt.
func (p DeliveryAttempted) AttemptOf() int64 { return p.Delivery }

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

// Check is why a write of this package's isn't taken, by what it says itself.
func Check(ev eventlog.Event) error {
	p, ok := ev.Payload.(RedeliveryRequested)
	switch {
	case !ok:
		return nil
	case !strings.HasSuffix(ev.Actor, orgdomain.BotSuffix):
		return fmt.Errorf("%w: an App asks for its webhook deliveries again, as its bot, not %q", eventlog.ErrNotAllowed, ev.Actor)
	case ev.Installation != 0:
		return fmt.Errorf("%w: an App asks for a webhook delivery again as itself, not through an installation", eventlog.ErrNotAllowed)
	}
	return orgdomain.CausedBefore(p.Delivery, ev)
}
