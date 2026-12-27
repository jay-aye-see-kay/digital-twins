package refusal_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

func TestBecause(t *testing.T) {
	t.Parallel()
	blank := refusal.Reason{Field: "name", Words: "can't be blank"}
	unsaid := refusal.Reason{Field: "color", Words: "no page says", Twin: true}
	gone := refusal.Reason{Kind: "no-door", Field: "door_id", Words: "there is no door 3", As: eventlog.ErrReference}
	for _, c := range []struct {
		name    string
		reasons []refusal.Reason
		words   string
		is, not []error
	}{
		{"a value", []refusal.Reason{blank}, "invalid event: name can't be blank", []error{eventlog.ErrInvalid}, []error{refusal.ErrNotImplemented, eventlog.ErrReference}},
		{"another kind stands by itself", []refusal.Reason{gone}, "unknown reference: there is no door 3", []error{eventlog.ErrReference}, []error{eventlog.ErrInvalid}},
		{"the twin's own", []refusal.Reason{unsaid}, "invalid event: not implemented by the twin: color: no page says", []error{eventlog.ErrInvalid, refusal.ErrNotImplemented}, nil},
		{"the twin's own of no field", []refusal.Reason{{Kind: "k", Words: "teams", Twin: true}}, "invalid event: not implemented by the twin: teams", []error{refusal.ErrNotImplemented}, nil},
		{"the service's go first", []refusal.Reason{unsaid, gone, blank}, "unknown reference: there is no door 3", []error{eventlog.ErrReference, eventlog.ErrInvalid}, []error{refusal.ErrNotImplemented}},
	} {
		err := refusal.Because(c.reasons...)
		if err == nil || err.Error() != c.words {
			t.Errorf("%s: %v, want %q", c.name, err, c.words)
		}
		wrapped := fmt.Errorf("event 7: %w", err)
		for _, is := range c.is {
			if !errors.Is(wrapped, is) {
				t.Errorf("%s: is not %v", c.name, is)
			}
		}
		for _, not := range c.not {
			if errors.Is(wrapped, not) {
				t.Errorf("%s: is %v", c.name, not)
			}
		}
		if got := refusal.Of(wrapped); len(got) != len(c.reasons) || got[0] != c.reasons[0] {
			t.Errorf("%s: %v came back", c.name, got)
		}
	}
	if err := refusal.Because(); err != nil {
		t.Errorf("no reason is %v", err)
	}
	if got := refusal.Of(eventlog.ErrInvalid); got != nil {
		t.Errorf("an error that is none has the reasons %v", got)
	}
	if err := refusal.Because(blank, gone); !refusal.Has(err, "no-door") || refusal.Has(err, "door") || refusal.Has(nil, refusal.Value) {
		t.Error("Has finds another kind, or not its own")
	}
}
