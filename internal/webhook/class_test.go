package webhook

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
)

// TestClass: the reasons in each of the shapes they have, and that only a withheld delivery
// has a class, before a load and after.
func TestClass(t *testing.T) {
	t.Parallel()
	for reason, want := range map[string]string{
		checkAgain:                      "W35",
		jobCopied:                       "A35",
		packageAgain:                    "K6",
		refOfGroup:                      "Q70",
		testInactive:                    "W202",
		startNotTold:                    ClassStartNotTold,
		tooLarge + ": 1":                ClassTooLarge,
		commentNotServed:                ClassNotServed,
		outbox.PastLimit + ": this one": ClassPastLimit,
		"not implemented: which of its branches (fix-9, R18) (docs)":                        "R18",
		"not implemented: whether an App hears of it (K5 in docs/packages.md)":              "K5",
		"not implemented: the head_repository of a workflow run whose branch isn't (yet) A": ClassNotServed,
	} {
		if got := (Delivery{State: outbox.Withheld, Reason: reason}).Class(); got != want {
			t.Errorf("%s: %q, want %q", reason, got, want)
		}
		if got := (Delivery{State: outbox.Past, Reason: reason}).Class(); got != want {
			t.Errorf("%s, after a load: %q, want %q", reason, got, want)
		}
	}
	for _, d := range []Delivery{
		{State: outbox.Attempted, Reason: "GitHub doesn't document it (W3)", Attempt: &Attempt{}},
		{State: outbox.Blocked, Reason: "not loopback"},
		{State: outbox.Owed},
	} {
		if got := d.Class(); got != "" {
			t.Errorf("%s, and of class %q", d.State, got)
		}
	}
}
