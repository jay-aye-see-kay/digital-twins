package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// What the families of reviews, review comments, threads and issue comments
// share: a notice about something said on an issue or a pull request.

// AboutSaid is what such a payload is about: the review, the comment or the
// thread, by its ID, from which the renderer finds the rest.
type AboutSaid struct {
	ID int64
	// Was is edited's: the text it had.
	Was string
}

// Why the twin can't make an edit's delivery.
const (
	saidRestated  = "whether an edit that leaves the text as it was is announced isn't documented (open question W31)"
	saidEmptyBody = "what changes.body.from is when there was no body isn't documented (open question W21)"
)

// oweIn owes a notice to the Apps on a repository.
func (c *Cause) oweIn(ctx context.Context, repo string, n Notice) error {
	id, err := c.Orgs.RepoID(ctx, repo)
	if err != nil {
		return fmt.Errorf("%s: %w", c.event, err)
	}
	n.To = Repository(id)
	return c.Owe(ctx, n)
}

// said is a rule that owes one notice, about what the write leaves.
func said[P write.Payload](action string, of func(P) (repo string, id int64)) Rule {
	return after(func(ctx context.Context, c *Cause, p P) error {
		repo, id := of(p)
		return c.oweIn(ctx, repo, Notice{Action: action, About: AboutSaid{ID: id}})
	})
}

// unsaid is the rule of a deletion: the payload is of the moment before it, the
// comment as it was and what it was on still counting it, as the published
// samples have it (open question W30).
func unsaid[P write.Payload](of func(P) (repo string, id int64)) Rule {
	return before(func(ctx context.Context, c *Cause, p P) (After, error) {
		repo, id := of(p)
		return nil, c.oweIn(ctx, repo, Notice{Action: deleted, About: AboutSaid{ID: id}})
	})
}

// resaid is the rule of an edit: changes has the old text.
func resaid[P write.Payload](on prdomain.Subject, of func(P) (repo string, id int64, body string)) Rule {
	return before(func(ctx context.Context, c *Cause, p P) (After, error) {
		repo, id, body := of(p)
		was, err := c.Pulls.SaidBody(ctx, on, id)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.event, err)
		}
		n := Notice{Action: edited, About: AboutSaid{ID: id, Was: was}}
		switch was {
		case body:
			n.Withheld = saidRestated
		case "":
			n.Withheld = saidEmptyBody
		}
		return func(ctx context.Context) error { return c.oweIn(ctx, repo, n) }, nil
	})
}
