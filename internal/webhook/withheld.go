package webhook

import (
	"context"
	"fmt"
	"reflect"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// withheld is the rule of an event type GitHub sends, or may send, the
// family's webhook event for and the twin can't make: every App that would get
// it has it listed, with the reason. action is empty if the twin can't name it.
// The payload type must be about a repository (repoOf).
func withheld(action, reason string) Rule {
	return func(_ context.Context, c *Cause) (After, error) {
		name, err := repoOf(c.Write.Payload)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) error {
			id, err := c.Orgs.RepoID(ctx, name)
			if err != nil {
				return fmt.Errorf("withheld %s: %w", c.event, err)
			}
			return c.Owe(ctx, Notice{Action: action, To: Repository(id), Withheld: reason})
		}, nil
	}
}

// repoOf is the full name of the repository a payload is about: its Repo, or
// for one that makes a repository, that one.
func repoOf(p write.Payload) (string, error) {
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
	return "", fmt.Errorf("%w: %s is about no one repository", ErrRule, p.WriteType())
}
