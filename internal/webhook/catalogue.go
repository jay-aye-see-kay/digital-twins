package webhook

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Family is one webhook event: what each event type that can cause it owes.
// It is declared in the event's own file (family_<event>.go) and listed once,
// in families. An event type can be in several families.
type Family struct {
	// Event is the webhook event's name, one of orgdomain.WebhookEvents.
	Event string
	// Causes are the event types that cause it, each with its rule.
	Causes map[eventlog.Type]Rule
}

// Rule says what one event owes of its family's webhook event. It runs before
// the event is applied, so the World it reads is the old one: a rule that
// announces what the event removes calls Tick.Owe there. It returns what to do
// once the event is applied, nil for nothing, which can close over what the
// rule read before.
//
// Make one with before, after or withheld.
type Rule func(ctx context.Context, t *Tick) (After, error)

// After is the part of a rule that runs once the event is applied.
type After func(ctx context.Context) error

// families are the webhook events, in the order one cause's deliveries come in
// (docs/webhooks.md#events: the twin's choice, one GitHub allows). To add an
// event, add its file and its line.
func families() []Family {
	return []Family{
		installation(),
		installationRepositories(),
		ping(),
		push(),
		pullRequest(),
		mergeGroup(),
		pullRequestReview(),
		pullRequestReviewComment(),
		pullRequestReviewThread(),
		issues(),
		subIssues(),
		issueDependencies(),
		issueComment(),
		commitComment(),
		label(),
		milestone(),
		workflowDispatch(), // before the run it starts
		repositoryDispatch(),
		workflowJob(),
		checkRun(),
		checkSuite(),
		workflowRun(), // after its jobs, and their check runs
		status(),
		deployment(),
		deploymentStatus(),
		deploymentReview(),
		branchProtectionRule(),
		registryPackage(),
		ownPackage(),
		repositoryRuleset(),
		repository(),
		public(),
		fork(),
		create(),
		deletion(),
		release(), // after the push and the create of the tag it made
		star(),
		watch(),
		organization(),
		team(),
		membership(),
		teamAdd(),
		member(),
		orgBlock(),
	}
}

// before is a rule for one payload type that needs the old world: f runs before
// the event is applied, and what it returns after.
func before[P eventlog.Payload](f func(ctx context.Context, t *Tick, p P) (After, error)) Rule {
	return func(ctx context.Context, t *Tick) (After, error) {
		p, ok := t.Event.Payload.(P)
		if !ok {
			return nil, fmt.Errorf("%w: %s holds a %T", ErrRule, t.Event.Type(), t.Event.Payload)
		}
		return f(ctx, t, p)
	}
}

// after is a rule for one payload type that needs only the new world: f runs
// once the event is applied.
func after[P eventlog.Payload](f func(ctx context.Context, t *Tick, p P) error) Rule {
	return before(func(_ context.Context, t *Tick, p P) (After, error) {
		return func(ctx context.Context) error { return f(ctx, t, p) }, nil
	})
}

// also adds a rule for an event type to those a family has, to run after its own.
func also(causes map[eventlog.Type]Rule, typ eventlog.Type, next Rule) {
	first, ok := causes[typ]
	if !ok {
		causes[typ] = next
		return
	}
	causes[typ] = both(first, next)
}

// both is one rule, then the other.
func both(first, next Rule) Rule {
	return func(ctx context.Context, t *Tick) (After, error) {
		var afters []After
		for _, r := range []Rule{first, next} {
			run, err := r(ctx, t)
			if err != nil {
				return nil, err
			}
			if run != nil {
				afters = append(afters, run)
			}
		}
		return func(ctx context.Context) error {
			for _, run := range afters {
				if err := run(ctx); err != nil {
					return err
				}
			}
			return nil
		}, nil
	}
}

// rule is a family's rule for one event type, with the family's place in the
// catalogue.
type rule struct {
	family int
	event  string
	run    Rule
}

// catalogue is what every event type owes.
type catalogue struct {
	rules map[eventlog.Type][]rule
}

// newCatalogue puts the families and the silent types together. It refuses,
// naming each: a type of the log with no row or in both, a row for a type the
// log doesn't have, a silent type without a reason, a family listed twice, and
// families that aren't exactly the webhook events of orgdomain.WebhookEvents.
func newCatalogue(families []Family, silent map[eventlog.Type]string, types []eventlog.Type) (*catalogue, error) {
	c := &catalogue{rules: map[eventlog.Type][]rule{}}
	var errs []error
	refuse := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("%w: %s", ErrCatalogue, fmt.Sprintf(format, args...)))
	}
	listed := map[string]bool{}
	for i, f := range families {
		if listed[f.Event] {
			refuse("%s is listed twice", f.Event)
		}
		listed[f.Event] = true
		for _, typ := range slices.Sorted(maps.Keys(f.Causes)) {
			c.rules[typ] = append(c.rules[typ], rule{family: i, event: f.Event, run: f.Causes[typ]})
		}
	}
	for _, e := range orgdomain.WebhookEvents() {
		if !listed[e.Name] {
			refuse("%s is a webhook event an App can get, and has no family", e.Name)
		}
		delete(listed, e.Name)
	}
	for _, name := range slices.Sorted(maps.Keys(listed)) {
		refuse("%s isn't in orgdomain.WebhookEvents", name)
	}
	for _, typ := range types {
		reason, quiet := silent[typ]
		switch owes := len(c.rules[typ]) > 0; {
		case owes && quiet:
			refuse("event type %s is both in a family and silent", typ)
		case !owes && !quiet:
			refuse("event type %s has no row: add it to the families it causes and say family in its row of internal/eventlog/typetable, or say silent: there with the reason (docs/webhooks.md#adding-an-event)", typ)
		case quiet && reason == "":
			refuse("event type %s is silent without a reason", typ)
		}
	}
	for _, typ := range slices.Sorted(maps.Keys(c.rules)) {
		if !slices.Contains(types, typ) {
			refuse("event type %s is in a family and not in the log", typ)
		}
	}
	for _, typ := range slices.Sorted(maps.Keys(silent)) {
		if !slices.Contains(types, typ) {
			refuse("event type %s is silent and not in the log", typ)
		}
	}
	return c, errors.Join(errs...)
}
