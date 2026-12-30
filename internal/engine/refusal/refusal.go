// Package refusal is how a twin's domain says why an event can't be, so that an API can
// answer in its service's words what the domain judged, and needn't judge it again.
//
// A domain's Check returns Because(reasons). A handler appends its event and asks Of what
// came back: it has one table from a Kind to a status and words. No status is here, and no
// domain has one (docs/server.md, "Refusals").
package refusal

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrNotImplemented means that an event says what the service allows and the twin doesn't
// model. The message names it.
var ErrNotImplemented = errors.New("not implemented by the twin")

// Kind names the rule that refuses. The domain that has the rule has a constant for it.
type Kind string

// Value is the kind of a value that can't be, or that the twin doesn't model: Field and
// Words are all there is to say of it.
const Value Kind = ""

// Reason is one thing that is wrong with an event.
type Reason struct {
	Kind Kind
	// Field is what the reason is about as the service's API names it, such as
	// provider_settings.trigger_mode, or empty where it is about the whole write.
	Field string
	// Words are the reason. Those of a Value come after the field's name ("can't be
	// blank"), and those of any other kind stand by themselves. An API may have others.
	Words string
	// Twin says that the refusal is the twin's own: the service allows it, or no source says
	// what it does.
	Twin bool
	// As is eventlog's error that it is, such as eventlog.ErrReference: nil is ErrInvalid.
	As error
}

func (r Reason) as() error {
	if r.As == nil {
		return eventlog.ErrInvalid
	}
	return r.As
}

// refused is reasons as an error, of which there is at least one.
type refused []Reason

// Because is the reasons as an event's error, or nil if there are none.
func Because(reasons ...Reason) error {
	if len(reasons) == 0 {
		return nil
	}
	return refused(slices.Clone(reasons))
}

// Of are the reasons of an error that Because made, however it was wrapped since, or nil.
func Of(err error) []Reason {
	if r, ok := errors.AsType[refused](err); ok {
		return slices.Clone(r)
	}
	return nil
}

// Has says whether an error is a refusal of a kind.
func Has(err error, k Kind) bool {
	return slices.ContainsFunc(Of(err), func(r Reason) bool { return r.Kind == k })
}

// theirs are the reasons that are the service's, which go before the twin's own: what the
// service would refuse is refused as it does, whatever else the twin can't do of it.
func (r refused) theirs() []Reason {
	return slices.DeleteFunc(slices.Clone(r), func(one Reason) bool { return one.Twin })
}

// Error says the first reason: of the service's, if it has any.
func (r refused) Error() string {
	if theirs := r.theirs(); len(theirs) > 0 {
		first := theirs[0]
		if first.Kind == Value && first.Field != "" {
			return fmt.Sprintf("%v: %s %s", first.as(), first.Field, first.Words)
		}
		return fmt.Sprintf("%v: %s", first.as(), first.Words)
	}
	first := r[0]
	if first.Field != "" {
		return fmt.Sprintf("%v: %v: %s: %s", first.as(), ErrNotImplemented, first.Field, first.Words)
	}
	return fmt.Sprintf("%v: %v: %s", first.as(), ErrNotImplemented, first.Words)
}

// Unwrap has eventlog's errors that the service's reasons are, or the twin's own and
// ErrNotImplemented if there are only those.
func (r refused) Unwrap() []error {
	all, out := r.theirs(), make([]error, 0, len(r)+1)
	if len(all) == 0 {
		all, out = r, append(out, ErrNotImplemented)
	}
	for _, one := range all {
		out = append(out, one.as())
	}
	return out
}

// Own is the twin's own refusal of a value: that it isn't modelled, or that no source says
// what it does.
func Own(field, words string) Reason { return Reason{Field: field, Words: words, Twin: true} }
