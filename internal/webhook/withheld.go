package webhook

import (
	"context"
	"fmt"
	"reflect"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// withheld is the rule of an event type GitHub sends, or may send, the
// family's webhook event for and the twin can't make: every App that would get
// it has it listed, with the reason. action is empty if the twin can't name it.
// The payload type must be about a repository (repoOf).
func withheld(action, reason string) Rule {
	return func(_ context.Context, t *Tick) (After, error) {
		name, err := repoOf(t.Event.Payload)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) error {
			id, err := t.Orgs.RepoID(ctx, name)
			if err != nil {
				return fmt.Errorf("withheld %s: %w", t.event, err)
			}
			return t.Owe(ctx, Notice{Action: action, To: Repository(id), Withheld: reason})
		}, nil
	}
}

// unbuilt are the causes of a family no card has built yet: withheld, each. A
// card that builds one replaces its line with a rule.
func unbuilt(event string, types ...eventlog.Type) map[eventlog.Type]Rule {
	out := make(map[eventlog.Type]Rule, len(types))
	for _, typ := range types {
		out[typ] = withheld("", "not built: the twin doesn't make "+event+" payloads yet, and this may cause one")
	}
	return out
}

// repoOf is the full name of the repository a payload is about: its Repo, or
// for one that makes a repository, that one.
func repoOf(p eventlog.Payload) (string, error) {
	switch p := p.(type) {
	case orgdomain.RepoCreated:
		return p.Owner + "/" + p.Name, nil
	case orgdomain.RepoForked:
		return p.Owner + "/" + p.Name, nil
	case orgdomain.RepoGenerated:
		return p.Owner + "/" + p.Name, nil
	}
	if f := reflect.ValueOf(p).FieldByName("Repo"); f.Kind() == reflect.String {
		return f.String(), nil
	}
	return "", fmt.Errorf("%w: %s is about no one repository", ErrRule, p.EventType())
}
